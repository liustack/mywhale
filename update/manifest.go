package update

import (
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// ErrManifest means the list of the newest version is not one we signed.
var ErrManifest = errors.New("update: the update information is not signed by us")

// maxArchive is the largest download accepted, far above any real one.
const maxArchive = 1 << 30

// Manifest describes the newest version for one kind of machine. It is
// signed whole, so the notes and the address can be trusted as much as the
// archive.
type Manifest struct {
	App       string    `json:"app"` // bundle identifier
	Version   string    `json:"version"`
	Target    string    `json:"target"`     // such as darwin-arm64
	MinimumOS string    `json:"minimum_os"` // oldest macOS it runs on
	Published time.Time `json:"published"`
	// Notes say what is new, Markdown, by the tag of the language, such as "en".
	Notes  map[string]string `json:"notes"`
	URL    string            `json:"url"` // the archive, a zip with the app in it
	Size   int64             `json:"size"`
	SHA256 string            `json:"sha256"`
}

// signedManifest is the file that the feed address serves. The manifest is
// kept as the very bytes that were signed.
type signedManifest struct {
	Manifest  []byte `json:"manifest"`
	Signature []byte `json:"signature"`
}

// signContext goes in front of what is signed, so that a signature made with
// this key for anything else is worth nothing here.
const signContext = "mywhale update manifest 1\n"

// SignManifest returns the file to publish at the feed address.
func SignManifest(m Manifest, key ed25519.PrivateKey) ([]byte, error) {
	if err := m.check(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return json.Marshal(signedManifest{raw, ed25519.Sign(key, slices.Concat([]byte(signContext), raw))})
}

// OpenManifest reads a file made by SignManifest. The signature is checked
// before anything in the manifest is looked at.
func OpenManifest(file []byte, keys []ed25519.PublicKey) (Manifest, error) {
	var s signedManifest
	if err := json.Unmarshal(file, &s); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	msg := slices.Concat([]byte(signContext), s.Manifest)
	if !slices.ContainsFunc(keys, func(k ed25519.PublicKey) bool { return ed25519.Verify(k, msg, s.Signature) }) {
		return Manifest{}, fmt.Errorf("%w: no trusted key made its signature", ErrManifest)
	}
	var m Manifest
	if err := json.Unmarshal(s.Manifest, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	if err := m.check(); err != nil {
		return Manifest{}, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	return m, nil
}

func (m Manifest) check() error {
	if m.App == "" || m.Target == "" {
		return errors.New("update: the manifest does not say which app and machine it is for")
	}
	if _, err := parseVersion(m.Version); err != nil {
		return err
	}
	if _, err := parseNumbers(m.MinimumOS); err != nil {
		return err
	}
	if err := checkURL(m.URL); err != nil {
		return err
	}
	if m.Size <= 0 || m.Size > maxArchive {
		return fmt.Errorf("update: the archive cannot be %d bytes", m.Size)
	}
	if sum, err := hex.DecodeString(m.SHA256); err != nil || len(sum) != 32 {
		return fmt.Errorf("update: %q is not a SHA-256", m.SHA256)
	}
	return nil
}
