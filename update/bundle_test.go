package update_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/liustack/mywhale/update"
)

func copyFile(t *testing.T, src string) string {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), filepath.Base(src))
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

// Programs that come with macOS stand in for ours: they are signed with a
// real certificate, which a test machine cannot be asked to have.
func TestSameSigner(t *testing.T) {
	const installed, other = "/usr/bin/true", "/usr/bin/false"
	ctx := context.Background()
	if err := update.SameSigner(ctx, installed, copyFile(t, installed)); err != nil {
		t.Errorf("the same program from the same signer is refused: %v", err)
	}

	changed := copyFile(t, installed)
	b, err := os.ReadFile(changed)
	if err != nil {
		t.Fatal(err)
	}
	for i := len(b) / 2; i < len(b); i += 512 {
		b[i] ^= 1
	}
	if err := os.WriteFile(changed, b, 0o755); err != nil {
		t.Fatal(err)
	}

	resigned := copyFile(t, installed)
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", resigned).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %s", out)
	}

	for name, c := range map[string]struct{ current, candidate string }{
		"another program of the same signer":      {installed, other},
		"changed after signing":                   {installed, changed},
		"signed again by someone else":            {installed, resigned},
		"the installed app is only signed ad hoc": {resigned, resigned},
		"nothing there":                           {installed, filepath.Join(t.TempDir(), "None.app")},
	} {
		if err := update.SameSigner(ctx, c.current, c.candidate); !errors.Is(err, update.ErrSigner) {
			t.Errorf("%s: err = %v, want ErrSigner", name, err)
		}
	}
}
