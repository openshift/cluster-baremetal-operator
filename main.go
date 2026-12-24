/*

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"context"
	"crypto/tls"
	"flag"
	"os"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	_ "k8s.io/client-go/plugin/pkg/client/auth/gcp"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
	"k8s.io/klog/v2/klogr"
	"k8s.io/utils/clock"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/metrics/filters"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"

	// +kubebuilder:scaffold:imports

	baremetalv1alpha1 "github.com/metal3-io/baremetal-operator/apis/metal3.io/v1alpha1"
	osconfigv1 "github.com/openshift/api/config/v1"
	machinev1beta1 "github.com/openshift/api/machine/v1beta1"
	osclientset "github.com/openshift/client-go/config/clientset/versioned"
	metal3iov1alpha1 "github.com/openshift/cluster-baremetal-operator/api/v1alpha1"
	"github.com/openshift/cluster-baremetal-operator/controllers"
	"github.com/openshift/cluster-baremetal-operator/internal/tlsprofile"
	"github.com/openshift/cluster-baremetal-operator/provisioning"
	utiltls "github.com/openshift/controller-runtime-common/pkg/tls"
	"github.com/openshift/library-go/pkg/operator/events"
	"github.com/openshift/library-go/pkg/operator/resource/resourceapply"
)

var (
	scheme = runtime.NewScheme()
)

func init() {
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(metal3iov1alpha1.AddToScheme(scheme))
	utilruntime.Must(osconfigv1.AddToScheme(scheme))
	utilruntime.Must(machinev1beta1.AddToScheme(scheme))
	utilruntime.Must(baremetalv1alpha1.AddToScheme(scheme))

	// +kubebuilder:scaffold:scheme
	// The following is needed to read the Infrastructure CR
	utilruntime.Must(osconfigv1.Install(scheme))
}

func secretCacheNamespaces() map[string]cache.Config {
	return map[string]cache.Config{
		controllers.ComponentNamespace:        {},
		provisioning.OpenshiftConfigNamespace: {FieldSelector: fields.OneTermEqualSelector("metadata.name", provisioning.PullSecretName)},
	}
}

func defaultCacheNamespaces() map[string]cache.Config {
	return map[string]cache.Config{controllers.ComponentNamespace: {}}
}

func main() {
	var metricsAddr string
	var enableLeaderElection bool
	var imagesJSONFilename string

	klog.InitFlags(nil)
	flag.StringVar(&metricsAddr, "metrics-addr", ":8443", "The address the metric endpoint binds to.")
	flag.BoolVar(&enableLeaderElection, "enable-leader-election", false,
		"Enable leader election for controller manager. Enabling this will ensure there is only one active controller manager.")
	flag.StringVar(&imagesJSONFilename, "images-json", "/etc/cluster-baremetal-operator/images/images.json",
		"The location of the file containing the images to use for our operands.")
	flag.Parse()

	ctrl.SetLogger(klogr.New())

	releaseVersion := os.Getenv("RELEASE_VERSION")
	if releaseVersion == "" {
		klog.Info("Environment variable RELEASE_VERSION not provided")
	}

	config := ctrl.GetConfigOrDie()
	osClient := osclientset.NewForConfigOrDie(rest.AddUserAgent(config, controllers.ComponentName))

	// Read the APIServer CR to check tlsAdherence and optionally apply
	// the cluster-wide TLS profile to the CBO webhook and metrics servers.
	k8sClient, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		klog.ErrorS(err, "unable to create client for TLS profile fetch")
		os.Exit(1)
	}

	tlsFetchCtx, tlsFetchCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer tlsFetchCancel()

	featureGates, err := controllers.ReadFeatureGates(tlsFetchCtx, osClient, releaseVersion)
	if err != nil {
		klog.ErrorS(err, "unable to get feature gates")
		os.Exit(1)
	}

	var webhookTLSOpts []func(*tls.Config)
	var tlsProfileSpec osconfigv1.TLSProfileSpec
	var tlsAdherencePolicy osconfigv1.TLSAdherencePolicy

	if tlsAdherencePolicy, err = utiltls.FetchAPIServerTLSAdherencePolicy(tlsFetchCtx, k8sClient); err != nil {
		klog.ErrorS(err, "unable to get TLS Adherence Policy from APIServer")
		os.Exit(1)
	}

	// Always fetch the current TLS profile so the SecurityProfileWatcher is
	// seeded with the real value, regardless of whether enforcement is active.
	tlsProfileSpec, err = utiltls.FetchAPIServerTLSProfile(tlsFetchCtx, k8sClient)
	if err != nil {
		klog.ErrorS(err, "unable to get TLS profile from APIServer")
		os.Exit(1)
	}

	// Only apply the TLS profile to the webhook and metrics servers when adherence is enforced.
	if provisioning.ShouldHonorClusterTLSProfile(tlsAdherencePolicy) {
		tlsProfileForServers, err := tlsprofile.ForCluster(featureGates.ApplyTLSProfileFeatureGates(tlsProfileSpec))
		if err != nil {
			klog.ErrorS(err, "unable to apply cluster TLS profile to webhook and metrics servers")
			os.Exit(1)
		}

		tlsConfig, unsupportedTLSSettings, tlsConfigErr := utiltls.NewTLSConfigFromProfile(tlsProfileForServers)
		if tlsConfigErr != nil {
			klog.ErrorS(tlsConfigErr, "unable to create TLS configuration from APIServer TLS profile")
			os.Exit(1)
		}
		if len(unsupportedTLSSettings) > 0 {
			klog.Infof("TLS configuration contains unsupported ciphers or groups that will be ignored: %v", unsupportedTLSSettings)
		}
		webhookTLSOpts = append(webhookTLSOpts, tlsConfig)
		klog.Info("Applying cluster TLS profile to webhook and metrics servers")
	} else {
		klog.Info("Cluster TLS adherence does not require enforcement, using defaults")
	}

	controllerOptions := ctrl.Options{
		Scheme: scheme,
		Metrics: server.Options{
			BindAddress:    metricsAddr,
			SecureServing:  true,
			FilterProvider: filters.WithAuthenticationAndAuthorization,
			CertDir:        "/etc/tls/private",
			TLSOpts:        webhookTLSOpts,
		},
		WebhookServer: webhook.NewServer(webhook.Options{
			Port:    9443,
			TLSOpts: webhookTLSOpts,
			CertDir: "/etc/cluster-baremetal-operator/tls",
		}),
		Cache: cache.Options{
			DefaultNamespaces: defaultCacheNamespaces(),
			ByObject: map[client.Object]cache.ByObject{
				&corev1.Secret{}: {
					Namespaces: secretCacheNamespaces(),
				},
				&unstructured.Unstructured{
					Object: map[string]interface{}{
						"apiVersion": "monitoring.coreos.com/v1",
						"kind":       "ServiceMonitor",
					},
				}: {
					Namespaces: map[string]cache.Config{
						controllers.ComponentNamespace: {},
					},
				},
				&unstructured.Unstructured{
					Object: map[string]interface{}{
						"apiVersion": "monitoring.coreos.com/v1",
						"kind":       "PrometheusRule",
					},
				}: {
					Namespaces: map[string]cache.Config{
						controllers.ComponentNamespace: {},
					},
				},
			},
		},
	}

	if enableLeaderElection {
		controllerOptions.LeaderElection = true
		controllerOptions.LeaderElectionReleaseOnCancel = true
		controllerOptions.LeaderElectionID = "cluster-baremetal-operator"
		controllerOptions.LeaderElectionNamespace = controllers.ComponentNamespace

		// these values match library-go LeaderElectionDefaulting, to produce this outcome
		// see https://github.com/openshift/library-go/blob/release-4.15/pkg/config/leaderelection/leaderelection.go#L97-L105
		// 1. clock skew tolerance is leaseDuration-renewDeadline == 30s
		// 2. kube-apiserver downtime tolerance is == 78s
		//      lastRetry=floor(renewDeadline/retryPeriod)*retryPeriod == 104
		//      downtimeTolerance = lastRetry-retryPeriod == 78s
		// 3. worst non-graceful lease acquisition is leaseDuration+retryPeriod == 163s
		// 4. worst graceful lease acquisition is retryPeriod == 26s
		leaseDuration := 137 * time.Second
		renewDeadline := 107 * time.Second
		retryPeriod := 26 * time.Second
		controllerOptions.LeaseDuration = &leaseDuration
		controllerOptions.RenewDeadline = &renewDeadline
		controllerOptions.RetryPeriod = &retryPeriod
	}

	mgr, err := ctrl.NewManager(config, controllerOptions)
	if err != nil {
		klog.ErrorS(err, "unable to start manager")
		os.Exit(1)
	}

	kubeClient := kubernetes.NewForConfigOrDie(rest.AddUserAgent(config, controllers.ComponentName))
	dynamicClient := dynamic.NewForConfigOrDie(rest.AddUserAgent(config, controllers.ComponentName))

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer startupCancel()

	enabledFeatures, err := controllers.EnabledFeatures(startupCtx, osClient)
	if err != nil {
		klog.ErrorS(err, "unable to get enabled features")
		os.Exit(1)
	}

	enableWebhook := provisioning.WebhookDependenciesReady(osClient)
	resourceCache := resourceapply.NewResourceCache()

	if err = (&controllers.ProvisioningReconciler{
		Client:          mgr.GetClient(),
		DynamicClient:   dynamicClient,
		Scheme:          mgr.GetScheme(),
		OSClient:        osClient,
		KubeClient:      kubeClient,
		ReleaseVersion:  releaseVersion,
		ImagesFilename:  imagesJSONFilename,
		WebHookEnabled:  enableWebhook,
		EnabledFeatures: enabledFeatures,
		FeatureGates:    featureGates,
		ResourceCache:   resourceCache,
	}).SetupWithManager(mgr); err != nil {
		klog.ErrorS(err, "unable to create controller", "controller", "Provisioning")
		os.Exit(1)
	}
	if controllers.IsEnabled(enabledFeatures) && enableWebhook {
		info := &provisioning.ProvisioningInfo{
			Client:        kubeClient,
			EventRecorder: events.NewLoggingEventRecorder(controllers.ComponentName, clock.RealClock{}),
			Namespace:     controllers.ComponentNamespace,
			OSClient:      osClient,
			ResourceCache: resourceCache,
		}
		if err = provisioning.EnableValidatingWebhook(info, mgr, enabledFeatures); err != nil {
			klog.ErrorS(err, "problem enabling validating webhook")
			os.Exit(1)
		}
	}
	ctx, cancel := context.WithCancel(ctrl.SetupSignalHandler())
	defer cancel()

	// Watch the APIServer CR for changes to both tlsAdherence and the TLS
	// security profile. Always registered so that transitions in either
	// direction (e.g. tlsAdherence "" -> "StrictAllComponents" or vice
	// versa) trigger a graceful restart.
	tlsWatcher := &utiltls.SecurityProfileWatcher{
		Client:                    mgr.GetClient(),
		InitialTLSProfileSpec:     tlsProfileSpec,
		InitialTLSAdherencePolicy: tlsAdherencePolicy,
		OnAdherencePolicyChange: func(ctx context.Context, tlsAdherencePolicy, newTlsAdherencePolicy osconfigv1.TLSAdherencePolicy) {
			klog.Infof("TLS adherence policy has changed, initiating a shutdown to reload it. %q: %+v, %q: %+v",
				"old TLS Adherence policy", tlsAdherencePolicy,
				"new TLS Adherence policy", newTlsAdherencePolicy,
			)
			cancel()
		},
	}

	// Only add watcher for TLS profile if TLS Adherence is enabled
	if provisioning.ShouldHonorClusterTLSProfile(tlsAdherencePolicy) {
		tlsWatcher.OnProfileChange = func(ctx context.Context, old, new osconfigv1.TLSProfileSpec) {
			if featureGates.TLSProfileChanged(old, new) {
				klog.Info("TLS profile changed, shutting down")
				cancel()
			}
		}
	}

	if err := tlsWatcher.SetupWithManager(mgr); err != nil {
		klog.ErrorS(err, "unable to create TLS config watcher controller")
		os.Exit(1)
	}

	// Watch the FeatureGate CR for changes to the active feature set. When it
	// changes, restart so the operator picks up the new feature gate configuration.
	fgWatcher := &controllers.FeatureGateWatcher{
		Client:         mgr.GetClient(),
		ReleaseVersion: releaseVersion,
		Current:        featureGates,
		OnChange: func(ctx context.Context) {
			klog.Infof("Feature gate set has changed, initiating a shutdown to reload it")
			cancel()
		},
	}
	if err := fgWatcher.SetupWithManager(mgr); err != nil {
		klog.ErrorS(err, "unable to create feature gate watcher controller")
		os.Exit(1)
	}
	// +kubebuilder:scaffold:builder

	klog.Info("starting manager")
	if err := mgr.Start(ctx); err != nil {
		klog.ErrorS(err, "problem running manager")
		os.Exit(1)
	}
}
