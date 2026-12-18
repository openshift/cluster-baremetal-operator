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

package v1alpha1

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	configv1 "github.com/openshift/api/config/v1"
)

const testBaremetalProvisioningCR = "test-provisioning-configuration"

func TestVirtualMediaServerTLSValidate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version string
		ciphers []string
		groups  []configv1.TLSGroup
		valid   bool
	}{
		{name: "TLS 1.0", version: "VersionTLS10", valid: true},
		{name: "TLS 1.1", version: "VersionTLS11", valid: true},
		{name: "TLS 1.2", version: "VersionTLS12", valid: true},
		{name: "TLS 1.3", version: "VersionTLS13", valid: true},
		{name: "TLS 1.2 and cipher names", version: "VersionTLS12", ciphers: []string{"ECDHE-RSA-AES128-GCM-SHA256", "TLS_AES_128_GCM_SHA256"}, valid: true},
		{name: "TLS groups", version: "VersionTLS12", groups: []configv1.TLSGroup{configv1.TLSGroupX25519, configv1.TLSGroupSecP256r1}, valid: true},
		{name: "unset", valid: false},
		{name: "invalid", version: "TLSv1.2", valid: false},
		{name: "empty cipher list", version: "VersionTLS12", ciphers: []string{}, valid: false},
		{name: "cipher with whitespace", version: "VersionTLS12", ciphers: []string{"ECDHE-RSA AES128"}, valid: false},
		{name: "cipher with separator", version: "VersionTLS12", ciphers: []string{"ECDHE-RSA:AES128"}, valid: false},
		{name: "empty groups", version: "VersionTLS12", groups: []configv1.TLSGroup{}, valid: false},
		{name: "unsupported group", version: "VersionTLS12", groups: []configv1.TLSGroup{"not-a-tls-group"}, valid: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (VirtualMediaServerTLS{MinTLSVersion: tc.version, Ciphers: tc.ciphers, Groups: tc.groups}).Validate()
			if tc.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestVirtualMediaServerTLSValidateCipherStringSize(t *testing.T) {
	maxSize := maxVirtualMediaCipherLength
	tls12Cipher := strings.Repeat("A", maxSize/2)
	tls13Cipher := "TLS_" + strings.Repeat("A", maxSize/2-4)
	tests := []struct {
		name    string
		ciphers []string
		valid   bool
	}{
		{
			name:    "TLS 1.2 cipher string over limit",
			ciphers: []string{tls12Cipher, tls12Cipher},
		},
		{
			name:    "TLS 1.3 cipher string over limit",
			ciphers: []string{tls13Cipher, tls13Cipher},
		},
		{
			name:    "separate cipher strings within limit",
			ciphers: []string{strings.Repeat("A", maxSize), "TLS_A"},
			valid:   true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := (VirtualMediaServerTLS{MinTLSVersion: "VersionTLS12", Ciphers: tc.ciphers}).Validate()
			if tc.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestValidateVirtualMediaTLSWithTLSDisabled(t *testing.T) {
	virtualMediaServerTLS := &VirtualMediaServerTLS{MinTLSVersion: "VersionTLS12"}
	groups := []configv1.TLSGroup{configv1.TLSGroupSecP384r1, configv1.TLSGroupSecP256r1}
	tests := []struct {
		name                   string
		disableVirtualMediaTLS bool
		virtualMediaServerTLS  *VirtualMediaServerTLS
		wantError              string
	}{
		{
			name:                   "TLS disabled without TLS settings",
			disableVirtualMediaTLS: true,
		},
		{
			name:                  "TLS settings without disabling TLS",
			virtualMediaServerTLS: virtualMediaServerTLS,
		},
		{
			name:                  "explicit virtual-media groups",
			virtualMediaServerTLS: &VirtualMediaServerTLS{MinTLSVersion: "VersionTLS12", Groups: groups},
		},
		{
			name:                  "unusable virtual-media group",
			virtualMediaServerTLS: &VirtualMediaServerTLS{MinTLSVersion: "VersionTLS12", Groups: []configv1.TLSGroup{"unusable"}},
			wantError:             "virtualMediaServerTLS.groups",
		},
		{
			name:                   "TLS settings while TLS is disabled",
			disableVirtualMediaTLS: true,
			virtualMediaServerTLS:  virtualMediaServerTLS,
			wantError:              "virtualMediaServerTLS cannot be set when disableVirtualMediaTLS is true",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			prov := &Provisioning{Spec: *disabledProvisioning().build()}
			prov.Spec.DisableVirtualMediaTLS = tc.disableVirtualMediaTLS
			prov.Spec.VirtualMediaServerTLS = tc.virtualMediaServerTLS

			err := prov.ValidateBaremetalProvisioningConfig(allProvisioningNetworkFeatures())
			if tc.wantError == "" {
				assert.NoError(t, err)
				return
			}
			if assert.Error(t, err) {
				assert.Contains(t, err.Error(), tc.wantError)
			}
		})
	}
}

func TestValidateManagedProvisioningConfig(t *testing.T) {
	baremetalCR := &Provisioning{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Provisioning",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: testBaremetalProvisioningCR,
		},
	}

	tCases := []struct {
		name          string
		spec          *ProvisioningSpec
		expectedError bool
		expectedMode  ProvisioningNetwork
		expectedMsg   string
	}{
		{
			// All fields are specified as they should including the ProvisioningNetwork
			name:          "ValidManaged",
			spec:          managedProvisioning().build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkManaged,
		},
		{
			// ProvisioningNetwork is not specified and ProvisioningDHCPExternal is the default value
			name:          "ImpliedManaged",
			spec:          managedProvisioning().ProvisioningNetwork("").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkManaged,
		},
		{
			// Provisioning IP is in the DHCP Range
			name:          "InvalidManagedProvisioningIPInDHCPRange",
			spec:          managedProvisioning().ProvisioningIP("172.30.20.20").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "value must be outside of the provisioningDHCPRange",
		},
		{
			// OSDownloadURL Image must end in qcow2.gz or qcow2.xz
			name:          "InvalidManagedDownloadURLSuffix",
			spec:          managedProvisioning().ProvisioningOSDownloadURL("http://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.zip?sha256=e98f83a2b9d4043719664a2be75fe8134dc6ca1fdbde807996622f8cc7ecd234").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "OS image and must end in",
		},
		{
			// ProvisioningIP is not in the NetworkCIDR
			name:          "InvalidManagedProvisioningIPCIDR",
			spec:          managedProvisioning().ProvisioningIP("172.30.30.3").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "is not in the range defined by the provisioningNetworkCIDR",
		},
		{
			// ProvisioningIP missing
			name:          "MissingProvisioningIP",
			spec:          managedProvisioning().ProvisioningIP("").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "could not parse provisioningIP",
		},
		{
			// DHCPRange is invalid
			name:          "InvalidManagedDHCPRangeIPIncorrect",
			spec:          managedProvisioning().ProvisioningDHCPRange("172.30.20.11, 172.30.20.xxx").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "could not parse provisioningDHCPRange",
		},
		{
			// DHCPRange is not properly formatted
			name:          "InvalidManagedIncorrectDHCPRange",
			spec:          managedProvisioning().ProvisioningDHCPRange("172.30.20.11:172.30.30.100").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "not a valid provisioningDHCPRange",
		},
		{
			// OS URL has invalid checksum
			name:          "InvalidManagedNoChecksumURL",
			spec:          managedProvisioning().ProvisioningOSDownloadURL("http://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.gz?sha256=sputnik").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "the sha256 parameter in the provisioningOSDownloadURL",
		},
		{
			// DHCPRange is not part of the network CIDR
			name:          "InvalidManagedDHCPRangeOutsideCIDR",
			spec:          managedProvisioning().ProvisioningDHCPRange("172.30.30.11, 172.30.30.100").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "is not part of the provisioningNetworkCIDR",
		},
		{
			// DHCP Range is not set
			name:          "InvalidManagedDHCPRangeNotSet",
			spec:          managedProvisioning().ProvisioningDHCPRange("").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "provisioningDHCPRange is required in Managed mode",
		},
		{
			// OS URL is not http/https
			name:          "InvalidManagedURLNotHttp",
			spec:          managedProvisioning().ProvisioningOSDownloadURL("gopher://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.gz?sha256=e98f83a2b9d4043719664a2be75fe8134dc6ca1fdbde807996622f8cc7ecd234").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "unsupported scheme",
		},
		{
			// Valid gateway in CIDR, outside DHCP range
			name:          "ValidManagedWithGateway",
			spec:          managedProvisioning().ProvisioningNetworkGateway("172.30.20.1").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkManaged,
		},
		{
			// Gateway with invalid IP format
			name:          "InvalidManagedGatewayBadIP",
			spec:          managedProvisioning().ProvisioningNetworkGateway("not-an-ip").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "could not parse provisioningNetworkGateway",
		},
		{
			// Gateway outside CIDR
			name:          "InvalidManagedGatewayOutsideCIDR",
			spec:          managedProvisioning().ProvisioningNetworkGateway("192.168.1.1").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "is not in the range defined by the provisioningNetworkCIDR",
		},
		{
			// Gateway same as provisioningIP
			name:          "InvalidManagedGatewaySameAsProvisioningIP",
			spec:          managedProvisioning().ProvisioningNetworkGateway("172.30.20.3").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "cannot be the same as provisioningIP",
		},
		{
			// Gateway is network address
			name:          "InvalidManagedGatewayIsNetworkAddress",
			spec:          managedProvisioning().ProvisioningNetworkGateway("172.30.20.0").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "is not a usable host address",
		},
		{
			// Gateway is broadcast address
			name:          "InvalidManagedGatewayIsBroadcastAddress",
			spec:          managedProvisioning().ProvisioningNetworkGateway("172.30.20.255").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "is not a usable host address",
		},
		{
			// Gateway in DHCP range
			name:          "InvalidManagedGatewayInDHCPRange",
			spec:          managedProvisioning().ProvisioningNetworkGateway("172.30.20.50").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "value must be outside of the provisioningDHCPRange",
		},
		{
			// Gateway on /31 network (RFC 3021 - all addresses usable)
			name:          "ValidManagedGatewayOn31Network",
			spec:          managedProvisioning().ProvisioningNetworkCIDR("172.30.20.0/31").ProvisioningDHCPRange("").ProvisioningNetworkGateway("172.30.20.0").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "provisioningDHCPRange is required in Managed mode",
		},
		{
			// Gateway on /32 network (point-to-point - all addresses usable)
			name:          "ValidManagedGatewayOn32Network",
			spec:          managedProvisioning().ProvisioningNetworkCIDR("172.30.20.1/32").ProvisioningDHCPRange("").ProvisioningNetworkGateway("172.30.20.1").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkManaged,
			expectedMsg:   "provisioningDHCPRange is required in Managed mode",
		},
		{
			// Empty provisioningNetwork with gateway (defaults to Managed)
			name:          "ValidImpliedManagedWithGateway",
			spec:          managedProvisioning().ProvisioningNetwork("").ProvisioningNetworkGateway("172.30.20.1").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkManaged,
		},
		{
			// IPv6 gateway using subnet base address (should be allowed)
			name:          "ValidManagedIPv6GatewaySubnetBase",
			spec:          managedProvisioning().ProvisioningNetworkCIDR("fd00::/64").ProvisioningIP("fd00::2").ProvisioningDHCPRange("fd00::10,fd00::ff").ProvisioningNetworkGateway("fd00::").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkManaged,
		},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Logf("Testing tc : %s", tc.name)
			baremetalCR.Spec = *tc.spec
			err := baremetalCR.ValidateBaremetalProvisioningConfig(EnabledFeatures{
				ProvisioningNetwork: map[ProvisioningNetwork]bool{
					ProvisioningNetworkManaged: true,
				},
			})
			if !tc.expectedError && err != nil {
				t.Errorf("unexpected errors: %v", err)
				return
			}
			assert.Equal(t, tc.expectedMode, baremetalCR.getProvisioningNetworkMode(), "enabled results did not match")
			if tc.expectedError {
				assert.True(t, strings.Contains(err.Error(), tc.expectedMsg))
				if !strings.Contains(err.Error(), tc.expectedMsg) {
					t.Errorf("unexpected errors: %v", err)
				}
			}
		})
	}
}

func TestValidateUnmanagedProvisioningConfig(t *testing.T) {
	baremetalCR := &Provisioning{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Provisioning",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: testBaremetalProvisioningCR,
		},
	}

	tCases := []struct {
		name          string
		spec          *ProvisioningSpec
		expectedError bool
		expectedMode  ProvisioningNetwork
		expectedMsg   string
	}{
		{
			// All fields are specified as they should including the ProvisioningNetwork
			name:          "ValidUnmanaged",
			spec:          unmanagedProvisioning().build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkUnmanaged,
		},
		{
			//ProvisioningDHCPExternal is true and ProvisioningNetwork missing
			name:          "ImpliedUnmanaged",
			spec:          unmanagedProvisioning().ProvisioningNetwork("").ProvisioningDHCPExternal(true).build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkUnmanaged,
		},
		{
			//ProvisioningDHCPRange is set and should be ignored
			name:          "ValidUnmanagedIgnoreDHCPRange",
			spec:          unmanagedProvisioning().ProvisioningDHCPRange("172.30.10.11,172.30.10.30").ProvisioningDHCPExternal(true).build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkUnmanaged,
		},
		{
			// Invalid provisioning IP.
			name:          "InvalidUnmanagedBadIP",
			spec:          unmanagedProvisioning().ProvisioningIP("172.30.20.500").ProvisioningDHCPExternal(true).build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkUnmanaged,
			expectedMsg:   "provisioningIP",
		},
		{
			// ProvisioningIP is not in the NetworkCIDR
			name:          "InvalidUnmanagedProvisioningIPCIDR",
			spec:          unmanagedProvisioning().ProvisioningIP("172.30.30.3").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkUnmanaged,
			expectedMsg:   "is not in the range defined by the provisioningNetworkCIDR",
		},
		{
			// Missing provisioning IP.
			name:          "MissingProvisioningIP",
			spec:          unmanagedProvisioning().ProvisioningIP("").ProvisioningDHCPExternal(true).build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkUnmanaged,
			expectedMsg:   "provisioningIP",
		},
		{
			// Gateway set for Unmanaged provisioning network (should be rejected)
			name:          "InvalidUnmanagedWithGateway",
			spec:          unmanagedProvisioning().ProvisioningNetworkGateway("172.30.20.1").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkUnmanaged,
			expectedMsg:   "provisioningNetworkGateway is only supported for Managed provisioning network",
		},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Logf("Testing tc : %s", tc.name)
			baremetalCR.Spec = *tc.spec
			err := baremetalCR.ValidateBaremetalProvisioningConfig(EnabledFeatures{
				ProvisioningNetwork: map[ProvisioningNetwork]bool{
					ProvisioningNetworkUnmanaged: true,
				},
			})
			if !tc.expectedError && err != nil {
				t.Errorf("unexpected errors: %v", err)
				return
			}
			assert.Equal(t, tc.expectedMode, baremetalCR.getProvisioningNetworkMode(), "enabled results did not match")
			if tc.expectedError {
				assert.True(t, strings.Contains(err.Error(), tc.expectedMsg))
			}
		})
	}
}

