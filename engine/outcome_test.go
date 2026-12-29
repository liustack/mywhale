package engine_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine/enginetest"
)

// newsFails makes every write of news for whales fail, as a crash right after
// the write before it would leave it out.
func newsFails(w *enginetest.World) (mend func()) {
	w.T.Helper()
	w.Must(execErr(w, `CREATE TRIGGER no_news BEFORE INSERT ON engine_news BEGIN SELECT RAISE(ABORT, 'the disk is gone'); END`))
	return func() { w.Must(execErr(w, `DROP TRIGGER no_news`)) }
}

func execErr(w *enginetest.World, stmt string) error {
	_, err := w.DB.Exec(stmt)
	return err
}

// toldIfOver fails when the record says a task ended a round and the whale has
// nothing waiting to be told of it.
func toldIfOver(t *testing.T, w *enginetest.World, taskID int64) {
	t.Helper()
	w.Settle()
	var phase string
	var news int
	w.Must(w.DB.QueryRow(`SELECT phase FROM task WHERE id = ?`, taskID).Scan(&phase))
	w.Must(w.DB.QueryRow(`SELECT count(*) FROM engine_news WHERE text LIKE ?`, fmt.Sprintf("%%long task #%d,%%", taskID)).Scan(&news))
	switch phase {
	case "running", "awaiting_approval", "awaiting_answer":
	default:
		if news == 0 {
			t.Errorf("task %d is %s on record, and the whale is never to hear of it", taskID, phase)
		}
	}
}

func TestATaskEndsOnlyWithWhatTheWhaleIsToBeTold(t *testing.T) {
	for name, scene := range map[string]enginetest.Scene{
		"done": func(t *enginetest.Turn) { t.Done("写好了") },
		"failed": func(t *enginetest.Turn) {
			t.Ours("task_finish", args{"task_id": t.Task(), "summary": "做不了", "failed": true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				newsFails(w)
				k := w.StartTask(id, "周报", scene)
				w.Sleep(time.Minute)
				toldIfOver(t, w, k.ID)
				w.Logged()
			})
		})
	}
}

func TestATaskStoppedEndsOnlyWithWhatTheWhaleIsToBeTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", long)
		newsFails(w)
		w.Must(w.StopTask(ctx, k.ID))
		w.Sleep(time.Minute)
		toldIfOver(t, w, k.ID)
		w.Logged()
	})
}

func TestATaskCutOffByTheEndOfTheAppIsToldOfOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", long)
		mend := newsFails(w)
		w.Must(w.Close())
		toldIfOver(t, w, k.ID)
		mend()
		w.Reopen()
		toldIfOver(t, w, k.ID)
		w.Restart()
		var news int
		w.Must(w.DB.QueryRow(`SELECT count(*) FROM engine_news WHERE text LIKE ?`, fmt.Sprintf("%%long task #%d,%%", k.ID)).Scan(&news))
		if news > 1 {
			t.Errorf("the whale is to be told %d times", news)
		}
		w.Logged()
	})
}
