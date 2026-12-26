package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/liustack/mywhale/page/build"
	"github.com/liustack/mywhale/whale/workdir"
)

// The tests run the program itself, as a whale does: this test binary, told to
// be it.
func TestMain(m *testing.M) {
	if os.Getenv("MYWHALE_TEST_RUN") != "" {
		main()
	}
	os.Exit(m.Run())
}

// ran is one run of the program from a folder below that of all whales.
func ran(t *testing.T, whales, cwd string, args ...string) (said string, code int) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, args...)
	cmd.Dir, cmd.Env = cwd, append(os.Environ(), "MYWHALE_TEST_RUN=1", workdir.Env+"="+whales)
	// Something that never comes on the standard input, which must not be waited for.
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func home(t *testing.T, all map[string]string) (whales, own string) {
	t.Helper()
	whales, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	own = filepath.Join(whales, "3")
	for name, text := range all {
		path := filepath.Join(own, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return whales, own
}

func TestTheCodeSaysHowItWent(t *testing.T) {
	whales, own := home(t, map[string]string{"page.html": "<h1>hello</h1>", "bad.html": "<img src=gone.png>", "tasks/7/x": "", "../4/x": ""})
	for _, c := range []struct {
		args string
		cwd  string
		code int
		said string
	}{
		{"guide", own, 0, "mywhale page guide"},
		{"page guide", own, 0, "three/addons/controls/OrbitControls.js"},
		{"page build page.html new.html", own, 0, "page_check"},
		{"page build ../../page.html ../../new.html", filepath.Join(own, "tasks", "7"), 0, "page_check"},
		{"--version", own, 0, "mywhale dev"},
		{"--help", own, 0, "mywhale page build <page.html> <finished.html>"},
		{"guide --help", own, 0, "when to use it"},
		{"page --help", own, 0, "mywhale page guide"},
		{"page guide --help", own, 0, "examples"},
		{"page build --help", own, 0, "Example: mywhale page build globe.html out/globe.html"},

		{"page build bad.html new.html", own, 10, "gone.png is not there"},
		{"page build gone.html new.html", own, 10, "gone.html is not there"},
		{"page build page.html ../4/new.html", own, 10, "outside of your working folder"},
		{"page build " + own + "/page.html " + own + "/new.html", whales, 10, "does not run in your working folder"},

		{"", own, 2, "mywhale guide"},
		{"page", own, 2, "mywhale page build"},
		{"pages", own, 2, `no command "pages"`},
		{"page make", own, 2, `no command "page make"`},
		{"page build page.html", own, 2, "takes 2 arguments, not 1"},
		{"page build page.html new.html --minify", own, 2, "no option --minify"},
		{"guide page", own, 2, "takes 0 arguments, not 1"},
	} {
		if said, code := ran(t, whales, c.cwd, strings.Fields(c.args)...); code != c.code || !strings.Contains(said, c.said) {
			t.Errorf("mywhale %s ends with %d, want %d, and says, without %q:\n%s", c.args, code, c.code, c.said, said)
		}
	}
	if _, err := os.Stat(filepath.Join(whales, "4", "new.html")); err == nil {
		t.Error("it wrote into the folder of another whale")
	}
}

// dsh takes these words for its sandbox at work, and asks the user to open it.
func TestNothingSoundsLikeTheSandbox(t *testing.T) {
	whales, own := home(t, map[string]string{
		"page.html": "<h1>hello</h1>", "closed/page.html": "<h1>hello</h1>", "locked.png": "x", "locked.css": "", "locked.js": "", "locked.html": "",
		"img.html": "<img src=locked.png>", "css.html": "<link rel=stylesheet href=locked.css>", "bg.html": "<style>p{background:url(locked.png)}</style>",
		"js.html": "<script src=locked.js></script>", "module.html": "<script type=module src=locked.js></script>", "import.html": "<script type=module>import './locked.js'</script>",
		"in.html": "<img src=closed/a.png>", "in-module.html": "<script type=module>import './closed/a.js'</script>",
		"Permission denied.html": "<img src='READ-ONLY FILE SYSTEM.png'>", "code.html": "<script type=module>\nimport 'permission denied'</script>",
	})
	for name, mode := range map[string]os.FileMode{"locked.png": 0, "locked.css": 0, "locked.js": 0, "locked.html": 0, "closed": 0} {
		path := filepath.Join(own, name)
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(path, 0o755) })
	}
	readOnly := filepath.Join(own, "read-only")
	if err := os.Mkdir(readOnly, 0o555); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"locked.html", "new.html"}, {"closed/page.html", "new.html"}, {"page.html", "read-only/new.html"}, {"page.html", "closed/new.html"},
		{"img.html", "new.html"}, {"css.html", "new.html"}, {"bg.html", "new.html"}, {"js.html", "new.html"}, {"module.html", "new.html"}, {"import.html", "new.html"},
		{"in.html", "new.html"}, {"in-module.html", "new.html"}, {"Permission denied.html", "new.html"}, {"code.html", "new.html"},
		{"page.html/x.html", "new.html"}, {"page.html", "page.html/new.html"}, {"page.html", "/new.html"}, {"page.html", "/System/new.html"},
	} {
		said, code := ran(t, whales, own, append([]string{"page", "build"}, args...)...)
		if code != 10 {
			t.Errorf("%v ends with %d", args, code)
		}
		if m := regexp.MustCompile(`(?i)permission denied|read-only file system`).FindString(said); m != "" {
			t.Errorf("%v prints %q:\n%s", args, m, said)
		}
		if closed := strings.Contains(strings.Join(args, " "), "closed") || strings.HasPrefix(args[0], "locked") || strings.HasPrefix(args[1], "read-only"); closed && !strings.Contains(said, "in a place you may not use") {
			t.Errorf("%v does not say what is the matter:\n%s", args, said)
		}
		if !strings.Contains(said, "Not built") || strings.Contains(said, "\x1b") {
			t.Errorf("%v prints:\n%s", args, said)
		}
		t.Logf("%v: %s", args, said)
	}
	if said, code := ran(t, whales, own, "permission denied"); code != 2 || strings.Contains(said, "permission denied") {
		t.Errorf("%d: %s", code, said)
	}
}

// What a whale reads each time has to stay short.
func TestTheGuidesAreShort(t *testing.T) {
	if n := strings.Count(guide, "\n"); n > 25 {
		t.Errorf("the guide has %d lines", n)
	}
	if n := len(build.Guide()); n > 10_000 {
		t.Errorf("the guide to pages has %d characters", n)
	}
	for _, c := range commands() {
		if !strings.Contains(guide, "mywhale "+c.name) && c.name != "guide" {
			t.Errorf("the guide does not name %s", c.name)
		}
	}
}

// The interface would make it ten times as big and slow to start.
func TestNothingOfTheInterfaceIsInIt(t *testing.T) {
	info, err := exec.Command("go", "version", "-m", os.Args[0]).Output()
	if err != nil {
		t.Skipf("go is not here: %v", err)
	}
	if !strings.Contains(string(info), "github.com/evanw/esbuild") {
		t.Fatalf("it does not say what is in it:\n%s", info)
	}
	for _, mod := range []string{"github.com/egoist/mygo", "github.com/liustack/sqlite"} {
		if strings.Contains(string(info), mod) {
			t.Errorf("%s is in it", mod)
		}
	}
}
