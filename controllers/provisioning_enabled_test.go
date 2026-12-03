package controllers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	configv1 "github.com/openshift/api/config/v1"
	fakeconfigclientset "github.com/openshift/client-go/config/clientset/versioned/fake"
	metal3iov1alpha1 "github.com/openshift/cluster-baremetal-operator/api/v1alpha1"
)

func TestIsEnabled(t *testing.T) {
	infra := configv1.Infrastructure{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Infrastructure",
			APIVersion: "config.openshift.io/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: "cluster",
		},
		Status: configv1.InfrastructureStatus{
			PlatformStatus: &configv1.PlatformStatus{
				Type: configv1.NonePlatformType,
			},
		},
	}
	withPlatformType := func(in configv1.Infrastructure, pt configv1.PlatformType) *configv1.Infrastructure {
		out := in.DeepCopy()
		out.Status.PlatformStatus.Type = pt
		return out
	}
	withExternalControlPlane := func(in configv1.Infrastructure) *configv1.Infrastructure {
		out := in.DeepCopy()
		out.Status.ControlPlaneTopology = "External"
		return out
	}

	testCases := []struct {
		name          string
		infra         *configv1.Infrastructure
		expectedError bool
		isEnabled     bool
	}{
		{
			name:          "BaremetalPlatform",
			infra:         withPlatformType(infra, configv1.BareMetalPlatformType),
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "NonePlatform",
			infra:         &infra,
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "ExternalPlatform",
			infra:         withPlatformType(infra, configv1.ExternalPlatformType),
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "aws",
			infra:         withPlatformType(infra, configv1.AWSPlatformType),
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "azure",
			infra:         withPlatformType(infra, configv1.AzurePlatformType),
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "gcp",
			infra:         withPlatformType(infra, configv1.GCPPlatformType),
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "kubevirt",
			infra:         withPlatformType(infra, configv1.KubevirtPlatformType),
			expectedError: false,
			isEnabled:     true,
		},
		{
			name:          "NoPlatform",
			infra:         withPlatformType(infra, ""),
			expectedError: false,
			isEnabled:     false,
		},
		{
			name:          "BadPlatform",
			infra:         &configv1.Infrastructure{},
			expectedError: true,
			isEnabled:     false,
		},
		{
			name:          "external controlplane",
			infra:         withExternalControlPlane(infra),
			expectedError: false,
			isEnabled:     true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Logf("Testing tc : %s", tc.name)

			ef, err := EnabledFeatures(context.TODO(), fakeconfigclientset.NewSimpleClientset(tc.infra))
			if tc.expectedError && err == nil {
				t.Error("should have produced an error")
				return
			}
			if !tc.expectedError && err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			assert.Equal(t, tc.isEnabled, IsEnabled(ef), "enabled results did not match")
		})
	}
}

func TestExternalPlatformMatchesNoneProvisioningNetworks(t *testing.T) {
	noneInfra := &configv1.Infrastructure{
		ObjectMeta: metav1.ObjectMeta{Name: "cluster"},
		Status: configv1.InfrastructureStatus{
			PlatformStatus: &configv1.PlatformStatus{
				Type: configv1.NonePlatformType,
			},
		},
	}
	externalInfra := noneInfra.DeepCopy()
	externalInfra.Status.PlatformStatus.Type = configv1.ExternalPlatformType

	noneFeatures, err := EnabledFeatures(context.TODO(), fakeconfigclientset.NewSimpleClientset(noneInfra))
	assert.NoError(t, err)
	externalFeatures, err := EnabledFeatures(context.TODO(), fakeconfigclientset.NewSimpleClientset(externalInfra))
	assert.NoError(t, err)

	assert.Equal(t, noneFeatures, externalFeatures)
	for _, mode := range []metal3iov1alpha1.ProvisioningNetwork{
		metal3iov1alpha1.ProvisioningNetworkDisabled,
		metal3iov1alpha1.ProvisioningNetworkUnmanaged,
		metal3iov1alpha1.ProvisioningNetworkManaged,
	} {
		assert.Truef(t, externalFeatures.ProvisioningNetwork[mode], "platform External should enable provisioning network %s", mode)
	}
}
