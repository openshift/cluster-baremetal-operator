package controllers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	osconfigv1 "github.com/openshift/api/config/v1"
	"github.com/openshift/api/features"
	fakeconfigclientset "github.com/openshift/client-go/config/clientset/versioned/fake"
)

func makeFeatureGateCR(featureSet osconfigv1.FeatureSet, details []osconfigv1.FeatureGateDetails) *osconfigv1.FeatureGate {
	return &osconfigv1.FeatureGate{
		TypeMeta: metav1.TypeMeta{
			Kind:       "FeatureGate",
			APIVersion: "config.openshift.io/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: featureGateCRName,
		},
		Spec: osconfigv1.FeatureGateSpec{
			FeatureGateSelection: osconfigv1.FeatureGateSelection{
				FeatureSet: featureSet,
			},
		},
		Status: osconfigv1.FeatureGateStatus{
			FeatureGates: details,
		},
	}
}

func TestReadFeatureGates(t *testing.T) {
	const version = "4.18.0"
	const gateA osconfigv1.FeatureGateName = "GateA"
	const gateB osconfigv1.FeatureGateName = "GateB"
	const gateC osconfigv1.FeatureGateName = "GateB"

	details := []osconfigv1.FeatureGateDetails{
		{
			Version: version,
			Enabled: []osconfigv1.FeatureGateAttributes{
				{Name: gateA},
			},
			Disabled: []osconfigv1.FeatureGateAttributes{
				{Name: gateB},
			},
		},
	}

	testCases := []struct {
		name           string
		cr             *osconfigv1.FeatureGate
		releaseVersion string
		expectedSet    osconfigv1.FeatureSet
		expectedError  string
		gateAEnabled   bool
		gateBEnabled   bool
	}{
		{
			name:           "matching version",
			cr:             makeFeatureGateCR(osconfigv1.Default, details),
			releaseVersion: version,
			expectedSet:    osconfigv1.Default,
			gateAEnabled:   true,
			gateBEnabled:   false,
		},
		{
			name:           "different set",
			cr:             makeFeatureGateCR(osconfigv1.TechPreviewNoUpgrade, details),
			releaseVersion: version,
			expectedSet:    osconfigv1.TechPreviewNoUpgrade,
			gateAEnabled:   true,
			gateBEnabled:   false,
		},
		{
			name:           "non-matching version",
			cr:             makeFeatureGateCR(osconfigv1.Default, details),
			releaseVersion: "99.0.0",
			expectedError:  `no feature gate status found for release version "99.0.0"`,
		},
		{
			name:           "empty release version",
			cr:             makeFeatureGateCR(osconfigv1.Default, details),
			releaseVersion: "",
			expectedSet:    osconfigv1.Default,
			gateAEnabled:   false,
			gateBEnabled:   false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeconfigclientset.NewClientset(tc.cr)
			fg, err := ReadFeatureGates(context.Background(), client, tc.releaseVersion)
			if tc.expectedError == "" {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedSet, fg.FeatureSet)
				assert.Equal(t, tc.gateAEnabled, fg.Enabled[gateA])
				assert.Equal(t, tc.gateBEnabled, fg.Enabled[gateB])
				// Unknown feature gate is considered disabled
				assert.False(t, fg.Enabled[gateC])
			} else {
				assert.ErrorContains(t, err, tc.expectedError)
			}
		})
	}
}

func TestCustomNoUpgradeFeatureGatesEquality(t *testing.T) {
	// Define a FeatureGate with CustomNoUpgrade featureSet and CustomNoUpgrade gates.
	cr := makeFeatureGateCR(osconfigv1.CustomNoUpgrade, nil)
	cr.Spec.CustomNoUpgrade = &osconfigv1.CustomFeatureGates{
		Enabled: []osconfigv1.FeatureGateName{"ClusterAPIOperator", "CRDCompatibilityRequirementOperator"},
	}

	// Check the processing does not error.
	newFeatureGates, err := processFeatureGates(cr, "")
	assert.NoError(t, err)

	// In case the CustomNoUpgrade are the same, assert equality.
	current := newFeatureGates
	current.customNoUpgrade = newFeatureGates.customNoUpgrade.DeepCopy()
	assert.True(t, featureGatesEqual(newFeatureGates, current))

	// In case the CustomNoUpgrade are differing, assert inequality.
	current.customNoUpgrade.Enabled[0] = "DifferentGate"
	assert.False(t, featureGatesEqual(newFeatureGates, current))

	// In case the CustomNoUpgrade disabled gates differ, assert inequality.
	current = newFeatureGates
	current.customNoUpgrade = newFeatureGates.customNoUpgrade.DeepCopy()
	current.customNoUpgrade.Disabled = []osconfigv1.FeatureGateName{"DifferentGate"}
	assert.False(t, featureGatesEqual(newFeatureGates, current))

	// In case only one CustomNoUpgrade value is nil, assert inequality.
	assert.False(t, featureGatesEqual(newFeatureGates, FeatureGates{
		FeatureSet:      newFeatureGates.FeatureSet,
		Enabled:         newFeatureGates.Enabled,
		customNoUpgrade: nil,
	}))

	// In case both CustomNoUpgrade values are nil, assert equality.
	assert.True(t, featureGatesEqual(FeatureGates{}, FeatureGates{}))
}

func TestApplyTLSProfileFeatureGates(t *testing.T) {
	profile := *osconfigv1.TLSProfiles[osconfigv1.TLSProfileIntermediateType]
	assert.NotEmpty(t, profile.Groups, "test requires a profile with groups")

	testCases := []struct {
		name           string
		enabled        map[osconfigv1.FeatureGateName]bool
		expectedGroups []osconfigv1.TLSGroup
	}{
		{
			name:           "gate enabled keeps groups",
			enabled:        map[osconfigv1.FeatureGateName]bool{features.FeatureGateTLSGroupPreferences: true},
			expectedGroups: profile.Groups,
		},
		{
			name:    "gate disabled drops groups",
			enabled: map[osconfigv1.FeatureGateName]bool{features.FeatureGateTLSGroupPreferences: false},
		},
		{
			name:    "gate absent drops groups",
			enabled: map[osconfigv1.FeatureGateName]bool{},
		},
		{
			name: "nil gate map drops groups",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			result := FeatureGates{Enabled: tc.enabled}.ApplyTLSProfileFeatureGates(profile)
			assert.Equal(t, tc.expectedGroups, result.Groups)
			assert.Equal(t, profile.MinTLSVersion, result.MinTLSVersion)
			assert.Equal(t, profile.Ciphers, result.Ciphers)
		})
	}

	// The shared predefined profile must not be mutated.
	assert.NotEmpty(t, osconfigv1.TLSProfiles[osconfigv1.TLSProfileIntermediateType].Groups)
}

func TestTLSProfileChanged(t *testing.T) {
	initial := *osconfigv1.TLSProfiles[osconfigv1.TLSProfileIntermediateType]
	current := initial
	current.Groups = []osconfigv1.TLSGroup{osconfigv1.TLSGroupSecP384r1}

	disabled := FeatureGates{}
	enabled := FeatureGates{Enabled: map[osconfigv1.FeatureGateName]bool{features.FeatureGateTLSGroupPreferences: true}}
	assert.False(t, disabled.TLSProfileChanged(initial, current))
	assert.True(t, enabled.TLSProfileChanged(initial, current))

	current.MinTLSVersion = osconfigv1.VersionTLS13
	assert.True(t, disabled.TLSProfileChanged(initial, current))
}
