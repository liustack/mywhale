package release_test

import (
	"bytes"
	"crypto/ed25519"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/mywhale/update"
)

// The scripts run here with stand-ins for the programs that need a
// certificate, an account or the network.

type release struct {
	t    *testing.T
	root string // the repository
	dir  string
	env  map[string]string
}

func write(t *testing.T, path, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// prepared has everything a release needs, and a main package with the
// given imports and body.
func prepared(t *testing.T, program string) *release {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	r := &release{t: t, root: root, dir: t.TempDir()}
	pub, secret, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(r.dir, "bin")
	write(t, filepath.Join(bin, "security"), `#!/bin/bash
case "$1 $*" in
find-identity*) echo '  1) 0000000000000000000000000000000000000000 "Developer ID Application: Test"' ;;
find-generic-password*-w*) echo '`+base64.StdEncoding.EncodeToString(secret.Seed())+`' ;;
esac
`, 0o755)
	write(t, filepath.Join(bin, "xcrun"), "#!/bin/bash\nexit 0\n", 0o755)

	main := filepath.Join(r.dir, "main")
	write(t, filepath.Join(main, "main.go"), program, 0o644)
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	// The requirements of the repository, so that nothing is downloaded.
	write(t, filepath.Join(main, "go.mod"), strings.Replace(string(mod), "module github.com/liustack/mywhale", "module test.test/app", 1)+
		"\nrequire github.com/liustack/mywhale v0.0.0\nreplace github.com/liustack/mywhale => "+root+"\n", 0o644)
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(main, "go.sum"), string(sum), 0o644)

	write(t, filepath.Join(r.dir, "notes", "en.md"), "- Fixed a thing\n", 0o644)
	write(t, filepath.Join(r.dir, "notes", "zh-Hans.md"), "- 修好了一件事\n", 0o644)
	r.env = map[string]string{
		"PATH":        bin + ":" + os.Getenv("PATH"),
		"GOFLAGS":     "-mod=mod",
		"MAIN":        main,
		"OUT":         filepath.Join(r.dir, "dist"),
		"VERSION":     "1.2.3",
		"UPDATE_KEYS": write(t, filepath.Join(r.dir, "keys.pub"), base64.StdEncoding.EncodeToString(pub)+"\n", 0o644),
		"NOTES":       filepath.Join(r.dir, "notes"),
		// The real one needs the source in the installed dsh, and minutes.
		"COMPUTER": write(t, filepath.Join(bin, "computer"), `#!/bin/bash
[ "$1" = --check ] && exit 0
b="$1/MyWhale Computer Use.app/Contents"
mkdir -p "$b/MacOS"
cp '`+filepath.Join(root, "cmd", "computer", "Info.plist")+`' "$b/Info.plist"
for k in CFBundleShortVersionString CFBundleVersion; do plutil -replace $k -string "$2" "$b/Info.plist"; done
plutil -replace MyWhaleHarnessVersion -string "$(tr -d '[:space:]' <'`+filepath.Join(root, "cmd", "computer", "harness-version")+`')" "$b/Info.plist"
echo 'int main(void) { return 0; }' | cc -x c -target arm64-apple-macos14 -o "$b/MacOS/mywhale-computer" -
mkdir -p "$b/Resources" && cp "$ICON_CAR" "$b/Resources/Assets.car"
`, 0o755),
		// The real one wants a real icon, and takes half a minute.
		"CALENDAR": write(t, filepath.Join(bin, "calendar"), `#!/bin/bash
b="$1/MyWhale Calendar and Reminders.app/Contents"
mkdir -p "$b/MacOS"
cp '`+filepath.Join(root, "cmd", "calendar", "Info.plist")+`' "$b/Info.plist"
for k in CFBundleShortVersionString CFBundleVersion; do plutil -replace $k -string "$2" "$b/Info.plist"; done
plutil -replace MyWhaleCaller -string "$CALLER" "$b/Info.plist"
echo 'int main(void) { return 0; }' | cc -x c -target arm64-apple-macos14 -o "$b/MacOS/mywhale-calendar" -
mkdir -p "$b/Resources" && cp "$ICON_CAR" "$b/Resources/Assets.car"
`, 0o755),
		"ICON":     write(t, filepath.Join(r.dir, "icon.icns"), "icns", 0o644),
		"UPLOADER": write(t, filepath.Join(bin, "upload"), "#!/bin/bash\n[ \"$1\" = --check ] || touch '"+filepath.Join(r.dir, "uploaded")+"'\n", 0o755),
	}
	return r
}

