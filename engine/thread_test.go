package engine_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

var asideKey int

// aside sends a message of the user in the thread under another one.
func aside(w *enginetest.World, root int64, text string) engine.Message {
	w.T.Helper()
	asideKey++
	m, err := w.SendInThread(ctx, root, engine.Outgoing{Key: fmt.Sprintf("aside-%d", asideKey), Text: text})
	w.Must(err)
	return m
}

// lastSession gives the session that was last written to.
func lastSession(w *enginetest.World) string {
	w.T.Helper()
	all := w.Dsh.Prompts()
	if len(all) == 0 {
		w.T.Fatal("nothing was sent")
	}
	return all[len(all)-1].Session
}

func threadLines(t *testing.T, w *enginetest.World, root int64, want ...string) {
	t.Helper()
	ms, err := w.ThreadMessages(ctx, root, 0, 1000)
	w.Must(err)
	var got []string
	for _, m := range ms {
		got = append(got, enginetest.Line(m))
	}
	if !slices.Equal(got, want) {
		t.Errorf("thread:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// replyTo gives the answer of the whale after a message.
func replyTo(w *enginetest.World, m engine.Message) engine.Message {
	w.T.Helper()
	ms, err := w.MessagesAfter(ctx, m.WhaleID, m.ID, 10)
	w.Must(err)
	for _, x := range ms {
		if x.Kind == whale.KindWhale {
			return x
		}
	}
	w.T.Fatal("no answer")
	return engine.Message{}
}

// It must never happen that what is said in a thread gets into the chat, or
// what the chat goes on to say into the thread.
func TestAThreadAndTheChatDoNotHearEachOther(t *testing.T) {
	for _, forks := range []bool{true, false} {
		t.Run(fmt.Sprintf("forks %t", forks), func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, says("先说甲方案"), says("再说乙方案"))
				w.Say(id, "有哪些办法")
				second := w.Say(id, "还有呢")
				root := replyTo(w, second)
				chatSession := lastSession(w)
				w.Dsh.Play(id, says("后来说丙方案"))
				w.Say(id, "主里后来的话")

				if !forks {
					w.Dsh.Do(func(f *enginetest.Faults) { f.Fork = []error{errors.New("no fork")} })
					w.Logged()
				}
				w.Dsh.Play(id, says("串里答的话"))
				aside(w, root.ID, "串里问的话")
				threadSession := lastSession(w)
				knows := w.Dsh.Knows(threadSession)
				contains(t, "the thread", knows, "先说甲方案", "乙方案", "有哪些办法", "串里问的话")
				lacks(t, "the thread", knows, "后来", "丙方案")
				if threadSession == chatSession {
					t.Fatal("the thread is in the session of the chat")
				}

				// Both go on, are renewed, and still do not hear each other.
				w.Say(id, "主里再说")
				aside(w, root.ID, "串里再说")
				for _, s := range []string{chatSession, threadSession} {
					w.Forget(s)
				}
				w.Restart()
				w.Logged()
				w.Say(id, "接着聊")
				contains(t, "the chat is brought up to date", lastTold(w, id), "主里再说")
				lacks(t, "the chat", w.Dsh.Knows(lastSession(w)), "串里")
				w.Must(w.ClearHead(ctx, id))
				w.Say(id, "换个脑子")
				lacks(t, "the chat after a fresh start", w.Dsh.Knows(lastSession(w)), "串里")
				aside(w, root.ID, "串里还在")
				knows = w.Dsh.Knows(lastSession(w))
				contains(t, "the thread is brought up to date", knows, "串里问的话", "串里答的话", "乙方案")
				lacks(t, "the thread", knows, "后来", "丙方案", "主里", "接着聊", "note to self")
				lacks(t, "the chat as it shows", strings.Join(w.Lines(id), "\n"), "串里")
			})
		})
	}
}

