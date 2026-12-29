package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// aHome is a home folder of the user with a Documents in it. Call it before
// enginetest.Run.
func aHome(t *testing.T) (documents string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"Documents", "Library", ".config"} {
		if err := os.Mkdir(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(home, "Documents")
}

func writing(path string) string { return `{"file_path":"` + path + `","content":"一"}` }

// notified gives the one notification there is by now.
func notified(t *testing.T, w *enginetest.World) engine.Notification {
	t.Helper()
	w.Sleep(10 * time.Second)
	ns := w.Notifications()
	if len(ns) != 1 {
		t.Fatalf("notifications: %+v, want one", ns)
	}
	return ns[0]
}

func press(a engine.Ask, do engine.PressKind) engine.Press {
	return engine.Press{Do: do, Ask: a.ID, At: a.At}
}

// What deletes, sends, pays or cannot be taken back, and what nobody can tell
// about, has no button on its notification. And should one be pressed all the
// same, by an old notification or a mistake of ours, nothing is done.
func TestNothingThatCannotBeTakenBackIsApprovedOnANotification(t *testing.T) {
	docs := aHome(t)
	home := filepath.Dir(docs)
	old := filepath.Join(docs, "旧的.md")
	if err := os.WriteFile(old, []byte("一"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".config"), filepath.Join(docs, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "nowhere"), filepath.Join(docs, "空.md")); err != nil {
		t.Fatal(err)
	}
	ask := func(tool, args string) func(*enginetest.World, int64) {
		return func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				if t.Do(tool, args, "要做") {
					t.Say("做了")
				}
			})
		}
	}
	ours := func(tool string, a args) func(*enginetest.World, int64) {
		return func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				if answer, refused := t.Ours(tool, a); refused {
					w.T.Error(answer)
				}
			})
		}
	}
	for name, play := range map[string]func(*enginetest.World, int64){
		"deletes":                 ask("bash", rm),
		"a command not on a list": ask("bash", `{"command":"make"}`),
		"a command that reads":    ask("bash", `{"command":"ls"}`),
		"sends":                   ask("bash", `{"command":"curl -d @a https://x.test"}`),
		"pushes":                  ask("bash", `{"command":"git push"}`),
		"deletes a file":          ask("apply_patch", `{"input":"*** Begin Patch\n*** Delete File: old.md\n*** End Patch\n"}`),
		"changes a file":          ask("edit", `{"file_path":"`+old+`","old_string":"一","new_string":"二"}`),
		"overwrites a file":       ask("write", writing(old)),
		"writes over a dead link": ask("write", writing(filepath.Join(docs, "空.md"))),
		"writes a script":         ask("write", writing(filepath.Join(docs, "a.sh"))),
		"sets a program up":       ask("write", writing(filepath.Join(home, ".config", "a.txt"))),
		"does so through a link":  ask("write", writing(filepath.Join(docs, "link", "a.txt"))),
		"in the library":          ask("write", writing(filepath.Join(home, "Library", "a.txt"))),
		"outside the home folder": ask("write", writing("/tmp/a.txt")),
		"to a folder not there":   ask("write", writing(filepath.Join(docs, "no", "a.txt"))),
		"more than is known":      ask("write", `{"file_path":"`+filepath.Join(docs, "a.txt")+`","content":"一","mode":"x"}`),
		"cannot be seen": func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ask("unknown", "write", "要做") })
		},
		"a connector": func(w *enginetest.World, id int64) {
			ledgerOf(w)
			w.Dsh.Play(id, func(t *enginetest.Turn) { t.Theirs("ledger", "write", entry) })
		},
		"an application": func(w *enginetest.World, id int64) {
			w.Must(w.SetComputer(ctx, true))
			w.Sleep(3 * time.Second)
			w.Dsh.Play(id, func(t *enginetest.Turn) { t.Operate("Notes") })
		},
		"a folder":         ours("folder_request", args{"path": docs, "reason": "改"}),
		"the goal reached": ours("goal_reached", args{"summary": "好了"}),
		"the goal stuck":   ours("goal_stuck", args{"where": "没有密码", "need": "密码"}),
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				w.NewWhale("小鲸", "") // the main one, whose goal is never reached
				id := w.NewWhale("小蓝", "发 1.4")
				play(w, id)
				w.Notifications()
				w.Say(id, "做")
				a := w.Waits()
				if n := notified(t, w); n.Offer != engine.OfferNone || n.Reply || n.Off != "" {
					t.Errorf("the notification offers %q, to type: %v, and to turn off %q", n.Offer, n.Reply, n.Off)
				}
				for _, do := range []engine.PressKind{engine.PressApprove, engine.PressDeny, engine.PressAnswer, engine.PressReply, "nonsense", ""} {
					if err := w.Press(ctx, press(a, do)); !errors.Is(err, engine.ErrLookFirst) {
						t.Errorf("a press of %q gave %v", do, err)
					}
				}
				if now := w.Waits(); now.ID != a.ID || now.Status != approval.Pending {
					t.Errorf("after the presses there is %+v", now)
				}
				if got := w.Servers.Calls(); len(got) != 0 {
					t.Errorf("a connector was called: %q", got)
				}
			}, newSystem)
		})
	}
}