func TestValidateDisabledProvisioningConfig(t *testing.T) {
	baremetalCR := &Provisioning{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Provisioning",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: testBaremetalProvisioningCR,
		},
	}

	tCases := []struct {
		name          string
		spec          *ProvisioningSpec
		expectedError bool
		expectedMode  ProvisioningNetwork
		expectedMsg   string
	}{
		{
			// All fields are specified as they should including the ProvisioningNetwork
			name:          "ValidDisabled",
			spec:          disabledProvisioning().build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkDisabled,
		},
		{
			// All fields are specified, except ProvisioningIP and CIDR
			name:          "ValidDisabledNoNetwork",
			spec:          disabledProvisioning().ProvisioningIP("").ProvisioningNetworkCIDR("").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkDisabled,
		},
		{
			name:          "InvalidDisabledBadDownloadURL",
			spec:          disabledProvisioning().ProvisioningOSDownloadURL("http://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.zip?sha256=e98f83a2b9d4043719664a2be75fe8134dc6ca1fdbde807996622f8cc7ecd234").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkDisabled,
			expectedMsg:   "provisioningOSDownloadURL",
		},
		{
			// Missing ProvisioningOSDownloadURL
			name:          "InvalidDisabled",
			spec:          disabledProvisioning().ProvisioningOSDownloadURL("").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkDisabled,
		},
		{
			// No Provisioning IP or Network but interface provided
			name:          "WithProvisioningInterfaceNoIP",
			spec:          disabledProvisioning().ProvisioningIP("").ProvisioningNetworkCIDR("").ProvisioningInterface("em1").build(),
			expectedError: false,
			expectedMode:  ProvisioningNetworkDisabled,
		},
		{
			// Gateway set for Disabled provisioning network (should be rejected)
			name:          "InvalidDisabledWithGateway",
			spec:          disabledProvisioning().ProvisioningNetworkGateway("172.30.20.1").build(),
			expectedError: true,
			expectedMode:  ProvisioningNetworkDisabled,
			expectedMsg:   "provisioningNetworkGateway is only supported for Managed provisioning network",
		},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Logf("Testing tc : %s", tc.name)
			baremetalCR.Spec = *tc.spec
			err := baremetalCR.ValidateBaremetalProvisioningConfig(EnabledFeatures{
				ProvisioningNetwork: map[ProvisioningNetwork]bool{
					ProvisioningNetworkDisabled: true,
				},
			})
			if !tc.expectedError && err != nil {
				t.Errorf("unexpected errors: %v", err)
				return
			}
			assert.Equal(t, tc.expectedMode, baremetalCR.getProvisioningNetworkMode(), "enabled results did not match")
			if tc.expectedError {
				assert.True(t, strings.Contains(err.Error(), tc.expectedMsg))
				if !strings.Contains(err.Error(), tc.expectedMsg) {
					t.Errorf("Non-matching errors: %v", err)
				}
			}
		})
	}
}

