package update_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/liustack/mywhale/update"
	"github.com/liustack/mywhale/update/updatetest"
)

// The tests here put the test program itself into app bundles, so that real
// processes quit, get replaced and start again. With a certificate in this
// variable the bundles are signed with it, checked with the real check and
// opened by macOS itself (make test-update).
const signIdentity = "MYWHALE_SIGN_IDENTITY"

// world is what an app started by a test knows, in a file beside its bundle.
type world struct {
	Dir    string
	Feed   string
	Key    string
	Real   bool              // signed with a certificate, opened by macOS
	Behave map[string]string // what each version does when it starts
}

func TestMain(m *testing.M) {
	exe, err := os.Executable()
	if err == nil && strings.HasSuffix(filepath.Dir(exe), ".app/Contents/MacOS") {
		if err := runApp(filepath.Dir(filepath.Dir(filepath.Dir(exe)))); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func plistVersion(app string) string {
	out, _ := exec.Command("/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", filepath.Join(app, "Contents", "Info.plist")).Output()
	return strings.TrimSpace(string(out))
}

func execOpen(app string) error {
	cmd := exec.Command(filepath.Join(app, "Contents", "MacOS", "mywhale"))
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// runApp is what mywhale's main does around an update, cut down to that.
func runApp(app string) error {
	home := filepath.Dir(app)
	version := plistVersion(app)
	say := func(format string, args ...any) {
		f, err := os.OpenFile(filepath.Join(home, "events"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			panic(err)
		}
		defer f.Close()
		fmt.Fprintf(f, "%s "+format+"\n", append([]any{version}, args...)...)
	}
	b, err := os.ReadFile(filepath.Join(home, "world.json"))
	if err != nil {
		return err
	}
	var w world
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	key, err := base64.StdEncoding.DecodeString(w.Key)
	if err != nil {
		return err
	}
	c := update.Config{
		Dir:          w.Dir,
		Build:        update.Build{Version: version, Feed: w.Feed, Keys: []ed25519.PublicKey{key}},
		QuitTimeout:  5 * time.Second,
		StartTimeout: 5 * time.Second,
	}
	if w.Real {
		c.StartTimeout = 30 * time.Second
	} else {
		c.SameSigner, c.Open = updatetest.Untouched, execOpen
	}
	if w.Behave["open"] == "many times" {
		c.Open = func(app string) error {
			return errors.Join(execOpen(app), execOpen(app), execOpen(app), execOpen(app))
		}
	}
	data := filepath.Join(home, "data")
	if ran, err := c.RunHelper(os.Args[1:], func(_ context.Context, backup string) error {
		if w.Behave["restore"] == "fail" {
			return errors.New("the disk is full")
		}
		return os.Rename(backup, data)
	}); ran {
		if err != nil {
			say("helper: %v", err)
		}
		return err
	}

	launch, err := c.Begin()
	if err != nil {
		say("begin: %v", err)
		return err
	}
	if launch.Exit {
		say("gives way")
		return nil
	}
	os.WriteFile(filepath.Join(home, "pid"), []byte(strconv.Itoa(os.Getpid())), 0o600)
	var later time.Duration
	if launch.Undone != nil {
		say("was put back after %s: %s", launch.Undone.Version, launch.Undone.Reason)
		later = 48 * time.Hour // the next check is due, and must not offer it again
	}
	if launch.Problem != "" {
		say("problem: %s", launch.Problem)
	}
	say("started")

	switch w.Behave[version] {
	case "migrate and crash":
		// As after a migration: the data is of the new version, the backup
		// is known, and then it dies.
		os.Rename(data, data+".backup")
		os.WriteFile(data, []byte("changed by "+version), 0o600)
		if err := launch.KeepBackup(data + ".backup"); err != nil {
			return err
		}
		os.Exit(3)
	case "fail":
		return launch.Fail(errors.New("migration x failed"))
	case "hang":
		time.Sleep(30 * time.Second)
		return nil
	}
	if err := launch.Confirm(); err != nil {
		say("confirm: %v", err)
		return err
	}
	if launch.Updated != "" {
		say("replaced %s", launch.Updated)
	}

	quit := make(chan struct{})
	u, err := update.New(update.Options{
		Config: c,
		Now:    func() time.Time { return time.Now().Add(later) },
		Hold:   func() (func(), string) { return func() { say("goes on") }, "" },
		Quit: func() {
			if w.Behave[version] == "tampers" {
				// Something changes the waiting version after the app checked
				// it for the last time.
				filepath.WalkDir(w.Dir, func(p string, _ os.DirEntry, _ error) error {
					if filepath.Base(p) == "Info.plist" {
						os.WriteFile(p, []byte("damaged"), 0o644)
					}
					return nil
				})
			}
			if w.Behave[version] != "never quits" {
				close(quit)
			}
		},
	})
	if err != nil {
		return err
	}
	if err := u.Status().Err; err != nil {
		say("was not updated: %v", errors.Is(err, update.ErrDidNotQuit))
	}
	if w.Behave[version] == "at launch" && u.InstallAtLaunch(context.Background()) {
		say("installs at launch")
		<-quit
		return nil
	}
	u.Tick(context.Background())
	if err := u.Status().Err; err != nil {
		say("check: %v", err)
	}
	if u.Status().Phase == update.Ready && w.Behave[version] != "only downloads" {
		if err := u.Restart(context.Background()); err != nil {
			say("restart: %v", err)
		}
	}
	say("waits with %s", u.Status().Phase)
	for deadline := time.Now().Add(60 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		select {
		case <-quit:
			return nil
		default:
		}
		if s := u.Status(); errors.Is(s.Err, update.ErrDidNotQuit) {
			say("is still here, %s", s.Phase)
			return nil
		}
		if _, err := os.Stat(filepath.Join(home, "stop")); err == nil {
			return nil
		}
	}
	return nil
}

type running struct {
	*updatetest.Server
	home, app, dir string
	w              world
}

// run puts 1.0.0 on the disk and publishes 1.1.0.
func run(t *testing.T, behave map[string]string) *running {
	t.Helper()
	if os.Getenv(signIdentity) == "" {
		t.Parallel() // macOS would mix up several apps with one identifier
	}
	exe := executable(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &running{Server: updatetest.NewServer(t), home: home}
	r.app = makeApp(t, filepath.Join(home, "mywhale.app"), appID, "1.0.0", exe)
	r.dir = filepath.Join(home, "updates")
	next := makeApp(t, filepath.Join(t.TempDir(), "mywhale.app"), appID, "1.1.0", exe)
	r.Publish(t, "1.1.0", updatetest.Zip(t, next))
	os.WriteFile(filepath.Join(home, "data"), []byte("written by the user"), 0o600)
	r.w = world{Dir: r.dir, Feed: r.URL + "/feed.json", Key: base64.StdEncoding.EncodeToString(r.Keys()[0]), Real: os.Getenv(signIdentity) != "", Behave: behave}
	r.save(t)
	t.Cleanup(func() {
		os.WriteFile(filepath.Join(home, "stop"), nil, 0o600)
		for _, f := range []string{filepath.Join(home, "pid"), filepath.Join(r.dir, "helper.lock")} {
			waitFor(t, "the process in "+filepath.Base(f)+" to end", func() bool { return !alive(pidIn(f)) })
		}
		if t.Failed() {
			t.Logf("events:\n%s\nhelper:\n%s", r.events(), read(filepath.Join(r.dir, "helper.log")))
		}
	})
	return r
}

func pidIn(file string) int {
	pid, _ := strconv.Atoi(read(file))
	return pid
}

func alive(pid int) bool { return pid > 1 && syscall.Kill(pid, 0) == nil }

func (r *running) pid() int { return pidIn(filepath.Join(r.home, "pid")) }

func (r *running) save(t *testing.T) {
	t.Helper()
	b, _ := json.Marshal(r.w)
	if err := os.WriteFile(filepath.Join(r.home, "world.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (r *running) open(t *testing.T) {
	t.Helper()
	if r.w.Real {
		if out, err := exec.Command("/usr/bin/open", r.app).CombinedOutput(); err != nil {
			t.Fatalf("open: %s", out)
		}
		return
	}
	if err := execOpen(r.app); err != nil {
		t.Fatal(err)
	}
}

func (r *running) events() string { return read(filepath.Join(r.home, "events")) }

func (r *running) wait(t *testing.T, event string) {
	t.Helper()
	waitFor(t, strconv.Quote(event), func() bool { return strings.Contains("\n"+r.events()+"\n", "\n"+event+"\n") })
}

func (r *running) installed(t *testing.T, version string) {
	t.Helper()
	if got := plistVersion(r.app); got != version {
		t.Fatalf("the app on the disk is %s, want %s\n%s", got, version, r.events())
	}
	if out, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", r.app).CombinedOutput(); err != nil {
		t.Fatalf("the app on the disk is damaged: %s", out)
	}
}

func (r *running) kept() []string {
	var apps []string
	filepath.WalkDir(r.dir, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(p, ".app") {
			apps = append(apps, p)
		}
		return nil
	})
	return apps
}

func TestRestartReplacesTheAppAndOpensIt(t *testing.T) {
	r := run(t, nil)
	r.open(t)
	// The app is there at every moment, not only before and after.
	gone, stop := 0, make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-stop:
				return
			default:
				if _, err := os.Stat(filepath.Join(r.app, "Contents", "Info.plist")); err != nil {
					gone++
				}
			}
		}
	}()
	r.wait(t, "1.1.0 replaced 1.0.0")
	close(stop)
	<-watched
	if gone > 0 {
		t.Errorf("the app was missing for a moment, seen %d times", gone)
	}
	r.wait(t, "1.1.0 waits with idle")
	r.installed(t, "1.1.0")
	if left := r.kept(); len(left) != 0 {
		t.Fatalf("the old version is still on the disk after the new one is up: %v", left)
	}
}

func TestVersionThatCrashesAtStartIsPutBack(t *testing.T) {
	r := run(t, map[string]string{"1.1.0": "migrate and crash"})
	r.open(t)
	r.wait(t, "1.1.0 started")
	r.wait(t, "1.0.0 was put back after 1.1.0: it ended before it was up")
	r.installed(t, "1.0.0")
	if got := read(filepath.Join(r.home, "data")); got != "written by the user" {
		t.Fatalf("data = %q, want what the user had before the update", got)
	}
	// Two days later the feed still has 1.1.0. It is not offered again.
	r.wait(t, "1.0.0 waits with idle")
	if n := r.Count("/feed.json"); n != 2 {
		t.Fatalf("the feed was asked %d times, want 2: this proves nothing otherwise", n)
	}
}

// An impatient user, or macOS, opens the new version several times at once.
// One of them is on trial, the others leave.
func TestOnlyOneProcessIsOnTrial(t *testing.T) {
	r := run(t, map[string]string{"open": "many times", "1.1.0": "hang"})
	r.open(t)
	waitFor(t, "all of them to start", func() bool {
		return strings.Count(r.events(), "1.1.0 started")+strings.Count(r.events(), "1.1.0 gives way") >= 4
	})
	if n := strings.Count(r.events(), "1.1.0 started"); n != 1 {
		t.Errorf("%d processes took themselves for the one on trial, want 1", n)
	}
	syscall.Kill(r.pid(), syscall.SIGKILL)
	r.wait(t, "1.0.0 was put back after 1.1.0: it ended before it was up")
	r.installed(t, "1.0.0")
	r.wait(t, "1.0.0 waits with idle")
	if n := strings.Count(r.events(), "was put back"); n != 1 {
		t.Errorf("the user was told %d times, want once", n)
	}
}

func TestVersionThatReportsFailureIsPutBack(t *testing.T) {
	r := run(t, map[string]string{"1.1.0": "fail"})
	r.open(t)
	r.wait(t, "1.0.0 was put back after 1.1.0: migration x failed")
	r.installed(t, "1.0.0")
}

func TestHungVersionIsPutBackWhenOpenedAgain(t *testing.T) {
	r := run(t, map[string]string{"1.1.0": "hang"})
	r.open(t)
	r.wait(t, "1.1.0 started")
	// The power goes: neither the app nor the helper gets to do anything.
	helper, app := pidIn(filepath.Join(r.dir, "helper.lock")), r.pid()
	if !alive(helper) || !alive(app) {
		t.Fatalf("helper %d and app %d should both be running", helper, app)
	}
	syscall.Kill(helper, syscall.SIGKILL)
	syscall.Kill(app, syscall.SIGKILL)
	waitFor(t, "both to die", func() bool { return !alive(helper) && !alive(app) })
	r.installed(t, "1.1.0")

	r.open(t)
	r.wait(t, "1.1.0 gives way")
	r.wait(t, "1.0.0 was put back after 1.1.0: it ended before it was up")
	r.installed(t, "1.0.0")
}

func TestDataThatCannotBePutBackStopsTheRollback(t *testing.T) {
	r := run(t, map[string]string{"1.1.0": "migrate and crash", "restore": "fail"})
	r.open(t)
	r.wait(t, "1.1.0 started")
	waitFor(t, "the problem to be told", func() bool {
		return strings.Contains(r.events(), "1.1.0 problem: ") && strings.Contains(r.events(), "the disk is full")
	})
	// The old program with the new data would be worse than what is there.
	r.installed(t, "1.1.0")
}

func TestAppThatDoesNotQuitIsLeftAlone(t *testing.T) {
	r := run(t, map[string]string{"1.0.0": "never quits"})
	r.open(t)
	r.wait(t, "1.0.0 goes on")
	r.wait(t, "1.0.0 is still here, ready")
	r.installed(t, "1.0.0")
}

func TestVersionChangedAfterTheLastCheckIsNotInstalled(t *testing.T) {
	r := run(t, map[string]string{"1.0.0": "tampers"})
	r.open(t)
	r.wait(t, "1.0.0 was not updated: false")
	r.wait(t, "1.0.0 waits with idle")
	r.installed(t, "1.0.0")
	if left := r.kept(); len(left) != 0 {
		t.Fatalf("the damaged version is still waiting: %v", left)
	}
}

func TestWaitingVersionIsInstalledAtLaunch(t *testing.T) {
	r := run(t, map[string]string{"1.0.0": "only downloads"})
	r.open(t)
	r.wait(t, "1.0.0 waits with ready")
	os.WriteFile(filepath.Join(r.home, "stop"), nil, 0o600)
	waitFor(t, "the app to quit", func() bool { return !alive(r.pid()) })
	os.Remove(filepath.Join(r.home, "stop"))
	r.installed(t, "1.0.0")

	r.w.Behave["1.0.0"] = "at launch"
	r.save(t)
	r.open(t)
	r.wait(t, "1.0.0 installs at launch")
	r.wait(t, "1.1.0 replaced 1.0.0")
	r.installed(t, "1.1.0")
}

func TestDamagedVersionIsNotTriedAtEveryLaunch(t *testing.T) {
	r := run(t, map[string]string{"1.0.0": "only downloads"})
	r.open(t)
	r.wait(t, "1.0.0 waits with ready")
	os.WriteFile(filepath.Join(r.home, "stop"), nil, 0o600)
	waitFor(t, "the app to quit", func() bool { return !alive(r.pid()) })
	os.Remove(filepath.Join(r.home, "stop"))
	for _, app := range r.kept() {
		os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("damaged"), 0o644)
	}

	r.w.Behave["1.0.0"] = "at launch"
	r.save(t)
	r.open(t)
	// It starts as the old version, and gets the new one again by itself.
	r.wait(t, "1.1.0 replaced 1.0.0")
	r.installed(t, "1.1.0")
	if strings.Contains(r.events(), "1.0.0 installs at launch") {
		t.Fatal("the app quit for a version that cannot be installed")
	}
}
