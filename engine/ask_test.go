package engine_test

import (
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

const rm = `{"command":"rm -r build"}`

// asker plays a whale that wants to run rm, and notes whether it did.
func asker(ran *int) enginetest.Scene {
	return func(t *enginetest.Turn) {
		if t.Do("bash", rm, "清掉旧的产物") {
			*ran++
			t.Say("删了")
		} else {
			t.Say("没删")
		}
	}
}

// Whoever hears of a card and asks what waits for the user is told where the
// card is. Nothing tells him again.
func TestACardIsKnownWhenItIsToldOf(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ask := make(chan struct{})
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			<-ask
			t.Ask("", "bash", "清掉旧的产物")
		})
		w.Say(id, "清理一下")
		sub := w.Subscribe()
		defer sub.Close()

		release := sub.Hold()
		close(ask)
		var card int64
		for card == 0 {
			ms, err := w.Messages(ctx, id, 0, 1)
			if err != nil {
				t.Error(err)
				break
			}
			if len(ms) == 1 && ms[0].Ask != nil {
				card = ms[0].ID
			}
			runtime.Gosched()
		}
		// It is in the chat, and the engine stands still telling so.
		var got int64
		for i := 0; i < 5000 && got == 0; i++ {
			got = w.Waits().MessageID
		}
		release()
		if got != card {
			t.Errorf("the card waits at message %d, want %d", got, card)
		}
	})
}

func TestNothingRunsBeforeTheUserApproves(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		// No amount of time decides it.
		w.Sleep(72 * time.Hour)
		a := w.Waits()
		if ran != 0 || a.Status != approval.Pending {
			t.Fatalf("ran %d times, the request is %s: want it to wait", ran, a.Status)
		}
		if string(a.Args) != rm || a.Unseen || a.Text != "清掉旧的产物" || a.Tool != "bash" || a.MessageID == 0 {
			t.Errorf("the card shows %+v", a)
		}
		state(t, w, id, engine.Waiting)

		w.Must(w.Approve(ctx, a.ID))
		if ran != 1 {
			t.Errorf("ran %d times after approval, want 1", ran)
		}
		lines(t, w, id, "user sent: 清理一下", "tool done: bash rm -r build = done", "approval allowed: 清掉旧的产物", "whale done: 删了")
		if err := w.Approve(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("approving twice: %v", err)
		}
		if err := w.Deny(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("denying after approving: %v", err)
		}
	})
}

func TestADeniedActionDoesNotRun(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		w.Must(w.Deny(ctx, w.Waits().ID))
		if ran != 0 {
			t.Error("it ran although the user said no")
		}
		lines(t, w, id, "user sent: 清理一下", "tool done: bash rm -r build = Error: the user refused", "approval denied: 清掉旧的产物", "whale done: 没删")
	})
}

func TestAnActionThatCannotBeSeenSaysSo(t *testing.T) {
	for name, args := range map[string]string{"no call": "", "ambiguous": `{"command":"ls","command":"rm -rf ~"}`} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, func(t *enginetest.Turn) {
					call := "unknown"
					if args != "" {
						call = t.Call("bash", args)
					}
					t.Ask(call, "bash", "")
				})
				w.Say(id, "做")
				a := w.Waits()
				if !a.Unseen || a.Args != nil {
					t.Errorf("the card shows %+v, want it to say that the action cannot be seen", a)
				}
				w.Must(w.Deny(ctx, a.ID))
			})
		})
	}
}

func TestAQuestionWaitsForItsAnswers(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var got []engine.Answer
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Question(
				engine.Question{ID: "color", Header: "颜色", Text: "红还是蓝", Choices: []engine.Choice{{Label: "红", Detail: "像火"}, {Label: "蓝"}}},
				engine.Question{ID: "name", Text: "叫什么"},
			)
			t.Say("好")
		})
		w.Say(id, "帮我选")
		asks, err := w.Waiting(ctx)
		w.Must(err)
		if len(asks) != 2 || asks[0].Text != "红还是蓝" || len(asks[0].Choices) != 2 || asks[0].Choices[0].Detail != "像火" || asks[1].Choices != nil {
			t.Fatalf("waiting: %+v", asks)
		}
		w.Must(w.Answer(ctx, asks[1].ID, "小明"))
		if got != nil {
			t.Error("dsh was answered before the last question was")
		}
		state(t, w, id, engine.Waiting)
		w.Must(w.Answer(ctx, asks[0].ID, "蓝"))
		if want := []engine.Answer{{QuestionID: "color", Choices: []string{"蓝"}}, {QuestionID: "name", Text: "小明"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("dsh got %+v", got)
		}
	})
}

