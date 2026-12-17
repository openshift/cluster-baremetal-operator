package tlsprofile

import (
	"io/fs"
	"os"
	"testing"
)

func TestRequiresFIPSGroups(t *testing.T) {
	if !requiresFIPSGroups(true, "") {
		t.Error("native Go FIPS must restrict groups")
	}
	if !requiresFIPSGroups(false, "1") {
		t.Error("GOLANG_FIPS=1 must restrict groups")
	}
	value, err := os.ReadFile(nodeFIPSPath)
	want := nodeRequiresFIPS(value, err)
	for _, mode := range []string{"", "0"} {
		if got := requiresFIPSGroups(false, mode); got != want {
			t.Errorf("GOLANG_FIPS=%q: got %t, want node policy %t", mode, got, want)
		}
	}
}

func TestNodeRequiresFIPS(t *testing.T) {
	for _, tc := range []struct {
		name    string
		node    string
		readErr error
		want    bool
	}{
		{name: "OpenSSL FIPS node", node: "1\n", want: true},
		{name: "ordinary node", node: "0\n"},
		{name: "kernel without FIPS support", readErr: fs.ErrNotExist},
		{name: "unreadable node policy", readErr: fs.ErrPermission, want: true},
		{name: "invalid node policy", node: "unknown", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nodeRequiresFIPS([]byte(tc.node), tc.readErr); got != tc.want {
				t.Errorf("nodeRequiresFIPS() = %t, want %t", got, tc.want)
			}
		})
	}
}
