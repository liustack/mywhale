package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func begin(w *enginetest.World, key, text string) engine.Whale {
	w.T.Helper()
	made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: key, Text: text})
	w.Must(err)
	w.Sleep(3 * time.Second)
	return made
}

func whaleNow(w *enginetest.World, id int64) engine.Whale {
	w.T.Helper()
	all, err := w.Whales(ctx, true)
	w.Must(err)
	i := slices.IndexFunc(all, func(x engine.Whale) bool { return x.ID == id })
	if i < 0 {
		w.T.Fatalf("there is no whale %d", id)
	}
	return all[i]
}

func TestAWhaleBeginsWithTheFirstMessage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		starts := len(w.Dsh.Starts())
		w.Events()
		made, m, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排一下三月底去东京的五天行程\n预算一万"})
		w.Must(err)
		if made.Name != "排一下三月底…" || made.Primary || made.Duty != "" || m.WhaleID != made.ID || m.Text != "排一下三月底去东京的五天行程\n预算一万" || m.State != "sending" {
			t.Errorf("made %+v with %+v", made, m)
		}
		var kinds []engine.EventKind
		for _, e := range w.Events() {
			if e.WhaleID == made.ID && e.Kind == engine.MessageAdded || e.Kind == engine.WhalesChanged {
				kinds = append(kinds, e.Kind)
			}
		}
		if len(kinds) < 2 || kinds[0] != engine.WhalesChanged || kinds[1] != engine.MessageAdded {
			t.Errorf("events %v", kinds)
		}
		w.Sleep(3 * time.Second)
		w.Say(made.ID, "还有")
		lines(t, w, made.ID, "user sent: 排一下三月底去东京的五天行程\n预算一万", "whale done: ok", "user sent: 还有", "whale done: ok")
		if s := sessions(w, made.ID); len(s) != 2 || s[0] != s[1] || len(tidies(t, w, made.ID)) != 0 || len(w.Dsh.Starts()) != starts {
			t.Errorf("sessions %v, want one, with no round and no restart", s)
		}

		again, first, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排一下三月底去东京的五天行程\n预算一万"})
		w.Must(err)
		if again.ID != made.ID || first.ID != m.ID || len(w.Lines(made.ID)) != 4 {
			t.Errorf("the same key gave whale %d with message %d", again.ID, first.ID)
		}
		if other := begin(w, "k2", "排一下三月底去东京的五天行程"); other.Name != "排一下三月… 2" || other.Look == made.Look {
			t.Errorf("the same words again made %+v", other)
		}
	})
}

func TestAWhaleBeginsWithFiles(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		var into string
		made, m, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Attach: func(inbox string) ([]engine.Attachment, error) {
			into = filepath.Join(inbox, "预算 2026.xlsx")
			return []engine.Attachment{{Name: "预算 2026.xlsx", Path: into, Size: 1}}, os.WriteFile(into, []byte("x"), 0o600)
		}})
		w.Must(err)
		w.Sleep(3 * time.Second)
		if made.Name != "预算 2026" || filepath.Dir(filepath.Dir(into)) != made.Dir || len(m.Attachments) != 1 {
			t.Errorf("made %+v with %+v, the file went to %s", made, m, into)
		}
		if p := w.Dsh.Chat(made.ID); len(p) != 1 || len(p[0].Attachments) != 1 || p[0].Attachments[0].Path != into {
			t.Errorf("dsh got %+v", p)
		}
		if made := whaleNow(w, made.ID); made.Status.State != engine.Done {
			t.Errorf("status %+v", made.Status)
		}
	})
}

// It must never happen that there is a whale without its message.
func TestAWhaleThatCannotBeginLeavesNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		full := errors.New("the disk is full")
		var into string
		for what, c := range map[string]struct {
			b    engine.Beginning
			want error
		}{
			"no key":       {engine.Beginning{Text: "x"}, engine.ErrNoKey},
			"nothing said": {engine.Beginning{Key: "a", Text: " \n"}, engine.ErrEmpty},
			"no files":     {engine.Beginning{Key: "b", Attach: func(string) ([]engine.Attachment, error) { return nil, nil }}, engine.ErrEmpty},
			"files that cannot be copied": {engine.Beginning{Key: "c", Text: "看看", Attach: func(inbox string) ([]engine.Attachment, error) {
				into = inbox
				return nil, errors.Join(full, os.WriteFile(filepath.Join(inbox, "half"), nil, 0o600))
			}}, full},
		} {
			if made, _, err := w.BeginWhale(ctx, c.b); !errors.Is(err, c.want) || made.ID != 0 {
				t.Errorf("%s: whale %d, %v", what, made.ID, err)
			}
		}
		if got := names(w); got != "小鲸" {
			t.Errorf("there are %s", got)
		}
		if _, err := os.Stat(filepath.Dir(into)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the folder is left: %v", err)
		}
		if made := begin(w, "c", "看看"); made.Name != "看看" {
			t.Errorf("another try made %+v", made)
		}
	})
}