func TestAQuestionWithSeveralAnswers(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var got []engine.Answer
		choices := []engine.Choice{{Label: "红"}, {Label: "蓝"}, {Label: "绿"}}
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Question(
				engine.Question{ID: "colors", Text: "要哪几种", Choices: choices, Multi: true},
				engine.Question{ID: "one", Text: "哪种打底", Choices: choices})
			t.Say("好")
		})
		w.Say(id, "刷墙")
		asks, err := w.Waiting(ctx)
		w.Must(err)
		if len(asks) != 2 || !asks[0].Multi || asks[1].Multi {
			t.Fatalf("asks: %+v", asks)
		}
		if err := w.Answer(ctx, asks[1].ID, "红", "蓝"); !errors.Is(err, engine.ErrOneAnswer) {
			t.Errorf("two answers to a question that takes one: %v", err)
		}
		if err := w.Answer(ctx, asks[0].ID); !errors.Is(err, approval.ErrNoAnswer) {
			t.Errorf("no answer: %v", err)
		}
		w.Must(w.Answer(ctx, asks[1].ID, "红"))
		w.Must(w.Answer(ctx, asks[0].ID, "红", "绿", "还有金色"))
		if want := []engine.Answer{{QuestionID: "colors", Choices: []string{"红", "绿"}, Text: "还有金色"}, {QuestionID: "one", Choices: []string{"红"}}}; !reflect.DeepEqual(got, want) {
			t.Errorf("the whale got %+v, want %+v", got, want)
		}
		m, err := w.Message(ctx, asks[0].MessageID)
		w.Must(err)
		if !slices.Equal(m.Ask.Answers, []string{"红", "绿", "还有金色"}) {
			t.Errorf("the card says %q", m.Ask.Answers)
		}
	})
}

func TestDismissingAQuestion(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dismissed := false
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			dismissed = t.Question(engine.Question{ID: "a", Text: "一"}, engine.Question{ID: "b", Text: "二"}) == nil
		})
		w.Say(id, "问我")
		asks, err := w.Waiting(ctx)
		w.Must(err)
		w.Must(w.Deny(ctx, asks[0].ID))
		if left, _ := w.Waiting(ctx); !dismissed || len(left) != 0 {
			t.Errorf("dismissed: %v, still waiting: %+v", dismissed, left)
		}
	})
}

func TestAnApprovalAfterACrashPassesTheSameActionOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		a := w.Waits()
		w.Dsh.Crash()
		w.Settle()
		if left, _ := w.Waiting(ctx); len(left) != 0 {
			t.Errorf("still waiting after the process is gone: %+v", left)
		}
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "approval expired: 清掉旧的产物", "notice lapsed", "notice cut_off")
		w.Sleep(5 * time.Second)

		w.Dsh.Play(id, asker(&ran), asker(&ran))
		w.Must(w.Approve(ctx, a.ID))
		approvedAgain(t, w, a.ID)
		contains(t, "what the whale is told", w.Dsh.Chat(id)[1].Text, "approved it", rm)
		if ran != 1 {
			t.Errorf("ran %d times, want the same action to pass once", ran)
		}
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice pre_approved: bash: rm -r build", "whale done: 删了")

		w.Say(id, "再来一次")
		if w.Waits(); ran != 1 {
			t.Errorf("ran %d times, want the second time to be asked about", ran)
		}
	})
}

// approvedAgain checks that the card of a lapsed approval says so, where it is
// read and to whoever follows the events.
func approvedAgain(t *testing.T, w *enginetest.World, id int64) {
	t.Helper()
	var told *engine.Ask
	for _, e := range w.Events() {
		if e.Kind == engine.MessageChanged && e.Message.Ask != nil && e.Message.Ask.ID == id {
			told = e.Message.Ask
		}
	}
	if told == nil || !told.Reapproved || told.Status != approval.Expired {
		t.Errorf("the events tell of the card %+v, want approved again", told)
	}
}

