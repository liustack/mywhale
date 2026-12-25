package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// RunHelper is the first thing the program calls, before it touches the
// screen. When the program was started as the updater's helper it does that
// work and returns true, and the caller ends the process. args are the
// arguments without the program's name.
//
// restore puts back the data that KeepBackup named. It is called while no
// version of the app runs.
func (c Config) RunHelper(args []string, restore func(ctx context.Context, backup string) error) (ran bool, err error) {
	if len(args) != 1 || args[0] != helperFlag {
		return false, nil
	}
	c = c.withDefaults()
	lock, ok, err := c.lockHelper()
	if err != nil {
		return true, err
	}
	if !ok {
		return true, errors.New("update: another helper is at work")
	}
	defer lock.Close()
	if err := errors.Join(lock.Truncate(0), writeLine(lock, os.Getpid())); err != nil {
		return true, fmt.Errorf("update: %w", err)
	}
	if _, err := io.WriteString(os.Stdout, helperReady); err != nil {
		return true, fmt.Errorf("update: %w", err)
	}
	h := helper{c, restore}
	return true, h.run(context.Background())
}

func writeLine(f *os.File, n int) error {
	_, err := fmt.Fprintln(f, n)
	return err
}

type helper struct {
	Config
	restore func(ctx context.Context, backup string) error
}

func (h helper) run(ctx context.Context) error {
	if err := waitEnd(os.Stdin, h.QuitTimeout); err != nil {
		// The app is still there. Nothing happened yet, or the rest is done
		// when it starts the next time.
		_, stateErr := h.change(func(s *state) {
			if s.Swap != nil && s.Swap.Step == stepQuitting {
				s.Swap = nil
			}
		})
		return errors.Join(err, stateErr)
	}
	s, err := h.load()
	if err != nil {
		return err
	}
	if s.Swap == nil {
		return errors.New("update: there is nothing to do")
	}
	if s.Swap.Step != stepQuitting {
		return h.undo(ctx)
	}

	if err := h.install(ctx, s); err != nil {
		// Nothing was replaced. The app goes on as it was. The version that
		// waited is dropped, or the app would quit for it at every launch.
		_, stateErr := h.change(func(s *state) {
			s.Swap, s.Staged, s.InstallError = nil, nil, err.Error()
		})
		return errors.Join(err, stateErr, os.RemoveAll(h.stagedDir()), h.Open(h.App))
	}
	return h.watch(ctx)
}

// install checks the waiting version once more and puts it in place.
func (h helper) install(ctx context.Context, s state) error {
	if s.Staged == nil || s.Staged.Version != s.Swap.To {
		return errors.New("update: the version to install is gone")
	}
	m, err := OpenManifest(s.Staged.Feed, h.Build.Keys)
	if err != nil {
		return err
	}
	next := h.stagedApp(m.Version)
	if err := h.check(ctx, next, m); err != nil {
		return err
	}
	if err := exchange(h.App, next); err != nil {
		return fmt.Errorf("update: replace the app: %w", err)
	}
	_, err = h.change(func(s *state) { s.Swap.Step = stepSwapped })
	if err != nil {
		// Without a record nobody would watch over the new version.
		return errors.Join(err, exchange(h.App, next))
	}
	// Finder and the Dock look at the date to notice a new icon and name.
	// It is no reason to give up a swap that went well.
	now := time.Now()
	_ = os.Chtimes(h.App, now, now)
	return nil
}

// watch opens the new version and stays until it is confirmed, or puts the
// old one back.
func (h helper) watch(ctx context.Context) error {
	if err := h.Open(h.App); err != nil {
		return h.undoFor(ctx, "it could not be opened: "+err.Error())
	}
	opened := time.Now()
	deadline := opened.Add(h.StartTimeout)
	again := opened.Add(h.StartTimeout / 4)
	for ; ; time.Sleep(100 * time.Millisecond) {
		s, err := h.load()
		if err != nil {
			return err
		}
		if s.Swap == nil {
			return nil // confirmed
		}
		if s.Swap.Step == stepStarted || s.Swap.Step == stepFailed {
			if running(s.Swap.PID) {
				continue
			}
			// It may have confirmed between the two looks.
			if s, err = h.load(); err != nil || s.Swap == nil {
				return err
			}
			return h.undo(ctx)
		}
		if now := time.Now(); now.After(deadline) {
			return h.undoFor(ctx, "it did not start")
		} else if now.After(again) {
			// macOS may have taken the old process for a running app, and
			// then opening does nothing. For an app that runs it does
			// nothing either.
			again = deadline
			if err := h.Open(h.App); err != nil {
				return h.undoFor(ctx, "it could not be opened: "+err.Error())
			}
		}
	}
}

func (h helper) undoFor(ctx context.Context, reason string) error {
	started := false
	if _, err := h.change(func(s *state) {
		if s.Swap == nil || s.Swap.Step != stepSwapped {
			started = true // it got there in the last moment
			return
		}
		s.Swap.Step, s.Swap.Reason = stepFailed, reason
	}); err != nil {
		return err
	}
	if started {
		return h.watch(ctx)
	}
	return h.undo(ctx)
}

// undo puts the data and the old version back. The new version does not run.
func (h helper) undo(ctx context.Context) error {
	s, err := h.load()
	if err != nil {
		return err
	}
	if running(s.Swap.PID) {
		return fmt.Errorf("update: version %s still runs, it cannot be replaced", s.Swap.To)
	}
	if err := h.putBack(ctx, s.Swap); err != nil {
		// The new version stays, and says so when it starts. It is not on
		// trial any more: trying again would end the same way.
		reason := fmt.Sprintf("version %s did not work and could not be taken back: %v", s.Swap.To, err)
		_, stateErr := h.change(func(s *state) { s.Swap.Step, s.Swap.Reason = stepStuck, reason })
		return errors.Join(err, stateErr, h.Open(h.App))
	}
	if _, err := h.finishUndo(); err != nil {
		return err
	}
	return h.Open(h.App)
}

func (h helper) putBack(ctx context.Context, w *swap) error {
	old := h.stagedApp(w.To)
	info, err := readBundle(ctx, old)
	if err != nil {
		return err
	}
	if info.Version != w.From {
		return fmt.Errorf("update: the old version is not where it was kept, %s is there", info.Version)
	}
	if err := h.SameSigner(ctx, h.App, old); err != nil {
		return err
	}
	// The data first. If that fails or the power goes, the new version meets
	// data it can read. The other way round the old one would not.
	if w.Backup != "" {
		if err := h.restore(ctx, w.Backup); err != nil {
			return err
		}
		if _, err := h.change(func(s *state) { s.Swap.Backup = "" }); err != nil {
			return err
		}
	}
	return exchange(h.App, old)
}

// finishUndo writes down that the old version is back.
func (c Config) finishUndo() (state, error) {
	s, err := c.change(func(s *state) {
		reason := s.Swap.Reason
		if reason == "" {
			reason = "it ended before it was up"
		}
		s.Undone = &undone{Version: s.Swap.To, Reason: reason}
		s.Swap, s.Staged = nil, nil
	})
	if err != nil {
		return s, err
	}
	return s, os.RemoveAll(c.stagedDir())
}
