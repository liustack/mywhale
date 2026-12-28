package engine_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

const outside = `{"command":"touch /Users/me/x"}`

func permit(w *enginetest.World, id int64, p engine.Permission) {
	w.T.Helper()
	w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Permission: &p}))
}

// inForce checks that the permission the user sees is the one that every open
// session of the whale has in dsh.
func inForce(t *testing.T, w *enginetest.World, id int64, want engine.Permission) {
	t.Helper()
	all, err := w.Whales(ctx, true)
	w.Must(err)
	i := slices.IndexFunc(all, func(k engine.Whale) bool { return k.ID == id })
	if all[i].Permission != want {
		t.Errorf("the user sees %s, want %s", all[i].Permission, want)
	}
	have := w.Dsh.Permissions(id)
	if len(have) == 0 {
		t.Error("the whale has no session open")
	}
	for session, p := range have {
		if p != want {
			t.Errorf("%s runs with %s, the user sees %s", session, p, want)
		}
	}
}

// writer wants to write outside of its folder, and notes what it might do.
func writer(had *[]engine.Permission) enginetest.Scene {
	return func(t *enginetest.Turn) {
		*had = append(*had, t.Permission())
		if t.Outside("bash", outside, "要写到外面") {
			t.Say("写好了")
		} else {
			t.Say("没写")
		}
	}
}

func TestAWhaleAtRestHasItsNewPermissionAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "嗨")
		before := len(w.Dsh.Starts())
		for _, p := range []engine.Permission{whale.PermissionFull, whale.PermissionReadOnly, whale.PermissionWorkspaceWrite} {
			permit(w, id, p)
			inForce(t, w, id, p)
			w.Say(id, "在吗")
		}
		if n := len(w.Dsh.Starts()) - before; n != 0 {
			t.Errorf("dsh was started %d times over it", n)
		}
		if s := sessions(w, id); s[0] != s[len(s)-1] {
			t.Errorf("sessions %v, want one", s)
		}
	})
}

// What another whale is at may take hours. The user sees the new permission from
// the moment they pick it, so no turn may begin with the old one.
func TestOthersAtWorkDoNotKeepThePermissionBack(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") })
		w.Say(other, "干活")
		w.Say(id, "嗨")
		var had []engine.Permission
		w.Dsh.Play(id, writer(&had))
		permit(w, id, whale.PermissionFull)
		w.Say(id, "写到外面去")
		if !slices.Equal(had, []engine.Permission{whale.PermissionFull}) {
			t.Errorf("it worked with %v", had)
		}
		lines(t, w, id, "user sent: 嗨", "whale done: ok", "user sent: 写到外面去", "tool done: bash touch /Users/me/x = done", "whale done: 写好了")
		inForce(t, w, id, whale.PermissionFull)
	})
}

func TestThePermissionChangesAfterTheTurn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var during engine.Permission
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("说到一半")
			t.Pause(time.Minute)
			during = t.Permission()
			t.Say("，说完了")
		})
		w.Say(id, "干活")
		permit(w, id, whale.PermissionReadOnly)
		w.Say(id, "快点") // joins the turn
		w.Sleep(2 * time.Minute)
		if during != whale.PermissionWorkspaceWrite {
			t.Errorf("the turn went on with %s", during)
		}
		inForce(t, w, id, whale.PermissionReadOnly)
		if s := sessions(w, id); s[0] != s[len(s)-1] {
			t.Errorf("sessions %v, want one", s)
		}
	})
}

// A card on the table is for the user to decide, whatever they pick meanwhile.
func TestACardWaitsOnThroughANewPermission(t *testing.T) {
	for _, p := range []engine.Permission{whale.PermissionFull, whale.PermissionReadOnly} {
		for _, yes := range []bool{true, false} {
			t.Run(string(p)+map[bool]string{true: " approved", false: " denied"}[yes], func(t *testing.T) {
				enginetest.Run(t, func(w *enginetest.World) {
					id := w.NewWhale("小蓝", "")
					var had []engine.Permission
					w.Dsh.Play(id, writer(&had), writer(&had))
					w.Say(id, "写到外面去")
					a := w.Waits()
					permit(w, id, p)
					w.Sleep(time.Hour)
					if now := w.Waits(); now.ID != a.ID || now.Status != approval.Pending {
						t.Fatalf("the card is %+v, was %+v", now, a)
					}
					state(t, w, id, engine.Waiting)
					decide, end := w.Approve, "whale done: 写好了"
					if !yes {
						decide, end = w.Deny, "whale done: 没写"
					}
					w.Must(decide(ctx, a.ID))
					if ls := w.Lines(id); ls[len(ls)-1] != end {
						t.Errorf("it ended with %q, want %q", ls[len(ls)-1], end)
					}
					inForce(t, w, id, p)

					w.Say(id, "再写一个")
					waiting, err := w.Waiting(ctx)
					w.Must(err)
					if asks := len(waiting) == 1; asks == (p == whale.PermissionFull) {
						t.Errorf("after the change %d cards wait", len(waiting))
					}
					if s := sessions(w, id); s[0] != s[len(s)-1] {
						t.Errorf("sessions %v, want one", s)
					}
				})
			})
		}
	}
}

