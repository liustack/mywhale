package computer_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/computer"
)

func TestAccessTellsAllFromSomeFromNone(t *testing.T) {
	h := playHelper(t)
	for answer, want := range map[string]computer.Access{
		`{"platform":"darwin","accessibility":true,"accessibilityScope":"all","screenRecording":true}`:    {Control: computer.All, Screen: true},
		`{"platform":"darwin","accessibility":true,"accessibilityScope":"some","screenRecording":false}`:  {Control: computer.Some},
		`{"platform":"darwin","accessibility":false,"accessibilityScope":"none","screenRecording":false}`: {Control: computer.None},
	} {
		h.set(func(p *plan) { p.Answers["permissionStatus"] = answer })
		if got, err := h.Access(t.Context()); err != nil || got != want {
			t.Errorf("Access = %+v, %v, want %+v", got, err, want)
		}
	}
}

// A helper that says something else than expected is not taken for one that has
// no permission, nor for one that has.
func TestAccessIsAnErrorWhenItCannotBeTold(t *testing.T) {
	h := playHelper(t)
	for _, answer := range []string{`{}`, `{"accessibilityScope":"most","screenRecording":true}`, `{"accessibilityScope":"all"}`, `!NATIVE_TIMEOUT it took too long`} {
		h.set(func(p *plan) { p.Answers["permissionStatus"] = answer })
		if got, err := h.Access(t.Context()); err == nil {
			t.Errorf("Access = %+v for %s, want an error", got, answer)
		}
	}
	h.set(func(p *plan) { p.Refuse = "macOS could not launch it" })
	if _, err := h.Access(t.Context()); err == nil || !strings.Contains(err.Error(), "macOS could not launch it") {
		t.Errorf("Access: %v, want what kept it from starting", err)
	}
}

