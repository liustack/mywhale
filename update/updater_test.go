package update_test

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/update"
	"github.com/liustack/mywhale/update/updatetest"
)

func TestNewVersionIsDownloadedAndWaits(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	u := f.start(t)
	var seen []update.Phase
	var last update.Status
	stop := u.Subscribe(func(s update.Status) {
		if len(seen) == 0 || seen[len(seen)-1] != s.Phase {
			seen = append(seen, s.Phase)
		}
		last = s
	})
	defer stop()

	u.Tick(ctx)
	s := want(t, u, update.Ready, "1.1.0")
	if !maps.Equal(s.Notes, map[string]string{"en": "notes of 1.1.0", "zh-Hans": "1.1.0 的说明"}) || s.Err != nil || !s.LastCheck.Equal(f.now()) {
		t.Fatalf("status = %+v", s)
	}
	if !slices.Equal(seen, []update.Phase{update.Idle, update.Checking, update.Downloading, update.Ready}) {
		t.Fatalf("a subscriber saw %v", seen)
	}
	if last.Downloaded == 0 || last.Downloaded != last.Total {
		t.Fatalf("progress ended at %d of %d", last.Downloaded, last.Total)
	}
	if f.quit != 0 {
		t.Fatal("the app was asked to quit although nobody said to restart")
	}
	for _, a := range f.Agents {
		if a != "mywhale" {
			t.Fatalf("a request says %q, want only the app's name", a)
		}
	}

	// The next start of the app finds it without asking the network again.
	again := f.start(t)
	want(t, again, update.Ready, "1.1.0")
	f.advance(48 * time.Hour)
	again.Tick(ctx)
	want(t, again, update.Ready, "1.1.0")
	if n := f.Count("/app.zip"); n != 1 {
		t.Fatalf("downloaded the same version %d times", n)
	}
}

func TestNothingNewer(t *testing.T) {
	for _, version := range []string{"1.0.0", "0.9.9"} {
		f := installed(t)
		f.Publish(t, version, updatetest.Zip(t, small(t, version)))
		u := f.start(t)
		if err := u.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
		want(t, u, update.Idle, "")
		if f.Count("/feed.json") != 1 || f.Count("/app.zip") != 0 {
			t.Fatalf("feed asked %d times, %s downloaded %d times", f.Count("/feed.json"), version, f.Count("/app.zip"))
		}
	}
}

func TestBadUpdatesAreRefused(t *testing.T) {
	good := updatetest.Zip(t, small(t, "1.1.0"))
	for name, c := range map[string]struct {
		want    error
		publish func(t *testing.T, f *fixture)
	}{
		"signed with someone else's key": {update.ErrManifest, func(t *testing.T, f *fixture) {
			_, f.Key = newKey(t)
			f.Publish(t, "1.1.0", good)
		}},
		"the archive is another file": {update.ErrArchive, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good)
			f.Archive = append([]byte("X"), good[1:]...)
		}},
		"the archive is cut short": {update.ErrArchive, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good)
			f.Archive = good[:len(good)/2]
		}},
		"the archive goes on": {update.ErrArchive, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good)
			f.Archive = append(slices.Clone(good), 0)
		}},
		"an old version sold as a new one": {update.ErrArchive, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "0.5.0")))
		}},
		"another new version than announced": {update.ErrArchive, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.0.5")))
		}},
		"the transfer breaks off": {update.ErrNetwork, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good, func(m *update.Manifest) { m.URL = f.URL + "/broken.zip" })
		}},
		"another app": {update.ErrArchive, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", updatetest.Zip(t, makeApp(t, filepath.Join(t.TempDir(), "mywhale.app"), "dev.test.other", "1.1.0", "/usr/bin/true")))
		}},
		"a manifest for another app": {update.ErrManifest, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good, func(m *update.Manifest) { m.App = "dev.test.other" })
		}},
		"a manifest for another machine": {update.ErrManifest, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good, func(m *update.Manifest) { m.Target = "darwin-vax" })
		}},
		"another signer": {update.ErrSigner, func(t *testing.T, f *fixture) {
			f.opts.SameSigner = nil // the real check, which an ad hoc signature cannot pass
			f.Publish(t, "1.1.0", good)
		}},
		"sent on to plain http": {update.ErrNetwork, func(t *testing.T, f *fixture) {
			f.Publish(t, "1.1.0", good, func(m *update.Manifest) { m.URL = f.URL + "/elsewhere.zip" })
		}},
		"the server is down": {update.ErrNetwork, func(t *testing.T, f *fixture) {
			f.SetStatus(http.StatusBadGateway)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := installed(t)
			c.publish(t, f)
			u := f.start(t)
			if err := u.Check(context.Background()); !errors.Is(err, c.want) {
				t.Fatalf("Check = %v, want %v", err, c.want)
			}
			if s := want(t, u, update.Idle, ""); !errors.Is(s.Err, c.want) {
				t.Fatalf("status shows %v, want %v", s.Err, c.want)
			}
			if err := u.Restart(context.Background()); !errors.Is(err, update.ErrNotReady) {
				t.Fatalf("Restart = %v, want ErrNotReady", err)
			}
			want(t, f.start(t), update.Idle, "")
			if slices.Contains(f.hosts, "example.invalid") {
				t.Fatal("followed the way to a plain http address")
			}
		})
	}
}

