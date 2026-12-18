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

package controllers

import (
	"context"
	"fmt"
	"net"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/ghodss/yaml"
	"github.com/pkg/errors"
	"github.com/stretchr/stew/slice"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/selection"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/record"
	"k8s.io/klog/v2"
	"k8s.io/utils/clock"
	utilnet "k8s.io/utils/net"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	baremetalv1alpha1 "github.com/metal3-io/baremetal-operator/apis/metal3.io/v1alpha1"
	osconfigv1 "github.com/openshift/api/config/v1"
	machinev1beta1 "github.com/openshift/api/machine/v1beta1"
	osclientset "github.com/openshift/client-go/config/clientset/versioned"
	metal3iov1alpha1 "github.com/openshift/cluster-baremetal-operator/api/v1alpha1"
	"github.com/openshift/cluster-baremetal-operator/internal/tlsprofile"
	"github.com/openshift/cluster-baremetal-operator/provisioning"
	utiltls "github.com/openshift/controller-runtime-common/pkg/tls"
	"github.com/openshift/library-go/pkg/operator/events"
	"github.com/openshift/library-go/pkg/operator/resource/resourceapply"
)

const (
	// ComponentNamespace is namespace where CBO resides
	ComponentNamespace = "openshift-machine-api"
	// ComponentName is the full name of CBO
	ComponentName = "cluster-baremetal-operator"
	// install-config access details
	clusterConfigName      = "cluster-config-v1"
	clusterConfigKey       = "install-config"
	clusterConfigNamespace = "kube-system"
	// Annotation linking a machine to a host
	HostAnnotation = "metal3.io/BareMetalHost"
)

// ProvisioningReconciler reconciles a Provisioning object
type ProvisioningReconciler struct {
	// This client, initialized using mgr.Client() above, is a split client
	// that reads objects from the cache and writes to the apiserver
	Client          client.Client
	DynamicClient   dynamic.Interface
	Scheme          *runtime.Scheme
	OSClient        osclientset.Interface
	KubeClient      kubernetes.Interface
	ReleaseVersion  string
	ImagesFilename  string
	WebHookEnabled  bool
	NetworkStack    provisioning.NetworkStackType
	EnabledFeatures metal3iov1alpha1.EnabledFeatures
	FeatureGates    FeatureGates
	ResourceCache   resourceapply.ResourceCache
	EventRecorder   record.EventRecorder
}

type ensureFunc func(*provisioning.ProvisioningInfo) (bool, error)

// +kubebuilder:rbac:namespace=openshift-machine-api,groups="",resources=configmaps;secrets;services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:namespace=openshift-machine-api,groups="",resources=pods,verbs=get;list;watch
// +kubebuilder:rbac:namespace=openshift-machine-api,groups=security.openshift.io,resources=securitycontextconstraints,verbs=use
// +kubebuilder:rbac:namespace=openshift-machine-api,groups=apps,resources=deployments;daemonsets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:namespace=openshift-machine-api,groups=monitoring.coreos.com,resources=servicemonitors;prometheusrules,verbs=create;watch;get;list;patch;delete;update