// The first message is what the thread is under, also in the middle of a turn
// that went on to say more.
func TestAThreadBeginsAtItsMessage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Say("第一步想好了")
			turn.Settle("第一步想好了")
			turn.Use("bash", `{"command":"ls"}`, "列出来的秘密")
			turn.Say("第二步也好了")
		})
		root := replyTo(w, w.Say(id, "分两步"))
		if root.Text != "第一步想好了" {
			t.Fatalf("root: %q", root.Text)
		}
		aside(w, root.ID, "第一步为什么")
		knows := w.Dsh.Knows(lastSession(w))
		contains(t, "the thread", knows, "你好", "分两步", "第一步想好了")
		lacks(t, "the thread", knows, "第二步", "秘密")

		// Nothing is told twice that the session has already.
		if n := strings.Count(w.Dsh.Prompts()[len(w.Dsh.Prompts())-1].Text, "你好"); n != 0 {
			t.Errorf("what the fork has is told %d times more", n)
		}
	})
}

// A message the whale had not read when its turn failed is not in the session
// at that place, so the thread has to be told of it.
func TestAThreadIsToldWhatTheChatHadNotRead(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Pause(time.Minute)
			turn.Say("答到一半")
			turn.Settle("答到一半")
			turn.Fail(engine.ServerError, "500")
		})
		first := w.Say(id, "先问一句")
		w.Say(id, "插一句话")
		w.Sleep(2 * time.Minute)
		aside(w, replyTo(w, first).ID, "串里问")
		contains(t, "the thread", w.Dsh.Knows(lastSession(w)), "先问一句", "插一句话", "答到一半")
	})
}

func TestAThreadShowsUnderItsMessage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "写个标题")
		if th, err := w.Thread(ctx, root.ID); err != nil || th.Replies != 0 || th.Status.State != engine.Idle {
			t.Errorf("before: %+v, %v", th, err)
		}
		w.Events()
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Say("短", "一点")
			turn.Pause(time.Minute)
			turn.Settle("短一点")
		})
		aside(w, root.ID, "再短些")
		th, err := w.Thread(ctx, root.ID)
		w.Must(err)
		if th.Status.State != engine.Thinking {
			t.Errorf("while it answers: %+v", th.Status)
		}
		main := w.State(id)
		if s := status(w, id); main != engine.Done || s.Threads != engine.Thinking {
			t.Errorf("the chat: %+v", s)
		}
		w.Sleep(2 * time.Minute)
		th, err = w.Thread(ctx, root.ID)
		w.Must(err)
		if th.Replies != 2 || th.Unread != 1 || th.LastText != "短一点" || th.LastKind != whale.KindWhale || th.Status.State != engine.Done {
			t.Errorf("after: %+v", th)
		}
		all, err := w.Threads(ctx, id)
		w.Must(err)
		if len(all) != 1 || all[0].RootID != root.ID {
			t.Errorf("threads: %+v", all)
		}
		threadLines(t, w, root.ID, "user sent: 再短些", "whale done: 短一点")
		var grew, seen bool
		for _, e := range w.Events() {
			grew = grew || e.Kind == engine.ReplyGrew && e.ThreadID == root.ID
			seen = seen || e.Kind == engine.ThreadChanged && e.Thread.RootID == root.ID && e.Thread.LastText == "短一点"
			if e.Message != nil && e.Message.ThreadID != e.ThreadID {
				t.Errorf("message %d of thread %d comes as of %d", e.Message.ID, e.Message.ThreadID, e.ThreadID)
			}
		}
		if !grew || !seen {
			t.Errorf("events: grew %t, thread changed %t", grew, seen)
		}
		ws, err := w.Whales(ctx, true)
		w.Must(err)
		if ws[0].UnreadInThreads != 1 {
			t.Errorf("unread in threads: %d", ws[0].UnreadInThreads)
		}
		w.Must(w.MarkThreadRead(ctx, root.ID, th.LastID))
		if th, _ = w.Thread(ctx, root.ID); th.Unread != 0 || th.Status.State != engine.Idle {
			t.Errorf("once read: %+v", th)
		}
	})
}

func status(w *enginetest.World, id int64) engine.Status {
	w.T.Helper()
	ws, err := w.Whales(ctx, true)
	w.Must(err)
	for _, x := range ws {
		if x.ID == id {
			return x.Status
		}
	}
	return engine.Status{}
}