func (r *release) run(args ...string) (string, error) {
	cmd := exec.Command(filepath.Join(r.root, "release", "release.sh"), args...)
	cmd.Env = os.Environ()
	for k, v := range r.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *release) uploaded() bool {
	_, err := os.Stat(filepath.Join(r.dir, "uploaded"))
	return err == nil
}

const app = `package main

import (
	"fmt"

	"github.com/liustack/mywhale/update"
)

func main() { fmt.Println(update.Current().Version) }
`

func TestEverythingMissingIsSaidAtOnce(t *testing.T) {
	r := prepared(t, app)
	gone := filepath.Join(r.dir, "gone")
	for _, k := range []string{"MAIN", "UPDATE_KEYS", "NOTES", "ICON", "ICON_CAR", "UPLOADER"} {
		r.env[k] = gone
	}
	write(t, r.env["COMPUTER"], "#!/bin/bash\necho 'computer: the dsh it is made for is not here.' >&2\nexit 1\n", 0o755)
	write(t, filepath.Join(r.dir, "bin", "security"), "#!/bin/bash\nexit 1\n", 0o755)
	write(t, filepath.Join(r.dir, "bin", "xcrun"), "#!/bin/bash\nexit 1\n", 0o755)
	out, err := r.run()
	if err == nil {
		t.Fatalf("released with nothing there:\n%s", out)
	}
	for _, what := range []string{"main package", "Developer ID Application certificate", "public key", "Release notes in " + gone + "/en.md", "Release notes in " + gone + "/zh-Hans.md", "The icon", "The layered icon", "notarytool keychain profile", "uploader", "dsh it is made for"} {
		if !strings.Contains(out, what) {
			t.Errorf("the missing %s is not mentioned:\n%s", what, out)
		}
	}
	if _, err := os.Stat(r.env["OUT"]); err == nil {
		t.Error("something was built")
	}
}

// The app says what is new in its own language, so a release has the notes in all
// of them.
func TestNotesMissingInOneLanguageStopTheRelease(t *testing.T) {
	r := prepared(t, app)
	r.env["TRIAL"] = "1"
	en, zh := filepath.Join(r.env["NOTES"], "en.md"), filepath.Join(r.env["NOTES"], "zh-Hans.md")
	stops := func(missing, there string) {
		t.Helper()
		out, err := r.run()
		if err == nil || !strings.Contains(out, "Release notes in "+missing) || strings.Contains(out, there) {
			t.Errorf("err %v, want a word about %s alone:\n%s", err, missing, out)
		}
	}
	write(t, zh, " \n\n", 0o644)
	stops(zh, en)
	write(t, zh, "- 修好了一件事\n", 0o644)
	if err := os.Remove(en); err != nil {
		t.Fatal(err)
	}
	stops(en, zh)
}

// A trial from end to end. Installed apps get the notes in every language, the
// page on GitHub has them one after the other.
func TestNotesOfEveryLanguageAreReleased(t *testing.T) {
	r := prepared(t, app)
	r.signs("")
	if err := os.Remove(filepath.Join(r.dir, "bin", "hdiutil")); err != nil { // the real one
		t.Fatal(err)
	}
	if out, err := r.run(); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	built := filepath.Join(r.env["OUT"], "1.2.3")
	page, err := os.ReadFile(filepath.Join(built, "notes.md"))
	if want := "- Fixed a thing\n\n- 修好了一件事\n"; err != nil || string(page) != want {
		t.Errorf("the page on GitHub says %q, %v, want %q", page, err, want)
	}
	feed, err := os.ReadFile(filepath.Join(built, "update-darwin-arm64.json"))
	if err != nil {
		t.Fatal(err)
	}
	keys, err := os.ReadFile(r.env["UPDATE_KEYS"])
	if err != nil {
		t.Fatal(err)
	}
	key, err := update.ParsePublicKey(strings.TrimSpace(string(keys)))
	if err != nil {
		t.Fatal(err)
	}
	m, err := update.OpenManifest(feed, []ed25519.PublicKey{key})
	if want := map[string]string{"en": "- Fixed a thing", "zh-Hans": "- 修好了一件事"}; err != nil || !maps.Equal(m.Notes, want) {
		t.Errorf("installed apps get the notes %q, %v, want %q", m.Notes, err, want)
	}
}