// +kubebuilder:rbac:groups=authentication.k8s.io,resources=tokenreviews,verbs=create
// +kubebuilder:rbac:groups=authorization.k8s.io,resources=subjectaccessreviews,verbs=create
// +kubebuilder:rbac:groups=config.openshift.io,resources=apiservers,verbs=get;list;watch
// +kubebuilder:rbac:groups=config.openshift.io,resources=imagedigestmirrorsets,verbs=get;list;watch
// +kubebuilder:rbac:groups=config.openshift.io,resources=proxies,verbs=get;list;watch
// +kubebuilder:rbac:groups=config.openshift.io,resources=featuregates,verbs=get;list;watch
// +kubebuilder:rbac:groups=config.openshift.io,resources=infrastructures,verbs=get;list;watch
// +kubebuilder:rbac:groups=config.openshift.io,resources=networks,verbs=get;list;watch
// +kubebuilder:rbac:groups=security.openshift.io,resources=securitycontextconstraints,verbs=use
// +kubebuilder:rbac:groups=config.openshift.io,resources=clusteroperators;clusteroperators/status,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=config.openshift.io,resources=infrastructures;infrastructures/status,verbs=get
// +kubebuilder:rbac:groups="",resources=events,verbs=create;watch;list;patch
// +kubebuilder:rbac:groups="",resources=configmaps;secrets;services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps,resources=deployments;daemonsets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=machine.openshift.io,resources=machines,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal3.io,resources=provisionings;provisionings/finalizers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=provisionings/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=baremetalhosts,verbs=get;list;watch;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=baremetalhosts/status;baremetalhosts/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal3.io,resources=hostfirmwaresettings,verbs=get;create;list;watch;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=hostfirmwaresettings/status,verbs=update
// +kubebuilder:rbac:groups=metal3.io,resources=firmwareschemas,verbs=get;create;list;watch;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=preprovisioningimages,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=preprovisioningimages/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=bmceventsubscriptions,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=bmceventsubscriptions/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=admissionregistration.k8s.io,resources=validatingwebhookconfigurations,verbs=get;list;watch;update;patch;create;delete
// +kubebuilder:rbac:groups=metal3.io,resources=hardwaredata,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=hostfirmwarecomponents,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=hostfirmwarecomponents/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=hostfirmwarecomponents/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal3.io,resources=dataimages,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=dataimages/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=dataimages/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal3.io,resources=hostupdatepolicies,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=hostupdatepolicies/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=hostupdatepolicies/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal3.io,resources=hostclaims,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=metal3.io,resources=hostclaims/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=metal3.io,resources=hostclaims/finalizers,verbs=update
// +kubebuilder:rbac:groups=metal3.io,resources=hostdeploypolicies,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal3.io,resources=hostnetworkattachments,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal3.io,resources=baremetalswitches,verbs=get;list;watch
// +kubebuilder:rbac:groups=metal3.io,resources=baremetalswitches/status,verbs=get;update;patch

func (r *ProvisioningReconciler) readProvisioningCR(ctx context.Context) (*metal3iov1alpha1.Provisioning, error) {
	// Fetch the Provisioning instance
	instance := &metal3iov1alpha1.Provisioning{}
	namespacedName := types.NamespacedName{Name: metal3iov1alpha1.ProvisioningSingletonName, Namespace: ""}
	if err := r.Client.Get(ctx, namespacedName, instance); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "unable to read Provisioning CR")
	}
	return instance, nil
}

type InstallConfigData struct {
	SSHKey string
}

func (r *ProvisioningReconciler) readSSHKey() string {
	installConfigData := InstallConfigData{}
	clusterConfig, err := r.KubeClient.CoreV1().ConfigMaps(clusterConfigNamespace).Get(context.Background(), clusterConfigName, metav1.GetOptions{})
	if err != nil {
		klog.Warningf("Error: %v", err)
		return ""
	}
	err = yaml.Unmarshal([]byte(clusterConfig.Data[clusterConfigKey]), &installConfigData)
	if err != nil {
		klog.Warningf("Error: %v", err)
		return ""
	}
	return strings.TrimSpace(installConfigData.SSHKey)
}

func (r *ProvisioningReconciler) checkDaemonSet(state appsv1.DaemonSetConditionType, stateError error, name string, deleter func() error) error {
	if stateError != nil {
		msg := fmt.Sprintf("%s daemonset inaccessible", name)
		err := r.updateCOStatus(ReasonResourceNotFound, msg, "")
		if err != nil {
			return fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}

		return errors.Wrapf(stateError, "failed to determine state of %s daemonset", name)
	}

	if state == provisioning.DaemonSetReplicaFailure {
		msg := fmt.Sprintf("%s rollout taking too long", name)
		err := r.updateCOStatus(ReasonDeployTimedOut, msg, "")
		if err != nil {
			return fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}

		return errors.New(msg)
	}

	if state == provisioning.DaemonSetDisabled {
		return deleter()
	}

	return nil
}

func getSuccessStatus(imageCacheState appsv1.DaemonSetConditionType, ironicProxyState appsv1.DaemonSetConditionType) string {
	parts := []string{"metal3 pod"}
	if imageCacheState == provisioning.DaemonSetAvailable {
		parts = append(parts, "image cache")
	} else if imageCacheState != provisioning.DaemonSetDisabled {
		return ""
	}

	if ironicProxyState == provisioning.DaemonSetAvailable {
		parts = append(parts, "ironic proxy")
	} else if ironicProxyState != provisioning.DaemonSetDisabled {
		return ""
	}

	if len(parts) > 1 {
		return fmt.Sprintf("%s are running", strings.Join(parts, ", "))
	} else {
		return fmt.Sprintf("%s is running", parts[0])
	}
}

