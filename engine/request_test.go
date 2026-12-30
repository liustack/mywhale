package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

func names(w *enginetest.World) string {
	w.T.Helper()
	all, err := w.Whales(ctx, true)
	w.Must(err)
	var out []string
	for _, x := range all {
		out = append(out, x.Name)
	}
	return strings.Join(out, " ")
}

// The answer of the user must lead to a whale that is at work, and to one. What
// the proposer wrote goes to it as the proposer's words, never as the user's,
// and nothing of it waits in the input box.
func TestAWhaleThatIsAgreedToBeginsAtOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "三月底去东京五天", "message": "排一下三月底去东京的五天行程"})
		})
		w.Say(id, "三月底想去东京，之后慢慢聊")
		a := w.Waits()
		w.Events()
		w.Must(w.Approve(ctx, a.ID))
		var made int64
		for _, e := range w.Events() {
			if e.Kind == engine.MessageChanged && e.Message.Ask != nil && e.Message.Ask.ID == a.ID {
				made = e.Message.Ask.Made
			}
		}
		got := whaleNow(w, made)
		if got.Name != "东京之行" || got.Duty != "三月底去东京五天" || got.NameByUser || got.DutyByUser || got.Look.Seed == got.Name {
			t.Errorf("made %+v", got)
		}
		w.Sleep(5 * time.Second)
		if d, err := w.Draft(ctx, made); err != nil || !d.Empty() {
			t.Errorf("the input box holds %+v, %v", d, err)
		}
		chat := w.Dsh.Chat(made)
		if len(chat) != 1 {
			t.Fatalf("the new whale was told %d things", len(chat))
		}
		contains(t, "what the new whale begins with", chat[0].Text, "排一下三月底去东京的五天行程", "小鲸", "not the user's own words")
		lines := func(whaleID int64) (out []engine.Handoff) {
			all, err := w.Messages(ctx, whaleID, 0, 50)
			w.Must(err)
			for _, m := range all {
				if m.Handoff != nil {
					out = append(out, *m.Handoff)
				}
			}
			return out
		}
		for _, side := range []int64{id, made} {
			if all := lines(side); len(all) != 1 || !all[0].Opening || all[0].From.ID != id || all[0].To.ID != made || all[0].Text != "排一下三月底去东京的五天行程" {
				t.Errorf("the line in the chat of whale %d: %+v", side, all)
			}
		}
		all, err := w.Messages(ctx, made, 0, 50)
		w.Must(err)
		for _, m := range all {
			if m.Kind == whale.KindUser {
				t.Errorf("the opening shows as the user's own: %+v", m)
			}
		}
		contains(t, "what it knows of itself", w.Dsh.Resident(made), "not the user's words", "> 三月底去东京五天")
		w.Say(id, "好")
		contains(t, "the proposer is told", w.Dsh.Chat(id)[1].Text, "东京之行", "begun")
		w.Must(w.DeleteWhale(ctx, made))
		if m, err := w.Message(ctx, a.MessageID); err != nil || m.Ask.Made != 0 {
			t.Errorf("the card after it was deleted: %+v, %v", m.Ask, err)
		}
	})
}

func folders(w *enginetest.World, id int64) []string {
	w.T.Helper()
	all, err := w.Whales(ctx, true)
	w.Must(err)
	for _, x := range all {
		if x.ID == id {
			return x.Folders
		}
	}
	return nil
}