// A button on a page may order, send or delete, and only the card has the picture
// of it. The first thing done on a site, and what the user is to do there, are no
// different.
func TestTheBrowserIsNotLetOnOnANotification(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := surfer(w)
		var got []string
		w.Dsh.Play(id, surfs(&got, "browser_navigate", toShop, "browser_click", `{"target":"e7"}`, "browser_type", `{"target":"e3","text":"茶"}`, "browser_type", `{"target":"e4","text":"x"}`))
		w.Say(id, "买茶")
		for i := range 4 {
			w.Sleep(2 * time.Minute)
			all, err := w.Waiting(ctx)
			w.Must(err)
			if len(all) == 0 {
				if i < 2 {
					t.Fatalf("only %d cards: %q", i, got)
				}
				break
			}
			for _, n := range w.Notifications() {
				if n.Offer != engine.OfferNone {
					t.Errorf("%+v offers %q", n.About[0].Ask.Browser, n.Offer)
				}
			}
			for _, do := range []engine.PressKind{engine.PressApprove, engine.PressDeny} {
				if err := w.Press(ctx, press(all[0], do)); !errors.Is(err, engine.ErrLookFirst) {
					t.Errorf("%+v: a press of %s gave %v", all[0].Browser, do, err)
				}
			}
			w.Must(w.Approve(ctx, all[0].ID))
		}
	})
}

// To turn a routine on again sets it going at once.
func TestARoutineIsNotTurnedOnOnItsNotification(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, r, a := givenUp(w)
		w.Sleep(10 * time.Second)
		for _, n := range w.Notifications() {
			if n.Offer != engine.OfferNone {
				t.Errorf("%s offers %q", about(n), n.Offer)
			}
		}
		if err := w.Press(ctx, press(a, engine.PressApprove)); !errors.Is(err, engine.ErrLookFirst) {
			t.Errorf("a press gave %v", err)
		}
		if isOn(w, id, r.ID) || len(runs(w, r.ID)) != 3 {
			t.Error("it goes on")
		}
	})
}

// A new document, and a new whale, are the two there is a button for. The chat
// has the answer like any other.
func TestWhatCanBeTakenBackIsApprovedOnItsNotification(t *testing.T) {
	path := filepath.Join(aHome(t), "报告.md")
	for _, yes := range []bool{true, false} {
		enginetest.Run(t, func(w *enginetest.World) {
			id, ran := w.NewWhale("小蓝", ""), 0
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				if t.Do("write", writing(path), "存一份") {
					ran++
				}
				t.Say("完")
			})
			w.Say(id, "写")
			n := notified(t, w)
			if n.Offer != engine.OfferDecision || ran != 0 {
				t.Fatalf("offers %q, ran %d times", n.Offer, ran)
			}
			do, want, times := engine.PressApprove, "approval allowed: 存一份", 1
			if !yes {
				do, want, times = engine.PressDeny, "approval denied: 存一份", 0
			}
			p := press(*n.About[0].Ask, do)
			w.Must(w.Press(ctx, p))
			if ran != times || !strings.Contains(strings.Join(w.Lines(id), "\n"), want) {
				t.Errorf("ran %d times, the chat has %q", ran, w.Lines(id))
			}
			for _, again := range []engine.PressKind{engine.PressApprove, engine.PressDeny} {
				p.Do = again
				if err := w.Press(ctx, p); !errors.Is(err, approval.ErrDecided) {
					t.Errorf("a second press gave %v", err)
				}
			}
		})
	}
}

