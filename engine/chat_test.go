package engine_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

var ctx = context.Background()

func lines(t *testing.T, w *enginetest.World, whaleID int64, want ...string) {
	t.Helper()
	if got := w.Lines(whaleID); !reflect.DeepEqual(got, want) {
		t.Errorf("conversation:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func state(t *testing.T, w *enginetest.World, whaleID int64, want engine.WhaleState) {
	t.Helper()
	if got := w.State(whaleID); got != want {
		t.Errorf("state is %s, want %s", got, want)
	}
}

func contains(t *testing.T, what, got string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(got, s) {
			t.Errorf("%s lacks %q:\n%s", what, s, got)
		}
	}
}

func lacks(t *testing.T, what, got string, not ...string) {
	t.Helper()
	for _, s := range not {
		if strings.Contains(got, s) {
			t.Errorf("%s should not have %q:\n%s", what, s, got)
		}
	}
}

func TestAMessageIsAnswered(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Think("想一想")
			t.Say("你", "好")
		})
		w.Events()
		m := w.Say(id, "在吗")
		if m.State != whale.StateSending {
			t.Errorf("Send returned the message as %q, want sending", m.State)
		}
		lines(t, w, id, "user sent: 在吗", "whale done: 你好")

		var got []string
		for _, e := range w.Events() {
			switch e.Kind {
			case engine.MessageAdded, engine.MessageChanged:
				got = append(got, string(e.Kind)+" "+enginetest.Line(*e.Message))
			case engine.ReplyGrew, engine.ThoughtGrew:
				got = append(got, string(e.Kind)+" "+e.Text)
			}
		}
		if got[0] != "message_added user sending: 在吗" {
			t.Errorf("the message has to show at once as being sent, first event is %q", got[0])
		}
		// Whether dsh confirms before it starts to talk is up to it.
		rest := strings.Join(got[1:], "\n")
		contains(t, "events", rest, "message_changed user sent: 在吗", "thought_grew 想一想", "message_added whale streaming: 你", "reply_grew 好", "message_changed whale done: 你好")
		if p := w.Dsh.Chat(id); len(p) != 1 || p[0].Text != "在吗" || p[0].Mode != engine.Queue {
			t.Errorf("dsh got %+v", p)
		}
	})
}

func TestTheSameKeyAddsNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		o := engine.Outgoing{Key: "k", Text: "你好"}
		first, err := w.Send(ctx, id, o)
		w.Must(err)
		again, err := w.Send(ctx, id, o)
		w.Must(err)
		if again.ID != first.ID {
			t.Errorf("the second send made message %d, want %d again", again.ID, first.ID)
		}
		lines(t, w, id, "user sent: 你好", "whale done: ok")
		if n := len(w.Dsh.Chat(id)); n != 1 {
			t.Errorf("dsh got %d messages, want 1", n)
		}
	})
}

func TestAMessageWithoutKeyOrContentIsRefused(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if _, err := w.Send(ctx, id, engine.Outgoing{Text: "x"}); !errors.Is(err, engine.ErrNoKey) {
			t.Errorf("without a key: %v", err)
		}
		if _, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: " \n"}); !errors.Is(err, engine.ErrEmpty) {
			t.Errorf("empty: %v", err)
		}
		if _, err := w.Send(ctx, 99, engine.Outgoing{Key: "k", Text: "x"}); !errors.Is(err, whale.ErrWhaleNotFound) {
			t.Errorf("no such whale: %v", err)
		}
	})
}

func TestAFailedMessageIsRetriedWithTheSameNumber(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		// The first time dsh takes the message but the answer is lost.
		w.Dsh.Do(func(f *enginetest.Faults) { f.Send = []error{errors.New("refused")} })
		m := w.Say(id, "你好")
		lines(t, w, id, "user failed: 你好")
		w.Must(w.Retry(ctx, m.ID))
		lines(t, w, id, "user sent: 你好", "whale done: ok")
		if err := w.Retry(ctx, m.ID); !errors.Is(err, whale.ErrBadState) {
			t.Errorf("retrying what was sent: %v", err)
		}
		w.Logged()
	})
}

func TestAMessageTakenDespiteAnErrorIsNotSentTwice(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) {
			f.SendLost, f.TurnLags = []error{errors.New("connection reset")}, time.Second
		})
		m := w.Say(id, "你好")
		lines(t, w, id, "user failed: 你好")
		w.Must(w.Retry(ctx, m.ID))
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 你好", "whale done: ok")
		if p := w.Dsh.Chat(id); len(p) != 1 || p[0].RequestID == "" {
			t.Errorf("dsh took %d messages, want 1", len(p))
		}
		w.Logged()
	})
}

