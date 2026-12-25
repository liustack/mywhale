package update

import (
	"cmp"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// stamp is what a release build knows about itself. The release script links
// it in with -ldflags -X, see Build.Stamp.
var stamp string

// devVersion is the version of a build that did not come from the release
// script. Such a build never updates itself.
const devVersion = "dev"

// Build says which release a program is, where its updates come from and who
// may sign them.
type Build struct {
	Version string
	Feed    string
	Keys    []ed25519.PublicKey // any one of them is enough, two during a change of key
}

// Current returns the build of the running program.
func Current() Build {
	if stamp == "" {
		return Build{Version: devVersion}
	}
	b, err := ParseStamp(stamp)
	if err != nil {
		panic(err) // the release script checks the stamp it links in
	}
	return b
}

// Released reports whether the build came from the release script.
func (b Build) Released() bool { return b.Version != devVersion }

const stampPrefix = "mywhale-release|"

// Stamp returns the build in the form the release script links in. It is one
// string, so that finding it in the finished program proves that the version,
// the address and the keys all got there: the linker says nothing when -X
// names a variable that does not exist.
func (b Build) Stamp() (string, error) {
	if _, err := parseVersion(b.Version); err != nil {
		return "", err
	}
	if err := checkURL(b.Feed); err != nil {
		return "", err
	}
	if strings.ContainsAny(b.Feed, "| '\"") {
		return "", fmt.Errorf("update: the address %q has characters that cannot be linked in", b.Feed)
	}
	if len(b.Keys) == 0 {
		return "", errors.New("update: a release needs a public key to check updates with")
	}
	keys := make([]string, len(b.Keys))
	for i, k := range b.Keys {
		keys[i] = base64.StdEncoding.EncodeToString(k)
	}
	return stampPrefix + b.Version + "|" + b.Feed + "|" + strings.Join(keys, ","), nil
}

// ParseStamp reads what Stamp wrote.
func ParseStamp(s string) (Build, error) {
	rest, ok := strings.CutPrefix(s, stampPrefix)
	parts := strings.Split(rest, "|")
	if !ok || len(parts) != 3 {
		return Build{}, fmt.Errorf("update: bad release stamp %q", s)
	}
	b := Build{Version: parts[0], Feed: parts[1]}
	for _, k := range strings.Split(parts[2], ",") {
		key, err := ParsePublicKey(k)
		if err != nil {
			return Build{}, err
		}
		b.Keys = append(b.Keys, key)
	}
	_, err := b.Stamp()
	return b, err
}

// ParsePublicKey reads a public key in base64.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("update: %q is not a public key", s)
	}
	return key, nil
}

// Newer reports whether version a comes after b. Versions are
// MAJOR.MINOR.PATCH and nothing else.
func Newer(a, b string) (bool, error) {
	x, err := parseVersion(a)
	if err != nil {
		return false, err
	}
	y, err := parseVersion(b)
	if err != nil {
		return false, err
	}
	return slices.Compare(x, y) > 0, nil
}

func parseVersion(s string) ([]int, error) {
	n, err := parseNumbers(s)
	if err != nil || len(n) != 3 {
		return nil, fmt.Errorf("update: %q is not a version like 1.2.3", s)
	}
	return n, nil
}

// parseNumbers reads numbers with dots between them, as in a macOS version.
func parseNumbers(s string) ([]int, error) {
	var out []int
	for _, p := range strings.Split(s, ".") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || strconv.Itoa(n) != p {
			return nil, fmt.Errorf("update: bad version %q", s)
		}
		out = append(out, n)
	}
	return out, nil
}

// olderOS reports whether the system version is below the one needed. 14 and
// 14.0.0 are the same version.
func olderOS(system, needed string) (bool, error) {
	a, err := parseNumbers(system)
	if err != nil {
		return false, err
	}
	b, err := parseNumbers(needed)
	if err != nil {
		return false, err
	}
	for i := range max(len(a), len(b)) {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if c := cmp.Compare(x, y); c != 0 {
			return c < 0, nil
		}
	}
	return false, nil
}

// checkURL allows https, and http only on this machine, for tests.
func checkURL(s string) error {
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("update: bad address: %w", err)
	}
	if u.Scheme == "https" && u.Host != "" {
		return nil
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && u.Scheme == "http" && ip.IsLoopback() {
		return nil
	}
	return fmt.Errorf("update: %s is not an https address", u.Redacted())
}