func TestAfterACrashAnythingElseIsAskedAbout(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		a := w.Waits()
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", `{"command":"rm -r ~"}`, "清掉旧的产物") })
		w.Must(w.Approve(ctx, a.ID))
		if got := w.Waits(); string(got.Args) != `{"command":"rm -r ~"}` {
			t.Errorf("waiting: %+v", got)
		}
	})
}

func TestADecisionThatDoesNotArriveIsTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		w.Dsh.Do(func(f *enginetest.Faults) { f.Decide = errors.New("lost") })
		w.Must(w.Approve(ctx, w.Waits().ID))
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice undelivered")
		w.Logged()
	})
}

func TestARequestForAnotherToolThanItsCallIsNotShownAsThatCall(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ask(t.Call("read_file", `{"path":"a"}`), "bash", "跑一下") })
		w.Say(id, "看看")
		if a := w.Waits(); !a.Unseen || len(a.Args) != 0 {
			t.Errorf("the card shows %+v", a)
		}
	})
}

func TestStopWithdrawsWhatWaitsForTheUser(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		a := w.Waits()
		w.Must(w.Stop(ctx, id))
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "approval cancelled: 清掉旧的产物")
		if err := w.Approve(ctx, a.ID); err != approval.ErrDecided || ran != 0 {
			t.Errorf("approving after the stop: %v, ran %d times", err, ran)
		}
	})
}

func TestNothingCanBeApprovedWhileItIsBeingStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		a := w.Waits()
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		w.Must(w.Stop(ctx, id))
		if err := w.Approve(ctx, a.ID); err != approval.ErrDecided || ran != 0 {
			t.Errorf("approving while it stops: %v, ran %d times", err, ran)
		}
	})
}

// Later puts a card off and decides nothing: the work stands still, dsh is told
// nothing, and in the morning the card is back and told of once more.
func TestLaterDecidesNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		w.Sleep(10 * time.Second)
		w.Notifications()
		a := w.Waits()

		until, err := w.Later(ctx, a.ID)
		w.Must(err)
		if in := until.Sub(w.Clock()); until.Hour() != 9 || until.Minute() != 0 || in < 4*time.Hour || in > 28*time.Hour {
			t.Errorf("it comes back %s, in %s: want nine in the morning, four hours off or more", until, in)
		}
		if a := w.Waits(); a.Status != approval.Pending || !a.Later.Equal(until) || a.MessageID == 0 {
			t.Errorf("put off: %+v", a)
		}
		if k := w.Whale(id); k.Waiting != 0 || k.PutOff != 1 || k.Status.State != engine.Waiting {
			t.Errorf("the whale: %d waiting, %d put off, %s", k.Waiting, k.PutOff, k.Status.State)
		}
		w.Sleep(until.Sub(w.Clock()) - time.Minute)
		if a := w.Waits(); a.Later.IsZero() || ran != 0 || len(w.Notifications()) != 0 {
			t.Errorf("before its time: %+v, ran %d", a, ran)
		}
		w.Sleep(time.Minute)
		wantTold(t, w, "needs_you: 小蓝: 清掉旧的产物")
		if a := w.Waits(); !a.Later.IsZero() || a.Status != approval.Pending || ran != 0 {
			t.Errorf("back: %+v, ran %d", a, ran)
		}
		if k := w.Whale(id); k.Waiting != 1 || k.PutOff != 0 {
			t.Errorf("the whale: %d waiting, %d put off", k.Waiting, k.PutOff)
		}
		w.Sleep(72 * time.Hour)
		if a := w.Waits(); a.Status != approval.Pending || ran != 0 {
			t.Errorf("long after: %s, ran %d", a.Status, ran)
		}
		w.Must(w.Approve(ctx, a.ID))
		if ran != 1 {
			t.Errorf("ran %d times after approval, want 1", ran)
		}
		if _, err := w.Later(ctx, a.ID); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("putting off what is decided: %v", err)
		}
	})
}

// A card that is put off can be taken up, and decided as it is.
func TestWhatIsPutOffCanBeDecided(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理一下")
		a := w.Waits()
		// The notification that is on its way is not sent any more.
		_, err := w.Later(ctx, a.ID)
		w.Must(err)
		wantTold(t, w)
		w.Must(w.TakeUp(ctx, a.ID))
		if a := w.Waits(); !a.Later.IsZero() {
			t.Errorf("taken up: %+v", a)
		}
		_, err = w.Later(ctx, a.ID)
		w.Must(err)
		w.Must(w.Deny(ctx, a.ID))
		if ran != 0 {
			t.Error("it ran although the user said no")
		}
		wantTold(t, w)
	})
}