func TestAnAnsweredMessageIsNotCalledFailed(t *testing.T) {
	for name, lag := range map[string]func(*enginetest.Faults){
		"the error comes before the turn": func(f *enginetest.Faults) { f.TurnLags = time.Second },
		"the turn comes before the error": func(f *enginetest.Faults) { f.LostLags = time.Second },
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Do(func(f *enginetest.Faults) { f.SendLost = []error{errors.New("connection reset")}; lag(f) })
				w.Say(id, "你好")
				w.Sleep(time.Minute)
				lines(t, w, id, "user sent: 你好", "whale done: ok")
				w.Logged()
			})
		})
	}
}

func TestWhalesDoNotWaitForEachOther(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Call("bash", `{"command":"sleep 100"}`); t.Hang() })
		w.Say(a, "跑个长的")
		w.Say(b, "你呢")
		lines(t, w, b, "user sent: 你呢", "whale done: ok")
		state(t, w, a, engine.Working)
	})
}

func TestAReplyIsSavedWhileItIsWritten(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("一")
			t.Pause(time.Second)
			t.Say("二", "三")
			t.Hang()
		})
		w.Say(id, "数数")
		body := func() (s string) {
			t.Helper()
			if err := w.DB.QueryRow(`SELECT body FROM messages WHERE kind = 'whale'`).Scan(&s); err != nil {
				t.Fatal(err)
			}
			return s
		}
		w.Sleep(time.Second)
		if got := body(); got != "一" {
			t.Errorf("saved %q before the interval is over, want 一", got)
		}
		// Whoever reads the conversation sees all of it all the same.
		lines(t, w, id, "user sent: 数数", "whale streaming: 一二三")
		w.Sleep(200 * time.Millisecond)
		if got := body(); got != "一二三" {
			t.Errorf("saved %q after the interval, want 一二三", got)
		}
	}, func(c *engine.Config) { c.SaveEvery = 200 * time.Millisecond })
}

func TestAMessageDuringATurnJoinsIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("开始")
			t.Use("bash", `{"command":"ls"}`, "a.txt")
			p := t.Steered()
			t.Say("收到：" + p.Text)
		})
		w.Say(id, "列一下")
		w.Say(id, "顺便数数")
		lines(t, w, id, "user sent: 列一下", "whale done: 开始", "tool done: bash ls = a.txt", "user sent: 顺便数数", "whale done: 收到：顺便数数")
		p := w.Dsh.Chat(id)
		if len(p) != 2 || p[1].Mode != engine.Steer || p[0].Session != p[1].Session {
			t.Errorf("dsh got %+v, want the second message steered into the turn", p)
		}
	})
}

func TestAMessageTooLateForTheTurnIsAnsweredNext(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("快写完了"); t.Pause(time.Second) }, func(t *enginetest.Turn) { t.Say("看到了") })
		w.Say(id, "写")
		w.Say(id, "等等")
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 写", "whale done: 快写完了", "user sent: 等等", "whale done: 看到了")
		state(t, w, id, engine.Done)
	})
}

func TestAToolTellsHowLongItTook(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			call := t.Call("bash", `{"command":"make"}`)
			t.Pause(3 * time.Second)
			t.Return(call, "ok")
			call = t.Call("bash", rm)
			t.Pause(time.Second)
			t.Ask(call, "bash", "清掉旧的产物")
			t.Pause(2 * time.Second)
			t.Return(call, "done")
			t.Call("bash", `{"command":"sleep"}`)
			t.Hang()
		})
		w.Say(id, "编译")
		w.Sleep(time.Hour)
		w.Must(w.Approve(ctx, w.Waits().ID))
		w.Sleep(time.Minute)
		took := func() (out []time.Duration) {
			ms, err := w.Messages(ctx, id, 0, 50)
			w.Must(err)
			for _, m := range ms {
				if m.Tool != nil {
					out = append(out, m.Tool.Took)
				}
			}
			return out
		}
		if got := took(); !slices.Equal(got, []time.Duration{3 * time.Second, 2 * time.Second, 0}) {
			t.Errorf("took %v", got)
		}
	})
}

func TestToolActivityShowsWhileItRuns(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			call := t.Call("bash", `{"command":"make\n check"}`)
			t.Pause(time.Minute)
			t.Return(call, "ok")
			t.Say("过了")
		})
		w.Say(id, "跑测试")
		lines(t, w, id, "user sent: 跑测试", "tool streaming: bash make check")
		if s := w.State(id); s != engine.Working {
			t.Errorf("state is %s, want working", s)
		}
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 跑测试", "tool done: bash make check = ok", "whale done: 过了")
	})
}

func TestARetriedStepIsWrittenOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("半句")
			t.Drop()
			t.Say("整", "x")
			t.Settle("整句")
		})
		w.Say(id, "说")
		lines(t, w, id, "user sent: 说", "whale done: 整句")
	})
}

func TestADroppedStepLeavesNothingBehind(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("半句"); t.Drop(); t.Say("整", "句") })
		w.Events()
		w.Say(id, "说")
		lines(t, w, id, "user sent: 说", "whale done: 整句")
		for _, e := range w.Events() {
			if e.Kind == engine.ReplyGrew && e.Text == "整" && e.From != 0 {
				t.Errorf("the new text starts at %d, want 0", e.From)
			}
		}
	})
}

func TestALongReplyIsNotSavedAtEveryWord(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		_, err := w.DB.Exec(`CREATE TABLE saves (n); CREATE TRIGGER saved AFTER UPDATE OF body ON messages WHEN new.kind = 'whale' BEGIN INSERT INTO saves VALUES (1); END`)
		w.Must(err)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			for range 100 {
				t.Say("字")
				t.Pause(10 * time.Millisecond)
			}
		})
		w.Say(id, "写")
		w.Sleep(time.Minute)
		var n int
		w.Must(w.DB.QueryRow(`SELECT count(*) FROM saves`).Scan(&n))
		if n < 3 || n > 5 {
			t.Errorf("saved %d times in a second, want about one in 300 ms", n)
		}
	})
}

func TestLongOutputIsCut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Use("bash", `{"command":"cat big"}`, strings.Repeat("长", 100_000)) })
		w.Say(id, "看看")
		ms, err := w.Messages(ctx, id, 0, 1)
		w.Must(err)
		if n := len([]rune(ms[0].Tool.Output)); n < 1000 || n > 5000 {
			t.Errorf("kept %d characters", n)
		}
	})
}

func TestTheOrderOfTheTurnIsTheOrderOfTheConversation(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		sub := w.Subscribe()
		defer sub.Close()
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("a", "b", "c")
			t.Use("read", `{"file_path":"/x"}`, "")
			t.Say("d")
		})
		w.Say(id, "走")
		// Built from events alone, the conversation is the same as when read.
		text := map[int64]string{}
		var order []int64
		for _, e := range w.Events() {
			switch e.Kind {
			case engine.MessageAdded:
				order = append(order, e.MessageID)
				text[e.MessageID] = e.Message.Text
			case engine.MessageChanged:
				text[e.MessageID] = e.Message.Text
			case engine.ReplyGrew:
				if len(text[e.MessageID]) != e.From {
					t.Errorf("a piece starts at %d, but %d bytes are there", e.From, len(text[e.MessageID]))
				}
				text[e.MessageID] += e.Text
			}
		}
		ms, err := w.Messages(ctx, id, 0, 100)
		w.Must(err)
		if len(ms) != len(order) {
			t.Fatalf("%d messages were announced, %d are there", len(order), len(ms))
		}
		for i, m := range ms {
			if m.ID != order[i] || m.Text != text[m.ID] {
				t.Errorf("message %d is %q, the events gave %d %q", m.ID, m.Text, order[i], text[order[i]])
			}
		}
	})
}

func TestRewritingTheLastMessage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("好的，订周五"); t.Hang() }, func(t *enginetest.Turn) { t.Say("改成周六") })
		m := w.Say(id, "订周五的票")
		fixed, err := w.Rewrite(ctx, m.ID, engine.Outgoing{Key: "fix", Text: "订周六的票"})
		w.Must(err)
		if fixed.Amends != m.ID {
			t.Errorf("the new message amends %d, want %d", fixed.Amends, m.ID)
		}
		old, err := w.Message(ctx, m.ID)
		w.Must(err)
		if old.AmendedBy != fixed.ID {
			t.Errorf("the old message is amended by %d, want %d", old.AmendedBy, fixed.ID)
		}
		got := w.Lines(id)
		contains(t, "conversation", strings.Join(got, "\n"), "whale stopped: 好的，订周五", "user sent: 订周六的票", "whale done: 改成周六")
		p := w.Dsh.Chat(id)
		contains(t, "the second prompt", p[1].Text, "rewrote their last message", "订周六的票")
		if stops, _ := w.Dsh.Counts(); stops != 1 {
			t.Errorf("stopped %d times, want 1", stops)
		}
		if _, err := w.Rewrite(ctx, m.ID, engine.Outgoing{Key: "late", Text: "x"}); !errors.Is(err, engine.ErrNotLast) {
			t.Errorf("rewriting an older message: %v", err)
		}
	})
}
