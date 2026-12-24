package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// state is what survives a restart. The app and the helper both write it,
// one at a time.
type state struct {
	ManualOnly     bool      `json:"manual_only,omitempty"`
	LastCheck      time.Time `json:"last_check,omitzero"`
	NextCheck      time.Time `json:"next_check,omitzero"`
	Failures       int       `json:"failures,omitempty"` // in a row
	Skipped        string    `json:"skipped,omitempty"`
	PostponedUntil time.Time `json:"postponed_until,omitzero"`
	Staged         *staged   `json:"staged,omitempty"`
	Swap           *swap     `json:"swap,omitempty"`
	Undone         *undone   `json:"undone,omitempty"`
	InstallError   string    `json:"install_error,omitempty"` // why the helper did not replace the app
}

// staged is a version that is downloaded and checked. The bundle is at
// Config.stagedApp.
type staged struct {
	Version string `json:"version"`
	Feed    []byte `json:"feed"` // as published, so that it can be checked again
}

// swap is a replacement under way. It is there from the moment the app
// decides to quit until the new version is up or the old one is back.
type swap struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Step   swapStep `json:"step"`
	PID    int      `json:"pid,omitempty"`    // the new version, once it runs
	Backup string   `json:"backup,omitempty"` // to restore if it is undone
	Reason string   `json:"reason,omitempty"` // why it is being undone
}

type swapStep string

const (
	stepQuitting swapStep = "quitting" // the old version is about to quit, it is still in place
	stepSwapped  swapStep = "swapped"  // the new version is in place and has not started
	stepStarted  swapStep = "started"  // it runs, and is not confirmed
	stepFailed   swapStep = "failed"   // it does not work and is to be taken back
	stepStuck    swapStep = "stuck"    // it could not be taken back
)

type undone struct {
	Version string `json:"version"`
	Reason  string `json:"reason"`
	Told    bool   `json:"told"`
}

func (c Config) statePath() string { return filepath.Join(c.Dir, "state.json") }

func (c Config) load() (state, error) {
	var s state
	b, err := os.ReadFile(c.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("update: %w", err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("update: %s is damaged: %w", c.statePath(), err)
	}
	return s, nil
}

// change reads the state, lets fn change it and writes it, with no other
// process in between.
func (c Config) change(fn func(*state)) (state, error) {
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return state{}, fmt.Errorf("update: %w", err)
	}
	lock, err := os.OpenFile(filepath.Join(c.Dir, "state.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return state{}, fmt.Errorf("update: %w", err)
	}
	defer lock.Close()
	if err := flock(lock, unix.LOCK_EX); err != nil {
		return state{}, fmt.Errorf("update: lock the state: %w", err)
	}
	s, err := c.load()
	if err != nil {
		return state{}, err
	}
	fn(&s)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return state{}, err
	}
	tmp := c.statePath() + ".new"
	if err := writeSynced(tmp, b); err != nil {
		return state{}, fmt.Errorf("update: %w", err)
	}
	if err := os.Rename(tmp, c.statePath()); err != nil {
		return state{}, fmt.Errorf("update: %w", err)
	}
	return s, nil
}

func writeSynced(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	return errors.Join(err, f.Sync(), f.Close())
}

// flock waits through signals, which the Go runtime sends to itself.
func flock(f *os.File, how int) error {
	for {
		if err := unix.Flock(int(f.Fd()), how); !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

func syncDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}
