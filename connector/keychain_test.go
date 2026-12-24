package connector_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/liustack/mywhale/connector"
)

// The real keychain tool on a keychain of its own: it finds the default
// keychain through HOME, so that of the user is never opened.
func TestKeychain(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("needs macOS")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	must(t, os.MkdirAll(filepath.Join(home, "Library", "Preferences"), 0o700))
	if out, err := exec.Command("security", "default-keychain").CombinedOutput(); err == nil {
		t.Fatalf("security does not follow HOME, stopping before the keychain of the user: %s", out)
	}
	file := filepath.Join(home, "test.keychain")
	for _, args := range [][]string{{"create-keychain", "-p", "x", file}, {"default-keychain", "-s", file}, {"unlock-keychain", "-p", "x", file}} {
		if out, err := exec.Command("security", args...).CombinedOutput(); err != nil {
			t.Fatalf("security %v: %v %s", args, err, out)
		}
	}
	k := connector.Keychain{Service: "mywhale-test"}
	_, err := k.Get("a")
	wantErr(t, err, connector.ErrSecretNotFound)
	wantErr(t, k.Delete("a"), connector.ErrSecretNotFound)
	for _, secret := range []string{"Bearer 'quoted\" $x`\n第二行", "second"} {
		must(t, k.Set("a", secret))
		got, err := k.Get("a")
		must(t, err)
		if got != secret {
			t.Fatalf("got %q, want %q", got, secret)
		}
	}
	if err := k.Set("a", strings.Repeat("x", 5000)); err == nil {
		t.Fatal("a secret too long for the keychain tool was taken")
	}
	must(t, k.Delete("a"))
	_, err = k.Get("a")
	wantErr(t, err, connector.ErrSecretNotFound)
}