func TestWhereNoThreadCanBe(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		in := aside(w, root.ID, "问一句")
		task := w.StartTask(id, "归发票", func(turn *enginetest.Turn) { turn.Hang() })
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Say("写到一半"); turn.Pause(time.Minute) })
		w.Say(id, "写长点")
		all, err := w.Messages(ctx, id, 0, 1)
		w.Must(err)
		for what, c := range map[string]struct {
			id   int64
			want error
		}{
			"in a thread": {in.ID, engine.ErrNoThread}, "the card of a task": {task.CardID, engine.ErrNoThread},
			"being written": {all[0].ID, engine.ErrRootUnfinished}, "none": {9999, whale.ErrMessageNotFound},
		} {
			if _, err := w.SendInThread(ctx, c.id, engine.Outgoing{Key: what, Text: "x"}); !errors.Is(err, c.want) {
				t.Errorf("%s: %v", what, err)
			}
		}
		w.Must(w.StopTask(ctx, task.ID))
		w.Sleep(2 * time.Minute)
	})
}

// It must never happen that an approval of a thread shows or counts in the chat
// or with another whale.
func TestAThreadAsksInTheThread(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		root := w.Say(id, "清理一下")
		ran := 0
		rm := func(turn *enginetest.Turn) {
			if turn.Do("bash", `{"command":"rm -r build"}`, "清掉旧的") {
				ran++
			}
			turn.Say("好了")
		}
		w.Dsh.Play(id, rm)
		aside(w, root.ID, "把 build 删掉")
		a := w.Waits()
		if a.ThreadID != root.ID || a.WhaleID != id {
			t.Errorf("the request: %+v", a)
		}
		m, err := w.Message(ctx, a.MessageID)
		w.Must(err)
		if m.ThreadID != root.ID || strings.Contains(strings.Join(w.Lines(id), "\n"), "清掉旧的") {
			t.Errorf("its card is in thread %d, the chat: %q", m.ThreadID, w.Lines(id))
		}
		if s := status(w, id); s.State == engine.Waiting || s.Threads != engine.Waiting {
			t.Errorf("the chat: %+v", s)
		}
		if r, err := w.Busy(ctx); err != nil || len(r.Reasons) != 1 || r.Reasons[0].ThreadID != root.ID || !r.Reasons[0].ForUser {
			t.Errorf("busy with %+v, %v", r, err)
		}
		// Stopping the chat, or a crash of what it does, is no answer.
		w.Must(w.Stop(ctx, id))
		w.Must(w.Approve(ctx, a.ID))
		if ran != 1 {
			t.Error("a yes did not get through")
		}

		// A yes that came too late counts in the thread that asked, and nowhere
		// else.
		w.Dsh.Play(id, rm)
		aside(w, root.ID, "再删一次")
		late := w.Waits()
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		w.Dsh.Play(id, rm)
		w.Must(w.Approve(ctx, late.ID))
		if ran != 2 {
			t.Errorf("ran %d times, want the late yes to count", ran)
		}
		if ws, _ := w.Waiting(ctx); len(ws) != 0 {
			t.Errorf("asked again: %+v", ws)
		}
		w.Dsh.Play(id, rm)
		aside(w, root.ID, "第三次")
		lateAgain := w.Waits()
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Say("先等等") })
		w.Must(w.Approve(ctx, lateAgain.ID))
		for _, x := range []int64{id, other} {
			w.Dsh.Play(x, rm)
			w.Say(x, "删 build")
			w.Must(w.Deny(ctx, w.Waits().ID)) // it had to ask
		}
		if ran != 2 {
			t.Errorf("the yes of the thread counted elsewhere: ran %d times", ran)
		}
	})
}

func TestAThreadIsStoppedByItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Pause(time.Minute); turn.Say("主里答完") })
		w.Say(id, "主里问")
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Use("bash", `{"command":"ls"}`, ""); turn.Hang() })
		aside(w, root.ID, "串里问")
		if s := status(w, id); s.State != engine.Thinking || s.Threads != engine.Thinking {
			t.Errorf("both at once: %+v", s)
		}
		w.Must(w.StopThread(ctx, root.ID))
		threadLines(t, w, root.ID, "user sent: 串里问", "tool done: bash ls", "notice stopped: 已停 (did bash: ls)")
		w.Sleep(2 * time.Minute)
		if got := w.Lines(id); got[len(got)-1] != "whale done: 主里答完" {
			t.Errorf("the chat: %q", got)
		}
	})
}

func TestAThreadIsCutOffAndGoesOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		hangs := func(turn *enginetest.Turn) { turn.Say("写到一半"); turn.Hang() }
		w.Dsh.Play(id, hangs)
		aside(w, root.ID, "串里问")
		w.Kill()
		threadLines(t, w, root.ID, "user sent: 串里问", "whale stopped: 写到一半", "notice cut_off: 刚才断了，没做完。说一声就接着来")
		if th, _ := w.Thread(ctx, root.ID); th.Status.State != engine.Blocked {
			t.Errorf("status: %+v", th.Status)
		}
		if got := strings.Join(w.Lines(id), "\n"); strings.Contains(got, "cut_off") {
			t.Errorf("the chat was not cut off:\n%s", got)
		}
		w.Dsh.Play(id, says("接上了"))
		aside(w, root.ID, "接着说")
		knows := w.Dsh.Knows(lastSession(w))
		contains(t, "the thread", knows, "串里问", "接着说")
		w.Dsh.Play(id, hangs)
		aside(w, root.ID, "又问")
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		ms, err := w.ThreadMessages(ctx, root.ID, 0, 1)
		w.Must(err)
		if ms[0].Notice == nil || ms[0].Notice.Kind != engine.NoticeCutOff {
			t.Errorf("after a crash: %s", enginetest.Line(ms[0]))
		}
	})
}

func TestThreadsAreBooked(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		booked := func() (n int64) {
			w.Must(w.DB.QueryRow(`SELECT coalesce(sum(input + output), 0) FROM spend WHERE whale_id = ? AND attended = 1`, id).Scan(&n))
			return n
		}
		before := booked()
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Spend(1000, 200, 1200, 100_000) })
		aside(w, root.ID, "串里问")
		if got := booked() - before; got != 1200 {
			t.Errorf("booked %d", got)
		}
	})
}

// Memories are the same everywhere, so each side hears what the other changed.
func TestMemoriesAreSharedWithThreads(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		aside(w, root.ID, "开个头")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("memory_write", remember("爱喝茶", "我爱喝茶", nil))
		})
		aside(w, root.ID, "我爱喝茶")
		if got := strings.Join(w.Lines(id), "\n"); strings.Contains(got, "爱喝茶") {
			t.Errorf("the line of the memory is in the chat:\n%s", got)
		}
		ms, err := w.ThreadMessages(ctx, root.ID, 0, 10)
		w.Must(err)
		i := slices.IndexFunc(ms, func(m engine.Message) bool { return m.Notice != nil && m.Notice.Memory != nil })
		if i < 0 {
			t.Fatal("no line of the memory in the thread")
		}
		aside(w, root.ID, "好")
		lacks(t, "the thread knows what it did", lastTold(w, id), "爱喝茶")
		w.Say(id, "在吗")
		contains(t, "the chat is told", lastTold(w, id), "爱喝茶", "by you, in a thread")

		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("memory_write", remember("养猫", "我养猫", nil))
		})
		w.Say(id, "我养猫")
		aside(w, root.ID, "在吗")
		contains(t, "the thread is told", lastTold(w, id), "养猫", "by you, in the chat")
		if got := strings.Join(w.Lines(id), "\n"); !strings.Contains(got, "养猫") {
			t.Errorf("no line in the chat:\n%s", got)
		}

		w.Must(w.UndoMemory(ctx, ms[i].ID))
		for _, m := range memories(t, w, id) {
			if m.Content == "爱喝茶" {
				t.Error("still remembered")
			}
		}
	})
}