// Between the notification and the press something else came to be there.
func TestAPressDoesNotOverwriteWhatCameMeanwhile(t *testing.T) {
	path := filepath.Join(aHome(t), "报告.md")
	enginetest.Run(t, func(w *enginetest.World) {
		id, ran := w.NewWhale("小蓝", ""), false
		w.Dsh.Play(id, func(t *enginetest.Turn) { ran = t.Do("write", writing(path), "存一份") })
		w.Say(id, "写")
		a := *notified(t, w).About[0].Ask
		if err := os.WriteFile(path, []byte("用户的"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := w.Press(ctx, press(a, engine.PressApprove)); !errors.Is(err, engine.ErrLookFirst) || ran {
			t.Errorf("gave %v, ran: %v", err, ran)
		}
		w.Must(w.Approve(ctx, a.ID)) // the card says that there is something
	})
}

// A press for something that lapsed does nothing. On its card it could be
// approved again, which a press must not do.
func TestAPressForWhatIsOverDoesNothing(t *testing.T) {
	path := filepath.Join(aHome(t), "报告.md")
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("write", writing(path), "存一份") })
		w.Say(id, "写")
		a := *notified(t, w).About[0].Ask
		w.Restart()
		before := len(w.Dsh.Prompts())
		if err := w.Press(ctx, press(a, engine.PressApprove)); !errors.Is(err, engine.ErrAskOver) {
			t.Errorf("after a restart: %v", err)
		}
		w.Settle()
		if got := len(w.Dsh.Prompts()); got != before {
			t.Error("the whale was told to go on")
		}
		for name, p := range map[string]engine.Press{
			"another one of that number": {Do: engine.PressApprove, Ask: a.ID, At: a.At.Add(time.Millisecond)},
			"none of that number":        {Do: engine.PressApprove, Ask: a.ID + 100, At: a.At},
		} {
			if err := w.Press(ctx, p); !errors.Is(err, engine.ErrAskOver) {
				t.Errorf("%s: %v", name, err)
			}
		}
	})
}

// A proposal waits through a restart, and so does its button. Agreed to there,
// the new whale begins at once, as it does when agreed to in the app.
func TestAWhaleIsAgreedToOnItsNotification(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("whale_propose", args{"codename": "阿白", "duty": "管账", "message": "记一笔"})
		})
		w.Say(id, "加一头")
		n := notified(t, w)
		if n.Offer != engine.OfferDecision {
			t.Fatalf("offers %q", n.Offer)
		}
		w.Restart()
		a := *n.About[0].Ask
		w.Must(w.Press(ctx, press(a, engine.PressApprove)))
		made, err := w.ProposedWhale(ctx, a.ID)
		w.Must(err)
		if made == 0 {
			t.Fatal("there is no whale")
		}
		w.Sleep(5 * time.Second)
		if got := w.Lines(made); !slices.Equal(got, []string{"forward done: 记一笔", "whale done: ok"}) {
			t.Errorf("its chat holds %q", got)
		}
		if chat := w.Dsh.Chat(made); len(chat) != 1 || !strings.Contains(chat[0].Text, "记一笔") {
			t.Errorf("it was told %+v", chat)
		}
	})
}

// Words are for questions. Nothing typed on a notification approves anything,
// not what has a button to approve it either, nor whether a whale may use an
// application.
func TestApprovalsTakeNoWordsFromANotification(t *testing.T) {
	docs := aHome(t)
	for name, play := range map[string]func(*enginetest.World, int64){
		"a new document": func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				if t.Do("write", writing(filepath.Join(docs, "报告.md")), "存一份") {
					w.T.Error("it was written")
				}
			})
		},
		"a new whale": func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				t.Ours("whale_propose", args{"codename": "阿白", "duty": "管账", "message": "记一笔"})
			})
		},
		"a command": func(w *enginetest.World, id int64) {
			w.Dsh.Play(id, func(t *enginetest.Turn) {
				if t.Do("bash", rm, "清理") {
					w.T.Error("it ran")
				}
			})
		},
		"an application": func(w *enginetest.World, id int64) {
			w.Must(w.SetComputer(ctx, true))
			w.Sleep(3 * time.Second)
			w.Dsh.Play(id, func(t *enginetest.Turn) { t.Operate("Notes") })
		},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				play(w, id)
				w.Notifications()
				w.Say(id, "做")
				a := w.Waits()
				if n := notified(t, w); n.Reply {
					t.Error("the notification takes words")
				}
				for _, words := range []string{"批准", "好", "yes", "approve", "allow_once", "true", ""} {
					p := press(a, engine.PressReply)
					p.Text = words
					if err := w.Press(ctx, p); !errors.Is(err, engine.ErrLookFirst) {
						t.Errorf("%q gave %v", words, err)
					}
				}
				if now := w.Waits(); now.ID != a.ID || now.Status != approval.Pending {
					t.Errorf("after the words there is %+v", now)
				}
				if all, err := w.Whales(ctx, true); err != nil || len(all) != 1 {
					t.Errorf("there are %d whales, %v", len(all), err)
				}
			}, newSystem)
		})
	}
}