// real gives a new folder by the path that has no links in it.
func real(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// It must never happen that a whale is made without the user agreeing.
func TestAWhaleIsOnlyMadeWhenTheUserAgrees(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		propose := func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "阿白", "duty": "管账", "message": "管账"})
			if answer, refused := turn.Ours("whale_propose", args{"codename": "小蓝", "duty": "x", "message": "x"}); !refused {
				t.Errorf("a name that is taken: %s", answer)
			}
			if answer, refused := turn.Ours("whale_propose", args{"codename": "阿白", "duty": "x", "message": "x"}); !refused {
				t.Errorf("proposed twice: %s", answer)
			}
		}
		w.Dsh.Play(id, propose)
		w.Say(id, "账太多了")
		w.Sleep(time.Hour)
		a := w.Waits()
		if names(w) != "小蓝" || a.Tool != "whale_propose" || !strings.Contains(string(a.Args), "管账") {
			t.Errorf("whales %s, the card %+v", names(w), a)
		}
		// The card outlives what usually ends one.
		w.Say(id, "回头再说")
		w.Must(w.Stop(ctx, id))
		w.Restart()
		w.Kill()
		if b := w.Waits(); names(w) != "小蓝" || b.ID != a.ID || b.MessageID != a.MessageID {
			t.Errorf("whales %s, the card %+v", names(w), b)
		}
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(5 * time.Second)
		if names(w) != "小蓝 阿白" {
			t.Errorf("whales: %s", names(w))
		}
		if err := w.Approve(ctx, a.ID); err == nil || names(w) != "小蓝 阿白" {
			t.Errorf("agreed twice: %v, whales %s", err, names(w))
		}
		w.Say(id, "好")
		contains(t, "the whale is told", w.Dsh.Chat(id)[0].Text, "阿白", "agreed")

		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "小黑", "duty": "x", "message": "x"})
		})
		w.Say(id, "再来一头")
		w.Must(w.Deny(ctx, w.Waits().ID))
		w.Say(id, "算了")
		if names(w) != "小蓝 阿白" {
			t.Errorf("whales after a no: %s", names(w))
		}
		contains(t, "the whale is told", w.Dsh.Chat(id)[2].Text, "小黑", "did not agree")
	})
}

// It must never happen that a whale gets into a folder without the user agreeing.
func TestAFolderIsOnlyOpenedWhenTheUserAgrees(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		dir := real(t)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if answer, refused := turn.Ours("folder_request", args{"path": dir, "reason": "发票在那里"}); refused {
				t.Error(answer)
			}
			if answer, refused := turn.Ours("task_start", args{"title": "归发票", "brief": "x", "folder": dir}); !refused {
				t.Errorf("a task before the user agreed: %s", answer)
			}
		})
		w.Say(id, "归发票")
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("好") })
		w.Say(other, "忙一会")
		starts := len(w.Dsh.Starts())
		w.Must(w.Approve(ctx, w.Waits().ID))
		w.Sleep(5 * time.Second)
		// It is open at once: nothing of dsh changes for it.
		if got := folders(w, id); !slices.Equal(got, []string{dir}) || len(w.Dsh.Starts()) != starts {
			t.Errorf("folders: %v, dsh started %d times more", got, len(w.Dsh.Starts())-starts)
		}
		told := w.Dsh.Chat(id)
		contains(t, "it is told", told[len(told)-1].Text, dir, "start a task there")
		lacks(t, "the chat", chat(w, id), "folder_later")
	})
}

// A folder is the whale's own: the others do not change it.
func TestAFolderIsOpenToTheWhaleWhoAskedForIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		dir := real(t)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("folder_request", args{"path": dir, "reason": "发票在那里"})
		})
		w.Say(id, "归发票")
		a := w.Waits()
		if a.Tool != engine.AskFolder {
			t.Errorf("the card is not known to be for a folder: %+v", a)
		}
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(5 * time.Second)
		all, err := w.Folders(ctx)
		w.Must(err)
		if len(all) != 1 || all[0].Path != dir || !slices.Equal(all[0].WhaleIDs, []int64{id}) {
			t.Errorf("folders: %+v", all)
		}
		w.Dsh.PlayTask(id, long)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if answer, refused := turn.Ours("folder_request", args{"path": dir, "reason": "再要"}); !refused || !strings.Contains(answer, "already") {
				t.Errorf("asking for a folder that is open: %s", answer)
			}
			if answer, refused := turn.Ours("task_start", args{"title": "对账", "brief": "x", "folder": dir}); refused {
				t.Error(answer)
			}
		})
		w.Say(id, "对账")
		w.Dsh.Play(other, func(turn *enginetest.Turn) {
			if answer, refused := turn.Ours("task_start", args{"title": "也对账", "brief": "x", "folder": dir}); !refused {
				t.Errorf("a task of another whale: %s", answer)
			}
			if answer, refused := turn.Ours("folder_request", args{"path": dir, "reason": "我也要"}); refused {
				t.Errorf("another whale asks for it: %s", answer)
			}
		})
		w.Say(other, "也对账")

		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{}}))
		if all, err := w.Folders(ctx); err != nil || len(all) != 0 {
			t.Errorf("folders after it was taken away: %+v, %v", all, err)
		}
	})
}