// What a whale looks up is bound by the same wall.
func TestHistoryKeepsThreadsApart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		early := w.Say(id, "茶叶的事先放放")
		root := w.Say(id, "你好")
		later := w.Say(id, "茶叶后来买了")
		mine := aside(w, root.ID, "茶叶在串里说")
		look := func(send func(), tool string, in args) string {
			t.Helper()
			var got string
			w.Dsh.Play(id, func(turn *enginetest.Turn) { got, _ = turn.Ours(tool, in) })
			send()
			return got
		}
		main, thread := func() { w.Say(id, "找找") }, func() { aside(w, root.ID, "找找") }

		got := look(main, "history_search", args{"query": "茶叶"})
		contains(t, "the chat finds", got, "先放放", "后来买了")
		lacks(t, "the chat finds", got, "串里")
		got = look(thread, "history_search", args{"query": "茶叶"})
		contains(t, "the thread finds", got, "先放放", "串里")
		lacks(t, "the thread finds", got, "后来")

		contains(t, "the chat reads", look(main, "history_read", args{"id": mine.ID}), "no message")
		contains(t, "the thread reads", look(thread, "history_read", args{"id": later.ID}), "no message")
		got = look(thread, "history_read", args{"id": early.ID, "around": 10})
		contains(t, "around an early one", got, "先放放", "你好")
		lacks(t, "around an early one", got, "后来", "找找")
		contains(t, "the thread reads itself", look(thread, "history_read", args{"id": mine.ID}), "串里说")
	})
}

// Two calls at the same moment are told apart by what they say, and when they
// say the same nothing is done rather than in the wrong place.
func TestCallsAtTheSameMomentAreNotMixedUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		propose := func(name string) enginetest.Scene {
			return func(turn *enginetest.Turn) {
				turn.Call("mcp__mywhale__whale_propose", `{"duty":"x","name":"另外一头"}`)
				turn.Pause(time.Second)
				turn.Ours("whale_propose", args{"name": name, "duty": "x"})
			}
		}
		w.Dsh.Play(id, propose("主里提的"), propose("串里提的"))
		w.Say(id, "主里")
		aside(w, root.ID, "串里")
		w.Sleep(time.Minute)
		all, err := w.Waiting(ctx)
		w.Must(err)
		if len(all) != 2 {
			t.Fatalf("%d cards", len(all))
		}
		for _, a := range all {
			if want := strings.Contains(string(a.Args), "串里提的"); want != (a.ThreadID == root.ID) {
				t.Errorf("%s is in thread %d", a.Args, a.ThreadID)
			}
		}

		answers := make(chan string, 2)
		same := func(turn *enginetest.Turn) {
			call := turn.Call("mcp__mywhale__folder_request", `{"path":"/tmp","reason":"x"}`)
			turn.Pause(5 * time.Second)
			answer, _ := turn.Ours("folder_request", args{"path": "/tmp", "reason": "x"})
			turn.Pause(5 * time.Second)
			turn.Return(call, "")
			answers <- answer
		}
		w.Dsh.Play(id, same, same)
		w.Say(id, "主里")
		aside(w, root.ID, "串里")
		w.Sleep(time.Minute)
		for range 2 {
			contains(t, "an answer that cannot be placed", <-answers, "cannot tell which conversation")
		}
	})
}

func TestWhatAThreadLeavesToTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		root := w.Say(id, "你好")
		file := filepath.Join(t.TempDir(), "标题.md")
		w.Must(os.WriteFile(file, []byte("x"), 0o600))
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			for tool, in := range map[string]args{
				"task_start":     {"title": "x", "brief": "x"},
				"whale_ask":      {"whale_id": other, "message": "x"},
				"routine_create": {"title": "x", "prompt": "x", "cron": "0 9 * * *"},
			} {
				answer, refused := turn.Ours(tool, in)
				if !refused {
					t.Errorf("%s went through: %s", tool, answer)
				}
				contains(t, tool, answer, "main chat")
			}
			if answer, refused := turn.Ours("present", args{"paths": []string{file}, "note": "标题在这里"}); refused {
				t.Error(answer)
			}
			if answer, refused := turn.Ours("skill_draft", draftOf("先列要点")); refused {
				t.Error(answer)
			}
		})
		aside(w, root.ID, "都试试")
		a := w.Waits()
		if a.ThreadID != root.ID {
			t.Errorf("the draft: %+v", a)
		}
		lacks(t, "the chat", strings.Join(w.Lines(id), "\n"), "files", "周报")
		// The card is still there after a restart, and the answer goes to the
		// thread.
		w.Restart()
		w.Must(w.Approve(ctx, w.Waits().ID))
		w.Say(id, "在吗")
		lacks(t, "the chat is told", lastTold(w, id), "skill")
		aside(w, root.ID, "在吗")
		contains(t, "the thread is told", lastTold(w, id), "agreed to the skill")
	})
}

