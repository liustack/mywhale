package engine_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/spend"
	"github.com/liustack/mywhale/whale"
)

const window = 1_000_000

// fill is a turn that leaves the session this full.
func fill(context int64) enginetest.Scene {
	return func(t *enginetest.Turn) {
		t.Say("嗯")
		t.Spend(1000, 100, context, window)
	}
}

func tidies(t *testing.T, w *enginetest.World, id int64) []engine.Tidy {
	t.Helper()
	all, err := w.Tidies(ctx, id, 10)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// sessions gives the session of each message in the chat of a whale.
func sessions(w *enginetest.World, id int64) (out []string) {
	for _, p := range w.Dsh.Chat(id) {
		out = append(out, p.Session)
	}
	return out
}

func TestAFullSessionIsTidiedAndCompacted(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, fill(150_000))
		w.Say(id, "周报用中文")
		if n := len(tidies(t, w, id)); n != 0 {
			t.Fatalf("tidied at 150k of 200k")
		}
		w.Dsh.PlayTidy(func(t *enginetest.Turn) {
			t.Say("先看看")
			t.Ours("memory_write", remember("周报用中文", "周报用中文", nil))
			t.Say("未完成：周报差", "第三节")
		})
		w.Dsh.Play(id, fill(200_000))
		w.Say(id, "写周报")
		w.Sleep(time.Minute)
		if _, compacts := w.Dsh.Counts(); compacts != 1 {
			t.Fatalf("compacted %d times, want 1", compacts)
		}
		// The user sees nothing of it, neither the round nor what it saved.
		lines(t, w, id, "user sent: 周报用中文", "whale done: 嗯", "user sent: 写周报", "whale done: 嗯")
		all := tidies(t, w, id)
		if len(all) != 1 || all[0].Outcome != "done" || all[0].Cause != "full" || all[0].Handoff != "未完成：周报差第三节" ||
			len(all[0].Changes) != 1 || all[0].Changes[0].Content != "周报用中文" {
			t.Fatalf("the record says %+v", all)
		}

		w.Say(id, "接着写")
		p := w.Dsh.Chat(id)
		contains(t, "the message after", p[2].Text, "context was renewed", "未完成：周报差第三节", "> 周报用中文", "> 写周报")
		if p[2].Session != p[1].Session {
			t.Error("compaction must not change the session")
		}
		w.Say(id, "好")
		if got := w.Dsh.Chat(id)[3].Text; got != "好" {
			t.Errorf("brought up to date twice: %q", got)
		}

		w.Must(w.UndoTidy(ctx, id, all[0].ID))
		if ms := memories(t, w, id); len(ms) != 0 {
			t.Errorf("after undoing the round: %+v", ms)
		}
	})
}

func TestTheShareOfTheWindowCountsWhenItIsLess(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Spend(1, 1, 60_000, 100_000) })
		w.Say(id, "你好")
		w.Sleep(time.Minute)
		if _, compacts := w.Dsh.Counts(); compacts != 1 {
			t.Errorf("compacted %d times at 60%% of a small window, want 1", compacts)
		}
	})
}

func TestWhatCompactionCannotShrinkIsLeftAlone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for range 4 {
			w.Dsh.Play(id, fill(210_000))
			w.Say(id, "嗯")
			w.Sleep(time.Minute)
		}
		if _, compacts := w.Dsh.Counts(); compacts != 1 {
			t.Errorf("compacted %d times for a session that stays full, want 1", compacts)
		}
	})
}

func TestTidyingWaitsForAPauseAndMessagesWaitForIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Pause(10 * time.Second); t.Say("交接") })
		w.Dsh.Play(id, fill(300_000), func(t *enginetest.Turn) { t.Say("来了") })
		w.Say(id, "一")
		state(t, w, id, engine.Done)
		w.Say(id, "二")
		lines(t, w, id, "user sent: 一", "whale done: 嗯", "user sending: 二")
		state(t, w, id, engine.Thinking)
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 一", "whale done: 嗯", "user sent: 二", "whale done: 来了")
	})
}

