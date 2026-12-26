package release_test

import (
	"crypto/ed25519"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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

	r.env = map[string]string{
		"PATH":        bin + ":" + os.Getenv("PATH"),
		"GOFLAGS":     "-mod=mod",
		"MAIN":        main,
		"OUT":         filepath.Join(r.dir, "dist"),
		"VERSION":     "1.2.3",
		"UPDATE_KEYS": write(t, filepath.Join(r.dir, "keys.pub"), base64.StdEncoding.EncodeToString(pub)+"\n", 0o644),
		"NOTES":       write(t, filepath.Join(r.dir, "notes.md"), "- 修好了一件事\n", 0o644),
		"ICON":        write(t, filepath.Join(r.dir, "icon.icns"), "icns", 0o644),
		"UPLOADER":    write(t, filepath.Join(bin, "upload"), "#!/bin/bash\n[ \"$1\" = --check ] || touch '"+filepath.Join(r.dir, "uploaded")+"'\n", 0o755),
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
	for _, k := range []string{"MAIN", "UPDATE_KEYS", "NOTES", "ICON", "UPLOADER"} {
		r.env[k] = gone
	}
	write(t, filepath.Join(r.dir, "bin", "security"), "#!/bin/bash\nexit 1\n", 0o755)
	write(t, filepath.Join(r.dir, "bin", "xcrun"), "#!/bin/bash\nexit 1\n", 0o755)
	out, err := r.run()
	if err == nil {
		t.Fatalf("released with nothing there:\n%s", out)
	}
	for _, what := range []string{"main package", "Developer ID Application certificate", "public key", "Release notes", "icon", "notarytool keychain profile", "uploader"} {
		if !strings.Contains(out, what) {
			t.Errorf("the missing %s is not mentioned:\n%s", what, out)
		}
	}
	if _, err := os.Stat(r.env["OUT"]); err == nil {
		t.Error("something was built")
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
	bundle := filepath.Join(r.env["OUT"], "1.2.3", "mywhale.app")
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
	for _, want := range []string{"github.com/evanw/esbuild ", "three.js authors", "\nGo 1."} {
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
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--strict", bundle).CombinedOutput(); err != nil {
		t.Errorf("signature: %s", out)
	}
}

// The commands for whales are a program of their own in the app, so they are signed
// by themselves, before the signature of the app is made over them. Nothing is
// signed here: a stand-in writes down what would be.
func TestTheCommandsForWhalesAreSignedToo(t *testing.T) {
	r := prepared(t, app)
	r.env["TRIAL"] = "1"
	log := filepath.Join(r.dir, "signed")
	write(t, filepath.Join(r.dir, "bin", "codesign"), `#!/bin/bash
echo "$*" >>'`+log+`'
case "$*" in
"-d --verbose"*) echo 'Authority=Developer ID Application: Test
CodeDirectory flags=0x10000(runtime)
Timestamp=now' >&2 ;;
esac
`, 0o755)
	write(t, filepath.Join(r.dir, "bin", "hdiutil"), "#!/bin/bash\necho enough\nexit 1\n", 0o755)
	out, err := r.run()
	if err == nil || !strings.Contains(out, "Developer ID, hardened runtime, timestamp.") {
		t.Fatalf("err %v, the signatures were not looked at:\n%s", err, out)
	}
	lines, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(r.env["OUT"], "1.2.3", "mywhale.app")
	helper := filepath.Join(bundle, "Contents", "Helpers", "mywhale")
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
	if in, over := at(helper, "--sign", "--timestamp", "--options runtime"), at(bundle, "--sign", "--timestamp", "--options runtime"); in > over {
		t.Errorf("the app is signed before what is in it:\n%s", lines)
	}
	at(helper, "-d --verbose")
	if said, err := exec.Command(helper, "--version").Output(); err != nil || string(said) != "mywhale 1.2.3\n" {
		t.Errorf("the commands for whales say %q, %v", said, err)
	}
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
