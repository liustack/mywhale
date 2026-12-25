package update

import (
	"os"
)

// Undone is an update that was taken back.
type Undone struct {
	Version string
	Reason  string
}

// Launch is what the updater has to say about this start of the app.
type Launch struct {
	// Exit is true when the helper is about to replace the app and open it.
	// The caller ends the process at once.
	Exit bool
	// Updated is the version this one replaced, at the first start after an
	// update.
	Updated string
	// Undone is set at one start after an update was taken back, to be shown
	// to the user.
	Undone *Undone
	// Problem is set when an update went wrong and could not be taken back
	// either. This version is in place and starts as usual.
	Problem string

	c     Config
	first bool // the new version is on trial
}

// Begin is called when the app starts, after it has made sure that no other
// instance runs and before it opens its data.
//
// At the first start after an update the new version is on trial until
// Confirm. If it ends before, it is replaced by the old one, with the backup
// given to KeepBackup put back. So nothing the user does may be accepted
// before Confirm.
func (c Config) Begin() (*Launch, error) {
	c = c.withDefaults()
	l := &Launch{c: c}
	s, err := c.load()
	if err != nil {
		return nil, err
	}
	if s.Swap == nil {
		if s.Undone != nil && !s.Undone.Told {
			_, err = c.change(func(s *state) {
				if s.Undone != nil && !s.Undone.Told {
					s.Undone.Told = true
					l.Undone = &Undone{s.Undone.Version, s.Undone.Reason}
				}
			})
		}
		return l, err
	}
	helper, err := c.helperRuns()
	if err != nil {
		return nil, err
	}

	switch c.Build.Version {
	case s.Swap.From:
		if helper {
			l.Exit = true // the user was faster than the helper
			return l, nil
		}
		if s.Swap.Step == stepQuitting {
			// The helper went away before the swap. The new version still waits.
			_, err = c.change(func(s *state) { s.Swap = nil })
			return l, err
		}
		// It went away after putting this version back.
		if _, err := c.finishUndo(); err != nil {
			return nil, err
		}
		return c.Begin()

	case s.Swap.To:
		switch s.Swap.Step {
		case stepStuck:
			l.Problem = s.Swap.Reason
			_, err = c.change(func(s *state) { s.Swap, s.Staged = nil, nil })
			return l, err
		case stepStarted, stepFailed:
			// This version ran before and never got to Confirm.
			l.Exit = true
			if helper {
				return l, nil
			}
			// No other instance runs, so the number of its process means
			// nothing any more. After a restart of the computer another
			// program may have it.
			if _, err := c.change(func(s *state) { s.Swap.Step, s.Swap.PID = stepFailed, 0 }); err != nil {
				return nil, err
			}
			_, err = c.startHelper()
			return l, err
		}
		l.first, l.Updated = true, s.Swap.From
		_, err = c.change(func(s *state) {
			// Since the state was read, another process may have begun the
			// trial, or the helper given up waiting for one.
			if s.Swap == nil || s.Swap.To != c.Build.Version || s.Swap.Step != stepQuitting && s.Swap.Step != stepSwapped {
				l.Exit = true
				return
			}
			s.Swap.Step, s.Swap.PID = stepStarted, os.Getpid()
		})
		return l, err
	}

	// Someone put a third version here by hand. The swap is history.
	_, err = c.change(func(s *state) { s.Swap, s.Staged = nil, nil })
	return l, err
}

// KeepBackup names the backup to put back if this version is replaced by the
// old one. It is called as soon as the backup exists.
func (l *Launch) KeepBackup(path string) error {
	if !l.first {
		return nil
	}
	_, err := l.c.change(func(s *state) { s.Swap.Backup = path })
	return err
}

// Confirm ends the trial: the app is up. The old version is deleted. It is
// also called when the user quits the app before that, which is no failure.
func (l *Launch) Confirm() error {
	if !l.first {
		return nil
	}
	if _, err := l.c.change(func(s *state) {
		s.Swap, s.Staged, s.Undone = nil, nil, nil
		s.Skipped, s.PostponedUntil = "", state{}.PostponedUntil
	}); err != nil {
		return err
	}
	l.first = false
	return os.RemoveAll(l.c.stagedDir())
}

// Fail says that this version cannot work, such as when its migration
// failed. The caller then ends the process, and the old version comes back.
// Outside a trial it does nothing.
func (l *Launch) Fail(reason error) error {
	if !l.first {
		return nil
	}
	if _, err := l.c.change(func(s *state) { s.Swap.Step, s.Swap.Reason = stepFailed, reason.Error() }); err != nil {
		return err
	}
	helper, err := l.c.helperRuns()
	if err == nil && !helper {
		_, err = l.c.startHelper()
	}
	return err
}