// Reconcile updates the cluster settings when the Provisioning
// resource changes
func (r *ProvisioningReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	// provisioning.metal3.io is a singleton
	// Note: this check is here to make sure that the early startup configuration
	// is correct. For day 2 operatations the webhook will validate this.
	if req.Name != metal3iov1alpha1.ProvisioningSingletonName {
		klog.Info("ignoring invalid CR", "name", req.Name)
		return ctrl.Result{}, nil
	}

	// Make sure ClusterOperator exists
	err := r.ensureClusterOperator()
	if err != nil {
		return ctrl.Result{}, err
	}

	if !IsEnabled(r.EnabledFeatures) {
		// set ClusterOperator status to disabled=true, available=true
		// We're disabled; don't requeue
		return ctrl.Result{}, errors.Wrapf(
			r.updateCOStatus(ReasonUnsupported, "Nothing to do on this Platform", ""),
			"unable to put %q ClusterOperator in Disabled state", clusterOperatorName)
	}

	result := ctrl.Result{}
	if !r.WebHookEnabled {
		if provisioning.WebhookDependenciesReady(r.OSClient) {
			klog.Info("restarting to enable the webhook")
			os.Exit(1)
		}
		// Keep checking for our webhook dependencies to be ready, so we can
		// enable the webhook.
		result.RequeueAfter = 5 * time.Minute
	}

	baremetalConfig, err := r.readProvisioningCR(ctx)
	if err != nil {
		// Error reading the object - requeue the request.
		return ctrl.Result{}, err
	}
	if baremetalConfig == nil {
		// Provisioning configuration not available at this time.
		// Cannot proceed wtih metal3 deployment.
		klog.Info("Provisioning CR not found")
		return result, errors.Wrapf(
			r.updateCOStatus(ReasonProvisioningCRNotFound, "Waiting for Provisioning CR", ""),
			"unable to put %q ClusterOperator in Available state", clusterOperatorName)
	}

	if _, ok := baremetalConfig.Annotations["provisioning.metal3.io/paused"]; ok {
		return ctrl.Result{RequeueAfter: time.Minute}, errors.New("provisioning CR paused")
	}

	// Read container images from Config Map
	var containerImages provisioning.Images
	if err := provisioning.GetContainerImages(&containerImages, r.ImagesFilename); err != nil {
		co_err := r.updateCOStatus(ReasonInvalidConfiguration, err.Error(), "invalid contents in images Config Map")
		if co_err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, co_err)
		}
		return ctrl.Result{}, err
	}

	info, err := r.provisioningInfo(ctx, baremetalConfig, &containerImages, r.readSSHKey())
	if err != nil {
		return ctrl.Result{}, err
	}

	// Check if Provisioning Configuartion is being deleted
	deleted, err := r.checkForCRDeletion(ctx, info)
	if err != nil {
		var coErr error
		if deleted {
			coErr = r.updateCOStatus(ReasonDeployTimedOut, err.Error(), "Unable to delete a metal3 resource on Provisioning CR deletion")
		} else {
			coErr = r.updateCOStatus(ReasonInvalidConfiguration, err.Error(), "Unable to add Finalizer on Provisioning CR")
		}
		if coErr != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, coErr)
		}
		return ctrl.Result{}, err
	}
	if deleted {
		return result, errors.Wrapf(
			r.updateCOStatus(ReasonResourceNotFound, "all Metal3 resources deleted", ""),
			"unable to put %q ClusterOperator in Available state", clusterOperatorName)
	}

	specChanged := baremetalConfig.Generation != baremetalConfig.Status.ObservedGeneration
	imagesMatch, err := provisioning.OperandImagesMatch(r.KubeClient.AppsV1(), ComponentNamespace, info.Images)
	if err != nil {
		return ctrl.Result{}, fmt.Errorf("unable to check operand images: %w", err)
	}

	if specChanged || !imagesMatch {
		if baremetalConfig.Spec.UnsupportedConfigOverrides != nil {
			klog.Warningf("using unsupportedConfigOverrides in the configuration: %+v", *baremetalConfig.Spec.UnsupportedConfigOverrides)
		}

		err = r.updateCOStatus(ReasonSyncing, "", "Applying metal3 resources")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Syncing state: %w", clusterOperatorName, err)
		}
	}

	// Always re-validate the provisioning configuration is valid.
	// This can occur if the CR was created prior to cbo getting upgraded.
	err = baremetalConfig.ValidateBaremetalProvisioningConfig(r.EnabledFeatures)
	if settings := baremetalConfig.Spec.VirtualMediaServerTLS; err == nil && settings != nil {
		info.VirtualMediaTLSGroups, err = tlsprofile.EffectiveGroups(settings.Groups, tlsprofile.FIPSRequired())
	}
	if err != nil {
		err = r.updateCOStatus(ReasonInvalidConfiguration, err.Error(), "Unable to apply Provisioning CR: invalid configuration")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %v", clusterOperatorName, err)
		}
		// Temporarily not requeuing request, as the user will have to fix the CR.
		return ctrl.Result{}, nil
	}
	r.warnDeprecatedVirtualMediaServerTLS(baremetalConfig)

	for _, ensureResource := range []ensureFunc{
		func(info *provisioning.ProvisioningInfo) (bool, error) {
			return provisioning.EnsureAllSecrets(ctx, info)
		},
		provisioning.EnsureMirrorConfig,
		func(info *provisioning.ProvisioningInfo) (bool, error) {
			return provisioning.EnsureIronicNetworkingDeployment(ctx, info)
		},
		func(info *provisioning.ProvisioningInfo) (bool, error) {
			return provisioning.EnsureIronicNetworkingService(ctx, info)
		},
		provisioning.EnsureMetal3Deployment,
		provisioning.EnsureBaremetalOperatorDeployment,
		provisioning.EnsureMetal3StateService,
		provisioning.EnsureImageCache,
		provisioning.EnsureBaremetalOperatorWebhook,
		provisioning.EnsureImageCustomizationService,
		provisioning.EnsureImageCustomizationDeployment,
		provisioning.EnsureIronicProxy,
		provisioning.EnsureIronicProxyService,
		provisioning.EnsureIronicServiceMonitor,
		provisioning.EnsureIronicPrometheusRule,
	} {
		updated, err := ensureResource(info)
		if err != nil {
			return ctrl.Result{}, err
		}
		if updated {
			return result, r.Client.Status().Update(ctx, baremetalConfig)
		}
	}

	if specChanged {
		baremetalConfig.Status.ObservedGeneration = baremetalConfig.Generation
		err = r.Client.Status().Update(ctx, baremetalConfig)
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to update observed generation: %w", err)
		}
	}

	// Determine the status of the baremetal deployment
	deploymentState, err := provisioning.GetDeploymentState(r.KubeClient.AppsV1(), ComponentNamespace, baremetalConfig)
	if err != nil {
		err = r.updateCOStatus(ReasonResourceNotFound, "metal3 deployment inaccessible", "")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}
		return ctrl.Result{}, errors.Wrap(err, "failed to determine state of metal3 deployment")
	}
	if deploymentState == appsv1.DeploymentReplicaFailure {
		err = r.updateCOStatus(ReasonDeployTimedOut, "metal3 deployment rollout taking too long", "")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}
	}

	// Determine the status of the BMO deployment
	bmoState, err := provisioning.GetBaremetalOperatorDeploymentState(r.KubeClient.AppsV1(), ComponentNamespace, baremetalConfig)
	if err != nil {
		err = r.updateCOStatus(ReasonResourceNotFound, "baremetal-operator deployment inaccessible", "")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}
		return ctrl.Result{}, errors.Wrap(err, "failed to determine state of baremetal-operator deployment")
	}
	if bmoState == appsv1.DeploymentReplicaFailure {
		err = r.updateCOStatus(ReasonDeployTimedOut, "baremetal-operator deployment rollout taking too long", "")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}
	}

	// Determine the status of the ironic-networking deployment
	networkingState, err := provisioning.GetIronicNetworkingDeploymentState(r.KubeClient.AppsV1(), ComponentNamespace, baremetalConfig)
	if err != nil {
		statusErr := r.updateCOStatus(ReasonResourceNotFound, "ironic-networking deployment inaccessible", "")
		if statusErr != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, statusErr)
		}
		return ctrl.Result{}, errors.Wrap(err, "failed to determine state of ironic-networking deployment")
	}
	if networkingState == appsv1.DeploymentReplicaFailure {
		err = r.updateCOStatus(ReasonDeployTimedOut, "ironic-networking deployment rollout taking too long", "")
		if err != nil {
			return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Degraded state: %w", clusterOperatorName, err)
		}
	}

	// Determine the status of the image cache DaemonSet
	imageCacheState, err := provisioning.GetImageCacheState(r.KubeClient.AppsV1(), ComponentNamespace, baremetalConfig)
	err = r.checkDaemonSet(imageCacheState, err, "metal3 image cache", func() error { return provisioning.DeleteImageCache(info) })
	if err != nil {
		return ctrl.Result{}, err
	}

	ironicProxyState, err := provisioning.GetIronicProxyState(r.KubeClient.AppsV1(), ComponentNamespace, info)
	err = r.checkDaemonSet(ironicProxyState, err, "ironic proxy", func() error { return provisioning.DeleteIronicProxy(info) })
	if err != nil {
		return ctrl.Result{}, err
	}

	if deploymentState == appsv1.DeploymentAvailable &&
		bmoState == appsv1.DeploymentAvailable &&
		networkingState == appsv1.DeploymentAvailable {
		msg := getSuccessStatus(imageCacheState, ironicProxyState)
		if msg != "" {
			err = r.updateCOStatus(ReasonComplete, msg, "")
			if err != nil {
				return ctrl.Result{}, fmt.Errorf("unable to put %q ClusterOperator in Progressing state: %w", clusterOperatorName, err)
			}
		}
	}

	return result, nil
}