func TestAWrongUpdateKeyStopsTheRelease(t *testing.T) {
	r := prepared(t, app)
	other, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, r.env["UPDATE_KEYS"], base64.StdEncoding.EncodeToString(other), 0o644)
	r.env["TRIAL"] = "1"
	if out, err := r.run(); err == nil || !strings.Contains(out, "the one in the keychain is another") {
		t.Fatalf("err %v, want a word about the wrong key:\n%s", err, out)
	}
}

func TestDevelopmentAppDoesNotUpdateItself(t *testing.T) {
	r := prepared(t, app)
	out, err := r.run("app")
	if err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	bundle := filepath.Join(r.env["OUT"], "1.2.3", "MyWhale.app")
	said, err := exec.Command(filepath.Join(bundle, "Contents", "MacOS", "mywhale")).Output()
	if err != nil || strings.TrimSpace(string(said)) != "dev" {
		t.Errorf("the program says %q, %v, want dev", said, err)
	}
	helper := filepath.Join(bundle, "Contents", "Helpers", "mywhale")
	if said, err := exec.Command(helper, "--version").Output(); err != nil || string(said) != "mywhale dev\n" {
		t.Errorf("the commands for whales say %q, %v, want mywhale dev", said, err)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--strict", helper).CombinedOutput(); err != nil {
		t.Errorf("signature of the commands for whales: %s", out)
	}
	credits, err := os.ReadFile(filepath.Join(bundle, "Contents", "Resources", "Acknowledgements.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(bundle, "Contents", "MacOS", "mywhale"), helper} {
		info, err := buildinfo.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range info.Deps {
			if !strings.Contains(string(credits), "\n"+m.Path+" ") {
				t.Errorf("%s is in the app, its license is not", m.Path)
			}
		}
	}
	for _, want := range []string{"github.com/evanw/esbuild ", "three.js authors", "\nGo 1.", "\ncua-driver\n", "\ndeepseek-harness\n"} {
		if !strings.Contains(string(credits), want) {
			t.Errorf("the licenses don't mention %q", want)
		}
	}
	if strings.Contains(string(credits), r.root) || strings.Contains(string(credits), os.Getenv("HOME")) {
		t.Error("the licenses tell where the app was built")
	}
	version, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist")).Output()
	if err != nil || strings.TrimSpace(string(version)) != "1.2.3" {
		t.Errorf("Info.plist says version %q, %v", version, err)
	}
	// Without these macOS neither offers the language of the app in System
	// Settings nor says its own words in it.
	catalogs, err := filepath.Glob("../locales/*.json")
	if err != nil || len(catalogs) < 2 {
		t.Fatalf("the catalogs are %v, %v", catalogs, err)
	}
	listed, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleLocalizations", "json", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist")).Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range catalogs {
		tag := strings.TrimSuffix(filepath.Base(c), ".json")
		if !strings.Contains(string(listed), `"`+tag+`"`) {
			t.Errorf("Info.plist lists the languages %s, not %s", listed, tag)
		}
		if _, err := os.Stat(filepath.Join(bundle, "Contents", "Resources", tag+".lproj", "InfoPlist.strings")); err != nil {
			t.Error(err)
		}
	}
	if own, _ := exec.Command("/usr/bin/plutil", "-extract", "CFBundleDevelopmentRegion", "raw", "-o", "-", filepath.Join(bundle, "Contents", "Info.plist")).Output(); strings.TrimSpace(string(own)) != "en" {
		t.Errorf("the app's own language is %s", own)
	}
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", bundle).CombinedOutput(); err != nil {
		t.Errorf("signature: %s", out)
	}

	// The programs macOS gives permissions to. It knows them by these.
	for name, id := range map[string]string{"MyWhale Computer Use": "com.liustack.mywhale.computer", "MyWhale Calendar and Reminders": "com.liustack.mywhale.calendar"} {
		in := filepath.Join(bundle, "Contents", "Helpers", name+".app")
		for key, want := range map[string]string{"CFBundleIdentifier": id, "CFBundleName": name, "CFBundleShortVersionString": "1.2.3"} {
			said, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join(in, "Contents", "Info.plist")).Output()
			if err != nil || strings.TrimSpace(string(said)) != want {
				t.Errorf("%s of %s is %s, %v, want %s", key, name, said, err, want)
			}
		}
		if out, err := exec.Command("/usr/bin/codesign", "--verify", "--strict", in).CombinedOutput(); err != nil {
			t.Errorf("the signature of %s: %s", name, out)
		}
	}

	// The item in Finder's menu. Everything the system finds it by, and its words in
	// every language of the app.
	menu := filepath.Join(bundle, "Contents", "PlugIns", "FinderMenu.appex", "Contents")
	for key, want := range map[string]string{
		"CFBundlePackageType": "XPC!", "CFBundleIdentifier": "com.liustack.mywhale.finder", "CFBundleShortVersionString": "1.2.3", "CFBundleVersion": "1.2.3",
		"NSExtension.NSExtensionPointIdentifier": "com.apple.FinderSync", "NSExtension.NSExtensionPrincipalClass": "FinderMenu.Menu",
	} {
		said, err := exec.Command("/usr/bin/plutil", "-extract", key, "raw", "-o", "-", filepath.Join(menu, "Info.plist")).Output()
		if err != nil || strings.TrimSpace(string(said)) != want {
			t.Errorf("%s of the item in Finder's menu is %s, %v, want %s", key, said, err, want)
		}
	}
	program, err := os.ReadFile(filepath.Join(menu, "MacOS", "FinderMenu"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(program), "_TtC10FinderMenu4Menu") { // FinderMenu.Menu, as the system looks it up
		t.Error("the class Info.plist names is not in the program")
	}
	if strings.Contains(string(program), r.root) {
		t.Error("the program tells where it was built")
	}
	for _, c := range catalogs {
		tag := strings.TrimSuffix(filepath.Base(c), ".json")
		said, err := exec.Command("/usr/bin/plutil", "-extract", "give", "raw", "-o", "-", filepath.Join(menu, "Resources", tag+".lproj", "Localizable.strings")).Output()
		if err != nil || !strings.HasSuffix(strings.TrimSpace(string(said)), "…") {
			t.Errorf("%s: the item in Finder's menu says %q, %v", tag, said, err)
		}
	}
	for _, picture := range []string{"MenuTemplate.png", "MenuTemplate@2x.png"} {
		if _, err := os.Stat(filepath.Join(menu, "Resources", picture)); err != nil {
			t.Error(err)
		}
	}
}

