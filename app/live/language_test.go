package live_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/locales"
)

var han = regexp.MustCompile(`\p{Han}`)

// busyDays 让两头鲸鱼把会给鲸鱼留话的事都碰一遍：支线做完、没核对上、没做成、被停、断了、
// 花到上限，问别的鲸鱼有回话和没回话，自动化，记忆，审批，最后断一次电。人写的和鲸鱼说的
// 全是英文，除了假的 dsh 自己的那几句，见 pretend。heard 是鲸鱼一路听到的。
//
// 支线和被问到的鲸鱼都过一会儿才说完：真的也是。一点时间都不花的话，它和派活的那头谁先说完
// 要看运气，对话里的两行就会换位置。
func busyDays(r *rig) (blue, bai int64, heard string) {
	r.T.Helper()
	blue, bai = r.NewWhale("Blue", "Reports"), r.NewWhale("Bai", "Accounts")
	asks := func(t *enginetest.Turn) {
		t.Ours("whale_ask", map[string]any{"whale_id": bai, "message": "How much?"})
		t.Say("Asked")
	}
	after := func(scene enginetest.Scene) enginetest.Scene {
		return func(t *enginetest.Turn) { t.Pause(time.Second); scene(t) }
	}
	task := func(title string, scene enginetest.Scene) {
		r.StartTask(blue, title, after(scene))
		r.Sleep(time.Minute)
	}
	task("Sort", func(t *enginetest.Turn) { t.Done("Sorted", map[string]any{"kind": "file", "path": "/no/such.md"}) })
	task("Fetch", func(t *enginetest.Turn) {
		t.Ours("task_finish", map[string]any{"task_id": t.Task(), "summary": "It wants a login", "failed": true})
	})
	task("Send", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
	k := r.StartTask(blue, "Clean", func(t *enginetest.Turn) { t.Use("bash", `{"command":"ls"}`, "x"); t.Pause(time.Hour) })
	r.must(r.sv.Tasks.Stop(k.ID))
	r.Dsh.Play(blue, asks)
	r.Dsh.Play(bai, after(func(t *enginetest.Turn) { t.Say("300") }))
	r.send(blue, "Ask Bai")
	r.Sleep(time.Minute)
	r.Dsh.Play(blue, asks)
	r.Dsh.Play(bai, func(t *enginetest.Turn) { t.Pause(time.Hour) })
	r.send(blue, "Ask again")
	r.must(r.sv.Conversations.Stop(bai))
	r.Dsh.Play(blue, func(t *enginetest.Turn) {
		t.Ours("memory_write", map[string]any{"kind": "fact", "content": "Reports are due on Friday"})
		t.Do("bash", `{"command":"rm -r build"}`, "Clean up")
	})
	r.send(blue, "Remember this and clean up")
	r.must(r.sv.Desk.Deny(r.sv.Pending.Items()[0].ID))
	_, err := r.sv.Routines.Create(blue, routines.Spec{Title: "Morning", Prompt: "Look", Timezone: "UTC", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
	r.must(err)
	r.must(r.Engine.SetLimits(context.Background(), engine.Limits{Day: 1_000_000, Task: 100, Run: 100}))
	task("Dig", func(t *enginetest.Turn) {
		t.Spend(200, 0, 1, 100_000)
		t.Pause(time.Second)
		t.Use("bash", `{"command":"ls"}`, "x")
	})
	r.Sleep(24 * time.Hour)
	r.send(blue, "So?")
	var said strings.Builder
	hear := func() {
		for _, p := range r.Dsh.Prompts() {
			said.WriteString(p.Text + "\n---\n")
		}
	}
	hear()
	r.again(r.Kill)
	r.send(blue, "And now?")
	hear()
	for _, id := range []int64{blue, bai} { // 工具回给它的话在 tool 那几行
		said.WriteString(strings.Join(r.Lines(id), "\n") + "\n")
	}
	return blue, bai, pretend.Replace(strings.ReplaceAll(said.String(), r.Dir, "DIR"))
}

// pretend 去掉假的 dsh 和起支线的帮手自己写的中文。
var pretend = strings.NewReplacer("，放后台", "", "放后台了", "", "做好了", "", "把", "", "这件事做完", "")

// 送给鲸鱼的话不跟着界面走：换一种语言把同样的事做一遍，鲸鱼听到的一个字不差，里面也没有我们写的中文。
func TestWhalesHearTheSameInEveryLanguage(t *testing.T) {
	heard := map[string]string{}
	for _, tag := range apptest.Languages {
		t.Run(tag, func(t *testing.T) {
			run(t, func(r *rig) {
				apptest.In(t, tag)
				_, _, heard[tag] = busyDays(r)
			})
		})
	}
	en, zh := heard["en"], heard["zh-Hans"]
	if en != zh {
		a, b := strings.Split(en, "\n"), strings.Split(zh, "\n")
		for i := range min(len(a), len(b)) {
			if a[i] != b[i] {
				t.Fatalf("第 %d 行不一样：\n英文界面 %s\n中文界面 %s", i, a[i], b[i])
			}
		}
		t.Fatalf("一边 %d 行，一边 %d 行", len(a), len(b))
	}
	for _, want := range []string{"/no/such.md", "It wants a login", "there was no network", "It was stopped.", "gave no answer", "300"} {
		if !strings.Contains(en, want) {
			t.Errorf("鲸鱼没听到 %q：\n%s", want, en)
		}
	}
	for line := range strings.Lines(en) {
		if han.MatchString(line) {
			t.Errorf("鲸鱼听到了我们写的中文：%s", line)
		}
	}
}

// 英文界面里，从引擎来的每一处都是英文。人写的和鲸鱼说的这里也都是英文，看得到汉字的就是漏了。
func TestNothingIsLeftInChinese(t *testing.T) {
	run(t, func(r *rig) {
		apptest.In(t, "en")
		blue, bai, _ := busyDays(r)
		r.Notifications()
		check := func(what string, all ...string) {
			t.Helper()
			for _, s := range all {
				s = pretend.Replace(s)
				if han.MatchString(s) {
					t.Errorf("%s里有汉字：%q", what, s)
				}
			}
		}
		for _, id := range []int64{blue, bai} {
			for _, e := range r.sv.Conversations.Entries(id, 0, 200) {
				switch e.Kind {
				case chat.Tool:
					for _, s := range e.Activity.Steps {
						check("动作", s.Do.Word(), s.Object)
					}
				case chat.Handoff:
					check("交接", e.Handover.What, e.Handover.Reason)
				case chat.Approval:
					check("审批", e.Request.Title, e.Request.Why, e.Request.Dir)
				default:
					check("对话", e.Text, e.Detail)
				}
			}
			for _, k := range r.sv.Tasks.Tasks(id) {
				check("支线", k.Summary, k.Doing)
				for _, e := range k.Evidence {
					check("证据", e.Title, e.Detail)
				}
			}
			for _, x := range r.sv.Routines.Routines(id) {
				check("自动化", x.When, x.Last)
				runs, err := r.sv.Routines.Runs(x.ID)
				r.must(err)
				for _, one := range runs {
					check("自动化的记录", one.Line)
				}
			}
		}
		for _, w := range r.sv.Whales.Whales() {
			check("鲸鱼列表", w.Last, w.Doing)
		}
		today, err := r.sv.Spending.Today()
		r.must(err)
		for _, p := range today.Parts {
			check("花费", p.What)
		}
	})
}

// 换语言当场就换：已经给出去的句子重写一遍，人和鲸鱼的原话一个字不动。
// 正等着你点头的那张卡片换了字，里面还是问的那一刻的文件，批准的就是你看到的。
func TestAnotherLanguageIsSpokenAtOnce(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		k := r.StartTask(id, "整理照片", func(t *enginetest.Turn) { t.Use("bash", `{"command":"ls"}`, "x"); t.Pause(time.Hour) })
		r.must(r.sv.Tasks.Stop(k.ID))
		if w := r.sv.Whales.Whales()[0]; w.Last != "已停" {
			t.Errorf("列表里最新的一行是 %q", w.Last)
		}
		file := filepath.Join(r.Dir, "a.md")
		if err := os.WriteFile(file, []byte("原来的"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Do("write", `{"file_path":"`+file+`","content":"新的"}`, "照你说的改")
		})
		r.send(id, "改一下")
		before := r.sv.Pending.Items()[0].Request
		if err := os.WriteFile(file, []byte("后来又变了"), 0o600); err != nil {
			t.Fatal(err)
		}

		apptest.In(t, "en")
		r.live.Reworded()
		r.Settle()
		stopped := slices.IndexFunc(v.all(), func(e chat.Entry) bool { return e.Kind == chat.Notice })
		if e := v.all()[stopped]; e.Text != "“整理照片” stopped" || !strings.HasPrefix(e.Detail, "Before that: ") {
			t.Errorf("对话里说的是 %q，%q", e.Text, e.Detail)
		}
		if got, _ := r.sv.Tasks.Task(k.ID); got.Summary != "You stopped it" {
			t.Errorf("支线说的是 %q", got.Summary)
		}
		after := r.sv.Pending.Items()[0].Request
		if before.Title != "写 a.md" || after.Title != "Write a.md" || after.Why != "照你说的改" {
			t.Errorf("卡片从 %q 换成了 %q，理由是 %q", before.Title, after.Title, after.Why)
		}
		if len(after.Changes) != 1 || after.Changes[0].Before != "原来的" || after.Changes[0].After != "新的" {
			t.Errorf("卡片里的文件成了 %+v", after.Changes)
		}
		v.same(r, id)
	})
}

// 通知在弹的时候才写成句子，几件并成一条也是。
func TestBannersInBothLanguages(t *testing.T) {
	run(t, func(r *rig) {
		id, other := r.NewWhale("Blue", ""), r.NewWhale("Bai", "")
		both := func(what string, ns []engine.Notification, zh, en string) {
			t.Helper()
			if len(ns) != 1 {
				t.Errorf("%s：弹了 %d 条", what, len(ns))
				return
			}
			for tag, want := range map[string]string{"zh-Hans": zh, "en": en} {
				apptest.In(t, tag)
				title, text := r.live.Banner(ns[0])
				if got := title + "｜" + text; got != want {
					t.Errorf("%s，%s：\n%q\n应当是\n%q", tag, what, got, want)
				}
			}
		}
		later := func() []engine.Notification { r.Sleep(2 * time.Minute); return r.Notifications() }
		done := func(t *enginetest.Turn) { t.Done("ok") }
		r.StartTask(id, "Sort", done)
		both("一件", later(), "Blue｜Sort：它说做完了：ok", "Blue｜Sort: It says it’s done: ok")
		r.StartTask(id, "A", done)
		r.StartTask(id, "B", done)
		both("同一头的两件", later(), "Blue：2 件｜A：它说做完了：ok\nB：它说做完了：ok", "Blue: 2 things｜A: It says it’s done: ok\nB: It says it’s done: ok")
		r.StartTask(id, "A", done)
		r.StartTask(other, "B", done)
		both("两头的", later(), "2 条支线做完了｜Blue：A：它说做完了：ok\nBai：B：它说做完了：ok", "2 threads are done｜Blue: A: It says it’s done: ok\nBai: B: It says it’s done: ok")
		r.StartTask(id, "A", func(t *enginetest.Turn) { t.Fail(engine.Offline, "") })
		both("没做成", later(), "Blue｜A：没做完：网络断了", "Blue｜A: Not finished: no internet connection")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", `{"command":"rm -r build"}`, "") })
		r.send(id, "Clean")
		both("没说理由的删除", later(), "Blue｜删掉 build：rm -r build", "Blue｜Delete build: rm -r build")
		r.must(r.sv.Desk.Deny(r.sv.Pending.Items()[0].ID))
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", `{"command":"rm -r build"}`, "占地方") })
		r.send(id, "Clean")
		both("说了理由的删除", later(), "Blue｜删掉 build：占地方", "Blue｜Delete build: 占地方")
		r.must(r.sv.Desk.Deny(r.sv.Pending.Items()[0].ID))
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Do("bash", `{"command":"make"}`, "") })
		r.send(id, "Build")
		both("没说理由的审批", later(), "Blue｜运行一条命令：make", "Blue｜Run a command: make")
	})
}

// 内置的浏览器叫什么跟着界面，你自己起的名字不动。
func TestTheBrowserIsNamedInTheLanguage(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("Blue", "")
		r.must(r.sv.Connectors.SetBrowser(true))
		apptest.In(t, "en")
		r.live.Reworded()
		for _, c := range r.sv.Connectors.Connectors() {
			if c.Browser && c.Title != locales.SettingsBrowser() || han.MatchString(c.Title+c.Why) {
				t.Errorf("浏览器叫 %q，%q", c.Title, c.Why)
			}
		}
	})
}