// warnDeprecatedVirtualMediaServerTLS emits a warning for TLS 1.0 or 1.1 when
// the virtual-media HTTPS listener is enabled.
func (r *ProvisioningReconciler) warnDeprecatedVirtualMediaServerTLS(provConfig *metal3iov1alpha1.Provisioning) {
	if r.EventRecorder == nil || provConfig == nil || provConfig.Spec.VirtualMediaServerTLS == nil || provConfig.Spec.DisableVirtualMediaTLS {
		return
	}

	version := provConfig.Spec.VirtualMediaServerTLS.MinTLSVersion
	if version != "VersionTLS10" && version != "VersionTLS11" {
		return
	}

	r.EventRecorder.Event(provConfig, corev1.EventTypeWarning, "DeprecatedVirtualMediaServerTLSVersion",
		fmt.Sprintf("virtualMediaServerTLS.minTLSVersion is %s, a deprecated TLS version with known security vulnerabilities; use only for legacy BMC compatibility", version))
}

func (r *ProvisioningReconciler) provisioningInfo(ctx context.Context, provConfig *metal3iov1alpha1.Provisioning, images *provisioning.Images, sshkey string) (*provisioning.ProvisioningInfo, error) {
	proxy, err := r.OSClient.ConfigV1().Proxies().Get(ctx, "cluster", metav1.GetOptions{})
	if err != nil {
		return nil, err
	}

	// Check tlsAdherence to decide whether to enforce the cluster TLS profile
	apiServer := &osconfigv1.APIServer{}
	if err := r.Client.Get(ctx, types.NamespacedName{Name: "cluster"}, apiServer); err != nil {
		return nil, fmt.Errorf("unable to read APIServer CR for TLS adherence check: %w", err)
	}
	honorTLS := provisioning.ShouldHonorClusterTLSProfile(apiServer.Spec.TLSAdherence)

	var tlsProfileSpec *osconfigv1.TLSProfileSpec
	if honorTLS && provConfig.DeletionTimestamp.IsZero() {
		spec, err := utiltls.GetTLSProfileSpec(apiServer.Spec.TLSSecurityProfile)
		if err != nil {
			return nil, fmt.Errorf("unable to get TLS profile from APIServer: %w", err)
		}
		spec = r.FeatureGates.ApplyTLSProfileFeatureGates(spec)
		spec, err = tlsprofile.ForCluster(spec)
		if err != nil {
			return nil, fmt.Errorf("unable to apply cluster TLS profile to Metal3 operands: %w", err)
		}
		tlsProfileSpec = &spec
	}

	infra, _ := r.OSClient.ConfigV1().Infrastructures().Get(ctx, "cluster", metav1.GetOptions{})
	isHyperShift := infra.Status.ControlPlaneTopology == osconfigv1.ExternalTopologyMode

	if !isHyperShift {
		if err := r.updateProvisioningMacAddresses(ctx, provConfig); err != nil {
			return nil, err
		}
	}
	enableBaremetalWebhook := provisioning.BaremetalWebhookDependenciesReady(r.OSClient)

	return &provisioning.ProvisioningInfo{
		Client:                  r.KubeClient,
		DynamicClient:           r.DynamicClient,
		EventRecorder:           events.NewLoggingEventRecorder(ComponentName, clock.RealClock{}),
		ProvConfig:              provConfig,
		Scheme:                  r.Scheme,
		Namespace:               ComponentNamespace,
		Images:                  images,
		Proxy:                   proxy,
		TLSProfileSpec:          tlsProfileSpec,
		NetworkStack:            r.NetworkStack,
		SSHKey:                  sshkey,
		BaremetalWebhookEnabled: enableBaremetalWebhook,
		OSClient:                r.OSClient,
		ResourceCache:           r.ResourceCache,
		IsHyperShift:            isHyperShift,
	}, nil
}