// What is typed on the notification answers like what is typed on the card,
// whatever choices there are beside it: the whale gets the same, and the chat
// says the same.
func TestAQuestionIsAnsweredInWordsOnItsNotification(t *testing.T) {
	some := []engine.Choice{{Label: "周五 (Recommended)"}, {Label: "周六"}}
	many := append(slices.Clone(some), engine.Choice{Label: "周日"}, engine.Choice{Label: "周一"})
	for name, c := range map[string]struct {
		q     engine.Question
		offer engine.Offer
		words string
	}{
		"in words":            {engine.Question{Text: "哪天"}, engine.OfferNone, "下周，看天气\n别太早"},
		"beside the choices":  {engine.Question{Text: "哪天", Choices: some}, engine.OfferAnswers, "周四"},
		"one of the choices":  {engine.Question{Text: "哪天", Choices: some}, engine.OfferAnswers, "周五"},
		"beside many choices": {engine.Question{Text: "哪天", Choices: many}, engine.OfferNone, "周四"},
		"several answers":     {engine.Question{Text: "哪几天", Multi: true, Choices: some}, engine.OfferNone, "都行"},
	} {
		t.Run(name, func(t *testing.T) {
			c.q.ID = "q"
			answered := func(answer func(w *enginetest.World, a engine.Ask) error) (got []engine.Answer, chat []string, said []string) {
				enginetest.Run(t, func(w *enginetest.World) {
					id := w.NewWhale("小蓝", "")
					w.Dsh.Play(id, func(t *enginetest.Turn) { got = t.Question(c.q); t.Say("好") })
					w.Say(id, "订票")
					n := notified(t, w)
					if n.Offer != c.offer || !n.Reply {
						t.Fatalf("offers %q, to type: %v", n.Offer, n.Reply)
					}
					a := *n.About[0].Ask
					w.Must(answer(w, a))
					chat = w.Lines(id)
					m, err := w.Message(ctx, a.MessageID)
					w.Must(err)
					said = m.Ask.Answers
				})
				return got, chat, said
			}
			got, chat, said := answered(func(w *enginetest.World, a engine.Ask) error {
				p := press(a, engine.PressReply)
				p.Text = ""
				if err := w.Press(ctx, p); !errors.Is(err, approval.ErrNoAnswer) {
					t.Errorf("no words gave %v", err)
				}
				p.Text = c.words
				err := w.Press(ctx, p)
				if again := w.Press(ctx, p); !errors.Is(again, approval.ErrDecided) {
					t.Errorf("the same words once more gave %v", again)
				}
				return err
			})
			wantGot, wantChat, wantSaid := answered(func(w *enginetest.World, a engine.Ask) error { return w.Answer(ctx, a.ID, c.words) })
			if len(got) != 1 || !reflect.DeepEqual(got, wantGot) || !slices.Equal(chat, wantChat) || !slices.Equal(said, wantSaid) {
				t.Errorf("the whale got %+v, the chat has %q, the card %q\non the card it is %+v, %q, %q", got, chat, said, wantGot, wantChat, wantSaid)
			}
		})
	}
}

// Words for a question that is over, or for another one of its number, answer
// nothing.
func TestWordsForAQuestionThatIsOverDoNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(engine.Question{ID: "q", Text: "哪天"}) })
		w.Say(id, "订票")
		p := press(*notified(t, w).About[0].Ask, engine.PressReply)
		p.Text = "周五"
		other := p
		other.At = p.At.Add(time.Millisecond)
		if err := w.Press(ctx, other); !errors.Is(err, engine.ErrAskOver) {
			t.Errorf("another one of that number: %v", err)
		}
		w.Restart()
		before := len(w.Dsh.Prompts())
		if err := w.Press(ctx, p); !errors.Is(err, engine.ErrAskOver) {
			t.Errorf("after a restart: %v", err)
		}
		w.Settle()
		if got := len(w.Dsh.Prompts()); got != before {
			t.Error("the whale was told to go on")
		}
	})
}