func TestAccessGivesUpWithItsContext(t *testing.T) {
	h := playHelper(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := h.Access(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Access: %v, want it called off", err)
	}
}

// The card next to System Settings belongs to the connection. It has to stay
// until it is called off, and go then.
func TestAskKeepsTheGuideUntilItIsDone(t *testing.T) {
	h := playHelper(t)
	h.set(func(p *plan) { p.Answers["requestPermission"] = `{}` })
	done, err := h.Ask(t.Context(), computer.ScreenRecording, computer.Guide{
		Instruction: "Turn on {application}.", Back: "Back", Finder: "Show in Finder", Moved: "It is gone.", Shut: "Open System Settings.",
	})
	if err != nil {
		t.Fatal(err)
	}
	asked := h.asked()
	if last := asked[len(asked)-1]; !strings.Contains(last, `"permission":"screenRecording"`) || !strings.Contains(last, `"instruction":"Turn on {application}."`) {
		t.Errorf("asked %s", last)
	}
	done()
	for range 200 {
		if slices.Contains(h.asked(), "closed") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("the guide is still there after it was called off")
}

func TestAskSaysWhySystemSettingsDidNotOpen(t *testing.T) {
	h := playHelper(t)
	h.set(func(p *plan) { p.Answers["requestPermission"] = `!SETTINGS_UNAVAILABLE Open System Settings.` })
	if _, err := h.Ask(t.Context(), computer.Accessibility, computer.Guide{}); err == nil || !strings.Contains(err.Error(), "SETTINGS_UNAVAILABLE") {
		t.Errorf("Ask: %v, want SETTINGS_UNAVAILABLE", err)
	}
}

func TestCalledFindsAppsByTheNameTheUserIsShown(t *testing.T) {
	h := playHelper(t)
	h.set(func(p *plan) {
		p.Answers["findApps"] = `[{"id":"com.example.notes","displayName":"Notes Pro","identity":"/Applications/Notes Pro.app","isRunning":false},` +
			`{"id":"com.apple.keychainaccess","displayName":"Keychain Access","identity":"/x/Keychain Access.app","isRunning":false}]`
		p.Answers["listApps"] = `[{"pid":3,"name":"钥匙串访问","bundleId":"com.apple.keychainaccess","isRunning":true},{"pid":4,"name":"loose"}]`
	})
	for name, want := range map[string][]string{
		"Notes Pro": {"com.example.notes"}, "notes pro": {"com.example.notes"},
		"Keychain Access": {"com.apple.keychainaccess"}, "钥匙串访问": {"com.apple.keychainaccess"},
		"Notes": nil, // the search finds parts of names
	} {
		if got, err := h.Called(t.Context(), name); err != nil || !slices.Equal(got, want) {
			t.Errorf("Called(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
}

func TestOffLimits(t *testing.T) {
	for _, id := range []string{
		"com.apple.keychainaccess", "com.apple.Passwords", "com.apple.systempreferences", "com.apple.Terminal",
		"com.googlecode.iterm2", "com.1password.1password", "com.agilebits.onepassword7", "com.bitwarden.desktop",
		"com.liustack.mywhale", "com.liustack.mywhale.computer",
	} {
		if !computer.OffLimits(id) {
			t.Errorf("%s may be operated", id)
		}
	}
	for _, id := range []string{"com.apple.Notes", "com.apple.finder", "com.google.Chrome", ""} {
		if computer.OffLimits(id) {
			t.Errorf("%s may not be operated", id)
		}
	}
}

func TestShutOutNamesTheAppTheUserLeftOut(t *testing.T) {
	for output, want := range map[string]string{
		"Error: PERMISSION_DENIED: macOS allows control of some applications only. Not allowed: Pages [com.apple.iWork.Pages].\n at x": "Pages",
		"Not allowed: A [b] C [com.x.y].":                         "A [b] C",
		"PERMISSION_DENIED: Accessibility permission is required": "",
		"all is well": "",
	} {
		if got, ok := computer.ShutOut(output); got != want || ok != (want != "") {
			t.Errorf("ShutOut(%q) = %q, %v, want %q", output, got, ok, want)
		}
	}
	// What the helper says is ours to change, in the patch.
	patch, err := os.ReadFile("../cmd/computer/mywhale.patch")
	if err != nil || !strings.Contains(string(patch), "Not allowed: ") {
		t.Errorf("the helper no longer says it that way: %v", err)
	}
}

// signed is a bundle that codesign accepts, which takes a real program.
func signed(t *testing.T, dir, version string) string {
	t.Helper()
	program, err := os.ReadFile("/bin/echo")
	if err != nil {
		t.Fatal(err)
	}
	app := bundle(t, dir, program)
	if out, err := exec.Command("/usr/bin/plutil", "-replace", "CFBundleVersion", "-string", version, filepath.Join(app, "Contents", "Info.plist")).CombinedOutput(); err != nil {
		t.Fatalf("plutil: %v\n%s", err, out)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--force", "--sign", "-", app).CombinedOutput(); err != nil {
		t.Fatalf("codesign: %v\n%s", err, out)
	}
	return app
}

func TestInstallPutsItWhereItStays(t *testing.T) {
	temp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(temp, "computer")
	from := signed(t, t.TempDir(), "1")
	h, err := computer.Install(t.Context(), from, dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, computer.Bundle, "Contents", "MacOS", "mywhale-computer"); h.Path() != want {
		t.Errorf("Path = %s, want %s", h.Path(), want)
	}
	if h.Harness() != "9.9.9" {
		t.Errorf("Harness = %q", h.Harness())
	}
	before, err := os.Stat(h.Path())
	if err != nil {
		t.Fatal(err)
	}
	// The same one is left alone, a new one takes its place.
	if h, err = computer.Install(t.Context(), from, dir); err != nil {
		t.Fatal(err)
	}
	if now, err := os.Stat(h.Path()); err != nil || !os.SameFile(before, now) {
		t.Errorf("the same helper was put there again: %v", err)
	}
	if h, err = computer.Install(t.Context(), signed(t, t.TempDir(), "2"), dir); err != nil {
		t.Fatal(err)
	}
	if now, err := os.Stat(h.Path()); err != nil || os.SameFile(before, now) {
		t.Errorf("the old helper is still there: %v", err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("the folder holds %v, %v, want the helper alone", left, err)
	}
}

func TestInstallRefusesABrokenSignature(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "computer")
	good := signed(t, t.TempDir(), "1")
	if _, err := computer.Install(t.Context(), good, dir); err != nil {
		t.Fatal(err)
	}
	bad := signed(t, t.TempDir(), "2")
	if err := os.WriteFile(filepath.Join(bad, "Contents", "Info.plist"), []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := computer.Install(t.Context(), bad, dir); err == nil {
		t.Fatal("a helper whose signature is broken was installed")
	}
	if _, err := computer.Open(filepath.Join(dir, computer.Bundle)); err != nil {
		t.Errorf("the one before is gone: %v", err)
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 1 {
		t.Errorf("the folder holds %v, %v, want the helper alone", left, err)
	}
}