// Ensure Finalizer is present on the Provisioning CR when not deleted and
// delete resources and remove Finalizer when it is
func (r *ProvisioningReconciler) checkForCRDeletion(ctx context.Context, info *provisioning.ProvisioningInfo) (bool, error) {
	// examine DeletionTimestamp to determine if object is under deletion
	if info.ProvConfig.DeletionTimestamp.IsZero() {
		// The object is not being deleted, so if it does not have our finalizer,
		// then lets add the finalizer and update the object. This is equivalent
		// to registering our finalizer.
		if slice.Contains(info.ProvConfig.Finalizers,
			metal3iov1alpha1.ProvisioningFinalizer) {
			return false, nil
		}

		// Add finalizer becasue it doesn't already exist
		controllerutil.AddFinalizer(info.ProvConfig, metal3iov1alpha1.ProvisioningFinalizer)

		return false, errors.Wrap(
			r.Client.Update(ctx, info.ProvConfig),
			"failed to update Provisioning CR with its finalizer")
	} else {
		// The Provisioning object is being deleted
		if !slice.Contains(info.ProvConfig.Finalizers, metal3iov1alpha1.ProvisioningFinalizer) {
			return false, nil
		}

		if err := r.deleteMetal3Resources(ctx, info); err != nil {
			return false, errors.Wrap(err, "failed to delete metal3 resource")
		}
		// Remove our finalizer from the list and update it.
		controllerutil.RemoveFinalizer(info.ProvConfig, metal3iov1alpha1.ProvisioningFinalizer)

		return true, errors.Wrap(
			r.Client.Update(ctx, info.ProvConfig),
			"failed to remove finalizer from Provisioning CR")
	}
}

