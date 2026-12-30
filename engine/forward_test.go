package engine_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func forwards(whaleID int64, words string) enginetest.Scene {
	return func(t *enginetest.Turn) {
		if answer, refused := t.Ours("whale_ask", args{"whale_id": whaleID, "message": words, "forward": true}); refused {
			t.Say("没转发：" + answer)
			return
		}
		t.Say("转发过去了")
	}
}

// linesOf counts the lines of a chat that begin with s.
func linesOf(w *enginetest.World, id int64, s string) (n int) {
	for _, l := range w.Lines(id) {
		if strings.HasPrefix(l, s) {
			n++
		}
	}
	return n
}

// What the user said in the wrong place goes over in their words, and is
// answered over there. It is done once it is there: the one it was said to does
// not wait for the answer.
func TestAWhaleForwardsWhatTheUserSaid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		const words = "上个月房租交了 3200"
		w.Dsh.Play(a, forwards(b, words))
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("记进三月的账了") })
		w.Say(a, "对了，"+words+"，帮我记一下")
		w.Sleep(time.Minute)
		contains(t, "before the answer, the line under the reply", chat(w, a), "whale done: 转发过去了\nforward done: "+words)
		contains(t, "before the answer over there", chat(w, b), "forward done: "+words)
		lacks(t, "before the answer over there", chat(w, b), "记进三月的账了")
		w.Sleep(2 * time.Hour)

		told := w.Dsh.Chat(b)
		if len(told) != 1 {
			t.Fatalf("the other one was told %d times", len(told))
		}
		contains(t, "what it is told", told[0].Text, "小蓝", "> "+words, "the user")
		lacks(t, "what it is told", told[0].Text, "not from the user", "goes back to it")
		contains(t, "the one it belongs to", chat(w, b), "forward done: "+words, "whale done: 记进三月的账了")
		if n := linesOf(w, a, "forward "); n != 1 {
			t.Errorf("%d lines of it where it was said, want one:\n%s", n, chat(w, a))
		}
		if n := linesOf(w, b, "forward "); n != 1 {
			t.Errorf("%d lines of it where it went, want one:\n%s", n, chat(w, b))
		}
		lacks(t, "the one it was said to", chat(w, a), "记进三月的账了")
		if n := len(w.Dsh.Chat(a)); n != 1 {
			t.Errorf("the one it was said to was told %d times, want only the user's message", n)
		}
		ms, err := w.Messages(ctx, b, 0, 100)
		w.Must(err)
		if h := ms[0].Handoff; h == nil || !h.Forward || h.From.ID != a || h.To.ID != b || h.Text != words {
			t.Errorf("handoff %+v", h)
		}
	})
}

// How the turn goes over there is told over there, as for anything said there.
func TestAForwardThatFailsOverThereStaysThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.Dsh.Play(a, forwards(b, "房租交了"))
		w.Dsh.Play(b, long)
		w.Say(a, "房租交了")
		w.Sleep(time.Minute)
		w.Must(w.Stop(ctx, b))
		w.Sleep(time.Minute)
		contains(t, "the one it was said to", chat(w, a), "forward done: 房租交了")
		if n := len(w.Dsh.Chat(a)); n != 1 {
			t.Errorf("the one it was said to was told %d times, want only the user's message", n)
		}
	})
}

// Whatever the whale makes of it, only words the user said go over.
func TestOnlyTheUsersWordsAreForwarded(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.Dsh.Play(a, forwards(b, "用户说房租是三千二"))
		w.Say(a, "上个月房租交了 3200")
		w.Sleep(time.Minute)
		contains(t, "the one it was said to", chat(w, a), "没转发", "exactly")
		if n := len(w.Dsh.Chat(b)); n != 0 {
			t.Errorf("the other one was told %d times", n)
		}
		lacks(t, "the one it belongs to", chat(w, b), "forward")
	})
}

func TestALongTaskForwardsNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		var answer string
		w.StartTask(a, "记账", func(t *enginetest.Turn) {
			answer, _ = t.Ours("whale_ask", args{"whale_id": b, "message": "记账", "forward": true, "task_id": t.Task()})
			t.Done("好了")
		})
		w.Sleep(time.Hour)
		contains(t, "the task", answer, "long task")
		if n := len(w.Dsh.Chat(b)); n != 0 {
			t.Errorf("the other one was told %d times", n)
		}
	})
}