// The application's own requests outlast it, and so does putting them off. A
// time that passed while it was closed counts when it opens.
func TestPutOffOutlastsTheApplication(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("whale_propose", args{"codename": "阿白", "duty": "管账", "message": "管账"})
		})
		w.Say(id, "账太乱了")
		until, err := w.Later(ctx, w.Waits().ID)
		w.Must(err)
		w.Restart()
		if a := w.Waits(); !a.Later.Equal(until) {
			t.Errorf("after a restart: %+v", a)
		}
		w.Pretend(until.Sub(w.Clock()) + time.Hour)
		w.Restart()
		if a := w.Waits(); !a.Later.IsZero() || a.Status != approval.Pending {
			t.Errorf("opened after its time: %+v", a)
		}
	})
}

// A whale says which answer it would take behind the label, as dsh tells it to.
// The user is shown both apart, and dsh gets the label it gave.
func TestAQuestionSaysWhatTheWhaleSuggests(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var got []engine.Answer
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Question(engine.Question{ID: "q", Text: "哪天去", Choices: []engine.Choice{{Label: "周六 (Recommended)", Detail: "人少"}, {Label: "周日"}}})
			got = append(got, t.Question(engine.Question{ID: "r", Text: "怎么去", Choices: []engine.Choice{{Label: "坐船（推荐）"}, {Label: "坐船"}, {Label: "走路"}}})...)
		})
		w.Say(id, "定一下")
		a := w.Waits()
		if want := []engine.Choice{{Label: "周六", Detail: "人少", Suggested: true}, {Label: "周日"}}; !reflect.DeepEqual(a.Choices, want) {
			t.Errorf("choices %+v, want %+v", a.Choices, want)
		}
		w.Must(w.Answer(ctx, a.ID, "周六"))
		b := w.Waits()
		// Without its mark this one could not be told from the next.
		if want := []engine.Choice{{Label: "坐船（推荐）", Suggested: true}, {Label: "坐船"}, {Label: "走路"}}; !reflect.DeepEqual(b.Choices, want) {
			t.Errorf("choices %+v, want %+v", b.Choices, want)
		}
		w.Must(w.Answer(ctx, b.ID, "坐船"))
		if len(got) != 2 || !slices.Equal(got[0].Choices, []string{"周六 (Recommended)"}) || got[0].Text != "" || !slices.Equal(got[1].Choices, []string{"坐船"}) {
			t.Errorf("dsh got %+v", got)
		}
		ms, err := w.Messages(ctx, id, 0, 9)
		w.Must(err)
		for _, m := range ms {
			if m.Ask != nil && m.Ask.ID == a.ID && !slices.Equal(m.Ask.Answers, []string{"周六"}) {
				t.Errorf("the card says %+v", m.Ask.Answers)
			}
		}
	})
}

// Two things asked as one question leave the user one box to answer both in.
// Such a question goes to nobody: the whale hears that each is to be a
// question of its own, and asked so, each gets a card of its own. A question
// mark in an address does not count.
func TestAQuestionAsksOneThing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var why string
		var got []engine.Answer
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			_, why = t.TryQuestion(engine.Question{ID: "mail", Text: "这封邮件要发给谁？落款用什么名字？"})
			got = t.Question(
				engine.Question{ID: "to", Text: "这封邮件要发给谁？"},
				engine.Question{ID: "sign", Text: "落款用 https://a.test/?n=1 上的名字吗?"},
			)
			t.Say("好")
		})
		w.Say(id, "写封报销邮件")
		contains(t, "what the whale is told", why, "more than one", "questions")
		asks, err := w.Waiting(ctx)
		w.Must(err)
		if len(asks) != 2 || asks[0].Text != "这封邮件要发给谁？" {
			t.Fatalf("waiting: %+v", asks)
		}
		w.Must(w.Answer(ctx, asks[0].ID, "财务"))
		w.Must(w.Answer(ctx, asks[1].ID, "是"))
		if len(got) != 2 {
			t.Errorf("dsh got %+v", got)
		}
	})
}