// The user's disk is full: that is not the fault of the download, and says
// nothing about who made it.
func TestNoRoomIsNotABadDownload(t *testing.T) {
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	if err := os.MkdirAll(f.opts.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	u := f.start(t)
	os.Chmod(f.opts.Dir, 0o500) // stands in for a disk that takes nothing more
	defer os.Chmod(f.opts.Dir, 0o700)
	err := u.Check(context.Background())
	if err == nil || errors.Is(err, update.ErrArchive) || errors.Is(err, update.ErrNetwork) {
		t.Fatalf("Check = %v, want an error about the disk", err)
	}
	if s := want(t, u, update.Idle, ""); s.Err == nil || !s.NextCheck.After(f.now()) {
		t.Fatalf("status = %+v, want the error and no hurry to try again", s)
	}
}

func upToDate(m *update.Manifest) { m.Size = 1 }

func TestChecksOnceADayAndBacksOffWhenItFails(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.0.0", nil, upToDate)
	u := f.start(t)
	u.Tick(ctx)
	u.Tick(ctx)
	if n := f.Count("/feed.json"); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
	f.advance(23 * time.Hour)
	// Starting the app over and over does not ask more often.
	u = f.start(t)
	u.Tick(ctx)
	if n := f.Count("/feed.json"); n != 1 {
		t.Fatalf("%d requests within a day, want 1", n)
	}
	f.advance(time.Hour)
	u.Tick(ctx)
	if n := f.Count("/feed.json"); n != 2 {
		t.Fatalf("%d requests after a day, want 2", n)
	}

	f.SetStatus(http.StatusInternalServerError)
	f.advance(24 * time.Hour)
	last := f.Count("/feed.json")
	var waits []int // hours from one try to the next
	for range 100 {
		u.Tick(ctx)
		if n := f.Count("/feed.json"); n != last {
			waits, last = append(waits, 0), n
		}
		if len(waits) == 0 {
			t.Fatal("no try after a day")
		}
		waits[len(waits)-1]++
		f.advance(time.Hour)
	}
	if !slices.Equal(waits[:7], []int{1, 2, 4, 8, 16, 24, 24}) {
		t.Fatalf("hours between tries after failures = %v, want 1 2 4 8 16 24 24", waits)
	}

	// The user can always ask, and a success ends the waiting.
	f.Publish(t, "1.0.0", nil, upToDate)
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if s := u.Status(); s.Err != nil || !s.NextCheck.Equal(f.now().Add(24*time.Hour)) {
		t.Fatalf("status = %+v, want the next check in a day", s)
	}
}

func TestAutomaticChecksCanBeTurnedOff(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	u := f.start(t)
	if !u.Status().Automatic {
		t.Fatal("automatic checks are off for a new user")
	}
	if err := u.SetAutomatic(false); err != nil {
		t.Fatal(err)
	}
	u = f.start(t)
	u.Tick(ctx)
	if n := f.Count("/feed.json"); n != 0 || u.Status().Automatic {
		t.Fatalf("%d requests with automatic checks off", n)
	}
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, u, update.Ready, "1.1.0")
	if u.InstallAtLaunch(ctx) {
		t.Fatal("installed at launch although the user turned automatic updates off")
	}
}

func TestSkippedVersionStaysAway(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	u := f.start(t)
	u.Tick(ctx)
	if err := u.Skip(); err != nil {
		t.Fatal(err)
	}
	want(t, u, update.Idle, "")
	f.advance(48 * time.Hour)
	u = f.start(t)
	u.Tick(ctx)
	want(t, u, update.Idle, "")

	f.Publish(t, "1.2.0", updatetest.Zip(t, small(t, "1.2.0")))
	f.advance(48 * time.Hour)
	u.Tick(ctx)
	want(t, u, update.Ready, "1.2.0")

	// Asked for by hand, a skipped version is offered again.
	if err := u.Skip(); err != nil {
		t.Fatal(err)
	}
	if err := u.Check(ctx); err != nil {
		t.Fatal(err)
	}
	want(t, u, update.Ready, "1.2.0")
}

