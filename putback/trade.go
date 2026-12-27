package putback

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"golang.org/x/sys/unix"
)

// Rounds tells of the rounds of a thread that changed something or could not be
// kept, the latest first.
func (s *Store) Rounds(ctx context.Context, taskID int64) ([]Round, error) {
	all, err := s.sittings(ctx, `WHERE task_id = ?`, taskID)
	if err != nil {
		return nil, err
	}
	var out []Round
	for _, t := range all {
		if len(out) == 0 || out[len(out)-1].Number != t.round {
			out = append(out, Round{Number: t.round, Root: t.root})
		}
		r := &out[len(out)-1]
		if r.Ended = t.ended; t.state == stateOpen || t.state == stateSorting {
			r.Ended = time.Time{}
		}
		r.Commits = r.Commits || t.commits
		r.Why = cmp.Or(r.Why, t.why)
		r.Files, r.Back, r.Bytes = t.files, t.back, t.bytes
		switch t.state {
		case stateOpen, stateSorting:
			r.Open = true
		case stateExpired:
			r.Expired = true
		}
	}
	slices.Reverse(out)
	return out, nil
}

// kept gives the sittings of a round that can be worked on, the latest first, with
// a trade that was cut off brought to an end on record. The lock is held.
func (s *Store) kept(ctx context.Context, taskID int64, round int) ([]sitting, error) {
	all, err := s.sittings(ctx, `WHERE task_id = ? AND round = ?`, taskID, round)
	if err != nil {
		return nil, err
	}
	var out []sitting
	for _, t := range slices.Backward(all) {
		switch t.state {
		case stateOpen, stateSorting:
			if _, err := os.Stat(t.root); errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("%w: %s", ErrFolderGone, t.root)
			}
			return nil, ErrOpen
		case stateKept:
			if info, err := os.Stat(t.root); errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
				return nil, fmt.Errorf("%w: %s", ErrFolderGone, t.root)
			}
			if t.trading {
				if err := s.recover(ctx, t); err != nil {
					return nil, err
				}
			}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, ErrNothing
	}
	return out, nil
}

// recover finds out what came of a trade that was cut off, by where the originals
// are.
func (s *Store) recover(ctx context.Context, t sitting) error {
	all, err := s.changes(ctx, t.id)
	if err != nil {
		return err
	}
	for i, c := range all {
		if c.why != "" {
			continue
		}
		e, err := look(s.place(t.id, c.place))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("putback: %w", err)
		}
		if c.kind == Made {
			all[i].back = err == nil
		} else {
			all[i].back = err != nil || e.Ino != c.ino
		}
	}
	return s.traded(ctx, t.id, all)
}

// trading notes that files are about to change places.
func (s *Store) trading(ctx context.Context, id int64) error {
	if _, err := s.d.ExecContext(ctx, `UPDATE putback_sitting SET trading = 1 WHERE id = ?`, id); err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	return nil
}