func TestARoundThatFailsDoesNotCompactRightAway(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		w.Dsh.Play(id, fill(300_000), fill(310_000))
		w.Say(id, "一")
		if _, compacts := w.Dsh.Counts(); compacts != 0 || tidies(t, w, id)[0].Outcome != "failed" {
			t.Errorf("compacted %d times after a round that saved nothing", compacts)
		}
		w.Say(id, "二")
		w.Sleep(time.Minute)
		if _, compacts := w.Dsh.Counts(); compacts != 1 {
			t.Errorf("compacted %d times after two failed rounds, want 1", compacts)
		}
	})
}

func TestARoundThatAsksForSomethingIsRefused(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := true
		w.Dsh.PlayTidy(func(t *enginetest.Turn) {
			ran = t.Do("bash", rm, "顺手清理")
			t.Question(engine.Question{ID: "a", Text: "?"})
			t.Say("交接")
		})
		w.Dsh.Play(id, fill(300_000))
		w.Say(id, "一")
		w.Sleep(time.Minute)
		if waiting, _ := w.Waiting(ctx); ran || len(waiting) != 0 {
			t.Errorf("ran: %v, waiting: %+v", ran, waiting)
		}
	})
}

func TestARoundThatHangsIsStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Hang() })
		w.Dsh.Play(id, fill(300_000))
		w.Say(id, "一")
		w.Say(id, "二")
		w.Sleep(10 * time.Minute)
		lines(t, w, id, "user sent: 一", "whale done: 嗯", "user sent: 二", "whale done: ok")
	})
}

func TestCompactionByDshIsMadeUpFor(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Compact()
			p := t.Steered()
			t.Say(fmt.Sprint(strings.Contains(p.Text, "context was renewed") && strings.Contains(p.Text, "> 约定：先问再删")))
		})
		w.Say(id, "约定：先问再删")
		w.Say(id, "还记得吗") // steered into the same turn
		w.Sleep(time.Minute)
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "whale done: true")
		if all := tidies(t, w, id); len(all) != 1 || all[0].Cause != "compacted" {
			t.Errorf("rounds: %+v, want one to make up for it", all)
		}
		if _, compacts := w.Dsh.Counts(); compacts != 0 {
			t.Error("compacted once more")
		}
	})
}

func TestANewSessionIsBroughtUpToDate(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "约定：先问再删")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Say("没做完：发票") })
		w.Must(w.ClearHead(ctx, id))
		w.Settle()
		// Something of a long task still waits for the user.
		r, err := approval.NewStore(w.DB, time.Now).Open(ctx, approval.New{WhaleID: id, TaskID: 7, Kind: approval.KindApproval, Tool: "bash", Args: []byte(rm), Detail: []byte(rm), Summary: "清理"})
		w.Must(err)
		w.Say(id, "接着")
		s := sessions(w, id)
		if s[0] == s[1] {
			t.Fatal("the session is the old one")
		}
		contains(t, "the first message", w.Dsh.Chat(id)[1].Text, "没做完：发票", "> 约定：先问再删", "waiting for the user's approval for your long task #7: bash rm -r build. 清理")
		lines(t, w, id, "user sent: 约定：先问再删", "whale done: ok", "user sent: 接着", "whale done: ok")
		_, err = approval.NewStore(w.DB, time.Now).Cancel(ctx, r.ID)
		w.Must(err)
	})
}

func TestTheVeryFirstMessageHasNothingInFront(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		if got := w.Dsh.Chat(id)[0].Text; got != "你好" {
			t.Errorf("dsh got %q", got)
		}
	})
}

func TestARestartKeepsTheSession(t *testing.T) {
	for name, again := range map[string]func(*enginetest.World){"quit": (*enginetest.World).Restart, "power cut": (*enginetest.World).Kill} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Say(id, "约定：先问再删")
				before := sessions(w, id)[0]
				again(w)
				w.Say(id, "还在吗")
				if p := w.Dsh.Chat(id)[0]; p.Session != before || p.Text != "还在吗" {
					t.Errorf("the message went to %s as %q, want %s", p.Session, p.Text, before)
				}
				lines(t, w, id, "user sent: 约定：先问再删", "whale done: ok", "user sent: 还在吗", "whale done: ok")
			})
		})
	}
}