// Words that did not count, as those typed on a locked screen, are worth keeping
// only while the very question they are for can still be answered in words.
func TestAQuestionWaitsForWordsUntilItIsOver(t *testing.T) {
	waits := func(w *enginetest.World, p engine.Press) bool {
		t.Helper()
		ok, err := w.Unanswered(ctx, p)
		w.Must(err)
		return ok
	}
	ask := func(w *enginetest.World) (int64, engine.Press) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(engine.Question{ID: "q", Text: "哪天"}) })
		w.Say(id, "订票")
		p := press(*notified(t, w).About[0].Ask, engine.PressReply)
		p.Text = "周五"
		return id, p
	}
	enginetest.Run(t, func(w *enginetest.World) {
		_, p := ask(w)
		if !waits(w, p) {
			t.Error("the question does not wait")
		}
		if _, err := w.Later(ctx, p.Ask); err != nil || !waits(w, p) {
			t.Errorf("put off, which gave %v, it does not wait", err)
		}
		for name, change := range map[string]func(p *engine.Press){
			"another one of that number": func(p *engine.Press) { p.At = p.At.Add(time.Millisecond) },
			"none of that number":        func(p *engine.Press) { p.Ask += 100 },
			"a button":                   func(p *engine.Press) { p.Do = engine.PressApprove },
		} {
			other := p
			if change(&other); waits(w, other) {
				t.Errorf("%s waits for words", name)
			}
		}
		w.Must(w.Press(ctx, p))
		if waits(w, p) {
			t.Error("it is answered and still waits")
		}
	})
	enginetest.Run(t, func(w *enginetest.World) {
		_, p := ask(w)
		w.Restart()
		if waits(w, p) {
			t.Error("it lapsed and still waits")
		}
	})
	aHome(t)
	enginetest.Run(t, func(w *enginetest.World) { // an approval never does
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", `{"command":"ls"}`, "") })
		w.Say(id, "看看")
		if p := press(*notified(t, w).About[0].Ask, engine.PressReply); waits(w, p) {
			t.Error("an approval waits for words")
		}
	})
}

func TestAQuestionIsAnsweredOnItsNotification(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var got []engine.Answer
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Question(engine.Question{ID: "q", Text: "哪天", Choices: []engine.Choice{{Label: "周五"}, {Label: "周六"}}})
		})
		w.Say(id, "订票")
		n := notified(t, w)
		if n.Offer != engine.OfferAnswers {
			t.Fatalf("offers %q", n.Offer)
		}
		p := press(*n.About[0].Ask, engine.PressAnswer)
		for _, bad := range []engine.Press{
			{Do: engine.PressAnswer, Ask: p.Ask, At: p.At, Choice: 2}, {Do: engine.PressAnswer, Ask: p.Ask, At: p.At, Choice: -1}, press(*n.About[0].Ask, engine.PressApprove),
		} {
			if err := w.Press(ctx, bad); !errors.Is(err, engine.ErrLookFirst) {
				t.Errorf("%+v gave %v", bad, err)
			}
		}
		p.Choice = 1
		w.Must(w.Press(ctx, p))
		if len(got) != 1 || len(got[0].Choices) != 1 || got[0].Choices[0] != "周六" {
			t.Errorf("the whale got %+v", got)
		}
		if err := w.Press(ctx, p); !errors.Is(err, approval.ErrDecided) {
			t.Errorf("a second press gave %v", err)
		}
	})
}

// What does not fit a few buttons as it is has none: nobody is to think that
// what is there is all there is.
func TestQuestionsThatDoNotFitButtons(t *testing.T) {
	some := func(labels ...string) (out []engine.Choice) {
		for _, l := range labels {
			out = append(out, engine.Choice{Label: l})
		}
		return out
	}
	for name, qs := range map[string][]engine.Question{
		"in words":        {{ID: "q", Text: "叫什么"}},
		"four choices":    {{ID: "q", Text: "哪天", Choices: some("一", "二", "三", "四")}},
		"several answers": {{ID: "q", Text: "哪几天", Multi: true, Choices: some("一", "二")}},
		"two alike":       {{ID: "q", Text: "哪天", Choices: some("一", "一")}},
		"two questions":   {{ID: "q", Text: "哪天", Choices: some("一", "二")}, {ID: "p", Text: "几点", Choices: some("三", "四")}},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, func(t *enginetest.Turn) { t.Question(qs...) })
				w.Say(id, "问")
				n := notified(t, w)
				if n.Offer != engine.OfferNone {
					t.Errorf("offers %q", n.Offer)
				}
				if n.Reply && len(qs) > 1 {
					t.Error("it takes words, though nothing says for which question")
				}
			})
		})
	}
}