// traded records which originals are back.
func (s *Store) traded(ctx context.Context, id int64, all []change) error {
	tx, err := s.d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	defer tx.Rollback()
	set, err := tx.PrepareContext(ctx, `UPDATE putback_change SET back = ?, original = ? WHERE sitting_id = ? AND place = ?`)
	if err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	defer set.Close()
	for _, c := range all {
		if _, err := set.ExecContext(ctx, c.back, c.original, id, c.place); err != nil {
			return fmt.Errorf("putback: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE putback_sitting SET trading = 0 WHERE id = ?`, id); err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("putback: %w", err)
	}
	return nil
}

// within says whether a path is a folder or lies in it.
func within(path, folder string) bool {
	return path == folder || len(path) > len(folder) && path[:len(folder)] == folder && path[len(folder)] == '/'
}

// Plan lists what putting a round back would do now, by path. What the user put
// back or threw away by hand is not in it any more.
func (s *Store) Plan(ctx context.Context, taskID int64, round int) ([]Change, error) {
	unlock, err := s.lock(ctx, taskID)
	if err != nil {
		return nil, err
	}
	defer unlock()
	sittings, err := s.kept(ctx, taskID, round)
	if err != nil {
		return nil, err
	}
	var out merged
	later := map[string]change{} // of the sittings gone through
	for _, t := range sittings {
		all, err := s.changes(ctx, t.id)
		if err != nil {
			return nil, err
		}
		made := madeIn(all)
		var here []Change
		for _, c := range all {
			if c.back {
				continue
			}
			n := c.view()
			if c.why == "" {
				l, same := later[c.path]
				_, inside := holder(later, c.path)
				if !same && !inside && c.folder {
					for path := range later {
						inside = inside || within(path, c.path)
					}
				}
				if same || inside {
					// A later sitting went on with it, and is put back first.
					n.Since = same && l.original != c.result
				} else {
					state, err := s.state(ctx, t, c, made[c.path])
					if err != nil {
						return nil, err
					}
					if state == asWas {
						continue
					}
					n.Since = state != asLeft
				}
			}
			here = append(here, n)
		}
		out.add(here)
		for _, c := range all {
			if !c.back && c.why == "" { // else its original is on the disk, to be looked at
				later[c.path] = c
			}
		}
	}
	return out.all(), nil
}

// madeIn gives the paths of what a sitting made and is still there.
func madeIn(all []change) map[string]bool {
	out := map[string]bool{}
	for _, c := range all {
		if c.kind == Made && !c.back {
			out[c.path] = true
		}
	}
	return out
}

// merged is a list of changes in which those of several sittings are one: what is
// of the same file, or in the same folder, is one thing to the user.
type merged struct {
	list map[string]Change
	also []Change // files where a folder was or the other way round, and what was not kept
}

// add puts changes of an earlier sitting to those of later ones.
func (m *merged) add(earlier []Change) {
	had := m.list
	m.list = maps.Clone(had)
	if m.list == nil {
		m.list = map[string]Change{}
	}
	for _, n := range earlier {
		if n.Why != "" {
			m.also = append(m.also, n)
			continue
		}
		o, same := had[n.Path]
		switch up, inside := holder(had, n.Path); {
		case same && o.Folder != n.Folder:
			m.also = append(m.also, n)
			continue
		case same && n.Kind == Made && o.Kind == Gone:
			delete(m.list, n.Path) // it came and went
			continue
		case same:
			n.Since = n.Since || o.Since
			if n.Kind == Gone && o.Kind == Made {
				n.Kind = Changed
			} else if n.Kind == Changed {
				n.Kind = o.Kind
			}
		case inside:
			o := m.list[up]
			o.Since = o.Since || n.Since
			m.list[up] = o
			continue
		case n.Folder:
			for path, o := range had {
				if within(path, n.Path) {
					n.Since = n.Since || o.Since
					delete(m.list, path)
				}
			}
		}
		if _, twice := m.list[n.Path]; twice && !same {
			m.also = append(m.also, n)
			continue
		}
		m.list[n.Path] = n
	}
}

func (m *merged) all() []Change {
	return slices.SortedFunc(slices.Values(slices.Concat(slices.Collect(maps.Values(m.list)), m.also)), func(a, b Change) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Kind, b.Kind))
	})
}

// holder finds the folder in a list that a path lies in.
func holder[T any](list map[string]T, path string) (folder string, ok bool) {
	for path = filepath.Dir(path); path != "."; path = filepath.Dir(path) {
		if _, ok := list[path]; ok {
			return path, true
		}
	}
	return "", false
}

// tally counts a round again after its files moved. The lock is held.
func (s *Store) tally(ctx context.Context, taskID int64, round int) error {
	all, err := s.sittings(ctx, `WHERE task_id = ? AND round = ? AND state = ?`, taskID, round, stateKept)
	if err != nil || len(all) == 0 {
		return err
	}
	var whole, rest merged
	for _, t := range slices.Backward(all) {
		changes, err := s.changes(ctx, t.id)
		if err != nil {
			return err
		}
		var a, b []Change
		for _, c := range changes {
			a = append(a, c.view())
			if !c.back {
				b = append(b, c.view())
			}
		}
		whole.add(a)
		rest.add(b)
	}
	files, left, bytes := 0, 0, int64(0)
	for _, c := range whole.all() {
		files += c.Files
		if c.Why == "" {
			bytes += c.Bytes
		}
	}
	for _, c := range rest.all() {
		left += c.Files
	}
	if _, err := s.d.ExecContext(ctx, `UPDATE putback_sitting SET files = ?, back = ?, bytes = ? WHERE id = ?`, files, max(files-left, 0), bytes, all[len(all)-1].id); err != nil {
		return fmt.Errorf("putback: count: %w", err)
	}
	return nil
}

