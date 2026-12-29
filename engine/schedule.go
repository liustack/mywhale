package engine

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/routine"
)

const (
	// lookAtMost is how long the timer sleeps at most. A clock that was set, or
	// a computer that slept without telling, is noticed within it.
	lookAtMost = 5 * time.Minute
	// lookAfterError is when to try again when the records could not be read.
	lookAfterError = time.Minute
	// watchEvery is how often folders are looked at. A change counts once the
	// folder has been the same twice, so that no half written file is taken.
	watchEvery = 15 * time.Second
)

// schedule starts routines when they come up. One timer waits for the next
// time of all of them. What is due is worked out from the records whenever it
// looks, and the records hold a (routine, time) once, so looking too often
// does nothing.
type schedule struct {
	*actor
	e         *Engine
	noTimer   func()
	noWatch   func()
	watches   map[int64]*folderWatch // by routine
	watchesOn bool
	// inTheWay are the routines whose run under way had a later one skipped,
	// which is told once for each such run.
	inTheWay map[int64]bool
}

// folderWatch is what is known of the folder of one routine. The files that are
// dealt with are in the records, so that those that come while the application
// is closed are found when it opens.
type folderWatch struct {
	routine.Watch
	whale int64
	title string
	until time.Time     // when to stop waiting and tell of it, zero for never
	last  routine.Files // at the last look
	lost  bool          // it could not be read, which has been told
	runs  bool          // a run of the routine is under way
	// after says that a run ended since, so that what is new may be its own
	// doing. again says that one more run was given to that.
	after, again bool
}

func newSchedule(e *Engine) *schedule {
	return &schedule{actor: newActor(), e: e, noTimer: func() {}, noWatch: func() {}, watches: map[int64]*folderWatch{}, inTheWay: map[int64]bool{}}
}

// Woke is to be called when the computer wakes up: timers do not notice how
// long it slept.
func (e *Engine) Woke() { e.schedule.post(e.schedule.look) }

// look starts what is due, brings back what was put off until now, and waits
// for what comes next.
func (s *schedule) look() {
	ctx := s.e.ctx
	s.noTimer()
	if s.e.keeper.isBarred() {
		return // it is looked again once that is over
	}
	if err := s.takeUpDue(); err != nil {
		s.e.log(fmt.Errorf("engine: requests put off: %w", err))
		s.lookIn(lookAfterError)
		return
	}
	now := s.e.now()
	start, skipped, err := s.e.routines.Check(ctx, now)
	if err != nil {
		s.e.log(fmt.Errorf("engine: routines: %w", err))
		s.lookIn(lookAfterError)
		return
	}
	for _, r := range start {
		s.begin(r, "")
	}
	for _, r := range skipped {
		if r.Status == routine.StatusSkippedOverlap {
			if s.inTheWay[r.RoutineID] {
				continue
			}
			s.inTheWay[r.RoutineID] = true
		}
		s.tellSkipped(r)
	}
	s.watchFolders()
	next, err := s.e.routines.NextAt(ctx, s.e.now())
	if err != nil {
		s.e.log(fmt.Errorf("engine: routines: %w", err))
		s.lookIn(lookAfterError)
		return
	}
	later, err := s.e.approvals.NextLater(ctx)
	if err != nil {
		s.e.log(fmt.Errorf("engine: requests put off: %w", err))
		s.lookIn(lookAfterError)
		return
	}
	wait := lookAtMost
	if !later.IsZero() {
		wait = min(wait, max(later.Sub(s.e.now()), 0))
	}
	if !next.IsZero() {
		in := max(next.Sub(s.e.now()), 0)
		wait = min(wait, in)
		for _, before := range []time.Duration{soon, awakeBefore} { // from then on it counts for that
			if in > before {
				wait = min(wait, in-before)
			}
		}
	}
	s.lookIn(wait)
	s.e.noteBusy()
	s.e.noteAwake()
}

func (s *schedule) lookIn(d time.Duration) {
	s.noTimer = s.e.cfg.Clock.AfterFunc(d, func() { s.post(s.look) })
}