// signs has codesign sign for this Mac only, and say what a Developer ID would
// have it say. What was asked for is written down in the file that is returned.
// change is Bash that runs first: it finds in "$last" what is signed or looked at.
func (r *release) signs(change string) (log string) {
	r.t.Helper()
	r.env["TRIAL"] = "1"
	log = filepath.Join(r.dir, "signed")
	write(r.t, filepath.Join(r.dir, "bin", "codesign"), `#!/bin/bash
echo "$*" >>'`+log+`'
real=/usr/bin/codesign last=${!#}
`+change+`
args=()
for a; do
	case "$a" in
	--timestamp) ;;
	0000000000000000000000000000000000000000) args+=(-) ;;
	*) args+=("$a") ;;
	esac
done
$real "${args[@]}" || exit
case "$*" in
"-d --verbose"*) echo 'Authority=Developer ID Application: Test
Timestamp=now' >&2 ;;
esac
`, 0o755)
	write(r.t, filepath.Join(r.dir, "bin", "hdiutil"), "#!/bin/bash\necho enough\nexit 1\n", 0o755)
	return log
}

// The commands for whales and the item in Finder's menu are programs of their own
// in the app, so they are signed by themselves, before the signature of the app is
// made over them.
func TestWhatIsInTheAppIsSignedBeforeIt(t *testing.T) {
	r := prepared(t, app)
	log := r.signs("")
	out, err := r.run()
	if err == nil || !strings.Contains(out, "Developer ID, hardened runtime, timestamp.") {
		t.Fatalf("err %v, the signatures were not looked at:\n%s", err, out)
	}
	lines, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(r.env["OUT"], "1.2.3", "MyWhale.app")
	helper := filepath.Join(bundle, "Contents", "Helpers", "mywhale")
	menu := filepath.Join(bundle, "Contents", "PlugIns", "FinderMenu.appex")
	computer := filepath.Join(bundle, "Contents", "Helpers", "MyWhale Computer Use.app")
	calendar := filepath.Join(bundle, "Contents", "Helpers", "MyWhale Calendar and Reminders.app")
	at := func(end string, with ...string) int {
	next:
		for i, l := range strings.Split(string(lines), "\n") {
			if !strings.HasSuffix(l, " "+end) {
				continue
			}
			for _, w := range with {
				if !strings.Contains(l, w) {
					continue next
				}
			}
			return i
		}
		t.Fatalf("%q of %s is not in\n%s", with, end, lines)
		return 0
	}
	over := at(bundle, "--sign", "--timestamp", "--options runtime")
	for _, in := range []string{helper, menu, computer, calendar} {
		if at(in, "--sign", "--timestamp", "--options runtime") > over {
			t.Errorf("the app is signed before what is in it:\n%s", lines)
		}
		at(in, "-d --verbose")
	}
	at(menu, "--sign", "--entitlements "+filepath.Join(r.root, "cmd", "finder", "entitlements.plist"))
	at(calendar, "--sign", "--entitlements "+filepath.Join(r.root, "cmd", "calendar", "entitlements.plist"))
	if said, err := exec.Command(helper, "--version").Output(); err != nil || string(said) != "mywhale 1.2.3\n" {
		t.Errorf("the commands for whales say %q, %v", said, err)
	}
}