// dsh does not start at all with such a folder.
func TestAFolderAroundTheApplicationIsRefused(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		data, err := filepath.EvalSymlinks(w.Dir)
		w.Must(err)
		starts := len(w.Dsh.Starts())
		for _, path := range []string{filepath.Dir(data), data, filepath.Join(data, "whales"), "/"} {
			if err := w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{path}}); !errors.Is(err, engine.ErrOwnFolder) {
				t.Errorf("%s for a whale there is: %v", path, err)
			}
			if _, err := w.CreateWhale(ctx, engine.NewWhale{Name: "阿白", Folders: []string{path}}); !errors.Is(err, engine.ErrOwnFolder) {
				t.Errorf("%s for a new whale: %v", path, err)
			}
		}
		w.Sleep(5 * time.Second)
		if len(w.Dsh.Starts()) != starts || names(w) != "小蓝" {
			t.Errorf("whales %s, dsh started %d times more", names(w), len(w.Dsh.Starts())-starts)
		}
	})
}

// A whale often hands its own working folder on, to have new files made. It
// is told that none is needed.
func TestItsOwnWorkingFolderIsNotToBeHandedOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		data, err := filepath.EvalSymlinks(w.Dir)
		w.Must(err)
		own := filepath.Join(data, "whales", fmt.Sprint(id))
		var started, asked string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			started, _ = t.Ours("task_start", args{"title": "写", "brief": "写 hello.txt", "folder": own})
			asked, _ = t.Ours("folder_request", args{"path": own, "reason": "写 hello.txt"})
			t.Say("好")
		})
		w.Say(id, "写 hello.txt")
		for tool, answer := range map[string]string{"task_start": started, "folder_request": asked} {
			if !strings.Contains(answer, "start the task with folder left out") {
				t.Errorf("%s answered %q", tool, answer)
			}
		}
	})
}

func TestAFolderThatIsRefused(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := real(t)
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Ours("folder_request", args{"path": dir, "reason": "x"}) })
		w.Say(id, "归发票")
		starts := len(w.Dsh.Starts())
		w.Must(w.Deny(ctx, w.Waits().ID))
		if got := folders(w, id); len(got) != 0 || len(w.Dsh.Starts()) != starts {
			t.Errorf("folders after a no: %v", got)
		}
		w.Say(id, "接着")
		contains(t, "it is told", w.Dsh.Chat(id)[1].Text, dir, "did not agree")
	})
}

func TestFoldersThatAreNotAskedFor(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := real(t)
		data, err := filepath.EvalSymlinks(w.Dir)
		w.Must(err)
		link := filepath.Join(dir, "link")
		w.Must(os.Symlink(data, link))
		for name, path := range map[string]string{
			"what is not there": "/no/such", "a file": "/etc/hosts", "its own": filepath.Join(w.Dir, "whales", "1"),
			"the data of the app": data, "a folder around it": filepath.Dir(data), "a link to it": link,
		} {
			if answer, refused := whaleTool(w, id, nil, "folder_request", args{"path": path, "reason": "x"}); !refused {
				t.Errorf("%s: %s", name, answer)
			}
		}
		if all, _ := w.Waiting(ctx); len(all) != 0 {
			t.Errorf("waiting: %+v", all)
		}
	})
}