func TestValidateSupportedFeatures(t *testing.T) {
	baremetalCR := &Provisioning{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Provisioning",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: testBaremetalProvisioningCR,
		},
	}

	tCases := []struct {
		name            string
		spec            *ProvisioningSpec
		enabledfeatures EnabledFeatures
		expectedError   bool
		expectedMode    ProvisioningNetwork
		expectedMsg     string
	}{
		{
			name:            "managed feature enabled",
			enabledfeatures: EnabledFeatures{ProvisioningNetwork: map[ProvisioningNetwork]bool{ProvisioningNetworkManaged: true}},
			spec:            managedProvisioning().build(),
			expectedError:   false,
			expectedMode:    ProvisioningNetworkManaged,
		},
		{
			name:            "managed feature disabled",
			enabledfeatures: EnabledFeatures{ProvisioningNetwork: map[ProvisioningNetwork]bool{}},
			spec:            managedProvisioning().build(),
			expectedError:   true,
			expectedMode:    ProvisioningNetworkManaged,
		},
		{
			name:            "unmanaged feature enabled",
			enabledfeatures: EnabledFeatures{ProvisioningNetwork: map[ProvisioningNetwork]bool{ProvisioningNetworkUnmanaged: true}},
			spec:            unmanagedProvisioning().build(),
			expectedError:   false,
			expectedMode:    ProvisioningNetworkUnmanaged,
		},
		{
			name:            "managed feature disabled",
			enabledfeatures: EnabledFeatures{ProvisioningNetwork: map[ProvisioningNetwork]bool{}},
			spec:            unmanagedProvisioning().build(),
			expectedError:   true,
			expectedMode:    ProvisioningNetworkUnmanaged,
		},
		{
			name:            "disabled feature enabled",
			spec:            disabledProvisioning().build(),
			enabledfeatures: EnabledFeatures{ProvisioningNetwork: map[ProvisioningNetwork]bool{ProvisioningNetworkDisabled: true}},
			expectedError:   false,
			expectedMode:    ProvisioningNetworkDisabled,
		},
		{
			name:            "disabled feature disabled",
			spec:            disabledProvisioning().build(),
			enabledfeatures: EnabledFeatures{ProvisioningNetwork: map[ProvisioningNetwork]bool{}},
			expectedError:   true,
			expectedMode:    ProvisioningNetworkDisabled,
		},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Logf("Testing tc : %s", tc.name)
			baremetalCR.Spec = *tc.spec
			err := baremetalCR.ValidateBaremetalProvisioningConfig(tc.enabledfeatures)
			if !tc.expectedError && err != nil {
				t.Errorf("unexpected errors: %v", err)
				return
			}
			assert.Equal(t, tc.expectedMode, baremetalCR.getProvisioningNetworkMode(), "enabled results did not match")
			if tc.expectedError {
				assert.True(t, strings.Contains(err.Error(), tc.expectedMsg))
				if !strings.Contains(err.Error(), tc.expectedMsg) {
					t.Errorf("Non-matching errors: %v", err)
				}
			}
		})
	}
}