// Finder says nothing about an item in its menu that it doesn't load. So what is
// wrong with it has to stop the release.
func TestAnUnfitItemInFindersMenuStopsTheRelease(t *testing.T) {
	const menu = `[[ "$last" == *.appex && "$*" == *--sign* ]] && `
	for name, c := range map[string]struct{ sign, strip, want string }{
		"not signed": {sign: menu + "exit 0", want: "the signature of the app does not hold"},
		"signed after the app": {sign: menu + `exit 0
if [[ "$last" == */MyWhale.app && "$*" == *--sign* ]]; then
	$real --force --sign - --options runtime "$last"
	exec $real --force --sign - --options runtime --entitlements 'ENTITLEMENTS' "$last/Contents/PlugIns/FinderMenu.appex"
fi`, want: "the signature of the app does not hold"},
		"not in the sandbox": {sign: menu + `exec $real --force --sign - --options runtime "$last"`, want: "not signed for the sandbox"},
		"another version":    {strip: "plutil -replace CFBundleVersion -string 9.9.9", want: "menu is version 9.9.9, this release is 1.2.3"},
		"not of this app":    {strip: "plutil -replace CFBundleIdentifier -string com.example.finder", want: "has to begin with the one of the app"},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepared(t, app)
			r.signs(strings.ReplaceAll(c.sign, "ENTITLEMENTS", filepath.Join(r.root, "cmd", "finder", "entitlements.plist")))
			if c.strip != "" { // the last program to touch it before it is signed
				write(t, filepath.Join(r.dir, "bin", "strip"), "#!/bin/bash\n"+c.strip+` "$(dirname "$2")/../Info.plist"`+"\n", 0o755)
			}
			out, err := r.run()
			if err == nil || !strings.Contains(out, c.want) || strings.Contains(out, "Developer ID, hardened runtime, timestamp.") {
				t.Errorf("err %v, want %q:\n%s", err, c.want, out)
			}
		})
	}
}

