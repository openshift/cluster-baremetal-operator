package tlsprofile

import (
	"slices"
	"testing"

	configv1 "github.com/openshift/api/config/v1"
)

func TestEffectiveGroups(t *testing.T) {
	const (
		x25519 = configv1.TLSGroupX25519
		p384   = configv1.TLSGroupSecP384r1
		p521   = configv1.TLSGroupSecP521r1
	)
	for _, tc := range []struct {
		name      string
		requested []configv1.TLSGroup
		fips      bool
		want      []configv1.TLSGroup
		wantErr   bool
	}{
		{name: "omitted in FIPS", fips: true},
		{name: "ordinary mode", requested: []configv1.TLSGroup{x25519, p384}, want: []configv1.TLSGroup{x25519, p384}},
		{name: "all excluded", requested: []configv1.TLSGroup{x25519}, fips: true, wantErr: true},
		{name: "mixed in FIPS", requested: []configv1.TLSGroup{p521, x25519, p384}, fips: true, want: []configv1.TLSGroup{p521, p384}},
		{name: "all unknown", requested: []configv1.TLSGroup{"unknown"}, wantErr: true},
		{name: "partially supported", requested: []configv1.TLSGroup{"unknown", p384}, want: []configv1.TLSGroup{p384}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := slices.Clone(tc.requested)
			got, err := EffectiveGroups(tc.requested, tc.fips)
			if (err != nil) != tc.wantErr || !slices.Equal(got, tc.want) {
				t.Errorf("EffectiveGroups(%v, %t) = %v, %v", tc.requested, tc.fips, got, err)
			}
			if !slices.Equal(original, tc.requested) {
				t.Errorf("input changed from %v to %v", original, tc.requested)
			}
		})
	}
}
