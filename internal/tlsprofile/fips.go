package tlsprofile

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"

	"k8s.io/klog/v2"

	"github.com/openshift/library-go/pkg/crypto"
)

const nodeFIPSPath = "/proc/sys/crypto/fips_enabled"

// FIPSRequired reports whether CBO must restrict the groups it configures.
// The RHEL Go OpenSSL backend uses the node's FIPS setting or GOLANG_FIPS=1
// independently of the native Go mode reported by library-go.
func FIPSRequired() bool {
	return fipsRequired()
}

// TODO: Revisit the OpenSSL checks after moving to the OCP 5.1+ builder and
// verifying that crypto.IsFIPSEnabled() tracks the node's FIPS mode.
var fipsRequired = sync.OnceValue(func() bool {
	return requiresFIPSGroups(crypto.IsFIPSEnabled(), os.Getenv("GOLANG_FIPS"))
})

func requiresFIPSGroups(native bool, opensslMode string) bool {
	if native || opensslMode == "1" {
		return true
	}
	value, err := os.ReadFile(nodeFIPSPath)
	return nodeRequiresFIPS(value, err)
}

func nodeRequiresFIPS(value []byte, err error) bool {
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err == nil {
		switch strings.TrimSpace(string(value)) {
		case "1":
			return true
		case "0":
			return false
		}
	}
	klog.Warningf("Cannot determine node FIPS mode from %s (value %q, error %v); restricting TLS groups", nodeFIPSPath, value, err)
	return true
}