func TestASessionThatIsLostIsReplaced(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "约定：先问再删")
		before := sessions(w, id)[0]
		w.Forget(before)
		w.Restart()
		w.Say(id, "还在吗")
		p := w.Dsh.Chat(id)[0]
		if p.Session == before {
			t.Error("still the lost session")
		}
		contains(t, "the first message", p.Text, "> 约定：先问再删", "还在吗")
		w.Logged()
	})
}

// It must never take a restart or a new session: every whale gets its name and
// its duty after the first answer.
func TestANewNameAndDutyGoOnInTheSameSession(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		other := w.NewWhale("小蓝", "")
		c := connect(w, ledger(w.Servers.Up("ledger", "", "read")), false)
		w.Must(w.SetConnectorForWhale(ctx, c.ID, other, true))
		w.Sleep(3 * time.Second)
		w.Say(other, "在吗")
		wantPlug(t, "before", plug(w, other, "ledger"), engine.ConnectorReady, "read")
		starts := len(w.Dsh.Starts())
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") })
		w.Say(other, "干活")

		made, err := w.CreateWhale(ctx, engine.NewWhale{Name: "阿白"})
		w.Must(err)
		id := made.ID
		w.Say(id, "你好")
		w.Sleep(5 * time.Second)
		lacks(t, "resident at first", w.Dsh.Resident(id), "管发票")
		name, duty := "发票", "管发票"
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Name: &name, Duty: &duty}))
		w.Say(id, "你管什么")
		contains(t, "resident after it", w.Dsh.Resident(id), "The codename of your goal is 发票.", "in the user's words:\n> 管发票")
		if s := sessions(w, id); len(s) != 2 || s[0] != s[1] || len(tidies(t, w, id)) != 0 {
			t.Errorf("sessions %v and %d rounds, want one session and none", s, len(tidies(t, w, id)))
		}
		if p := w.Dsh.Chat(id)[1]; p.Text != "你管什么" {
			t.Errorf("the message went out as %q", p.Text)
		}
		wantPlug(t, "after", plug(w, other, "ledger"), engine.ConnectorReady, "read")
		w.Sleep(time.Hour)
		lines(t, w, other, "user sent: 在吗", "whale done: ok", "user sent: 干活", "whale done: 完了")
		if n := len(w.Dsh.Starts()); n != starts {
			t.Errorf("dsh was started %d times more", n-starts)
		}
	})
}

// It must not answer to its old name without anybody knowing why.
func TestANewNameIsToldInTheMessageWhenDshCannotBeGivenIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "你好")
		name := "阿蓝"
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Name: &name}))
		w.Dsh.Do(func(f *enginetest.Faults) { f.SetResident = []error{os.ErrPermission} })
		w.Say(id, "你叫什么")
		w.Say(id, "还有呢")
		p := w.Dsh.Chat(id)
		contains(t, "the first message after it", p[1].Text, "Your name is 阿蓝.")
		lacks(t, "the one after that", p[2].Text, "阿蓝")
		contains(t, "resident", w.Dsh.Resident(id), "Your name is 阿蓝.")
		w.Logged()
	})
}

func TestAnotherMainWhaleTakesANewSession(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(id, "你好")
		w.Must(w.SetPrimary(ctx, other))
		w.Sleep(5 * time.Second)
		starts := w.Dsh.Starts()
		lacks(t, "the persona", starts[len(starts)-1].Presets[0].Persona, "main whale")
		w.Say(id, "你管什么")
		t.Log(w.Lines(id), sessions(w, id), lastTold(w, id))
		if s := sessions(w, id); len(s) < 2 || s[0] == s[1] {
			t.Error("the session is the one with the old persona")
		}
		if all := tidies(t, w, id); len(all) != 1 || all[0].Cause != "persona changed" || all[0].Outcome != "done" {
			t.Errorf("rounds: %+v", all)
		}
	})
}

