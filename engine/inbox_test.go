package engine_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine/enginetest"
)

// wakes gives the inbox: what rang, for what, and how far it came.
func wakes(w *enginetest.World) []string {
	w.T.Helper()
	w.Settle()
	rows, err := w.DB.Query(`SELECT kind, ref, status, quiet, (SELECT count(*) FROM engine_news n WHERE n.id = news) FROM engine_wake ORDER BY id`)
	if err != nil {
		w.T.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var kind, status, quiet string
		var ref, unread int64
		if err := rows.Scan(&kind, &ref, &status, &quiet, &unread); err != nil {
			w.T.Fatal(err)
		}
		s := fmt.Sprintf("%s %d %s", kind, ref, status)
		if quiet != "" {
			s += " quiet " + quiet
		}
		if unread > 0 {
			s += " unread"
		}
		out = append(out, s)
	}
	return out
}

func wakesAre(t *testing.T, w *enginetest.World, want ...string) {
	t.Helper()
	if got := wakes(w); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the inbox has\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// follows has the whale go on by itself once the task ends a round.
func follows(w *enginetest.World, taskID int64) {
	w.T.Helper()
	w.Must(execErr(w, fmt.Sprintf(`UPDATE task SET follow = 1 WHERE id = %d`, taskID)))
}

func TestATaskTheWhaleFollowsRingsForIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		later := func(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("写好了") }
		followed := w.StartTask(id, "周报", later)
		follows(w, followed.ID)
		w.StartTask(id, "月报", later)
		w.Sleep(2 * time.Hour)
		wakesAre(t, w, fmt.Sprintf("task %d waiting unread", followed.ID))
	})
}

func TestADoorbellThatCouldNotBeTakenComesAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("写好了") })
		follows(w, k.ID)
		w.Must(execErr(w, `CREATE TRIGGER no_wake BEFORE INSERT ON engine_wake BEGIN SELECT RAISE(ABORT, 'the disk is gone'); END`))
		w.Sleep(time.Hour)
		wakesAre(t, w)
		w.Must(execErr(w, `DROP TRIGGER no_wake`))
		// The first try again comes after about a second of the clock of the
		// bubble: the queue counts its waits on the clock of Go.
		from := w.Clock()
		for len(wakes(w)) == 0 && w.Clock().Sub(from) < time.Minute {
			w.Sleep(100 * time.Millisecond)
		}
		if took := w.Clock().Sub(from); took < 500*time.Millisecond || took > 2*time.Second {
			t.Errorf("taken again after %v", took)
		}
		wakesAre(t, w, fmt.Sprintf("task %d waiting unread", k.ID))
		w.Logged()
	})
}

func TestADoorbellOutlastsACrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "周报", func(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("写好了") })
		follows(w, k.ID)
		w.Must(execErr(w, `CREATE TRIGGER no_wake BEFORE INSERT ON engine_wake BEGIN SELECT RAISE(ABORT, 'the disk is gone'); END`))
		w.Sleep(time.Hour)
		w.Must(execErr(w, `DROP TRIGGER no_wake`))
		w.Kill() // before the doorbell is taken again
		wakesAre(t, w, fmt.Sprintf("task %d waiting unread", k.ID))
		w.Restart()
		wakesAre(t, w, fmt.Sprintf("task %d waiting unread", k.ID))
		w.Logged()
	})
}