type provisioningBuilder struct {
	ProvisioningSpec
}

func managedProvisioning() *provisioningBuilder {
	return &provisioningBuilder{
		ProvisioningSpec{
			ProvisioningInterface:     "eth0",
			ProvisioningIP:            "172.30.20.3",
			ProvisioningNetworkCIDR:   "172.30.20.0/24",
			ProvisioningDHCPRange:     "172.30.20.11, 172.30.20.101",
			ProvisioningOSDownloadURL: "http://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.gz?sha256=e98f83a2b9d4043719664a2be75fe8134dc6ca1fdbde807996622f8cc7ecd234",
			ProvisioningNetwork:       "Managed",
		},
	}
}

func unmanagedProvisioning() *provisioningBuilder {
	return &provisioningBuilder{
		ProvisioningSpec{
			ProvisioningInterface:     "ensp0",
			ProvisioningIP:            "172.30.20.3",
			ProvisioningNetworkCIDR:   "172.30.20.0/24",
			ProvisioningOSDownloadURL: "http://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.gz?sha256=e98f83a2b9d4043719664a2be75fe8134dc6ca1fdbde807996622f8cc7ecd234",
			ProvisioningNetwork:       "Unmanaged",
		},
	}
}

func disabledProvisioning() *provisioningBuilder {
	return &provisioningBuilder{
		ProvisioningSpec{
			ProvisioningInterface:     "",
			ProvisioningIP:            "172.30.20.3",
			ProvisioningNetworkCIDR:   "172.30.20.0/24",
			ProvisioningOSDownloadURL: "http://172.22.0.1/images/rhcos-44.81.202001171431.0-openstack.x86_64.qcow2.gz?sha256=e98f83a2b9d4043719664a2be75fe8134dc6ca1fdbde807996622f8cc7ecd234",
			ProvisioningNetwork:       "Disabled",
		},
	}
}