// dsh gives a session a new persona only once it is started again. Until the
// others let it, the whale is told in a message.
func TestANewPersonaIsToldWhileOthersAreBusy(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(id, "你好")
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Hour) })
		w.Say(other, "干活")
		w.Must(w.SetPrimary(ctx, id))
		w.Say(id, "你管什么")
		w.Say(id, "还有呢")
		p := w.Dsh.Chat(id)
		contains(t, "the first message after it", p[1].Text, "You are the main whale")
		lacks(t, "the one after that", p[2].Text, "You are the main whale")
		w.Sleep(2 * time.Hour)
		w.Say(id, "现在呢")
		if s := sessions(w, id); s[0] != s[2] || s[2] == s[3] {
			t.Errorf("sessions: %v, want a new one once dsh has the persona", s)
		}
	})
}

func TestErrorsInARowTakeANewSession(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		broken := func(t *enginetest.Turn) { t.Fail(engine.ModelError, "bad request") }
		w.Dsh.PlayTidy(broken) // the session is spoilt, so this fails too
		w.Dsh.Play(id, broken, broken, broken)
		for range 4 {
			w.Say(id, "在吗")
		}
		s := sessions(w, id)
		if s[0] != s[2] || s[2] == s[3] {
			t.Errorf("sessions: %v, want a new one after the third error", s)
		}
	})
}

func TestErrorsWithSuccessInBetweenDoNotAddUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		broken := func(t *enginetest.Turn) { t.Fail(engine.ModelError, "bad request") }
		fine := func(t *enginetest.Turn) { t.Say("ok") }
		w.Dsh.Play(id, broken, broken, fine, broken, fine)
		for range 5 {
			w.Say(id, "在吗")
		}
		if s := sessions(w, id); s[0] != s[4] {
			t.Errorf("sessions: %v, want one", s)
		}
	})
}

func TestASessionLostWhileRunningIsReplaced(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "约定：先问再删")
		w.Dsh.Do(func(f *enginetest.Faults) { f.Send = []error{engine.ErrNoSession} })
		w.Say(id, "还在吗")
		p := w.Dsh.Chat(id)
		if len(p) != 2 || p[0].Session == p[1].Session {
			t.Fatalf("messages: %+v, want the second in a new session", p)
		}
		contains(t, "the message", p[1].Text, "> 约定：先问再删", "还在吗")
	})
}

func TestARestartAfterACompactionStillBringsItUpToDate(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, fill(300_000))
		w.Say(id, "约定：先问再删")
		w.Sleep(time.Minute)
		w.Restart()
		w.Say(id, "还记得吗")
		contains(t, "the message", w.Dsh.Chat(id)[0].Text, "context was renewed", "> 约定：先问再删")
	})
}

func TestACompactionOfDshThatFailedNeedsNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.FailToCompact(); t.Say("嗯") })
		w.Say(id, "一")
		w.Say(id, "二")
		if got := w.Dsh.Chat(id)[1].Text; got != "二" || len(tidies(t, w, id)) != 0 {
			t.Errorf("dsh got %q, %d rounds", got, len(tidies(t, w, id)))
		}
	})
}

func TestTroubleOnTheWayIsNoReasonForANewSession(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for range 5 {
			w.Dsh.Play(id, func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
			w.Say(id, "在吗")
		}
		if s := sessions(w, id); s[0] != s[4] {
			t.Errorf("sessions: %v", s)
		}
	})
}

func TestAnOldSessionIsReplacedWhenAtRest(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("等"); t.Pause(15 * 24 * time.Hour); t.Say("完了") })
		w.Say(id, "等两周")
		w.Sleep(14*24*time.Hour + time.Hour)
		if n := len(tidies(t, w, id)); n != 0 {
			t.Fatal("replaced in the middle of a turn")
		}
		w.Sleep(24 * time.Hour)
		if all := tidies(t, w, id); len(all) != 1 || all[0].Cause != "too old" {
			t.Fatalf("rounds: %+v", all)
		}
		w.Say(id, "回来了")
		t.Log(w.Lines(id), sessions(w, id), lastTold(w, id))
		if s := sessions(w, id); len(s) < 2 || s[0] == s[1] {
			t.Error("the session is the old one")
		}
	})
}