func TestALongTaskHasTheNewPermissionToo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var had []engine.Permission
		var end func()
		k := w.StartTask(id, "编译", func(t *enginetest.Turn) {
			had = append(had, t.Permission())
			end = t.Job("make")
			t.Say("在编")
		})
		permit(w, id, whale.PermissionFull)
		inForce(t, w, id, whale.PermissionFull) // of the chat and of the task, whose command goes on
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { had = append(had, t.Permission()); t.Hang() })
		end()
		w.Sleep(5 * time.Second)
		phase(t, w, k.ID, engine.TaskRunning)
		if !slices.Equal(had, []engine.Permission{whale.PermissionWorkspaceWrite, whale.PermissionFull}) {
			t.Errorf("the task worked with %v", had)
		}
	})
}

// A session that is made or opened again in the same process begins with what dsh
// was started with.
func TestANewSessionHasTheNewPermission(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "嗨")
		permit(w, id, whale.PermissionReadOnly)
		w.Must(w.ClearHead(ctx, id))
		w.Sleep(time.Minute)
		var had []engine.Permission
		w.Dsh.Play(id, func(t *enginetest.Turn) { had = append(had, t.Permission()); t.Say("好") })
		w.Say(id, "接着")
		if s := sessions(w, id); s[0] == s[len(s)-1] {
			t.Fatal("it is the old session")
		}
		if !slices.Equal(had, []engine.Permission{whale.PermissionReadOnly}) {
			t.Errorf("it worked with %v", had)
		}
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		inForce(t, w, id, whale.PermissionReadOnly)
	})
}

// When dsh does not take the new permission, the message does not go out with the
// old one.
func TestNothingGoesOutWithAnOldPermission(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "嗨")
		no := errors.New("not now")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SetLevel = []error{no, no} })
		permit(w, id, whale.PermissionReadOnly)
		m := w.Say(id, "看一下")
		if n := len(w.Dsh.Chat(id)); n != 1 {
			t.Errorf("dsh got %d messages, want the first only", n)
		}
		if ls := w.Lines(id); ls[2] != "user failed: 看一下" {
			t.Errorf("the chat is %v", ls)
		}
		w.Must(w.Retry(ctx, m.ID))
		if ls := w.Lines(id); ls[2] != "user sent: 看一下" {
			t.Errorf("after trying again the chat is %v", ls)
		}
		inForce(t, w, id, whale.PermissionReadOnly)
		w.Logged()
	})
}

// The whale's own folder is free to change with the two wider permissions only. One
// that asks before every change asks there too, in the chat and in long tasks: see
// also TestAWhaleThatAlwaysAsksPutsNothingInTheTrashUnasked.
func TestAWhaleThatAlwaysAsksAsksInItsOwnFolderToo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		for p, asks := range map[engine.Permission]bool{whale.PermissionFull: false, whale.PermissionWorkspaceWrite: false, whale.PermissionReadOnly: true} {
			permit(w, id, p)
			w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
				t.Ours("would_do", args{"kind": tools.WouldWrite, "what": filepath.Join(w.Dir, "whales", "1", "draft.md")})
				t.Say("好")
			})
			try(w, r.ID)
			if held := tried(w, r.ID).Held; len(held) != 1 || held[0].Asks != asks {
				t.Errorf("%s: a trial that writes there holds %+v, want one that asks: %v", p, held, asks)
			}
		}
		permit(w, id, whale.PermissionReadOnly)
		var had engine.Permission
		w.StartTask(id, "写草稿", func(t *enginetest.Turn) { had = t.Permission(); t.Hang() }) // in a folder of its own
		if had != whale.PermissionReadOnly {
			t.Errorf("its task works with %s", had)
		}
		inForce(t, w, id, whale.PermissionReadOnly)
	})
}

// One that asks before every change needs no folder. It is told to go ahead with
// the change itself, which the user then sees, and not that it may only read.
func TestAWhaleThatAlwaysAsksIsToldToMakeTheChange(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		folder := real(t)
		use := func(tool string, a args) (answer string, refused bool) {
			w.Dsh.Play(id, func(t *enginetest.Turn) { answer, refused = t.Ours(tool, a) })
			w.Say(id, "整理一下")
			return answer, refused
		}
		start := args{"title": "整理", "brief": "整理好", "folder": folder}
		if answer, refused := use("task_start", start); !refused || !strings.Contains(answer, "folder_request") {
			t.Errorf("one that may ask: refused %v: %s", refused, answer)
		}
		permit(w, id, whale.PermissionReadOnly)
		for tool, a := range map[string]args{"task_start": start, "folder_request": {"path": folder, "reason": "要整理"}} {
			answer, refused := use(tool, a)
			if !refused || strings.Contains(answer, "folder_request") || strings.Contains(answer, "read only") ||
				!strings.Contains(answer, "asked before every change") || !strings.Contains(answer, "Make the change") {
				t.Errorf("%s: refused %v: %s", tool, refused, answer)
			}
		}
		waiting, err := w.Waiting(ctx)
		w.Must(err)
		if len(waiting) != 0 {
			t.Errorf("%d cards wait", len(waiting))
		}
	})
}