// It must never happen that a message was taken and nobody ever gets it.
func TestTheFirstMessageIsGivenBackWhenDshCannotBeSetUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小鲸", "")
		inTheWay := filepath.Join(w.Dir, "whales", "2")
		w.Must(os.WriteFile(inTheWay, nil, 0o600))
		made := begin(w, "k", "排行程")
		if made.ID != id+1 {
			t.Fatalf("made whale %d", made.ID)
		}
		lines(t, w, made.ID, "user failed: 排行程")
		if len(w.Logged()) == 0 {
			t.Error("nothing was logged")
		}
		w.Must(os.Remove(inTheWay))
		ms, err := w.Messages(ctx, made.ID, 0, 10)
		w.Must(err)
		w.Must(w.Retry(ctx, ms[0].ID))
		w.Sleep(3 * time.Second)
		lines(t, w, made.ID, "user sent: 排行程", "whale done: ok")
	})
}

func TestAWhaleThatHasJustBegunIsThereAfterAPowerCut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排行程"})
		w.Must(err)
		w.Kill()
		lines(t, w, made.ID, "user failed: 排行程")
		again, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "排行程"})
		if w.Must(err); again.ID != made.ID {
			t.Errorf("begun once more as whale %d", again.ID)
		}
		w.Must(w.Close())
		if _, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k2", Text: "x"}); !errors.Is(err, engine.ErrClosed) {
			t.Errorf("begun in an engine that is closed: %v", err)
		}
		w.Reopen()
		if got := names(w); got != "小鲸 排行程" {
			t.Errorf("there are %s", got)
		}
	})
}

func TestThereIsAMainWhaleFromTheStart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		first := whaleNow(w, 1)
		if first.Name != "小鲸" || !first.Primary {
			t.Errorf("got %+v", first)
		}
		w.Say(1, "你好")
		lines(t, w, 1, "user sent: 你好", "whale done: ok")
		lacks(t, "what it knows of itself", w.Dsh.Resident(1), "not taken anything on")
		name := "阿蓝"
		w.Must(w.UpdateWhale(ctx, 1, engine.WhaleUpdate{Name: &name}))
		w.Restart()
		if got := names(w); got != name {
			t.Errorf("after a restart there are %s", got)
		}
	}, func(c *engine.Config) { c.FirstWhale = "小鲸" })
}

func TestALongPasteMakesAShortName(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		made := begin(w, "k", strings.Repeat("很长的一段话", 60_000))
		if made.Name != "很长的一段话…" {
			t.Errorf("it is called %q", made.Name)
		}
		if p := w.Dsh.Chat(made.ID); len(p) != 1 || len(p[0].Text) != len("很长的一段话")*60_000 {
			t.Errorf("dsh got %d messages", len(p))
		}
	})
}

// A whale begun with a folder has it from the start. There is never one without,
// waiting for a second step that may not come.
func TestAWhaleBeginsWithItsFolders(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		dir := real(t)
		made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k", Text: "整理发票", Folders: []string{dir}})
		w.Must(err)
		w.Sleep(3 * time.Second)
		if got := whaleNow(w, made.ID); !slices.Equal(made.Folders, []string{dir}) || !slices.Equal(got.Folders, []string{dir}) {
			t.Errorf("made with %v, has %v, want %s", made.Folders, got.Folders, dir)
		}

		gone := filepath.Join(dir, "gone")
		if made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k2", Text: "看看", Folders: []string{gone}}); !errors.Is(err, engine.ErrFolder) || made.ID != 0 {
			t.Errorf("a folder that is not there: whale %d, %v", made.ID, err)
		}
		if made, _, err := w.BeginWhale(ctx, engine.Beginning{Key: "k3", Text: "看看", Folders: []string{w.Dir}}); !errors.Is(err, engine.ErrOwnFolder) || made.ID != 0 {
			t.Errorf("a folder of the application: whale %d, %v", made.ID, err)
		}
		if all, err := w.Whales(ctx, true); err != nil || len(all) != 2 {
			t.Errorf("there are %d whales, %v", len(all), err)
		}
	})
}

// The main whale looks after the user from the start, one from before that as
// well, and what the user makes of it stays.
func TestTheMainWhaleLooksAfterTheUser(t *testing.T) {
	goal := ""
	const said = "日常的事不漏，没想好放哪的事也有着落"
	enginetest.Run(t, func(w *enginetest.World) {
		if got := whaleNow(w, 1); got.Duty != "" {
			t.Fatalf("before there were goals for it: %+v", got)
		}
		goal = said
		w.Restart()
		if got := whaleNow(w, 1); got.Duty != said || got.DutyByUser {
			t.Errorf("after the update %+v", got)
		}
		w.Say(1, "你好")
		contains(t, "what it knows of itself", w.Dsh.Resident(1), "> "+said, "It has no end")
		// What it is there for says nothing of a job, and would pass for one.
		w.StartTask(1, "整理发票", func(turn *enginetest.Turn) { turn.Done("好了") })
		w.Sleep(10 * time.Second)
		for _, p := range w.Dsh.Prompts() {
			lacks(t, "a prompt", p.Text, "for this goal of the user")
		}
		for _, mine := range []string{"家里的事", ""} {
			w.Must(w.UpdateWhale(ctx, 1, engine.WhaleUpdate{Duty: &mine}))
			w.Restart()
			if got := whaleNow(w, 1); got.Duty != mine || !got.DutyByUser {
				t.Errorf("the user made it %q, after a restart it is %+v", mine, got)
			}
		}
	}, func(c *engine.Config) { c.FirstWhale, c.FirstGoal = "小鲸", goal })
}