func TestASessionIsNotReplacedWhileTheUserIsAsked(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理")
		w.Must(w.ClearHead(ctx, id))
		if len(tidies(t, w, id)) != 0 {
			t.Error("tidied up while a request was pending")
		}
		w.Must(w.Approve(ctx, w.Waits().ID))
		if ran != 1 || len(tidies(t, w, id)) != 1 {
			t.Errorf("ran %d times, %d rounds, want 1 and 1", ran, len(tidies(t, w, id)))
		}
	})
}

func TestSpendingIsRecordedAsWatchedOrNot(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Say("交接"); t.Spend(30, 3, 1000, window) })
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Spend(10, 1, 100, window)
			t.Spend(20, 2, 300_000, window)
		})
		w.Say(id, "一")
		w.Sleep(time.Minute)
		books := spend.NewStore(w.DB, time.Now)
		day, err := books.WhaleDay(ctx, id, time.Now(), time.UTC)
		w.Must(err)
		alone, err := books.UnattendedDay(ctx, time.Now(), time.UTC)
		w.Must(err)
		// The compaction of the fake costs 500 and 50.
		if day != (spend.Total{Input: 560, Output: 56}) || alone != (spend.Total{Input: 530, Output: 53}) {
			t.Errorf("in all %+v, unwatched %+v", day, alone)
		}
		var asTurn, asTidy int64
		w.Must(w.DB.QueryRow(`SELECT sum(input) FILTER (WHERE kind = 'turn'), sum(input) FILTER (WHERE kind = 'compaction') FROM spend`).Scan(&asTurn, &asTidy))
		if asTurn != 30 || asTidy != 530 {
			t.Errorf("%d for turns and %d for keeping order, want 30 and 530", asTurn, asTidy)
		}
		g, ok, err := whale.NewStore(w.DB, time.Now).CurrentSegment(ctx, id)
		w.Must(err)
		if !ok || g.UsedTokens != 1000 || g.WindowTokens != window {
			t.Errorf("the session is recorded as %+v", g)
		}
	})
}

func TestUnwatchedSpendingStopsAtItsLimit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		steps := 0
		w.Dsh.PlayTidy(func(t *enginetest.Turn) {
			for {
				t.Spend(60, 0, 1000, window)
				steps++
				t.Pause(time.Second)
			}
		})
		w.Dsh.Play(id, fill(300_000), fill(300_000))
		w.Say(id, "一")
		w.Sleep(time.Minute)
		if steps != 2 {
			t.Errorf("%d steps of 60 with a limit of 100, want 2", steps)
		}
		// The next round does not even begin. What the user does goes on.
		w.Say(id, "二")
		w.Sleep(time.Minute)
		if all := tidies(t, w, id); steps != 2 || all[0].Outcome != "skipped" {
			t.Errorf("%d steps, the last round: %+v", steps, all[0])
		}
		w.Say(id, "三")
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "user sent: 三\nwhale done: ok")
	}, func(c *engine.Config) { c.DayTokens = 100 })
}

// Compacting is a big call as well, and would take what was not saved.
func TestNothingIsCompactedWhenThereIsNothingLeftToTidyWith(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 100, Task: 1000, Run: 100}))
		w.StartTask(id, "查", func(t *enginetest.Turn) { t.Spend(120, 0, 100, window); t.Done("x") })
		w.Sleep(time.Minute)
		w.Dsh.Play(id, fill(200_000), fill(210_000), fill(220_000), fill(230_000))
		for n, text := range []string{"一", "二", "三"} {
			w.Say(id, text)
			w.Sleep(time.Minute)
			if _, compacts := w.Dsh.Counts(); compacts != 0 || tidies(t, w, id)[0].Outcome != "skipped" {
				t.Errorf("after %d messages compacted %d times, %+v", n+1, compacts, tidies(t, w, id)[0])
			}
		}
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1000, Task: 1000, Run: 100}))
		w.Say(id, "四")
		w.Sleep(time.Minute)
		if _, compacts := w.Dsh.Counts(); compacts != 1 || tidies(t, w, id)[0].Outcome != "done" {
			t.Errorf("with room again compacted %d times, %+v", compacts, tidies(t, w, id)[0])
		}
	})
}