// Delete Secrets and the Metal3 Deployment objects
func (r *ProvisioningReconciler) deleteMetal3Resources(ctx context.Context, info *provisioning.ProvisioningInfo) error {
	if err := provisioning.DeleteAllSecrets(info); err != nil {
		return errors.Wrap(err, "failed to delete one or more metal3 secrets")
	}
	if err := provisioning.DeleteValidatingWebhook(info); err != nil {
		return errors.Wrap(err, "failed to delete validatingwebhook and service")
	}
	if err := provisioning.DeleteMetal3Deployment(info); err != nil {
		return errors.Wrap(err, "failed to delete metal3 deployment")
	}
	if err := provisioning.DeleteIronicNetworkingDeployment(ctx, info); err != nil {
		return errors.Wrap(err, "failed to delete ironic-networking deployment")
	}
	if err := provisioning.DeleteIronicNetworkingService(ctx, info); err != nil {
		return errors.Wrap(err, "failed to delete ironic-networking service")
	}
	if err := provisioning.DeleteMetal3StateService(info); err != nil {
		return errors.Wrap(err, "failed to delete metal3 service")
	}
	if err := provisioning.DeleteImageCache(info); err != nil {
		return errors.Wrap(err, "failed to delete metal3 image cache")
	}
	if err := provisioning.DeleteImageCustomizationService(info); err != nil {
		return errors.Wrap(err, "failed to delete metal3 image customization service")
	}
	if err := provisioning.DeleteImageCustomizationDeployment(info); err != nil {
		return errors.Wrap(err, "failed to delete metal3 image customization deployment")
	}
	if err := provisioning.DeleteIronicProxy(info); err != nil {
		return errors.Wrap(err, "failed to delete ironic proxy")
	}
	if err := provisioning.DeleteIronicProxyService(info); err != nil {
		return errors.Wrap(err, "failed to delete ironic proxy service")
	}
	if err := provisioning.DeleteIronicServiceMonitor(info); err != nil {
		return errors.Wrap(err, "failed to delete ironic service monitor")
	}
	if err := provisioning.DeleteIronicPrometheusRule(info); err != nil {
		return fmt.Errorf("failed to delete ironic prometheus rule: %w", err)
	}
	return nil
}

