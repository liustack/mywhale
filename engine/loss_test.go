package engine_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// What a whale would take away for good is told wherever it asks: in the chat,
// in a thread, from a long task and from a routine with nobody watching. A tool
// that deletes and a command that does are told in the same way.
func TestAskingToDeleteSaysSoEverywhere(t *testing.T) {
	const patch = `{"input":"*** Begin Patch\n*** Delete File: old.md\n*** End Patch\n"}`
	lost := func(target string) engine.Loss {
		return engine.Loss{Things: []approval.Lost{{Kind: approval.LostFiles, Targets: []string{target}}}}
	}
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		check := func(where string, want engine.Loss) {
			t.Helper()
			a := w.Waits()
			if !reflect.DeepEqual(a.Loss, want) {
				t.Errorf("%s: it takes away %+v, want %+v", where, a.Loss, want)
			}
			if a.MessageID != 0 {
				if m, err := w.Message(ctx, a.MessageID); err != nil || !reflect.DeepEqual(m.Ask.Loss, want) {
					t.Errorf("%s: the card has %+v, %v", where, m.Ask, err)
				}
			}
			w.Sleep(10 * time.Second)
			news := w.Notifications()
			if len(news) != 1 || !reflect.DeepEqual(news[0].About[0].Ask.Loss, want) {
				t.Errorf("%s: notified of %+v", where, news)
			}
			w.Must(w.Deny(ctx, a.ID))
			w.Sleep(time.Hour)
			w.Notifications()
		}
		does := func(tool, args string) enginetest.Scene {
			return func(t *enginetest.Turn) { t.Do(tool, args, "") }
		}
		w.Dsh.Play(id, does("bash", rm))
		root := w.Say(id, "清理一下")
		check("a command", lost("build"))
		w.Dsh.Play(id, does("apply_patch", patch))
		w.Say(id, "删掉旧的")
		check("a tool", lost("old.md"))
		w.Dsh.Play(id, does("bash", `{"command":"make"}`))
		w.Say(id, "编译")
		check("a command that is not on the list", engine.Loss{})
		w.Dsh.Play(id, does("bash", rm))
		aside(w, root.ID, "这里也清一下")
		check("a thread", lost("build"))
		w.StartTask(id, "整理", does("bash", rm))
		check("a long task", lost("build"))
		w.Must(w.Mute(ctx, engine.NotifyRoutineDone, true))
		w.Must(w.Mute(ctx, engine.NotifyTaskDone, true))
		w.Must(w.Mute(ctx, engine.NotifyTaskFailed, true))
		makeRoutine(w, id, daily("清缓存"))
		w.Dsh.PlayTask(id, does("bash", rm))
		w.Sleep(24 * time.Hour)
		check("a routine", lost("build"))
	})
}

// A card that outlives the process that asked still says it.
func TestALapsedDeletionStillSaysSo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		card := w.Waits().MessageID
		w.Restart()
		m, err := w.Message(ctx, card)
		w.Must(err)
		if m.Ask.Status != approval.Expired || !slices.Equal(m.Ask.Loss.Things[0].Targets, []string{"build"}) {
			t.Errorf("the card has %+v", m.Ask)
		}
	})
}