// A task changes only the folder it works in, so a folder it asks for is for
// its whale.
func TestATaskWaitsForAFolder(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := real(t)
		k := w.StartTask(id, "归档", func(t *enginetest.Turn) {
			t.Ours("folder_request", args{"path": dir, "reason": "x"})
			t.Say("等你点头")
		}, func(t *enginetest.Turn) { t.Done("那边要另开一件任务") })
		w.Sleep(2 * time.Hour)
		if k := phase(t, w, k.ID, engine.TaskAwaitingApproval); len(k.Asks) != 1 {
			t.Errorf("it waits with %+v", k.Asks)
		}
		contains(t, "the card is in the chat", chat(w, id), "approval pending: x")
		w.Must(w.Approve(ctx, w.Waits().ID))
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskClaimed)
		if got := folders(w, id); len(got) != 1 || got[0] != dir {
			t.Errorf("folders: %v", got)
		}
		told := w.Dsh.TaskChat(id)
		contains(t, "what the task is told", told[len(told)-1].Text, dir, "change nothing there")
	})
}

func TestTheCardOfAStoppedTaskIsWithdrawn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := real(t)
		k := w.StartTask(id, "归档", func(t *enginetest.Turn) { t.Ours("folder_request", args{"path": dir, "reason": "x"}) })
		a := w.Waits()
		w.Must(w.StopTask(ctx, k.ID))
		if err := w.Approve(ctx, a.ID); err == nil || len(folders(w, id)) != 0 {
			t.Errorf("approved for a task that is over: %v", err)
		}
		contains(t, "conversation", chat(w, id), "approval cancelled: x")
	})
}

func TestApprovingAFolderThatIsGone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := filepath.Join(real(t), "a")
		w.Must(os.Mkdir(dir, 0o755))
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Ours("folder_request", args{"path": dir, "reason": "x"}) })
		w.Say(id, "归发票")
		w.Must(os.Remove(dir))
		w.Must(os.Symlink("/", dir)) // something else by the same name
		if err := w.Approve(ctx, w.Waits().ID); !errors.Is(err, engine.ErrFolder) || len(folders(w, id)) != 0 {
			t.Errorf("approved: %v, folders %v", err, folders(w, id))
		}
	})
}

// Two calls at the same moment are told apart by what they say, and when they
// say the same nothing is done rather than in the wrong place.
func TestCallsAtTheSameMomentAreNotMixedUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var at time.Time
		propose := func(dir, why string) enginetest.Scene {
			return func(turn *enginetest.Turn) {
				turn.Pause(time.Until(at))
				turn.Call("mcp__mywhale__folder_request", `{"path":"/tmp","reason":"另外一个"}`)
				turn.Pause(time.Second)
				turn.Ours("folder_request", args{"path": dir, "reason": why})
			}
		}
		at = time.Now().Add(time.Minute)
		inTask, inChat := real(t), real(t)
		k := w.StartTask(id, "归发票", propose(inTask, "后台任务里提的"))
		w.Dsh.Play(id, propose(inChat, "对话里提的"))
		w.Say(id, "提一头")
		w.Sleep(2 * time.Minute)
		all, err := w.Waiting(ctx)
		w.Must(err)
		if len(all) != 2 {
			t.Fatalf("%d cards", len(all))
		}
		for _, a := range all {
			var asked struct{ Path string }
			w.Must(json.Unmarshal(a.Args, &asked))
			if want := asked.Path == inTask; want != (a.TaskID == k.ID) {
				t.Errorf("%s is of task %d", a.Args, a.TaskID)
			}
		}

		answers := make(chan string, 2)
		same := func(turn *enginetest.Turn) {
			turn.Pause(time.Until(at))
			call := turn.Call("mcp__mywhale__folder_request", `{"path":"/tmp","reason":"x"}`)
			turn.Pause(5 * time.Second)
			answer, _ := turn.Ours("folder_request", args{"path": "/tmp", "reason": "x"})
			turn.Pause(5 * time.Second)
			turn.Return(call, "")
			answers <- answer
		}
		at = time.Now().Add(time.Minute)
		w.StartTask(id, "对账", same)
		w.StartTask(id, "备份", same)
		w.Sleep(2 * time.Minute)
		for range 2 {
			contains(t, "an answer that cannot be placed", <-answers, "cannot tell which conversation")
		}
	})
}