// A request that waits in a thread is no matter of the chat.
func TestWhatAThreadWaitsForStaysThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Ours("whale_propose", args{"name": "串里那头", "duty": "x"}) })
		aside(w, root.ID, "提一头")
		w.Must(w.ClearHead(ctx, id))
		w.Say(id, "还有什么没办")
		lacks(t, "the chat is told", lastTold(w, id), "whale_propose")
		contains(t, "the chat is new", lastTold(w, id), "context was renewed")
	})
}

func TestAThreadLetsItsSessionGo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		aside(w, root.ID, "串里问")
		s := lastSession(w)
		if !slices.Contains(w.Dsh.Open(), s) {
			t.Fatal("not open")
		}
		w.Sleep(time.Hour)
		if slices.Contains(w.Dsh.Open(), s) {
			t.Error("still open after an hour")
		}
		aside(w, root.ID, "串里再问")
		if lastSession(w) != s {
			t.Error("the session was not taken up again")
		}
	})
}

// A thread has no rounds of tidying up. One that gets full is compacted, and one
// that needs a new session gets it, and both are told again what was said.
func TestAThreadKeepsItsWordsWhenItsSessionChanges(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Spend(1000, 10, 90_000, 100_000)
			turn.Say("串里满了")
		})
		aside(w, root.ID, "串里头一句")
		w.Sleep(time.Minute)
		if _, n := w.Dsh.Counts(); n != 1 {
			t.Errorf("compacted %d times", n)
		}
		aside(w, root.ID, "串里第二句")
		contains(t, "after the compaction", lastTold(w, id), "This is a thread", "串里头一句", "串里满了")
		s := lastSession(w)
		duty := "改管账"
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Duty: &duty}))
		w.Sleep(5 * time.Second)
		aside(w, root.ID, "串里第三句")
		if lastSession(w) == s {
			t.Error("still the session of the old persona")
		}
		contains(t, "in the new session", lastTold(w, id), "串里头一句", "串里第二句")
		all, err := w.Tidies(ctx, id, 10)
		w.Must(err)
		for _, x := range all {
			if strings.Contains(x.Handoff, "串里") {
				t.Errorf("a note about the thread: %+v", x)
			}
		}
	})
}

func TestAWhaleGoesWithItsThreads(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		id := w.NewWhale("阿白", "")
		root := w.Say(id, "你好")
		w.Dsh.Play(id, func(turn *enginetest.Turn) { turn.Say("写"); turn.Hang() })
		aside(w, root.ID, "串里问")
		w.Must(w.DeleteWhale(ctx, id))
		w.Sleep(5 * time.Second)
		if _, err := w.SendInThread(ctx, root.ID, engine.Outgoing{Key: "x", Text: "x"}); !errors.Is(err, whale.ErrMessageNotFound) {
			t.Errorf("in a thread that is gone: %v", err)
		}
		for _, table := range []string{"engine_thread", "engine_mark", "engine_news", "messages"} {
			var n int
			w.Must(w.DB.QueryRow(`SELECT count(*) FROM ` + table + fmt.Sprintf(` WHERE whale_id = %d`, id)).Scan(&n))
			if n != 0 {
				t.Errorf("%d rows left in %s", n, table)
			}
		}
		if r, err := w.Busy(ctx); err != nil || r.Busy {
			t.Errorf("busy with %+v, %v", r, err)
		}
	})
}

func TestTheLastMessageOfAThreadIsRewrittenThere(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		root := w.Say(id, "你好")
		m := aside(w, root.ID, "写错了")
		w.Dsh.Do(func(f *enginetest.Faults) { f.Send = []error{errors.New("x")} })
		better, err := w.Rewrite(ctx, m.ID, engine.Outgoing{Key: "better", Text: "写对了"})
		w.Must(err)
		w.Logged()
		if better.ThreadID != root.ID || better.Amends != m.ID {
			t.Errorf("rewritten: %+v", better)
		}
		w.Must(w.Retry(ctx, better.ID))
		contains(t, "it is sent again, to the thread", w.Dsh.Knows(lastSession(w)), "写错了", "写对了", "takes its place")
		lacks(t, "the chat", strings.Join(w.Lines(id), "\n"), "写")
	})
}