// begin hands a run that is on record to the whale. why is told to it.
func (s *schedule) begin(r routine.Run, why string) {
	def, err := s.e.routines.Get(s.e.ctx, r.RoutineID)
	if errors.Is(err, routine.ErrNotFound) {
		return // deleted at this moment, and the run with it
	}
	if err != nil {
		s.e.log(fmt.Errorf("engine: run %d: %w", r.ID, err))
		return
	}
	if w := s.watches[r.RoutineID]; w != nil {
		w.runs = true
	}
	main := s.e.of(who{whale: def.WhaleID})
	if main == nil {
		return // the whale is being deleted
	}
	if why == "" {
		why = runWhy(def, r, s.e.cfg.Location)
	}
	err = main.call(s.e.ctx, func() error {
		if def.FollowUp {
			return main.followedUp(def, r)
		}
		if def.Tells(r) {
			return main.remind(def, r)
		}
		return main.startRun(def, r, why)
	})
	if err != nil && !errors.Is(err, ErrClosed) {
		s.e.log(fmt.Errorf("engine: run %d: %w", r.ID, err))
	}
}

func runWhy(def routine.Routine, r routine.Run, loc *time.Location) string {
	text := fmt.Sprintf("Your routine #%d set it off, which was due at %s.", def.ID, r.DueAt.In(loc).Format("Mon 2006-01-02 15:04"))
	if r.Missed > 0 {
		text += fmt.Sprintf(" The computer was off or asleep for the %d times before. This one run stands for all of them.", r.Missed)
	}
	return text
}

func (s *schedule) tellSkipped(r routine.Run) {
	def, err := s.e.routines.Get(s.e.ctx, r.RoutineID)
	if err != nil {
		s.e.log(fmt.Errorf("engine: run %d: %w", r.ID, err))
		return
	}
	if main := s.e.of(who{whale: def.WhaleID}); main != nil {
		main.post(func() { main.runCard(def, r) })
	}
}

// ended hears that a run of a routine is over.
func (s *schedule) ended(routineID int64) {
	delete(s.inTheWay, routineID)
	if w := s.watches[routineID]; w != nil {
		w.runs, w.after = false, true
	}
}

// watchFolders brings the watches in line with the routines there are.
func (s *schedule) watchFolders() {
	seen := map[int64]bool{}
	all, err := s.e.whales.Whales(s.e.ctx, true)
	if err != nil {
		s.e.log(fmt.Errorf("engine: routines: %w", err))
		return
	}
	for _, w := range all {
		list, err := s.e.routines.List(s.e.ctx, w.ID, s.e.now())
		if err != nil {
			s.e.log(fmt.Errorf("engine: routines: %w", err))
			return
		}
		for _, r := range list {
			if r.Paused || r.Trigger.Watch.Path == "" {
				continue
			}
			seen[r.ID] = true
			if had := s.watches[r.ID]; had == nil || had.Watch != r.Trigger.Watch {
				runs := r.Last != nil && (r.Last.Status == routine.StatusWaiting || r.Last.Status == routine.StatusRunning)
				s.watches[r.ID] = &folderWatch{Watch: r.Trigger.Watch, runs: runs}
				s.see(r.ID, s.watches[r.ID])
			}
			w := s.watches[r.ID]
			w.whale, w.title, w.until = r.WhaleID, r.Title, r.Waits
		}
	}
	maps.DeleteFunc(s.watches, func(id int64, _ *folderWatch) bool { return !seen[id] })
	if len(s.watches) > 0 && !s.watchesOn {
		s.watchesOn = true
		s.watchLater()
	}
}

func (s *schedule) watchLater() {
	s.noWatch = s.e.cfg.Clock.AfterFunc(watchEvery, func() {
		s.post(func() {
			if s.watchesOn = len(s.watches) > 0; !s.watchesOn {
				return
			}
			if s.e.keeper.isBarred() {
				s.watchLater()
				return
			}
			for _, id := range slices.Sorted(maps.Keys(s.watches)) {
				s.see(id, s.watches[id])
			}
			s.watchLater()
		})
	})
}

// see reads a folder beside this goroutine, as one on a network may hang.
func (s *schedule) see(id int64, w *folderWatch) {
	watch, began := w.Watch, s.e.now()
	s.e.spawn(func() {
		files, err := filesIn(watch)
		s.post(func() {
			if s.watches[id] == w {
				s.saw(id, w, began, files, err)
			}
		})
	})
}