func (c change) view() Change {
	return Change{Path: c.path, Kind: c.kind, Folder: c.folder, Files: c.files, Bytes: c.bytes, Why: c.why}
}

// The state of the place a change is about.
type state int

const (
	asLeft state = iota // as the round left it
	asWas               // as before the round, by the hand of somebody else
	since               // anything else
)

// state tells what is at the path of a change now, before it is put back. instead
// says that the round made something in the place of what it took away: that goes
// before this comes back.
func (s *Store) state(ctx context.Context, t sitting, c change, instead bool) (state, error) {
	path := filepath.Join(t.root, c.path)
	if real, err := filepath.EvalSymlinks(filepath.Dir(path)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return since, fmt.Errorf("putback: %w", err)
	} else if err != nil || real != filepath.Dir(path) {
		if c.kind == Made && err != nil {
			return asWas, nil
		}
		return since, nil // its folder went, or is a link to elsewhere now
	}
	is, err := at(ctx, path)
	gone := errors.Is(err, fs.ErrNotExist)
	if err != nil && !gone {
		return since, fmt.Errorf("putback: %w", err)
	}
	switch c.kind {
	case Gone:
		if gone || instead || !named(path) {
			if c.since {
				return since, nil
			}
			return asLeft, nil
		}
	case Made:
		if gone || !named(path) {
			return asWas, nil
		}
	}
	if !c.since && !gone && is.stamp == c.result {
		return asLeft, nil
	}
	if c.kind != Made && !gone && !is.dir() && !c.folder {
		old, err := look(s.place(t.id, c.place))
		if err != nil {
			return since, fmt.Errorf("putback: %w", err)
		}
		if same, err := alike(ctx, s.place(t.id, c.place), old, path, is.entry); err != nil {
			return since, fmt.Errorf("putback: %w", err)
		} else if same {
			return asWas, nil
		}
	}
	return since, nil
}

// PutBack puts files of a round back as they were before it. these are paths of
// Plan, and over those among them that may be put back although they changed since.
// Every path that is not put back is in Done.Left, with why.
func (s *Store) PutBack(ctx context.Context, taskID int64, round int, these, over []string) (Done, error) {
	picked, agreed := set(these), set(over)
	return s.each(ctx, taskID, round, false, func(ctx context.Context, t sitting, c *change, instead bool) (skip bool, left *Left) {
		if c.back || !picked.covers(c.path) {
			return true, nil
		}
		if c.why != "" {
			return false, &Left{Why: c.why}
		}
		now, err := s.state(ctx, t, *c, instead)
		switch {
		case err != nil:
			return false, failed(err)
		case now == asWas:
			return true, nil
		case now == since && !agreed.covers(c.path):
			return false, &Left{Why: WhySince}
		}
		return false, s.forth(ctx, t, c, now == since)
	})
}

// paths are files, and folders with all that is in them.
type paths map[string]bool

func set(list []string) paths {
	out := paths{}
	for _, p := range list {
		out[p] = true
	}
	return out
}

func (p paths) covers(path string) bool {
	_, inside := holder(p, path)
	return p[path] || inside
}

// Undo takes the last PutBack of a round back, as far as nothing changed since.
func (s *Store) Undo(ctx context.Context, taskID int64, round int) (Done, error) {
	return s.each(ctx, taskID, round, true, func(ctx context.Context, t sitting, c *change, _ bool) (skip bool, left *Left) {
		if !c.back {
			return true, nil
		}
		return false, s.again(ctx, t, c)
	})
}

// each has do trade the files of a round, and keeps what came of it on record. do
// is told of one after the other: first what the round made goes, then the files it
// changed, then what it took away comes back. undo turns that round.
func (s *Store) each(ctx context.Context, taskID int64, round int, undo bool, do func(context.Context, sitting, *change, bool) (bool, *Left)) (Done, error) {
	var out Done
	unlock, err := s.lock(ctx, taskID)
	if err != nil {
		return out, err
	}
	defer unlock()
	sittings, err := s.kept(ctx, taskID, round)
	if err != nil {
		return out, err
	}
	if undo {
		slices.Reverse(sittings)
	}
	order := []Kind{Made, Changed, Gone}
	if undo {
		slices.Reverse(order)
	}
	for _, t := range sittings {
		all, err := s.changes(ctx, t.id)
		if err != nil {
			return out, err
		}
		if err := s.trading(ctx, t.id); err != nil {
			return out, err
		}
		for _, kind := range order {
			made := madeIn(all)
			for i := range all {
				c := &all[i]
				if c.kind != kind || ctx.Err() != nil {
					continue
				}
				skip, left := do(ctx, t, c, made[c.path])
				if left != nil {
					left.Path, left.Files = c.path, c.files
					out.Left = append(out.Left, *left)
				} else if !skip {
					out.Files += c.files
				}
			}
		}
		if err := s.traded(context.WithoutCancel(ctx), t.id, all); err != nil {
			return out, err
		}
		if err := ctx.Err(); err != nil {
			break // what was done until then is on record
		}
	}
	return out, errors.Join(ctx.Err(), s.tally(context.WithoutCancel(ctx), taskID, round))
}