// A whale that is not sure asks first. Words of the user from before the
// question still go over once they say yes.
func TestAWhaleForwardsOnceTheUserSaysYes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("东京", "三月底去东京五天")
		const words = "酒店要能洗衣服"
		w.Dsh.Play(a, says("转到东京那里吗？"), forwards(b, words))
		w.Dsh.Play(b, says("记下了，按这个挑"))
		w.Say(a, words)
		w.Sleep(time.Minute)
		if n := len(w.Dsh.Chat(b)); n != 0 {
			t.Fatalf("it went over before the user said yes")
		}
		w.Say(a, "转吧")
		w.Sleep(5 * time.Minute)
		contains(t, "the one it belongs to", chat(w, b), "forward done: "+words, "whale done: 记下了，按这个挑")
		contains(t, "the one it was said to", chat(w, a), "whale done: 转到东京那里吗？", "forward done: "+words)
	})
}

// What keeps a forward from getting there leaves no line in either chat. The
// one it was said to hears the reason from the tool, in the same turn, and no
// more after.
func TestAForwardThatDoesNotGetThere(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(w *enginetest.World, b int64)
		want string
	}{
		"stopped":  {func(w *enginetest.World, b int64) { w.Dsh.Play(b, long); w.Say(b, "排行程"); w.Must(w.Stop(ctx, b)) }, "the user had stopped that whale"},
		"archived": {func(w *enginetest.World, b int64) { w.Must(w.WrapUp(ctx, b, false)) }, "the user has archived that whale"},
		"deleted":  {func(w *enginetest.World, b int64) { w.Must(w.DeleteWhale(ctx, b)) }, "there is no such whale"},
		"broken": {func(w *enginetest.World, b int64) {
			w.Dsh.Sicken(b, "bash is missing", false)
			w.Say(b, "排行程")
			w.Logged()
		}, "Nothing was forwarded to whale 东京之行"},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				a, b := w.NewWhale("小蓝", ""), w.NewWhale("东京之行", "三月底去东京五天")
				c.do(w, b)
				before := len(w.Dsh.Chat(b))
				var answer string
				w.Dsh.Play(a, func(t *enginetest.Turn) {
					answer, _ = t.Ours("whale_ask", args{"whale_id": b, "message": "酒店要能洗衣服", "forward": true})
					t.Say("没能转发")
				})
				w.Say(a, "酒店要能洗衣服")
				w.Sleep(5 * time.Minute)
				w.Logged()
				contains(t, "the tool", answer, c.want)
				contains(t, "the tool", answer, "here instead")
				if n := linesOf(w, a, "forward "); n != 0 {
					t.Errorf("%d lines of it where it was said:\n%s", n, chat(w, a))
				}
				if n := len(w.Dsh.Chat(a)); n != 1 {
					t.Errorf("the one it was said to was told %d times, want only the user's message", n)
				}
				if name == "deleted" {
					return
				}
				if n := linesOf(w, b, "forward "); n != 0 {
					t.Errorf("%d lines of it where it was to go:\n%s", n, chat(w, b))
				}
				if n := len(w.Dsh.Chat(b)); n != before {
					t.Errorf("the one it was to go to was told %d times more", n-before)
				}
			})
		})
	}
}

// The user is right there when they say it, so what it costs over there is
// spent with them watching, and the limit for nobody watching does not stop it.
func TestAForwardIsSpentWithTheUserThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
		w.StartTask(a, "大活", func(t *enginetest.Turn) { t.Spend(100, 0, 1, window) })
		w.Sleep(time.Hour)
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 50, Task: 1000, Run: 1000}))
		before, err := w.SpentToday(ctx)
		w.Must(err)
		w.Dsh.Play(a, forwards(b, "房租交了"))
		w.Dsh.Play(b, func(t *enginetest.Turn) { t.Spend(7, 0, 1, window); t.Say("记上了") })
		w.Say(a, "房租交了")
		w.Sleep(5 * time.Minute)
		contains(t, "the one it belongs to", chat(w, b), "forward done: 房租交了", "whale done: 记上了")
		after, err := w.SpentToday(ctx)
		w.Must(err)
		if after.Used != before.Used {
			t.Errorf("%d tokens counted as unwatched, want %d", after.Used, before.Used)
		}
	})
}

