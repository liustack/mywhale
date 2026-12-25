package engine

import (
	"time"

	"github.com/liustack/mywhale/task"
)

// awakeBefore is how long before a routine the computer is kept from sleeping.
const awakeBefore = time.Hour

// Awake keeps the computer from sleeping by itself while it is held. Closing
// the lid still works. Whether being on battery makes a difference is up to
// it. The engine holds it once at a time and always lets go in the end.
type Awake interface {
	Hold(reason string) (release func())
}

type awakeState struct {
	mu      lock
	release func() // nil while it is not held
	shut    bool
}

// noteAwake holds the computer awake while a long task is at work, though not
// while it waits for the user, and in the hour before a routine.
func (e *Engine) noteAwake() {
	if e.cfg.Awake == nil {
		return
	}
	e.awake.mu.Lock()
	defer e.awake.mu.Unlock()
	want := false
	if !e.awake.shut {
		e.workStates.Range(func(_, v any) bool {
			want = v.(workState).phase == task.Running
			return !want
		})
		if !want {
			near, err := e.routines.UpcomingWithin(e.ctx, e.now(), awakeBefore)
			if err != nil && e.ctx.Err() == nil {
				e.log(err)
			}
			want = near
		}
	}
	switch {
	case want && e.awake.release == nil:
		e.awake.release = e.cfg.Awake.Hold("mywhale: a whale is at work or a routine is nearly due")
	case !want && e.awake.release != nil:
		e.awake.release()
		e.awake.release = nil
	}
}

// letSleep lets go for good.
func (e *Engine) letSleep() {
	e.awake.mu.Lock()
	e.awake.shut = true
	e.awake.mu.Unlock()
	e.noteAwake()
}