func failed(err error) *Left {
	if errors.Is(err, fs.ErrExist) {
		return &Left{Why: WhyTaken}
	}
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &Left{Why: WhyError, Detail: err.Error()}
}

// forth puts the original of a change where it was. What stood there is looked at
// once it is out of the way, where nobody can write to it any more: if that is not
// what was agreed to go, it is put right back.
func (s *Store) forth(ctx context.Context, t sitting, c *change, over bool) *Left {
	path, place := filepath.Join(t.root, c.path), s.place(t.id, c.place)
	if over && c.kind != Made {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return failed(err)
		}
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(path)); err != nil || real != filepath.Dir(path) {
		return &Left{Why: WhyTaken} // that would write somewhere else
	}
	if c.kind == Made {
		if err := unix.RenamexNp(path, place, unix.RENAME_EXCL); err != nil {
			return failed(err)
		}
		if is, err := at(ctx, place); !over && (err != nil || is.stamp != c.result) {
			if back := unix.RenamexNp(place, path, unix.RENAME_EXCL); back != nil {
				c.back = true // it is kept, and not where the user has it
				return failed(back)
			}
			if err != nil {
				return failed(err)
			}
			return &Left{Why: WhySince}
		}
		c.back = true
		return nil
	}
	old, err := at(ctx, place)
	if err != nil {
		return failed(err)
	}
	if !named(path) {
		if c.kind == Changed && !over {
			return &Left{Why: WhySince}
		}
		if err := unix.RenamexNp(place, path, unix.RENAME_EXCL); err != nil {
			return failed(err)
		}
		c.back, c.original = true, old.stamp
		return nil
	}
	if c.kind == Gone && !over {
		return &Left{Why: WhyTaken}
	}
	if err := unix.RenamexNp(place, path, unix.RENAME_SWAP); err != nil {
		return failed(err)
	}
	c.back, c.original = true, old.stamp
	if is, err := look(place); !over && (err != nil || is.stamp() != c.result) {
		if back := unix.RenamexNp(place, path, unix.RENAME_SWAP); back != nil {
			return failed(back)
		}
		c.back = false
		return &Left{Why: WhySince}
	}
	return nil
}

// again is forth the other way round: the original goes back to be kept, and what
// it took the place of returns.
func (s *Store) again(ctx context.Context, t sitting, c *change) *Left {
	path, place := filepath.Join(t.root, c.path), s.place(t.id, c.place)
	if real, err := filepath.EvalSymlinks(filepath.Dir(path)); err != nil || real != filepath.Dir(path) {
		return &Left{Why: WhySince}
	}
	if c.kind == Made {
		if named(path) {
			return &Left{Why: WhyTaken}
		}
		if err := unix.RenamexNp(place, path, unix.RENAME_EXCL); err != nil {
			return failed(err)
		}
		c.back = false
		return nil
	}
	is, err := at(ctx, path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && is.stamp != c.original {
		return &Left{Why: WhySince}
	}
	if err != nil {
		return failed(err)
	}
	flag := uint32(unix.RENAME_SWAP)
	if _, err := look(place); errors.Is(err, fs.ErrNotExist) {
		flag = unix.RENAME_EXCL // nothing stood in its place
	}
	if err := unix.RenamexNp(path, place, flag); err != nil {
		return failed(err)
	}
	c.back = false
	if got, err := at(ctx, place); err != nil || got.stamp != c.original {
		if back := unix.RenamexNp(place, path, flag); back != nil {
			return failed(back)
		}
		c.back = true
		return &Left{Why: WhySince}
	}
	return nil
}