// What the user gave with what a proposal came of goes along to the new whale:
// a copy of what was kept for the one that proposed, into the new one's own
// folder, and the rest where it is. It is on the line it begins with, and with
// what it is first told.
func TestAProposedWhaleGetsTheFilesItCameOf(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		kept := inbox(w, id)
		w.Must(os.MkdirAll(kept, 0o700))
		passport := filepath.Join(kept, "护照.jpg")
		w.Must(os.WriteFile(passport, []byte("jpg"), 0o600))
		folder := t.TempDir()
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("whale_propose", args{"codename": "东京之行", "duty": "三月底去东京五天", "message": "照护照订三月底去东京的机票"})
		})
		_, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "三月底想去东京，护照在这", Attachments: []engine.Attachment{
			{Path: passport, Name: "护照.jpg", MIME: "image/jpeg", Size: 3},
			{Path: folder, Name: filepath.Base(folder), MIME: engine.FolderMIME},
		}})
		w.Must(err)
		a := w.Waits()
		w.Must(w.Approve(ctx, a.ID))
		w.Sleep(5 * time.Second)
		var made int64
		all, err := w.Whales(ctx, true)
		w.Must(err)
		for _, x := range all {
			if x.Name == "东京之行" {
				made = x.ID
			}
		}
		chat := w.Dsh.Chat(made)
		if len(chat) != 1 {
			t.Fatalf("the new whale was told %d things", len(chat))
		}
		copied := filepath.Join(inbox(w, made), "护照.jpg")
		if len(chat[0].Attachments) != 1 || chat[0].Attachments[0].Path != copied {
			t.Errorf("the new whale was given %+v", chat[0].Attachments)
		}
		if b, err := os.ReadFile(copied); err != nil || string(b) != "jpg" {
			t.Errorf("the copy: %q, %v", b, err)
		}
		contains(t, "what the new whale begins with", chat[0].Text, "照护照订三月底去东京的机票", folder)
		ms, err := w.Messages(ctx, made, 0, 50)
		w.Must(err)
		var on []engine.Attachment
		for _, m := range ms {
			if m.Handoff != nil && m.Handoff.Opening {
				on = m.Attachments
			}
		}
		if len(on) != 2 || on[0].Path != copied || on[1].Path != folder {
			t.Errorf("the line it begins with has %+v", on)
		}
	})
}

// What waits in the input box keeps its files as it keeps its words: across a
// restart, and with whether each is sent as it lies. Empty forgets both.
func TestTheInputBoxKeepsItsFiles(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		box := engine.Draft{Text: "照这个订", Files: []engine.DraftFile{
			{Attachment: engine.Attachment{Path: "/tmp/护照.jpg", Name: "护照.jpg", MIME: "image/jpeg", Size: 3}, InPlace: true},
			{Attachment: engine.Attachment{Path: "/tmp/行程", Name: "行程", MIME: engine.FolderMIME}},
		}}
		w.Must(w.SaveDraft(ctx, id, box))
		w.Restart()
		if got, err := w.Draft(ctx, id); err != nil || !reflect.DeepEqual(got, box) {
			t.Errorf("after a restart the box holds %+v, %v", got, err)
		}
		w.Must(w.SaveDraft(ctx, id, engine.Draft{}))
		if got, err := w.Draft(ctx, id); err != nil || !got.Empty() {
			t.Errorf("emptied, the box holds %+v, %v", got, err)
		}
	})
}