// filesIn gives a stamp for each file a watch is about.
func filesIn(w routine.Watch) (routine.Files, error) {
	entries, err := os.ReadDir(w.Path)
	if err != nil {
		return nil, err
	}
	out := routine.Files{}
	for _, f := range entries {
		if f.IsDir() || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		if w.Pattern != "" {
			if ok, err := filepath.Match(w.Pattern, f.Name()); err != nil || !ok {
				continue
			}
		}
		info, err := f.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue // gone since
		}
		if err != nil {
			return nil, err
		}
		out[f.Name()] = fmt.Sprint(info.Size(), info.ModTime().UnixNano())
	}
	return out, nil
}

// filesNow are the files a routine is to take for old from now on. They are nil
// when the folder cannot be read. Then the schedule tells so, and the first look
// that can read it takes them.
func filesNow(w routine.Watch) routine.Files {
	if w.Path == "" {
		return nil
	}
	files, err := filesIn(w)
	if err != nil {
		return nil
	}
	return files
}

// saw deals with a look at a folder that began at a time.
func (s *schedule) saw(id int64, w *folderWatch, began time.Time, files routine.Files, err error) {
	if err != nil {
		if !w.lost {
			w.lost = true
			s.tell(w, Notice{Kind: NoticeWatchLost, Title: w.title, Detail: w.Path})
		}
		return
	}
	w.lost = false
	settled := maps.Equal(files, w.last)
	w.last = files
	known, err := s.e.routines.Seen(s.e.ctx, id, w.Watch)
	switch {
	case err != nil:
		s.unseen(id, err)
		return
	case known == nil: // the folder could not be read when the watch was set
		s.unseen(id, s.e.routines.See(s.e.ctx, id, w.Watch, files))
		return
	case w.runs || !settled:
		return
	}
	var changed []string
	for name, stamp := range files {
		if known[name] != stamp {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	switch {
	// What was there in time was there at a look that began after it, so a file
	// that came at the last moment is not told as missing.
	case len(changed) == 0 && !w.until.IsZero() && !began.Before(w.until):
		s.nothingCame(id, w)
		return
	case maps.Equal(files, known) && !w.after && !w.again:
		return
	}
	// The run before was for what came during the one before that, and
	// something came again. Most likely the routine feeds itself.
	loop := w.after && w.again && len(changed) > 0
	if len(changed) == 0 || loop {
		if err := s.e.routines.See(s.e.ctx, id, w.Watch, files); err != nil {
			s.unseen(id, err)
			return
		}
		w.after, w.again = false, false
		if loop {
			s.tell(w, Notice{Kind: NoticeWatchLoop, Title: w.title})
		}
		return
	}
	r, err := s.e.routines.RecordEvent(s.e.ctx, id, w.Watch, files, s.e.now())
	if err != nil {
		s.unseen(id, err)
		return
	}
	w.after, w.again = false, w.after
	if r.Status != routine.StatusWaiting {
		return
	}
	names := changed[:min(len(changed), 20)]
	why := fmt.Sprintf("Your routine #%d set it off, as files in %s are new or changed: %s.", id, w.Path, strings.Join(names, ", "))
	if more := len(changed) - len(names); more > 0 {
		why += fmt.Sprintf(" And %d more.", more)
	}
	s.begin(r, why)
}

// nothingCame ends a watch that has waited long enough.
func (s *schedule) nothingCame(id int64, w *folderWatch) {
	r, ok, err := s.e.routines.NothingCame(s.e.ctx, id, w.Watch, w.until)
	if err != nil {
		s.e.log(fmt.Errorf("engine: routine %d: %w", id, err)) // the next look tries again
		return
	}
	w.until = time.Time{}
	if ok {
		s.begin(r, "")
	}
}

// unseen notes why the files of a look could not be dealt with. They are still
// new to the next look. A routine that was changed or paused at this moment is
// none of that: its watch goes with the look that follows.
func (s *schedule) unseen(id int64, err error) {
	if err != nil && !errors.Is(err, routine.ErrOtherWatch) && !errors.Is(err, routine.ErrPaused) {
		s.e.log(fmt.Errorf("engine: routine %d: %w", id, err))
	}
}

func (s *schedule) tell(w *folderWatch, n Notice) {
	if main := s.e.of(who{whale: w.whale}); main != nil {
		main.post(func() { main.notice(n, "") })
	}
}

// shut ends the schedule and waits for it.
func (s *schedule) shut() {
	s.post(func() { s.noTimer(); s.noWatch() })
	s.close()
	<-s.done
}