func TestPostponedUpdateKeepsQuiet(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	u := f.start(t)
	u.Tick(ctx)
	if err := u.Postpone(f.now().Add(72 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	u = f.start(t)
	if s := want(t, u, update.Ready, "1.1.0"); !s.Postponed {
		t.Fatal("the update asks for attention although it was postponed")
	}
	if u.InstallAtLaunch(ctx) {
		t.Fatal("installed a postponed update at launch")
	}
	f.advance(73 * time.Hour)
	u.Tick(ctx)
	if u.Status().Postponed {
		t.Fatal("still postponed after the time the user gave")
	}
}

func TestTooOldASystemIsToldAndNothingDownloaded(t *testing.T) {
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")), func(m *update.Manifest) { m.MinimumOS = "16" })
	u := f.start(t)
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := want(t, u, update.Idle, ""); s.NeedsOS != "16" || f.Count("/app.zip") != 0 {
		t.Fatalf("status = %+v, downloads %d", s, f.Count("/app.zip"))
	}
}

func TestWhereUpdatesCannotWork(t *testing.T) {
	for name, c := range map[string]struct {
		want   error
		change func(*fixture)
	}{
		"a build that was never released": {update.ErrDevBuild, func(f *fixture) { f.opts.Build = update.Build{Version: "dev"} }},
		"started from the disk image":     {update.ErrPlace, func(f *fixture) { f.opts.App = "/private/var/folders/x/AppTranslocation/1/d/mywhale.app" }},
		"a folder that cannot be written": {update.ErrPlace, func(f *fixture) { os.Chmod(filepath.Dir(f.opts.App), 0o555) }},
	} {
		t.Run(name, func(t *testing.T) {
			f := installed(t)
			f.Publish(t, "1.1.0", nil, upToDate)
			parent := filepath.Dir(f.opts.App)
			t.Cleanup(func() { os.Chmod(parent, 0o755) })
			c.change(f)
			u := f.start(t)
			u.Tick(context.Background())
			if s := want(t, u, update.Off, ""); !errors.Is(s.Err, c.want) {
				t.Fatalf("err = %v, want %v", s.Err, c.want)
			}
			if err := u.Check(context.Background()); !errors.Is(err, c.want) {
				t.Fatalf("Check = %v, want %v", err, c.want)
			}
			if f.Count("/feed.json") != 0 {
				t.Fatal("asked the network although it could not install anything")
			}
		})
	}
}

func TestRestartWaitsForRunningWork(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	u := f.start(t)
	u.Tick(ctx)

	f.busy = "1 个后台任务在跑"
	if err := u.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	if s := want(t, u, update.Waiting, "1.1.0"); s.WaitingFor != f.busy {
		t.Fatalf("waiting for %q, want %q", s.WaitingFor, f.busy)
	}
	f.advance(48 * time.Hour)
	u.Tick(ctx)
	want(t, u, update.Waiting, "1.1.0")
	if f.quit != 0 {
		t.Fatal("asked the app to quit while work was running")
	}

	// The user changes their mind: finishing the work restarts nothing.
	u.CancelRestart()
	want(t, u, update.Ready, "1.1.0")
	f.busy = ""
	u.Tick(ctx)
	if f.quit != 0 {
		t.Fatal("restarted after the user took it back")
	}
}

func TestStagedVersionChangedOnDiskIsThrownAway(t *testing.T) {
	ctx := context.Background()
	f := installed(t)
	f.Publish(t, "1.1.0", updatetest.Zip(t, small(t, "1.1.0")))
	u := f.start(t)
	u.Tick(ctx)
	var plists []string
	filepath.WalkDir(f.opts.Dir, func(p string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(p, "Info.plist") {
			plists = append(plists, p)
		}
		return nil
	})
	if len(plists) != 1 {
		t.Fatalf("waiting versions = %v, want 1", plists)
	}
	b, _ := os.ReadFile(plists[0])
	if err := os.WriteFile(plists[0], append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := u.Restart(ctx); !errors.Is(err, update.ErrSigner) {
		t.Fatalf("Restart = %v, want ErrSigner", err)
	}
	if f.quit != 0 || f.held != 0 {
		t.Fatal("the app was stopped for a version that cannot be installed")
	}
	// It comes back whole with the next check, without waiting for a day.
	u.Tick(ctx)
	want(t, u, update.Ready, "1.1.0")
}