func (r *ProvisioningReconciler) networkStackFromServiceNetwork(ctx context.Context) (provisioning.NetworkStackType, error) {
	ns := provisioning.NetworkStackType(0)
	network, err := r.OSClient.ConfigV1().Networks().Get(ctx, "cluster", metav1.GetOptions{})
	if err != nil {
		return ns, errors.Wrap(err, "unable to read Network CR")
	}

	serviceNetwork := network.Status.ServiceNetwork
	if len(serviceNetwork) == 0 {
		serviceNetwork = network.Spec.ServiceNetwork
	}
	for _, snet := range serviceNetwork {
		_, cidr, err := net.ParseCIDR(snet)
		if err != nil {
			return ns, errors.Wrapf(err, "could not parse Service Network %s", snet)
		}
		if utilnet.IsIPv6CIDR(cidr) {
			ns |= provisioning.NetworkStackV6
		} else {
			ns |= provisioning.NetworkStackV4
		}
	}
	return ns, nil
}

func getHostByMachine(meta metav1.ObjectMeta) string {
	annotations := meta.GetAnnotations()
	annotation, ok := annotations[HostAnnotation]
	if !ok {
		klog.Warningf("Machine %s has no annotation linking it to BareMetalHost", meta.Name)
		return ""
	}

	hostNamespace, hostName, err := cache.SplitMetaNamespaceKey(annotation)
	if err != nil {
		klog.Warningf("Machine %s has an invalid BareMetalHost link %s", meta.Name, annotation)
		return ""
	}
	if hostNamespace != ComponentNamespace {
		klog.Warningf("Machine %s is linked to a BareMetalHost in namespace %s (expected %s)", meta.Name, hostNamespace, ComponentNamespace)
		return ""
	}

	return hostName
}

func getMachineByHost(name string, consumerRef *corev1.ObjectReference) string {
	if consumerRef == nil || consumerRef.Name == "" {
		return ""
	}

	if consumerRef.APIVersion != "machine.openshift.io/v1beta1" || consumerRef.Kind != "Machine" {
		klog.Warningf("BareMetalHost %s is consumed by an object of kind %s (API %s)", name, consumerRef.Kind, consumerRef.APIVersion)
		return ""
	}

	if consumerRef.Namespace != ComponentNamespace {
		klog.Warningf("BareMetalHost %s is linked to a Machine in namespace %s (expected %s)", name, consumerRef.Namespace, ComponentNamespace)
		return ""
	}

	return consumerRef.Name
}

func (r *ProvisioningReconciler) updateProvisioningMacAddresses(ctx context.Context, provConfig *metal3iov1alpha1.Provisioning) error {
	if len(provConfig.Spec.ProvisioningMacAddresses) != 0 {
		return nil
	}

	machines := machinev1beta1.MachineList{}
	bmhNames := []string{}
	labelReq, _ := labels.NewRequirement("machine.openshift.io/cluster-api-machine-role", selection.Equals, []string{"master", "arbiter"})
	err := r.Client.List(ctx, &machines, &client.ListOptions{LabelSelector: labels.NewSelector().Add(*labelReq)})
	if err != nil {
		if runtime.IsNotRegisteredError(err) || meta.IsNoMatchError(err) {
			klog.Info("Machines CRD is not registered in the cluster, set provisioningMacAddresses if the metal3 pod fails to start")
			return nil
		} else {
			return errors.Wrap(err, "cannot list master machines")
		}
	}
	if len(machines.Items) < 1 {
		klog.Info("No Machines with cluster-api-machine-role=master found, set provisioningMacAddresses if the metal3 pod fails to start")
		return nil
	}

	masterMachineNames := []string{}
	for _, machine := range machines.Items {
		masterMachineNames = append(masterMachineNames, machine.Name)
		bmhName := getHostByMachine(machine.ObjectMeta)
		if bmhName != "" {
			bmhNames = append(bmhNames, bmhName)
		}
	}

	macs := []string{}
	bmhl := baremetalv1alpha1.BareMetalHostList{}
	if err := r.Client.List(ctx, &bmhl, &client.ListOptions{Namespace: ComponentNamespace}); err != nil {
		return err
	}
	for _, bmh := range bmhl.Items {
		if (slice.Contains(bmhNames, bmh.Name) || slice.Contains(masterMachineNames, getMachineByHost(bmh.Name, bmh.Spec.ConsumerRef))) &&
			len(bmh.Spec.BootMACAddress) > 0 {
			macs = append(macs, bmh.Spec.BootMACAddress)
		}
	}

	sort.Strings(macs)
	if !reflect.DeepEqual(provConfig.Spec.ProvisioningMacAddresses, macs) {
		klog.InfoS("Updating provisioning MAC addresses",
			"CurrentMacAddresses", provConfig.Spec.ProvisioningMacAddresses, "NewMacAddresses", macs)
		provConfig.Spec.ProvisioningMacAddresses = macs
		return r.Client.Update(ctx, provConfig)
	} else {
		return nil
	}
}

