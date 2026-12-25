package update

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrSigner means a new version is not signed by whoever signed the
// installed one, or was changed after signing.
var ErrSigner = errors.New("update: the new version is not signed by the developer of the installed one")

// SameSigner checks that the app bundle candidate is signed, unchanged since,
// and signed by whoever signed the bundle current. The installed app itself
// says what that means: every signature carries a requirement for its
// successors, which for a Developer ID names the bundle identifier, Apple as
// the root, and the team. Privacy permissions the user gave stay with the
// app by the same rule.
func SameSigner(ctx context.Context, current, candidate string) error {
	req, err := requirement(ctx, current)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSigner, err)
	}
	if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", "-R", "="+req, candidate).CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", ErrSigner, bytes.TrimSpace(out))
	}
	a, err := team(ctx, current)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSigner, err)
	}
	b, err := team(ctx, candidate)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSigner, err)
	}
	if a != b {
		return fmt.Errorf("%w: the team changed", ErrSigner)
	}
	return nil
}

func requirement(ctx context.Context, app string) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--display", "--requirements", "-", app).Output()
	if err != nil {
		return "", errors.New("the installed app has no signature")
	}
	for line := range strings.Lines(string(out)) {
		// With a "#" in front the requirement was not written by the signer
		// but worked out by codesign. For an ad hoc signature that is the hash
		// of this very build, which no other build can meet.
		if req, ok := strings.CutPrefix(strings.TrimPrefix(strings.TrimSpace(line), "# "), "designated => "); ok {
			if strings.Contains(req, "cdhash") {
				return "", errors.New("the installed app is not signed with a developer certificate")
			}
			return req, nil
		}
	}
	return "", errors.New("the installed app does not say who may replace it")
}

func team(ctx context.Context, app string) (string, error) {
	out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--display", "--verbose=2", app).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("codesign: %s", bytes.TrimSpace(out))
	}
	for line := range strings.Lines(string(out)) {
		if t, ok := strings.CutPrefix(strings.TrimSpace(line), "TeamIdentifier="); ok {
			return t, nil
		}
	}
	return "", errors.New("codesign did not name a team")
}

type bundleInfo struct{ ID, Version string }

func readBundle(ctx context.Context, app string) (bundleInfo, error) {
	get := func(key string) (string, error) {
		out, err := exec.CommandContext(ctx, "/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join(app, "Contents", "Info.plist")).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("update: read %s of %s: %s", key, filepath.Base(app), bytes.TrimSpace(out))
		}
		return strings.TrimSpace(string(out)), nil
	}
	id, err := get("CFBundleIdentifier")
	if err != nil {
		return bundleInfo{}, err
	}
	version, err := get("CFBundleShortVersionString")
	return bundleInfo{id, version}, err
}