func (pb *provisioningBuilder) build() *ProvisioningSpec {
	return &pb.ProvisioningSpec
}

func (pb *provisioningBuilder) ProvisioningInterface(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningInterface = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningIP(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningIP = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningDHCPExternal(value bool) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningDHCPExternal = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningNetworkCIDR(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningNetworkCIDR = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningDHCPRange(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningDHCPRange = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningNetwork(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningNetwork = ProvisioningNetwork(value)
	return pb
}

func (pb *provisioningBuilder) ProvisioningOSDownloadURL(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningOSDownloadURL = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningNetworkGateway(value string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningNetworkGateway = value
	return pb
}

func (pb *provisioningBuilder) AdditionalNTPServers(value []string) *provisioningBuilder {
	pb.ProvisioningSpec.AdditionalNTPServers = value
	return pb
}

func (pb *provisioningBuilder) ProvisioningMacAddresses(value []string) *provisioningBuilder {
	pb.ProvisioningSpec.ProvisioningMacAddresses = value
	return pb
}

func (pb *provisioningBuilder) ExternalIPs(value []string) *provisioningBuilder {
	pb.ProvisioningSpec.ExternalIPs = value
	return pb
}

func (pb *provisioningBuilder) PreProvisioningOSDownloadURLs(value PreProvisioningOSDownloadURLs) *provisioningBuilder {
	pb.ProvisioningSpec.PreProvisioningOSDownloadURLs = value
	return pb
}

func (pb *provisioningBuilder) IronicAgentImage(value string) *provisioningBuilder {
	pb.UnsupportedConfigOverrides = &UnsupportedConfigOverrides{IronicAgentImage: value}
	return pb
}

func allProvisioningNetworkFeatures() EnabledFeatures {
	return EnabledFeatures{
		ProvisioningNetwork: map[ProvisioningNetwork]bool{
			ProvisioningNetworkManaged:   true,
			ProvisioningNetworkUnmanaged: true,
			ProvisioningNetworkDisabled:  true,
		},
	}
}

func TestValidateProvisioningFieldFormats(t *testing.T) {
	baremetalCR := &Provisioning{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Provisioning",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: testBaremetalProvisioningCR,
		},
	}

	tCases := []struct {
		name          string
		spec          *ProvisioningSpec
		expectedError bool
		expectedMsg   string
	}{
		{
			name:          "ValidInterfaceVariants",
			spec:          managedProvisioning().ProvisioningInterface("br-ex").build(),
			expectedError: false,
		},
		{
			name:          "ValidVlanInterface",
			spec:          managedProvisioning().ProvisioningInterface("eno1.100").build(),
			expectedError: false,
		},
		{
			name:          "InvalidInterfaceWithSpace",
			spec:          managedProvisioning().ProvisioningInterface("eth 0").build(),
			expectedError: true,
			expectedMsg:   "provisioningInterface",
		},
		{
			name:          "InvalidInterfaceWithNewline",
			spec:          managedProvisioning().ProvisioningInterface("eth0\neth1").build(),
			expectedError: true,
			expectedMsg:   "provisioningInterface",
		},
		{
			name:          "InvalidInterfaceWithShellMetacharacters",
			spec:          managedProvisioning().ProvisioningInterface("eth0;id").build(),
			expectedError: true,
			expectedMsg:   "not a valid interface name",
		},
		{
			name:          "InvalidInterfaceTooLong",
			spec:          managedProvisioning().ProvisioningInterface("enx0011223344556").build(),
			expectedError: true,
			expectedMsg:   "not a valid interface name",
		},
		{
			name:          "ValidNTPServers",
			spec:          managedProvisioning().AdditionalNTPServers([]string{"192.168.1.1", "pool.ntp.org", "2001:db8::1"}).build(),
			expectedError: false,
		},
		{
			name:          "InvalidNTPServerNotHostOrIP",
			spec:          managedProvisioning().AdditionalNTPServers([]string{"not_a_host"}).build(),
			expectedError: true,
			expectedMsg:   "additionalNTPServers[0]",
		},
		{
			name:          "InvalidNTPServerWithNewline",
			spec:          managedProvisioning().AdditionalNTPServers([]string{"pool.ntp.org\nmalicious"}).build(),
			expectedError: true,
			expectedMsg:   "additionalNTPServers[0]",
		},
		{
			name:          "InvalidEmptyNTPServer",
			spec:          managedProvisioning().AdditionalNTPServers([]string{""}).build(),
			expectedError: true,
			expectedMsg:   "additionalNTPServers[0] must not be empty",
		},
		{
			name:          "ValidMacAddresses",
			spec:          managedProvisioning().ProvisioningMacAddresses([]string{"00:11:22:33:44:55", "aa:bb:cc:dd:ee:ff"}).build(),
			expectedError: false,
		},
		{
			name:          "InvalidMacAddress",
			spec:          managedProvisioning().ProvisioningMacAddresses([]string{"not-a-mac"}).build(),
			expectedError: true,
			expectedMsg:   "not a valid MAC address",
		},
		{
			name:          "ValidExternalIPs",
			spec:          managedProvisioning().ExternalIPs([]string{"192.0.2.10", "2001:db8::10"}).build(),
			expectedError: false,
		},
		{
			name:          "InvalidExternalIP",
			spec:          managedProvisioning().ExternalIPs([]string{"not-an-ip"}).build(),
			expectedError: true,
			expectedMsg:   "externalIPs[0]",
		},
		{
			name:          "ValidPreProvisioningURLs",
			spec:          managedProvisioning().PreProvisioningOSDownloadURLs(PreProvisioningOSDownloadURLs{IsoURL: "https://example.com/rhcos.iso"}).build(),
			expectedError: false,
		},
		{
			name:          "InvalidPreProvisioningURLScheme",
			spec:          managedProvisioning().PreProvisioningOSDownloadURLs(PreProvisioningOSDownloadURLs{IsoURL: "gopher://example.com/rhcos.iso"}).build(),
			expectedError: true,
			expectedMsg:   "preProvisioningOSDownloadURLs.isoURL",
		},
		{
			name:          "InvalidPreProvisioningURLMissingHost",
			spec:          managedProvisioning().PreProvisioningOSDownloadURLs(PreProvisioningOSDownloadURLs{IsoURL: "http:/rhcos.iso"}).build(),
			expectedError: true,
			expectedMsg:   "must include a host",
		},
		{
			name:          "InvalidIronicAgentImageWithNewline",
			spec:          managedProvisioning().IronicAgentImage("quay.io/example/ironic-agent:latest\nmalicious").build(),
			expectedError: true,
			expectedMsg:   "unsupportedConfigOverrides.ironicAgentImage",
		},
		{
			name:          "DisabledEmptyNetworkStillValidatesInterface",
			spec:          disabledProvisioning().ProvisioningIP("").ProvisioningNetworkCIDR("").ProvisioningInterface("eth0;id").build(),
			expectedError: true,
			expectedMsg:   "not a valid interface name",
		},
	}

	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			baremetalCR.Spec = *tc.spec
			err := baremetalCR.ValidateBaremetalProvisioningConfig(allProvisioningNetworkFeatures())
			if !tc.expectedError && err != nil {
				t.Errorf("unexpected errors: %v", err)
				return
			}
			if tc.expectedError {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedMsg)
			}
		})
	}
}