func TestATurnNobodyAskedForStopsAtTheLimitToo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.Begin(id, func(t *enginetest.Turn) {
			t.Say("命令跑完了")
			t.Spend(200, 0, 1000, window)
			t.Pause(time.Second)
			t.Use("bash", `{"command":"ls"}`, "")
		})
		w.Sleep(time.Minute)
		got := strings.Join(w.Lines(id), "\n")
		contains(t, "conversation", got, "命令跑完了", "notice over_limit")
		lacks(t, "conversation", got, "bash")
	}, func(c *engine.Config) { c.DayTokens = 100 })
}

func TestTheLimitDoesNotCutOffAChatThatDshCompacts(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 100, Task: 1000, Run: 100}))
		w.StartTask(id, "查", func(t *enginetest.Turn) { t.Spend(120, 0, 100, window); t.Done("x") })
		w.Sleep(time.Minute)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Spend(10, 10, 100, window)
			t.Say("前半")
			t.Bill(engine.Used{Input: 50, Output: 5, Compaction: true})
			t.Pause(time.Second)
			t.Say("后半")
		})
		before, err := w.SpentToday(ctx)
		w.Must(err)
		w.Say(id, "聊")
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "whale done: 后半")
		after, err := w.SpentToday(ctx)
		w.Must(err)
		if n := after.Used - before.Used; n != 55 {
			t.Errorf("%d more counts as unwatched, want the 55 of the compaction", n)
		}
	})
}

func TestNoNewSessionCanBeHad(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.NewSession = []error{errors.New("disk full")} })
		w.Say(id, "你好")
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "user failed: 你好", "notice failed")
		w.Logged()
	})
}

func TestWhatIsSavedAfterARoundIsNoPartOfIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.PlayTidy(func(t *enginetest.Turn) {
			t.Ours("memory_write", args{"kind": "fact", "content": "整理时记的"})
			t.Say("交接")
		})
		w.Dsh.Play(id, fill(300_000), func(t *enginetest.Turn) {
			t.Ours("memory_write", args{"kind": "fact", "content": "后来记的"})
		})
		w.Say(id, "一")
		w.Sleep(time.Minute)
		w.Say(id, "二")
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "后来记的")
		w.Must(w.UndoTidy(ctx, id, tidies(t, w, id)[0].ID))
		if ms := memories(t, w, id); len(ms) != 1 || ms[0].Content != "后来记的" {
			t.Errorf("after undoing the round: %+v", ms)
		}
	})
}

// A card that lapsed with dsh is still on the screen, and can be approved. A new
// session, which never saw it, has to know what is on it.
func TestANewSessionKnowsTheCardThatLapsed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		a := w.Waits()
		w.Forget(sessions(w, id)[0])
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		w.Say(id, "刚才要我批的是什么")
		const line = "- waiting for the user's approval, on a card that lapsed and that they can still approve: bash rm -r build. 清掉旧的产物\n"
		contains(t, "what it is told", lastTold(w, id), "context was renewed", line)
		w.Logged() // that the session could not be resumed

		// Once it is approved, the whale is told of that, and it is not open.
		w.Must(w.Approve(ctx, a.ID))
		w.Settle()
		w.Must(w.ClearHead(ctx, id))
		w.Say(id, "还有什么没批")
		if got := lastTold(w, id); strings.Contains(got, "a card that lapsed") {
			t.Errorf("still listed after it was approved:\n%s", got)
		}
	})
}