// Each whale has the others in view, one line each, so that it can tell where
// something belongs without being asked to look. One that is archived is left
// out, and the line follows a new name.
func TestAWhaleHasTheOtherGoalsInView(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		books, tokyo := w.NewWhale("每月对账", "每个月 5 号前把账对上"), w.NewWhale("东京之行", "三月底去东京五天")
		w.Say(books, "在吗")
		got := w.Dsh.Resident(books)
		contains(t, "the whale of the books", got, "## Other whales", fmt.Sprintf("- #%d 东京之行: 三月底去东京五天\n", tokyo),
			fmt.Sprintf("- #%d 小鲸, the main whale", main), fmt.Sprintf("forward it to 小鲸 (#%d)", main))
		lacks(t, "the whale of the books", got, "- #"+fmt.Sprint(books)+" ")
		w.Say(main, "在吗")
		contains(t, "the main whale", w.Dsh.Resident(main), fmt.Sprintf("- #%d 每月对账: 每个月 5 号前把账对上\n", books))
		lacks(t, "the main whale", w.Dsh.Resident(main), "forward it to 小鲸")
		name := "大阪出差"
		w.Must(w.UpdateWhale(ctx, tokyo, engine.WhaleUpdate{Name: &name}))
		w.Say(books, "改名了")
		contains(t, "after a new name", w.Dsh.Resident(books), fmt.Sprintf("- #%d 大阪出差: ", tokyo))
		w.Must(w.WrapUp(ctx, tokyo, false))
		w.Say(books, "归档了")
		lacks(t, "after it is archived", w.Dsh.Resident(books), "大阪出差", "东京")
	})
}

// What the user gave with what is passed on goes along, as it does to a whale
// they agreed to: a copy of what was kept for the one it was said to, into the
// folder of the other, and the rest where it is. A request that is not a
// forward takes it too.
func TestTheFilesOfTheUserGoAlong(t *testing.T) {
	for _, forward := range []bool{true, false} {
		t.Run(fmt.Sprint("forward ", forward), func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "管账")
				kept := inbox(w, a)
				w.Must(os.MkdirAll(kept, 0o700))
				bill := filepath.Join(kept, "房租.pdf")
				w.Must(os.WriteFile(bill, []byte("pdf"), 0o600))
				folder := t.TempDir()
				const words = "上个月房租交了 3200"
				w.Dsh.Play(a, func(turn *enginetest.Turn) {
					if answer, refused := turn.Ours("whale_ask", args{"whale_id": b, "message": words, "forward": forward}); refused {
						t.Errorf("refused: %s", answer)
					}
				})
				w.Dsh.Play(b, func(t *enginetest.Turn) { t.Say("记进三月的账了") })
				_, err := w.Send(ctx, a, engine.Outgoing{Key: "k", Text: words + "，帮我记一下", Attachments: []engine.Attachment{
					{Path: bill, Name: "房租.pdf", MIME: "application/pdf", Size: 3},
					{Path: folder, Name: filepath.Base(folder), MIME: engine.FolderMIME},
				}})
				w.Must(err)
				w.Sleep(time.Minute)
				told := w.Dsh.Chat(b)
				if len(told) != 1 {
					t.Fatalf("the other one was told %d times", len(told))
				}
				copied := filepath.Join(inbox(w, b), "房租.pdf")
				if len(told[0].Attachments) != 1 || told[0].Attachments[0].Path != copied {
					t.Errorf("the other one was given %+v", told[0].Attachments)
				}
				if got, err := os.ReadFile(copied); err != nil || string(got) != "pdf" {
					t.Errorf("the copy: %q, %v", got, err)
				}
				contains(t, "what the other one is told", told[0].Text, folder)
				ms, err := w.Messages(ctx, b, 0, 50)
				w.Must(err)
				var on []engine.Attachment
				for _, m := range ms {
					if m.Handoff != nil {
						on = m.Attachments
					}
				}
				if len(on) != 2 || on[0].Path != copied || on[1].Path != folder {
					t.Errorf("the line over there has %+v", on)
				}
			})
		})
	}
}