func TestValidateVLANID(t *testing.T) {
	tCases := []struct {
		name        string
		input       string
		expectError bool
		expectedMsg string
		expectedVal int
	}{
		{name: "valid", input: "100", expectedVal: 100},
		{name: "min", input: "1", expectedVal: 1},
		{name: "max", input: "4094", expectedVal: 4094},
		{name: "below min", input: "0", expectError: true, expectedMsg: "out of range"},
		{name: "above max", input: "4095", expectError: true, expectedMsg: "out of range"},
		{name: "not a number", input: "abc", expectError: true, expectedMsg: "not a valid VLAN ID"},
		{name: "leading plus", input: "+100", expectError: true, expectedMsg: "not a canonical VLAN ID"},
		{name: "leading zero", input: "0100", expectError: true, expectedMsg: "not a canonical VLAN ID"},
		{name: "leading whitespace", input: " 100", expectError: true, expectedMsg: "not a valid VLAN ID"},
		{name: "trailing whitespace", input: "100 ", expectError: true, expectedMsg: "not a valid VLAN ID"},
		{name: "negative", input: "-1", expectError: true, expectedMsg: "out of range"},
		{name: "empty", input: "", expectError: true, expectedMsg: "not a valid VLAN ID"},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			v, err := validateVLANID(tc.input)
			if tc.expectError {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedMsg)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedVal, v)
			}
		})
	}
}