// SetupWithManager configures the manager to run the controller
func (r *ProvisioningReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.EventRecorder = mgr.GetEventRecorderFor(ComponentName)
	ctx := context.Background()
	err := r.ensureClusterOperator()
	if err != nil {
		return errors.Wrap(err, "unable to set get baremetal ClusterOperator")
	}

	// Check the Platform Type to determine the state of the CO
	enabled := IsEnabled(r.EnabledFeatures)
	if !enabled {
		//Set ClusterOperator status to disabled=true, available=true
		err = r.updateCOStatus(ReasonUnsupported, "Nothing to do on this Platform", "")
		if err != nil {
			return fmt.Errorf("unable to put %q ClusterOperator in Disabled state: %w", clusterOperatorName, err)
		}
		return nil
	}

	// If Platform is BareMetal, we could still be missing the Provisioning CR
	if enabled {
		baremetalConfig, err := r.readProvisioningCR(context.Background())
		if err != nil || baremetalConfig == nil {
			err = r.updateCOStatus(ReasonProvisioningCRNotFound, "Waiting for Provisioning CR", "")
			if err != nil {
				return fmt.Errorf("unable to put %q ClusterOperator in Available state: %w", clusterOperatorName, err)
			}
		}
	}

	r.NetworkStack, err = r.networkStackFromServiceNetwork(ctx)
	if err != nil {
		return fmt.Errorf("unable to determine network stack from service network: %w", err)
	}

	klog.InfoS("Network stack calculation", "NetworkStack", r.NetworkStack)

	// Watch Secret openshift-config/pull-secret. If this secret changes, we must requeue the provisioning Singleton,
	// if it exists.
	mapToProvisioningSingleton := func(ctx context.Context, object client.Object) []reconcile.Request {
		prov, err := r.readProvisioningCR(ctx)
		// readProvisioningCR can return nil, nil upon IsNotFound, account for this as well.
		if err != nil || prov == nil {
			return []reconcile.Request{}
		}
		return []reconcile.Request{
			{
				NamespacedName: types.NamespacedName{
					Namespace: prov.Namespace,
					Name:      prov.Name,
				},
			},
		}
	}
	pullSecretFilter := predicate.NewPredicateFuncs(func(object client.Object) bool {
		return object.GetNamespace() == provisioning.OpenshiftConfigNamespace &&
			object.GetName() == provisioning.PullSecretName
	})

	// Own unstructured resources for IPE monitoring components
	serviceMonitor := &unstructured.Unstructured{}
	serviceMonitor.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   "monitoring.coreos.com",
		Version: "v1",
		Kind:    "ServiceMonitor",
	})

	prometheusRule := &unstructured.Unstructured{}
	prometheusRule.SetGroupVersionKind(schema.GroupVersionKind{
		Group:   "monitoring.coreos.com",
		Version: "v1",
		Kind:    "PrometheusRule",
	})

	return ctrl.NewControllerManagedBy(mgr).
		For(&metal3iov1alpha1.Provisioning{}).
		Owns(&corev1.Secret{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&appsv1.DaemonSet{}).
		Owns(serviceMonitor).
		Owns(prometheusRule).
		Watches(&osconfigv1.ClusterOperator{}, handler.EnqueueRequestsFromMapFunc(mapToProvisioningSingleton)).
		Watches(&osconfigv1.Proxy{}, handler.EnqueueRequestsFromMapFunc(mapToProvisioningSingleton)).
		Watches(&osconfigv1.APIServer{}, handler.EnqueueRequestsFromMapFunc(mapToProvisioningSingleton)).
		Watches(&osconfigv1.ImageDigestMirrorSet{}, handler.EnqueueRequestsFromMapFunc(mapToProvisioningSingleton)).
		Watches(&corev1.Secret{}, handler.EnqueueRequestsFromMapFunc(mapToProvisioningSingleton), builder.WithPredicates(pullSecretFilter)).
		Complete(r)
}
