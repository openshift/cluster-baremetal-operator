package tlsprofile

import (
	"fmt"

	"k8s.io/klog/v2"

	configv1 "github.com/openshift/api/config/v1"
	"github.com/openshift/library-go/pkg/crypto"
)

// EffectiveGroups selects supported groups while preserving the order of the
// request. Only an omitted list may select a TLS implementation's defaults.
func EffectiveGroups(requested []configv1.TLSGroup, fips bool) ([]configv1.TLSGroup, error) {
	if len(requested) == 0 {
		return nil, nil
	}
	candidates := requested
	if fips {
		candidates = crypto.FIPSApprovedTLSGroups(requested)
		if len(candidates) == 0 {
			return nil, fmt.Errorf("none of the requested TLS groups %v are permitted in FIPS mode", requested)
		}
	}
	var supported []configv1.TLSGroup
	for _, group := range candidates {
		if _, ok := crypto.TLSGroupToCurveID(group); ok {
			supported = append(supported, group)
		}
	}
	if len(supported) == 0 {
		return nil, fmt.Errorf("none of the requested TLS groups %v are supported", requested)
	}
	return supported, nil
}

// ForCluster filters the groups of a cluster profile after feature gates have been applied.
func ForCluster(spec configv1.TLSProfileSpec) (configv1.TLSProfileSpec, error) {
	groups, err := EffectiveGroups(spec.Groups, FIPSRequired())
	if err != nil {
		return configv1.TLSProfileSpec{}, err
	}
	if len(groups) != len(spec.Groups) {
		klog.InfoS("Filtered cluster TLS groups", "requested", spec.Groups, "applied", groups)
	}
	spec.Groups = groups
	return spec, nil
}