// macOS ties the permissions the user gives to the identifier and the signature of
// the program that controls the computer, and dsh understands one version of it. So
// a wrong one never leaves.
func TestAnUnfitProgramForTheComputerStopsTheRelease(t *testing.T) {
	const it = `[[ "$last" == *"Computer Use.app" && "$*" == *--sign* ]] && `
	for name, c := range map[string]struct{ sign, plist, want string }{
		"not signed":      {sign: it + "exit 0", want: "the signature of the app does not hold"},
		"another name":    {plist: "CFBundleIdentifier -string com.example.computer", want: "it has to be com.liustack.mywhale.computer"},
		"another version": {plist: "CFBundleVersion -string 9.9.9", want: "controls the computer is version 9.9.9, this release is 1.2.3"},
		"for another dsh": {plist: "MyWhaleHarnessVersion -string 0.0.1", want: "is made for dsh 0.0.1"},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepared(t, app)
			r.signs(c.sign)
			if c.plist != "" {
				made, err := os.ReadFile(r.env["COMPUTER"])
				if err != nil {
					t.Fatal(err)
				}
				write(t, r.env["COMPUTER"], string(made)+"plutil -replace "+c.plist+` "$b/Info.plist"`+"\n", 0o755)
			}
			out, err := r.run()
			if err == nil || !strings.Contains(out, c.want) || strings.Contains(out, "Developer ID, hardened runtime, timestamp.") {
				t.Errorf("err %v, want %q:\n%s", err, c.want, out)
			}
		})
	}
}

// The same for the one that reads the calendar. Without its entitlement macOS says no
// and asks nobody, and one that works for any caller is a way around our questions.
func TestAnUnfitProgramForTheCalendarStopsTheRelease(t *testing.T) {
	const it = `[[ "$last" == *"Calendar and Reminders.app" && "$*" == *--sign* ]] && `
	for name, c := range map[string]struct{ sign, plist, want string }{
		"not signed":             {sign: it + "exit 0", want: "the signature of the app does not hold"},
		"without the permission": {sign: it + `exec $real --force --sign - --options runtime "$last"`, want: "not signed with the entitlement for it"},
		"another name":           {plist: "CFBundleIdentifier -string com.example.calendar", want: "it has to be com.liustack.mywhale.calendar"},
		"another version":        {plist: "CFBundleVersion -string 9.9.9", want: "reads the calendar is version 9.9.9, this release is 1.2.3"},
		"for anybody":            {plist: "MyWhaleCaller -string ''", want: "works for '', it has to be this app alone"},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepared(t, app)
			r.signs(c.sign)
			if c.plist != "" {
				made, err := os.ReadFile(r.env["CALENDAR"])
				if err != nil {
					t.Fatal(err)
				}
				write(t, r.env["CALENDAR"], string(made)+"plutil -replace "+c.plist+` "$b/Info.plist"`+"\n", 0o755)
			}
			out, err := r.run()
			if err == nil || !strings.Contains(out, c.want) || strings.Contains(out, "Developer ID, hardened runtime, timestamp.") {
				t.Errorf("err %v, want %q:\n%s", err, c.want, out)
			}
		})
	}
}