func TestValidateAllowedVLANEntry(t *testing.T) {
	tCases := []struct {
		name        string
		input       string
		expectError bool
		expectedMsg string
	}{
		{name: "single valid", input: "100"},
		{name: "valid range", input: "100-200"},
		{name: "single with plus", input: "+100", expectError: true, expectedMsg: "not a canonical VLAN ID"},
		{name: "single with leading zero", input: "0100", expectError: true, expectedMsg: "not a canonical VLAN ID"},
		{name: "single with whitespace", input: " 100 ", expectError: true, expectedMsg: "not a valid VLAN ID"},
		{name: "range with whitespace", input: "100 - 200", expectError: true, expectedMsg: "not a valid VLAN ID"},
		{name: "range start equals end", input: "100-100", expectError: true, expectedMsg: "start (100) must be less than end (100)"},
		{name: "range reversed", input: "200-100", expectError: true, expectedMsg: "start (200) must be less than end (100)"},
		{name: "range with plus in start", input: "+100-200", expectError: true, expectedMsg: "not a canonical VLAN ID"},
		{name: "range with plus in end", input: "100-+200", expectError: true, expectedMsg: "not a canonical VLAN ID"},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAllowedVLANEntry(tc.input)
			if tc.expectError {
				assert.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectedMsg)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestValidateProviderNetwork(t *testing.T) {
	tCases := []struct {
		name        string
		sm          *SwitchManagement
		expectError bool
		expectedMsg string
	}{
		{
			name: "nil switch management",
			sm:   nil,
		},
		{
			name: "disabled with no network",
			sm:   &SwitchManagement{Enabled: false},
		},
		{
			name:        "disabled with network",
			sm:          &SwitchManagement{Enabled: false, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeAccess, NativeVLAN: 100}},
			expectError: true,
			expectedMsg: "providerNetwork cannot be set when switchManagement is not enabled",
		},
		{
			name:        "enabled without network",
			sm:          &SwitchManagement{Enabled: true},
			expectError: true,
			expectedMsg: "providerNetwork is required when switchManagement is enabled",
		},
		{
			name: "valid access mode",
			sm:   &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeAccess, NativeVLAN: 100}},
		},
		{
			name: "valid trunk mode",
			sm:   &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"200", "300"}}},
		},
		{
			name:        "access mode with allowedVLANs",
			sm:          &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeAccess, NativeVLAN: 100, AllowedVLANs: []string{"200"}}},
			expectError: true,
			expectedMsg: "allowedVLANs cannot be set in access mode",
		},
		{
			name:        "trunk mode without allowedVLANs",
			sm:          &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeTrunk, NativeVLAN: 100}},
			expectError: true,
			expectedMsg: "allowedVLANs required for trunk mode",
		},
		{
			name:        "hybrid mode without allowedVLANs",
			sm:          &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeHybrid, NativeVLAN: 100}},
			expectError: true,
			expectedMsg: "allowedVLANs required for hybrid mode",
		},
		{
			name:        "non-canonical VLAN in allowedVLANs",
			sm:          &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{"+200"}}},
			expectError: true,
			expectedMsg: "not a canonical VLAN ID",
		},
		{
			name:        "whitespace in allowedVLANs",
			sm:          &SwitchManagement{Enabled: true, ProviderNetwork: &ProviderNetworkConfig{Mode: SwitchPortModeTrunk, NativeVLAN: 100, AllowedVLANs: []string{" 200 "}}},
			expectError: true,
			expectedMsg: "not a valid VLAN ID",
		},
	}
	for _, tc := range tCases {
		t.Run(tc.name, func(t *testing.T) {
			errs := validateProviderNetwork(tc.sm)
			if tc.expectError {
				assert.NotEmpty(t, errs)
				found := false
				for _, err := range errs {
					if strings.Contains(err.Error(), tc.expectedMsg) {
						found = true
						break
					}
				}
				assert.True(t, found, "expected error containing %q, got %v", tc.expectedMsg, errs)
			} else {
				assert.Empty(t, errs)
			}
		})
	}
}
