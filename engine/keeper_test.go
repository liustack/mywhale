package engine_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// opens lets whales control the computer, which takes a restart of dsh.
func opens(w *enginetest.World) {
	w.T.Helper()
	w.Must(w.SetComputer(ctx, true))
}

// controls says whether dsh was set up for a whale to control the computer.
func controls(s engine.Setup, id int64) bool {
	for _, p := range s.Presets {
		if p.Name == fmt.Sprintf("whale-%d", id) {
			return p.Computer
		}
	}
	return false
}

func TestACrashInTheMiddleOfATurn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"ls"}`, "a")
			t.Say("说到一半")
			t.Hang()
		})
		w.Say(id, "干活")
		w.Say(other, "嗨")
		before := len(w.Dsh.Starts())
		w.Dsh.Crash()
		w.Settle()
		lines(t, w, id, "user sent: 干活", "tool done: bash ls = a", "whale stopped: 说到一半", "notice cut_off")
		lines(t, w, other, "user sent: 嗨", "whale done: ok") // it was at rest
		state(t, w, id, engine.Blocked)

		// A message of now waits for dsh to be back, in the same session.
		w.Say(id, "接着")
		lines(t, w, id, "user sent: 干活", "tool done: bash ls = a", "whale stopped: 说到一半", "notice cut_off", "user sending: 接着")
		w.Sleep(5 * time.Second)
		if n := len(w.Dsh.Starts()) - before; n != 1 {
			t.Errorf("started %d times, want 1", n)
		}
		if s := sessions(w, id); len(s) != 2 || s[0] != s[1] {
			t.Errorf("sessions: %v, want the same one resumed", s)
		}
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "user sent: 接着", "whale done: ok")
	})
}

func TestACrashWhileStopping(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Must(w.Stop(ctx, id))
		w.Dsh.Crash()
		w.Sleep(5 * time.Second)
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice stopped")
		w.Say(id, "接着")
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "whale done: ok")
	})
}

func TestDshThatKeepsFallingOverIsGivenUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		before := len(w.Dsh.Starts())
		boom := errors.New("exit status 1")
		w.Dsh.Do(func(f *enginetest.Faults) { f.Start = []error{boom, boom, boom, boom, boom, boom} })
		w.Dsh.Crash()
		w.Say(id, "在吗")
		w.Sleep(24 * time.Hour)
		if n := len(w.Dsh.Starts()) - before; n != 3 {
			t.Errorf("tried %d times, want 3 and then no more", n)
		}
		if h := w.Health(); len(h) != 1 || h[0].Problem != engine.Broken || !strings.Contains(h[0].Detail, "exit status 1") {
			t.Errorf("health: %+v", h)
		}
		// Nobody is left waiting for something that does not come.
		lines(t, w, id, "user failed: 在吗")
		m := w.Say(id, "喂")
		lines(t, w, id, "user failed: 在吗", "user failed: 喂")

		w.Dsh.Do(func(f *enginetest.Faults) { f.Start = nil })
		w.Must(w.TryAgain(ctx, engine.Broken))
		w.Sleep(5 * time.Second)
		w.Must(w.Retry(ctx, m.ID))
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "user sent: 喂", "whale done: ok")
		if h := w.Health(); len(h) != 0 {
			t.Errorf("health after it came up: %+v", h)
		}
		w.Logged()
	})
}

func TestDshThatEndsTheMomentItIsUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.FallsOver = 1 })
		w.Dsh.Crash()
		w.Say(id, "在吗")
		w.Sleep(time.Minute)
		lines(t, w, id, "user sent: 在吗", "whale done: ok")
	})
}

func TestMemoriesSavedBeforeACrashAreShown(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("memory_write", remember("先问再删", "先问再删", nil))
			t.Hang()
		})
		w.Say(id, "先问再删")
		w.Dsh.Crash()
		w.Settle()
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "notice memory: add 先问再删")
	})
}

func TestAMessageIntoAProcessThatJustEndedWaits(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.Do(func(f *enginetest.Faults) { f.GoneLags = time.Second })
		var crash sync.WaitGroup
		crash.Go(w.Dsh.Crash)
		w.Settle()
		w.Say(id, "二") // nobody knows yet
		w.Sleep(time.Minute)
		crash.Wait()
		lines(t, w, id, "user sent: 一", "whale done: ok", "user sent: 二", "whale done: ok")
	})
}

// dsh may still have a message that was on its way, and then says yes to the
// same one again without doing anything. Or it lost it. So it is not sent again
// by itself, and the user gets to know.
func TestACrashWhileAMessageIsOnItsWay(t *testing.T) {
	const unsure = "notice unsure"
	for name, late := range map[string]func(*enginetest.Faults){
		"the call comes back first": func(f *enginetest.Faults) { f.GoneLags = 5 * time.Second },
		"the end is told first":     func(f *enginetest.Faults) { f.LostLags = 5 * time.Second },
	} {
		// dsh had no time to write the message down, or it had.
		for fate, after := range map[string]time.Duration{"lost": 50 * time.Millisecond, "kept": time.Second} {
			fail := func(w *enginetest.World) {
				w.Dsh.Do(func(f *enginetest.Faults) {
					f.SendLost, f.LostLags, f.TurnLags = []error{engine.ErrGoneMidway}, after+50*time.Millisecond, time.Minute
					late(f)
				})
			}
			crash := func(w *enginetest.World) (id int64, m engine.Message) {
				id = w.NewWhale("小蓝", "")
				w.Say(id, "一")
				fail(w)
				go func() { time.Sleep(after); w.Dsh.Crash() }()
				m = w.Say(id, "二")
				w.Sleep(time.Minute)
				w.Dsh.Do(func(f *enginetest.Faults) { *f = enginetest.Faults{} })
				lines(t, w, id, "user sent: 一", "whale done: ok", "user failed: 二", unsure)
				return id, m
			}
			t.Run(name+", "+fate+", and the user sends it again", func(t *testing.T) {
				enginetest.Run(t, func(w *enginetest.World) {
					id, m := crash(w)
					w.Must(w.Retry(ctx, m.ID))
					w.Sleep(time.Minute)
					lines(t, w, id, "user sent: 一", "whale done: ok", "user sent: 二", unsure, "whale done: ok")
					state(t, w, id, engine.Done)
				})
			})
			t.Run(name+", "+fate+", and the user says something else", func(t *testing.T) {
				enginetest.Run(t, func(w *enginetest.World) {
					id, _ := crash(w)
					w.Say(id, "三")
					w.Sleep(time.Minute)
					want := []string{"user failed: 二", unsure, "user sent: 三", "whale done: ok"}
					if fate == "kept" { // it comes up with the next one, in a turn of its own
						want = []string{"user sent: 二", unsure, "user sent: 三", "whale done: ok", "whale done: ok"}
					}
					lines(t, w, id, append([]string{"user sent: 一", "whale done: ok"}, want...)...)
					state(t, w, id, engine.Done)
				})
			})
			t.Run(name+", "+fate+", in a long task", func(t *testing.T) {
				enginetest.Run(t, func(w *enginetest.World) {
					id := w.NewWhale("小蓝", "")
					w.Say(id, "一")
					w.Dsh.Play(id, func(t *enginetest.Turn) {
						fail(w)
						t.Ours("task_start", args{"title": "查", "brief": "x"})
					})
					w.Say(id, "查")
					time.Sleep(after)
					w.Dsh.Crash()
					w.Sleep(time.Minute)
					phase(t, w, 1, engine.TaskInterrupted)
				})
			})
		}
	}
}

// dsh says yes to a message before it is safe on disk. So its yes is worth
// nothing once it falls over before the whale has read the message.
func TestAMessageDshSaidYesToBeforeItFellOver(t *testing.T) {
	const (
		cut    = "notice cut_off"
		unsure = "notice unsure"
	)
	for fate, after := range map[string]time.Duration{"lost": 50 * time.Millisecond, "kept": time.Second} {
		crash := func(t *testing.T, w *enginetest.World) (id int64, m, n engine.Message) {
			id = w.NewWhale("小蓝", "")
			w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("写着"); t.Hang() })
			w.Say(id, "写")
			m, n = w.Say(id, "等等"), w.Say(id, "还有")
			lines(t, w, id, "user sent: 写", "whale streaming: 写着", "user sent: 等等", "user sent: 还有")
			time.Sleep(after)
			w.Dsh.Crash()
			w.Sleep(time.Minute)
			// Two were lost, and it is said once.
			lines(t, w, id, "user sent: 写", "whale stopped: 写着", "user failed: 等等", "user failed: 还有", cut, unsure)
			return id, m, n
		}
		t.Run(fate+", and the user sends them again", func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id, m, n := crash(t, w)
				w.Must(w.Retry(ctx, m.ID))
				w.Sleep(time.Minute)
				if fate == "lost" { // or else the first one brought it up
					contains(t, "conversation", chat(w, id), "user sent: 等等", "user failed: 还有")
					w.Must(w.Retry(ctx, n.ID))
					w.Sleep(time.Minute)
				}
				contains(t, "conversation", chat(w, id), "user sent: 等等", "user sent: 还有", "whale done: ok")
				if log := w.Dsh.Knows(w.Dsh.Prompts()[0].Session); strings.Count(log, "等等") != 1 || strings.Count(log, "还有") != 1 {
					t.Errorf("the whale got to read:\n%s", log)
				}
			})
		})
		t.Run(fate+", and the user says something else", func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id, _, _ := crash(t, w)
				w.Say(id, "算了")
				w.Sleep(time.Minute)
				got, log := chat(w, id), w.Dsh.Knows(w.Dsh.Prompts()[0].Session)
				want := "user failed: 等等"
				if fate == "kept" {
					want = "user sent: 等等"
				}
				if !strings.Contains(got, want) || strings.Contains(log, "等等") != (fate == "kept") {
					t.Errorf("want %q, got:\n%s\nand the whale got to read:\n%s", want, got, log)
				}
			})
		})
	}
}

func TestCrashesWithWorkDoneInBetweenAreNotCountedTogether(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for range 6 {
			w.Dsh.Crash()
			w.Say(id, "在吗")
			w.Sleep(40 * time.Second)
		}
		if !w.Dsh.Running() || len(w.Health()) != 0 {
			t.Errorf("given up although it did its work each time: %+v", w.Health())
		}
	})
}

func TestATurnOfDshItselfIsNotCutOffByASettingsChange(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "嗨")
		w.Dsh.Begin(id, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("跑完了") })
		w.Settle()
		opens(w)
		w.Sleep(5 * time.Minute)
		lines(t, w, id, "user sent: 嗨", "whale done: ok", "whale done: 跑完了")
		if starts := w.Dsh.Starts(); !controls(starts[len(starts)-1], id) {
			t.Error("the setting did not take")
		}
	})
}

func TestASettingsChangeWhileDshComesUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Crash()
		w.Sleep(1500 * time.Millisecond) // it is coming up
		opens(w)
		w.Sleep(time.Minute)
		if starts := w.Dsh.Starts(); !controls(starts[len(starts)-1], id) {
			t.Error("the setting did not take")
		}
	})
}

func TestSigningInAgainWaitsForWhalesAtWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") })
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Fail(engine.SignedOut, "") })
		w.Say(id, "干活")
		w.Say(other, "嗨")
		before := len(w.Dsh.Starts())
		w.Must(w.TryAgain(ctx, engine.SignedOut))
		if len(w.Dsh.Starts()) != before {
			t.Error("restarted while a whale was at work")
		}
		w.Sleep(2 * time.Hour)
		if n := len(w.Dsh.Starts()) - before; n != 1 {
			t.Errorf("restarted %d times once it was done, want 1", n)
		}
	})
}

func TestCrashesFarApartAreNotCountedTogether(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		for range 6 {
			w.Dsh.Crash()
			w.Sleep(10 * time.Minute)
		}
		if !w.Dsh.Running() || len(w.Health()) != 0 {
			t.Errorf("given up after crashes ten minutes apart: %+v", w.Health())
		}
	})
}

func TestProblemsAtStart(t *testing.T) {
	for _, p := range []engine.Problem{engine.NotInstalled, engine.NotFound, engine.SignedOut, engine.UnknownVersion, engine.Broken} {
		t.Run(string(p), func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Do(func(f *enginetest.Faults) { f.Start = []error{&engine.StartError{Problem: p, Detail: "why"}} })
				before := len(w.Dsh.Starts())
				w.Dsh.Crash()
				w.Sleep(time.Hour)
				if n := len(w.Dsh.Starts()) - before; n != 1 {
					t.Errorf("tried %d times, want 1: only the user can help", n)
				}
				if h := w.Health(); len(h) != 1 || h[0].Problem != p || h[0].Detail != "why" {
					t.Fatalf("health: %+v", h)
				}
				w.Must(w.TryAgain(ctx, p))
				w.Sleep(5 * time.Second)
				w.Say(id, "在吗")
				if len(w.Health()) != 0 || w.Lines(id)[0] != "user sent: 在吗" {
					t.Errorf("after trying again: %+v, %v", w.Health(), w.Lines(id))
				}
			})
		})
	}
}

// What is asked for while dsh starts is not lost, however that start ends.
func TestTryingAgainWhileDshStarts(t *testing.T) {
	for name, fails := range map[string][]error{"it comes up": nil, "it does not": {&engine.StartError{Problem: engine.NotFound, Detail: "why"}}} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Do(func(f *enginetest.Faults) { f.Start, f.StartLags = fails, time.Second })
				before := len(w.Dsh.Starts())
				w.Dsh.Crash()
				for len(w.Dsh.Starts()) == before {
					time.Sleep(100 * time.Millisecond)
				}
				w.Must(w.TryAgain(ctx, engine.NotFound))
				w.Sleep(time.Minute)
				if n := len(w.Dsh.Starts()) - before; n != 2 {
					t.Errorf("started %d times, want 2: one under way, one asked for", n)
				}
				if h := w.Health(); len(h) != 0 {
					t.Errorf("health: %+v", h)
				}
				w.Say(id, "在吗")
				lines(t, w, id, "user sent: 在吗", "whale done: ok")
				w.Logged()
			})
		})
	}
}

func TestProblemsOnTheWayToTheModel(t *testing.T) {
	for _, p := range []engine.Problem{engine.Offline, engine.OutOfCredit, engine.SignedOut, engine.ModelError, engine.RateLimited, engine.ServerError} {
		t.Run(string(p), func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("查到"); t.Fail(p, "why") }, func(t *enginetest.Turn) { t.Say("接着说") })
				w.Say(id, "查一下")
				if h := w.Health(); len(h) != 1 || h[0].Problem != p {
					t.Fatalf("health: %+v", h)
				}
				contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "user sent: 查一下\nwhale stopped: 查到\nnotice failed")
				state(t, w, id, engine.Blocked)
				starts := len(w.Dsh.Starts())
				w.Must(w.TryAgain(ctx, p))
				w.Sleep(5 * time.Second)
				contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "whale done: 接着说")
				if len(w.Health()) != 0 {
					t.Errorf("health after it worked: %+v", w.Health())
				}
				if got := w.Dsh.Chat(id)[1].Text; got != engine.ContinueText {
					t.Errorf("dsh got %q", got)
				}
				if again := len(w.Dsh.Starts()) > starts; again != (p == engine.SignedOut) {
					t.Errorf("restarted: %v. Only a new sign-in needs that", again)
				}
			})
		})
	}
}

func TestASettingsChangeWaitsForWhalesAtWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") })
		w.Say(id, "干活")
		w.Say(other, "嗨")
		before := len(w.Dsh.Starts())
		opens(w)
		w.Sleep(time.Minute)
		if len(w.Dsh.Starts()) != before {
			t.Fatal("restarted while a whale was at work")
		}
		// It is not kept waiting.
		w.Say(other, "在吗")
		lines(t, w, other, "user sent: 嗨", "whale done: ok", "user sent: 在吗", "whale done: ok")

		w.Sleep(2 * time.Hour)
		if n := len(w.Dsh.Starts()) - before; n != 1 {
			t.Errorf("restarted %d times once everybody was at rest, want 1", n)
		}
		w.Say(other, "再说一遍")
		w.Say(id, "还在吗")
		for _, id := range []int64{id, other} {
			if s := sessions(w, id); s[0] != s[len(s)-1] {
				t.Errorf("sessions of whale %d: %v, want the same one resumed", id, s)
			}
		}
	})
}

func TestACommandLeftRunningCountsAsWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		var end func()
		w.Dsh.Play(id, func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("在编") })
		w.Say(id, "编译")
		before := len(w.Dsh.Starts())
		opens(w)
		w.Sleep(time.Hour)
		if len(w.Dsh.Starts()) != before {
			t.Fatal("restarted and killed the command")
		}
		end()
		w.Sleep(5 * time.Second)
		starts := w.Dsh.Starts()
		if len(starts) != before+1 || !controls(starts[before], other) {
			t.Errorf("%d restarts, want 1 with the setting", len(starts)-before)
		}
	})
}

func TestANewWhaleIsNotKeptOutByBusyOnes(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		work := func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") }
		w.Dsh.Play(a, work)
		w.Dsh.Play(b, work)
		w.Say(a, "干活")
		made := apart(w, "小黑")
		w.Say(made, "你好")
		lines(t, w, made, "user sending: 你好")
		w.Sleep(time.Minute)
		w.Say(b, "你也干") // starts nothing new now, or it would never end
		lines(t, w, b, "user sending: 你也干")
		w.Sleep(time.Hour + time.Second)
		lines(t, w, made, "user sent: 你好", "whale done: ok")
		lines(t, w, b, "user sent: 你也干")
	})
}

// apart makes a whale that the running dsh does not take up, so that it takes a
// restart.
func apart(w *enginetest.World, name string) int64 {
	w.T.Helper()
	w.Dsh.Do(func(f *enginetest.Faults) { f.AddPreset = []error{engine.ErrNeedsStart} })
	made, err := w.CreateWhale(ctx, engine.NewWhale{Name: name})
	w.Must(err)
	w.Sleep(2 * time.Second)
	w.Logged()
	return made.ID
}

func TestANewWhaleJoinsWhileTheOthersWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a := w.NewWhale("小蓝", "")
		w.Dsh.Play(a, func(t *enginetest.Turn) { t.Pause(time.Hour); t.Say("完了") })
		w.Say(a, "干活")
		starts := len(w.Dsh.Starts())
		one, err := w.CreateWhale(ctx, engine.NewWhale{Name: "小黑"})
		w.Must(err)
		two, err := w.CreateWhale(ctx, engine.NewWhale{Name: "小白"})
		w.Must(err)
		w.Say(one.ID, "一")
		w.Say(two.ID, "二")
		waits(t, w, one.ID, engine.Wait{For: engine.WaitJoining})
		waits(t, w, two.ID, engine.Wait{For: engine.WaitJoining})
		w.Sleep(5 * time.Second)
		waits(t, w, one.ID, engine.Wait{})
		lines(t, w, one.ID, "user sent: 一", "whale done: ok")
		lines(t, w, two.ID, "user sent: 二", "whale done: ok")
		w.Say(one.ID, "三")
		if s := sessions(w, one.ID); len(s) != 2 || s[0] != s[1] || len(tidies(t, w, one.ID)) != 0 {
			t.Errorf("sessions %v, %d rounds, want one session and no round", s, len(tidies(t, w, one.ID)))
		}
		w.Sleep(time.Hour)
		lines(t, w, a, "user sent: 干活", "whale done: 完了")
		if n := len(w.Dsh.Starts()); n != starts {
			t.Errorf("dsh was started %d times more", n-starts)
		}
	})
}

func TestDshThatEndsWhileAWhaleJoins(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		made, err := w.CreateWhale(ctx, engine.NewWhale{Name: "小黑"})
		w.Must(err)
		w.Say(made.ID, "你好")
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		lines(t, w, made.ID, "user sent: 你好", "whale done: ok")
		w.Logged()
	})
}

func TestAWhaleThatIsDeletedWhileItJoins(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a := w.NewWhale("小蓝", "")
		made, err := w.CreateWhale(ctx, engine.NewWhale{Name: "小黑"})
		w.Must(err)
		w.Must(w.DeleteWhale(ctx, made.ID))
		w.Sleep(5 * time.Second)
		if s := w.Dsh.Starts(); len(s[len(s)-1].Presets) != 2 { // the chat of the one left, and its tasks
			t.Errorf("dsh has %+v", s[len(s)-1].Presets)
		}
		w.Say(a, "还好吗")
		lines(t, w, a, "user sent: 还好吗", "whale done: ok")
	})
}

func TestWhatDshIsConfiguredWith(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "管周报")
		folder := real(t)
		before := len(w.Dsh.Starts())
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{folder}}))
		w.Sleep(5 * time.Second)
		starts := w.Dsh.Starts()
		if len(starts) != before {
			t.Errorf("a folder took %d starts of dsh", len(starts)-before)
		}
		p := starts[len(starts)-1].Presets[0]
		if p.Name != "whale-1" || p.Permission != whale.PermissionWorkspaceWrite || p.ToolsToken == "" || p.Dir != filepath.Join(w.Dir, "whales", "1") {
			t.Errorf("preset: %+v", p)
		}
		if _, err := os.Stat(filepath.Join(p.Dir, "inbox")); err != nil {
			t.Error(err)
		}
		if err := w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{"/does/not/exist"}}); !errors.Is(err, engine.ErrFolder) {
			t.Errorf("a folder that is not there: %v", err)
		}
		// One that goes away later must not keep dsh from coming up.
		w.Must(os.RemoveAll(folder))
		w.Restart()
		if starts := w.Dsh.Starts(); len(starts) != 1 {
			t.Errorf("starts: %+v", starts)
		}
		w.Logged()
		pinned := true
		n := len(w.Dsh.Starts())
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Pinned: &pinned}))
		w.Sleep(5 * time.Second)
		if len(w.Dsh.Starts()) != n {
			t.Error("restarted for something dsh does not know about")
		}
	})
}

func TestDeletingAWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		first, id := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.StartTask(id, "后台任务", func(t *enginetest.Turn) { t.Done("好") })
		makeRoutine(w, id, daily("早报"))
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("memory_write", args{"kind": "fact", "content": "x"})
			t.Spend(1, 1, 1, window)
			asks(first, "它的秘密")(t)
			t.Do("bash", rm, "")
		})
		w.Say(id, "干活")
		if err := w.DeleteWhale(ctx, first); !errors.Is(err, whale.ErrPrimaryWhale) {
			t.Errorf("deleting the primary whale: %v", err)
		}
		w.Must(w.DeleteWhale(ctx, id))
		w.Sleep(5 * time.Second)
		for _, table := range []string{"whales WHERE id", "messages WHERE whale_id", "segments WHERE whale_id", "memories WHERE whale_id", "approval WHERE whale_id",
			"spend WHERE whale_id", "task WHERE whale_id", "routines WHERE whale_id", "artifact WHERE whale_id",
			"engine_whale WHERE whale_id", "engine_session WHERE whale_id", "engine_tidy WHERE whale_id", "engine_news WHERE whale_id", "engine_trash WHERE whale_id", "engine_wake WHERE whale_id",
			"engine_handoff WHERE data LIKE '%它的秘密%' AND from_whale"} {
			var n int
			w.Must(w.DB.QueryRow(`SELECT count(*) FROM `+table+` = ?`, id).Scan(&n))
			if n != 0 {
				t.Errorf("%d rows left in %s", n, table)
			}
		}
		starts := w.Dsh.Starts()
		if last := starts[len(starts)-1]; len(last.Presets) != 2 { // the chat of the one left, and its tasks
			t.Errorf("dsh still has %d presets", len(last.Presets))
		}
		if _, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "x"}); !errors.Is(err, whale.ErrWhaleNotFound) {
			t.Errorf("talking to a deleted whale: %v", err)
		}
		if stops, _ := w.Dsh.Counts(); stops != 1 {
			t.Errorf("stopped %d times, want 1", stops)
		}
		w.Say(first, "还好吗")
	})
}

func TestAWhaleThatCannotBeStoppedIsNotDeleted(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		id := w.NewWhale("阿白", "")
		w.Dsh.Play(id, busy)
		w.Say(id, "干活")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"sleep 100"} })
		if err := w.DeleteWhale(ctx, id); !errors.Is(err, engine.ErrStillRunning) {
			t.Errorf("DeleteWhale: %v", err)
		}
		contains(t, "conversation", w.Lines(id)[0], "user sent: 干活")
	})
}

func TestTheListOfWhales(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", "管周报"), w.NewWhale("阿白", "")
		ran := 0
		w.Dsh.Play(id, asker(&ran))
		w.Say(id, "清理")
		w.Say(other, "嗨")
		all, err := w.Whales(ctx, false)
		w.Must(err)
		if len(all) != 2 || !all[0].Primary || all[1].Primary || all[0].Duty != "管周报" || all[0].Waiting != 1 || all[1].LastText != "ok" || all[1].Unread != 1 {
			t.Errorf("whales: %+v", all)
		}
		state(t, w, id, engine.Waiting)
		state(t, w, other, engine.Done)
		_, err = w.Seen(ctx, other)
		w.Must(err)
		state(t, w, other, engine.Idle)
		w.Restart()
		state(t, w, other, engine.Idle)
	})
}

func TestStatesOfAWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		state(t, w, id, engine.Idle)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Pause(time.Second)
			call := t.Call("bash", `{"command":"make"}`)
			t.Pause(time.Second)
			t.Return(call, "")
			t.Say("写")
			t.Pause(time.Second)
		})
		w.Say(id, "编译")
		state(t, w, id, engine.Thinking)
		w.Sleep(time.Second)
		state(t, w, id, engine.Working)
		all, err := w.Whales(ctx, false)
		w.Must(err)
		if all[0].Status.Doing != "bash: make" {
			t.Errorf("doing %q", all[0].Status.Doing)
		}
		w.Sleep(time.Second)
		state(t, w, id, engine.Thinking)
		w.Sleep(time.Second)
		state(t, w, id, engine.Done)
	})
}

// Writing out a long file takes minutes, and the call for it comes at the end. Which
// file it is shows before.
func TestAFileBeingWrittenIsTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		drafts := func(t *enginetest.Turn) {
			t.Draft("bash", `{"description":"look"}`)
			t.Pause(time.Second)
			t.Draft("write", `{"content":"<p>"}`)
			t.Pause(time.Second)
			t.Draft("write", `{"file_path":"/tmp/a.html"}`)
			t.Pause(time.Second)
			t.Drop()
			t.Pause(time.Second)
			t.Draft("edit", `{"file_path":"/tmp/b.html"}`)
			t.Pause(time.Second)
			t.Return(t.Call("edit", `{"file_path":"/tmp/b.html"}`), "ok")
			t.Pause(time.Second)
		}
		want := []string{"", "", "write: /tmp/a.html", "", "edit: /tmp/b.html", ""}
		w.Dsh.Play(id, drafts)
		w.Say(id, "写个网页")
		for i, file := range want {
			s := w.Whale(id).Status
			if s.Drafting != file || s.State != engine.Thinking || !s.Answering {
				t.Errorf("step %d of the chat: %+v, want %q drafted", i, s, file)
			}
			w.Sleep(time.Second)
		}
		if s := w.Whale(id).Status; s.Answering || s.Drafting != "" {
			t.Errorf("at the end: %+v", s)
		}

		k := w.StartTask(id, "写网页", func(t *enginetest.Turn) { drafts(t); t.Hang() })
		for i, file := range want {
			if k := phase(t, w, k.ID, engine.TaskRunning); k.Drafting != file {
				t.Errorf("step %d of the task: %q, want %q", i, k.Drafting, file)
			}
			w.Sleep(time.Second)
		}
	})
}

// State says what the user has to know first. Whether the whale itself is at it in
// the chat is another thing: it can wait there, or leave the work to a long task.
func TestAWhaleAnswersOnlyWhileItIsAtItItself(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		answering := func(when string, want bool, st engine.WhaleState) {
			t.Helper()
			if s := w.Whale(id).Status; s.Answering != want || s.State != st {
				t.Errorf("%s: %+v, want %v in state %s", when, s, want, st)
			}
		}
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Pause(time.Hour); t.Do("bash", rm, ""); t.Hang() })
		answering("while its task works", false, engine.Working)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(2 * time.Hour) })
		w.Say(id, "在吗")
		answering("next to its task", true, engine.Thinking)
		w.Sleep(time.Hour + time.Minute)
		phase(t, w, k.ID, engine.TaskAwaitingApproval)
		answering("while the task asks", true, engine.Waiting)
		w.Sleep(time.Hour)
		answering("when only the task asks", false, engine.Waiting)

		other := w.NewWhale("阿白", "")
		id = other
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", rm, ""); t.Pause(time.Hour) })
		w.Say(id, "清理")
		answering("while it asks itself", false, engine.Waiting)
	})
}

func TestAPowerCutIsTold(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, quiet := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		ran := 0
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("memory_write", remember("先问再删", "先问再删", nil))
			t.Say("看看")
			t.Pause(time.Second)
			asker(&ran)(t)
		})
		w.Dsh.Play(quiet, func(t *enginetest.Turn) { t.Hang() })
		w.Say(id, "清理，先问再删")
		w.Say(quiet, "想想")
		w.Sleep(2 * time.Second)
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		w.Say(id, "快点") // on its way at that moment
		w.Kill()
		want := []string{"user sent: 清理，先问再删", "tool done: mcp__mywhale__memory_write 先问再删", "whale done: 看看", "tool stopped: bash rm -r build",
			"approval expired: 清掉旧的产物", "user failed: 快点", "notice cut_off", "notice lapsed", "notice memory: add 先问再删"}
		got := w.Lines(id)
		for i := range want {
			if i >= len(got) || !strings.HasPrefix(got[i], want[i]) {
				t.Fatalf("conversation:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
		lines(t, w, quiet, "user sent: 想想", "notice cut_off")
		// Told once, not at every start.
		w.Restart()
		if again := w.Lines(id); len(again) != len(got) {
			t.Errorf("after one more start:\n%s", strings.Join(again, "\n"))
		}
		if ran != 0 {
			t.Error("the action ran without approval")
		}
	})
}

func TestASlowSubscriberIsToldThatItMissedSomething(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		slow := w.Subscribe()
		defer slow.Close()
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			for range 10_000 {
				t.Say("字")
			}
		})
		w.Say(id, "写长点")
		contains(t, "conversation", w.Lines(id)[1], "whale done")
		first, ok := slow.Next(ctx)
		if !ok || first.Kind != engine.Lost {
			t.Fatalf("the first event is %q, want lost", first.Kind)
		}
		// From there on nothing is missing.
		at := -1
		for {
			e, _ := slow.Next(ctx)
			if e.Kind == engine.ReplyGrew {
				if at >= 0 && e.From != at {
					t.Fatalf("a piece starts at %d, want %d", e.From, at)
				}
				at = e.From + len(e.Text)
			}
			if e.Kind == engine.MessageChanged && e.Message.State == whale.StateDone {
				if len(e.Message.Text) != at {
					t.Errorf("the reply has %d bytes, the pieces end at %d", len(e.Message.Text), at)
				}
				return
			}
		}
	})
}

func TestAnEventsReaderCanGiveUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		sub := w.Subscribe()
		short, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if e, ok := sub.Next(short); ok {
			t.Errorf("got %+v", e)
		}
		sub.Close()
		if _, ok := sub.Next(ctx); ok {
			t.Error("an event after Close")
		}
	})
}

func TestClosingInTheMiddleOfEverything(t *testing.T) {
	// Run fails when a goroutine or dsh is left.
	enginetest.Run(t, func(w *enginetest.World) {
		a, b, c := w.NewWhale("小蓝", ""), w.NewWhale("阿白", ""), w.NewWhale("小黑", "")
		ran := 0
		w.Dsh.Play(a, busy)
		w.Dsh.Play(b, asker(&ran))
		w.Dsh.Play(c, fill(300_000))
		w.Dsh.PlayTidy(func(t *enginetest.Turn) { t.Hang() })
		w.Say(a, "一")
		w.Say(b, "二")
		w.Say(c, "三")
		w.Must(w.Close())
		if _, err := w.Send(ctx, a, engine.Outgoing{Key: "x", Text: "x"}); !errors.Is(err, engine.ErrClosed) {
			t.Errorf("sending after Close: %v", err)
		}
	})
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs, f.StopHangs = true, true })
		w.Say(id, "一")
		w.Must(w.Stop(ctx, id))
	})
}

func TestClosingWhileDshComesUpDoesNotWaitForIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		w.Dsh.Crash()
		w.Sleep(1500 * time.Millisecond)
		before := time.Now()
		w.Must(w.Close())
		if d := time.Since(before); d > 100*time.Millisecond {
			t.Errorf("Close took %s", d)
		}
	})
}

func TestQuittingKeepsWhatWasWrittenSoFar(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("一", "二", "三"); t.Hang() })
		w.Say(id, "数数")
		w.Restart() // before the next save is due
		contains(t, "conversation", strings.Join(w.Lines(id), "\n"), "whale stopped: 一二三", "notice cut_off")
	})
}

func TestOutstandingChecksOfLaterRounds(t *testing.T) {
	// docs/internals/testing.md lists what must never go wrong in silence. These have
	// nothing to stand on in the engine yet.
	for name, waits := range map[string]string{
		"the data of DeepSeek Harness itself is not touched": "the dsh package, the engine never goes near it",
	} {
		t.Run(name, func(t *testing.T) { t.Skip("waits for " + waits) })
	}
}