// From macOS 26 the system draws an icon from its layers. One that only brings a
// picture of a tile is made small and put on a grey plate, in the Dock and in
// System Settings alike. So each bundle people see has to bring the layers.
func TestABundleWithoutTheLayeredIconStopsTheRelease(t *testing.T) {
	for name, c := range map[string]struct{ builder, undo, want string }{
		"the program for the computer": {builder: "COMPUTER", undo: `rm "$b/Resources/Assets.car"`, want: "MyWhale Computer Use.app is without the layered icon"},
		"the program for the calendar": {builder: "CALENDAR", undo: `plutil -remove CFBundleIconName "$b/Info.plist"`, want: "MyWhale Calendar and Reminders.app is without the layered icon"},
	} {
		t.Run(name, func(t *testing.T) {
			r := prepared(t, app)
			r.signs("")
			made, err := os.ReadFile(r.env[c.builder])
			if err != nil {
				t.Fatal(err)
			}
			write(t, r.env[c.builder], string(made)+c.undo+"\n", 0o755)
			out, err := r.run()
			if err == nil || !strings.Contains(out, c.want) || strings.Contains(out, "Developer ID, hardened runtime, timestamp.") {
				t.Errorf("err %v, want %q:\n%s", err, c.want, out)
			}
		})
	}
	t.Run("the app", func(t *testing.T) {
		r := prepared(t, app)
		out, err := r.run("app")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		made := filepath.Join(r.env["OUT"], "1.2.3", "MyWhale.app", "Contents")
		name, err := exec.Command("/usr/libexec/PlistBuddy", "-c", "Print :CFBundleIconName", filepath.Join(made, "Info.plist")).Output()
		if err != nil || strings.TrimSpace(string(name)) != "mywhale" {
			t.Errorf("CFBundleIconName is %q (%v), want mywhale", name, err)
		}
		layers, err := os.ReadFile(filepath.Join(made, "Resources", "Assets.car"))
		want, _ := os.ReadFile(filepath.Join(r.root, "brand", "mywhale.car"))
		if err != nil || len(want) == 0 || !bytes.Equal(layers, want) {
			t.Errorf("Assets.car in the app is not brand/mywhale.car (%v)", err)
		}
	})
}

// What the Dock and Open With offer the app. It takes what people hand to a
// whale, never everything, and takes over from no other app.
func TestTheAppOpensWhatPeopleHandIt(t *testing.T) {
	out, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleDocumentTypes", "json", "-o", "-", "Info.plist").Output()
	if err != nil {
		t.Fatalf("no types are declared: %s", out)
	}
	var kinds []struct {
		CFBundleTypeName, CFBundleTypeRole, LSHandlerRank string
		LSItemContentTypes                                []string
	}
	if err := json.Unmarshal(out, &kinds); err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, k := range kinds {
		if k.CFBundleTypeRole != "Viewer" || k.LSHandlerRank != "Alternate" || len(k.LSItemContentTypes) == 0 {
			t.Errorf("%s: role %q, rank %q, types %q", k.CFBundleTypeName, k.CFBundleTypeRole, k.LSHandlerRank, k.LSItemContentTypes)
		}
		for _, id := range k.LSItemContentTypes {
			listed[id] = true
		}
	}
	for _, id := range []string{"public.image", "com.adobe.pdf", "public.text", "org.openxmlformats.wordprocessingml.document", "public.spreadsheet", "public.presentation", "public.audiovisual-content", "public.archive", "public.folder"} {
		if !listed[id] {
			t.Errorf("%s is not declared", id)
		}
	}
	for _, id := range []string{"public.item", "public.data", "public.content", "public.composite-content", "public.directory", "com.apple.package", "public.executable"} {
		if listed[id] {
			t.Errorf("%s takes in nearly everything", id)
		}
	}
}

// Finder's menu hands things over with a link, which starts the app when it is
// not open. The system knows whose the link is from here alone.
func TestTheAppIsWhoItsLinksAreFor(t *testing.T) {
	out, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleURLTypes.0.CFBundleURLSchemes", "json", "-o", "-", "Info.plist").Output()
	if err != nil || strings.TrimSpace(string(out)) != `["mywhale"]` {
		t.Errorf("the links of the app are %s, %v", out, err)
	}
}

// The linker says nothing when there is no variable to put the version in.
// Such an app would never find an update.
func TestAProgramThatDoesNotKnowItsVersionIsNotReleased(t *testing.T) {
	r := prepared(t, "package main\n\nfunc main() {}\n")
	r.env["TRIAL"] = "1"
	if out, err := r.run(); err == nil || !strings.Contains(out, "the version did not get into the program") {
		t.Fatalf("err %v, want the build to stop:\n%s", err, out)
	}
}

// Nobody would notice a license left out, so the build stops at the module that has
// none.
func TestAModuleWithoutALicenseStopsTheBuild(t *testing.T) {
	r := prepared(t, "package main\n\nimport _ \"example.test/next\"\n\nfunc main() {}\n")
	next := filepath.Join(r.dir, "next")
	write(t, filepath.Join(next, "go.mod"), "module example.test/next\n", 0o644)
	write(t, filepath.Join(next, "next.go"), "package next\n", 0o644)
	mod := filepath.Join(r.env["MAIN"], "go.mod")
	b, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	write(t, mod, string(b)+"require example.test/next v0.0.0\nreplace example.test/next => "+next+"\n", 0o644)
	stops := func(want string) {
		t.Helper()
		if out, err := r.run("app"); err == nil || !strings.Contains(out, want) {
			t.Errorf("err %v, want %q:\n%s", err, want, out)
		}
	}
	stops("example.test/next v0.0.0 has no license file")
	write(t, filepath.Join(next, "LICENSE"), "GNU GENERAL PUBLIC LICENSE\nVersion 3", 0o644)
	stops("example.test/next v0.0.0 is under the GNU GENERAL PUBLIC LICENSE")
}

func TestAnUnfitBuildIsNotUploaded(t *testing.T) {
	r := prepared(t, app)
	r.env["UPLOAD_ONLY"] = "1"
	if out, err := r.run("app"); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	built := filepath.Join(r.env["OUT"], "1.2.3")
	head, err := exec.Command("git", "-C", r.root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, uncommitted, commit, want string }{
		{"changes not committed", " M a.go\n", string(head), "changes not committed"},
		{"another commit", "", "0000000\n", "another commit"},
		{"signed for this Mac only", "", string(head), "is not signed with Developer ID"},
	} {
		write(t, filepath.Join(built, "uncommitted.txt"), c.uncommitted, 0o644)
		write(t, filepath.Join(built, "commit.txt"), c.commit, 0o644)
		out, err := r.run()
		if err == nil || !strings.Contains(out, c.want) || r.uploaded() {
			t.Errorf("%s: err %v, uploaded %v:\n%s", c.name, err, r.uploaded(), out)
		}
	}
}

// go.mod may point at a module in a folder next door. Nothing records which
// state of it goes into a release, so it has to be a commit too.
func TestAChangedModuleFromNextDoorCountsAsNotCommitted(t *testing.T) {
	r := prepared(t, "package main\n\nimport _ \"example.test/next\"\n\nfunc main() {}\n")
	r.env["TRIAL"] = "1"
	next := filepath.Join(r.dir, "next")
	write(t, filepath.Join(next, "go.mod"), "module example.test/next\n", 0o644)
	source := write(t, filepath.Join(next, "next.go"), "package next\n", 0o644)
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", next, "-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("add", "go.mod", "next.go")
	git("commit", "-q", "-m", "first")
	mod := filepath.Join(r.env["MAIN"], "go.mod")
	b, err := os.ReadFile(mod)
	if err != nil {
		t.Fatal(err)
	}
	write(t, mod, string(b)+"require example.test/next v0.0.0\nreplace example.test/next => "+next+"\n", 0o644)

	noted := func(file string) string {
		r.run() // stops later, the program has no version
		b, err := os.ReadFile(filepath.Join(r.env["OUT"], "1.2.3", file))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if s := noted("uncommitted.txt"); strings.Contains(s, "example.test/next") {
		t.Errorf("a committed module is called changed:\n%s", s)
	}
	if s, want := noted("modules.txt"), "example.test/next "+git("rev-parse", "HEAD"); !strings.Contains(s, want) {
		t.Errorf("modules.txt holds %q, want %q", s, want)
	}
	write(t, source, "package next // changed\n", 0o644)
	if s := noted("uncommitted.txt"); !strings.Contains(s, "example.test/next") {
		t.Errorf("the changed module is not mentioned:\n%s", s)
	}
}
