package live_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/theme"
)

// 第二轮的能力，从窗口走到假的 dsh 再回来。

// hands 让鲸鱼把一件事放到后台做，scenes 是那条支线一回合一回合怎么做。
func (d *desk) hands(whale int64, title string, scenes ...enginetest.Scene) {
	d.T.Helper()
	d.Dsh.PlayTask(whale, scenes...)
	d.Dsh.Play(whale, func(t *enginetest.Turn) {
		if answer, refused := t.Ours("task_start", map[string]any{"title": title, "brief": "把" + title + "这件事做完"}); refused {
			d.T.Errorf("支线没起来：%s", answer)
		}
		t.Say("放后台了")
	})
	d.say(title)
	d.pass(time.Second)
}

// group 报告有没有一组叫这个名字，读屏听到的就是它。
func (d *desk) group(name string) bool {
	_, ok := d.ui.AccessByRole(ui.RoleGroup, name)
	return ok
}

func (d *desk) grouped(name string) {
	d.T.Helper()
	if !d.group(name) {
		var all []string
		for _, a := range d.ui.AccessAll() {
			if a.Role == ui.RoleGroup && a.Name != "" {
				all = append(all, a.Name)
			}
		}
		d.T.Fatalf("没有「%s」这一组，有的是 %q", name, all)
	}
}

// inbox 去「需要你的」，back 回到第一头鲸鱼。
func (d *desk) inbox() { d.ui.Key(ui.Cmd|ui.Shift, ui.KeyI); d.pass(time.Second) }
func (d *desk) back()  { d.ui.Key(ui.Cmd, ui.Key1); d.pass(time.Second) }

func TestWindowTaskNeedsYouAndIsDone(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.hands(id, "整理发票", func(t *enginetest.Turn) {
			t.Ours("task_progress", map[string]any{"task_id": t.Task(), "note": "在看第 3 张"})
			t.Spend(9_000, 1_000, 10_000, 100_000)
			t.Pause(time.Minute)
			file := filepath.Join(t.Dir(), "汇总.md")
			if err := os.WriteFile(file, []byte("共 3 张"), 0o600); err != nil {
				panic(err)
			}
			if t.Do("bash", `{"command":"make 汇总"}`, "合成一份") {
				t.Done("整理好了", map[string]any{"kind": "file", "path": file}, map[string]any{"kind": "link", "url": "https://example.com"})
			}
		})
		d.shows("放后台了")
		d.grouped("支线：整理发票，在做")
		d.press("整理发票，在做")
		d.shows("在看第 3 张") // 它报的进度就写在经过里，不用点开
		if d.ui.HasText("报进度 1 次") {
			t.Errorf("进度还是笼统的一句：%q", d.ui.Texts())
		}
		d.ui.Key(0, ui.KeyEscape)
		d.pass(time.Second)
		d.pass(time.Minute)
		d.grouped("支线：整理发票，等你批准")
		d.shows("等你批准")

		d.inbox()
		d.shows("make 汇总")
		d.press("批准")
		d.pass(time.Second)
		d.shows("没有需要你的事")

		d.back()
		k, _ := d.sv.Tasks.Task(d.sv.Tasks.Tasks(id)[0].ID)
		d.grouped("支线：整理发票，做完了，已核对")                                // 文件核对过了，链接没去核对，下面分开写着
		row, ok := d.ui.AccessByRole(ui.RoleButton, "整理发票，做完了，已核对") // 核对过的收成一行，点开看证据
		if !ok {
			t.Fatal("卡片点不开")
		}
		d.ui.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y + row.Bounds.H/2})
		d.pass(time.Second)
		d.shows("整理好了")
		if row, ok := d.ui.AccessByRole(ui.RoleButton, "快速查看 汇总.md"); !ok || !strings.HasSuffix(row.Description, "，已核对") {
			t.Errorf("证据里的文件是 %+v", row)
		}
		d.grouped("https://example.com，没核对上：链接没去核对")
		if k.Spent != 10_000 || k.Guessed != 0 {
			t.Errorf("花了 %d，估的 %d", k.Spent, k.Guessed)
		}
	})
}

func TestWindowStopsATask(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.hands(id, "整理照片", func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"mv a b"}`, "")
			t.Hang()
		})
		d.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Second })
		d.press("整理照片，在做") // 推进来它自己的那一页，停在输入框右端
		d.press("停下")
		d.shows("正在停")
		d.hides("已停")
		d.pass(5 * time.Second)
		d.grouped("支线：整理照片，已停")
		d.shows("运行 mv a b")
	})
}

func TestWindowTaskAtItsLimit(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.must(d.Engine.SetLimits(context.Background(), engine.Limits{Day: 1_000_000, Task: 1_000, Run: 1_000}))
		d.hands(id, "翻译", func(t *enginetest.Turn) {
			t.Call("bash", `{"command":"sleep 99"}`)
			t.Spend(2_000, 0, 2_000, 100_000)
			t.Hang()
		})
		d.pass(5 * time.Second)
		d.grouped("支线：翻译，中断了")
		d.shows("到上限了")
	})
}

// 自动化：到点就做，停着就不做，右键能马上做一次，睡过头几次只补一次。
// 引擎的钟在 UTC，这台电脑的钟定在东八区，自动化后面才写着（UTC），不看跑测试的电脑在哪。
func TestWindowRoutines(t *testing.T) {
	was := time.Local
	time.Local = time.FixedZone("CST", 8*60*60)
	t.Cleanup(func() { time.Local = was })
	window(t, func(d *desk) {
		id := d.main()
		d.say("你好") // 一句话没说过的对话不显示右栏
		made, err := d.sv.Routines.Create(id, routines.Spec{Title: "看天气", Prompt: "看天气", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
		d.must(err)
		d.pass(time.Second)
		d.grouped("自动化")
		d.shows("看天气")
		d.shows("每天 09:00")
		runs := func(want int) routines.Run {
			d.T.Helper()
			rs, err := d.sv.Routines.Runs(made.ID)
			d.must(err)
			if len(rs) != want {
				d.T.Fatalf("做了 %d 次，应当是 %d 次：%+v", len(rs), want, rs)
			}
			return rs[0]
		}
		fine := func(t *enginetest.Turn) { t.Done("今天晴") }

		d.Dsh.PlayTask(id, fine)
		d.Sleep(10 * time.Hour) // 从半夜睡到九点以后
		d.pass(time.Second)
		runs(1)
		d.grouped("支线：看天气，它说做完了")
		d.shows("今天晴")

		turn := func(item string) {
			d.T.Helper()
			d.must(d.ui.RightClick("每天 09:00（UTC）"))
			d.must(d.ui.ChooseMenuItem(item))
			d.pass(time.Second)
		}
		turn("停用")
		if !d.sv.Routines.Routines(id)[0].Paused {
			t.Fatal("停用了，却没停")
		}
		d.Sleep(48 * time.Hour)
		d.pass(time.Second)
		runs(1)

		d.Dsh.PlayTask(id, fine)
		if err := d.ui.RightClick("每天 09:00（UTC）"); err != nil {
			t.Fatal(err)
		}
		d.must(d.ui.ChooseMenuItem("现在做一次"))
		d.pass(time.Minute)
		if r := runs(2); r.Cause != routines.Manual {
			t.Errorf("手动做的那次记成 %+v", r)
		}

		turn("启用")
		d.Dsh.PlayTask(id, fine)
		d.Pretend(3 * 24 * time.Hour)
		d.Woke()
		d.pass(time.Minute)
		if r := runs(3); r.Missed != 2 || r.Cause == routines.Manual {
			t.Errorf("睡过头补的是 %+v", r)
		}
		d.shows("错过了 3 次，只补 ")
	})
}

// 归档从头走到尾：收起，它的自动化不再做，说一句话回来，问一次自动化接不接着。
func TestWindowArchive(t *testing.T) {
	window(t, func(d *desk) {
		d.main()
		id := d.begin("东京之行")
		_, err := d.sv.Routines.Create(id, routines.Spec{Title: "看机票", Prompt: "看机票", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
		d.must(err)
		d.pass(time.Second)
		d.ui.Key(ui.Cmd|ui.Ctrl, ui.KeyA)
		d.pass(time.Second)
		d.shows("已归档")
		if r := d.sv.Routines.Routines(id)[0]; !r.Paused {
			t.Errorf("归档了，自动化还开着：%+v", r)
		}
		d.win.Go(id)
		d.pass(time.Second)
		d.say("酒店订好了")
		d.pass(time.Second)
		d.shows("归档时停用了 1 条自动化")
		d.press("启用")
		d.pass(time.Second)
		if r := d.sv.Routines.Routines(id)[0]; r.Paused || d.ui.HasText("归档时停用了 1 条自动化") || d.ui.HasText("已归档") {
			t.Errorf("回来以后：%+v，画面上是 %q", r, d.ui.Texts())
		}
	})
}

// 交接两边都看得见：问的那边和干活的那边。
func TestWindowHandover(t *testing.T) {
	window(t, func(d *desk) {
		one := d.main()
		two := d.begin("每月对账")
		d.back()
		d.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Ours("whale_ask", map[string]any{"whale_id": two, "message": "对一下 12 月的账"})
			t.Say("问了每月对账")
		})
		d.Dsh.Play(two, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("对上了") })
		d.say("对账")
		d.shows("对一下 12 月的账")
		d.hides("对上了")
		d.pass(5 * time.Minute)
		d.shows("对上了")
		d.ui.Key(ui.Cmd, ui.Key2)
		d.pass(time.Second)
		d.shows("对一下 12 月的账")
		d.shows("对上了")
		d.hides("问了每月对账")
	})
}

// 转发以后界面不自己跳。那头的回答回到这边的卡片上，卡片上回一句直接到那头，那头再答就换掉卡片上的。
// 「去那边」去那头，那头一行从哪转发来，底下是你的原话，点它回来。
func TestWindowForward(t *testing.T) {
	window(t, func(d *desk) {
		one := d.main()
		two := d.begin("每月对账")
		d.back()
		d.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Ours("whale_ask", map[string]any{"whale_id": two, "message": "房租交了 3200", "forward": true})
			t.Say("这是「每月对账」那边的事，我把这句转发过去了")
		})
		d.Dsh.Play(two, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("记进三月的账了") })
		d.say("房租交了 3200")
		d.pass(5 * time.Minute)
		d.shows("已转发到")
		d.shows("跟小鲸说")
		d.hides("转发来")
		d.shows("记进三月的账了")

		d.Dsh.Play(two, func(t *enginetest.Turn) { t.Say("改成四月的了") })
		d.must(d.ui.Focus("回复每月对账"))
		d.say("记到四月")
		d.pass(time.Minute)
		d.shows("跟小鲸说")
		d.shows("改成四月的了")
		d.hides("记进三月的账了")
		if said := d.mine(one); len(said) != 2 { // 开新目标的那一句，和转发走的那一句
			t.Errorf("卡片上回的那句不该经过小鲸，小鲸听到的是 %q", said)
		}
		if said := d.mine(two); !slices.Equal(said, []string{"user sent: 记到四月"}) { // 转发来的和小鲸写的开头都不算你在那里说的
			t.Errorf("每月对账那里你说过的只该有卡片上回的那句，是 %q", said)
		}

		d.press("去每月对账那边")
		d.pass(time.Second)
		d.shows("转发来")
		d.shows("记到四月")
		d.pressEdge("从小鲸转发来：房租交了 3200")
		d.pass(time.Second)
		d.shows("跟小鲸说")
		d.shows("已转发到")
	})
}

// pressEdge 点按钮靠左头的地方。转发那一行中间是鲸鱼的名字，点名字是看一眼，点别处才是跳过去。
func (d *desk) pressEdge(name string) {
	d.T.Helper()
	at := slices.DeleteFunc(d.ui.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleButton || a.Name != name })
	if len(at) == 0 {
		d.T.Fatalf("没有「%s」这个按钮，窗口里是 %q", name, d.ui.Texts())
	}
	b := at[len(at)-1].Bounds
	d.ui.ClickAt(ui.Point{X: b.X + b.H/2, Y: b.Y + b.H/2})
	d.pass(50 * time.Millisecond)
}

// 点别的鲸鱼的头像先看一眼，看完点「打开」才去那头。
func TestWindowPeek(t *testing.T) {
	window(t, func(d *desk) {
		one := d.main()
		two := d.begin("每月对账")
		d.back()
		d.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Ours("whale_ask", map[string]any{"whale_id": two, "message": "房租交了 3200", "forward": true})
			t.Say("转发过去了")
		})
		d.Dsh.Play(two, func(t *enginetest.Turn) { t.Say("记进三月的账了") })
		d.say("房租交了 3200")
		d.pass(5 * time.Minute)
		d.hides("打开")
		d.press("每月对账，看一眼")
		d.pass(time.Second)
		d.shows("打开")
		d.shows("跟小鲸说")
		d.press("打开")
		d.pass(time.Second)
		d.shows("跟每月对账说")
		d.hides("跟小鲸说")
		d.hides("打开")
	})
}

// 要文件夹和提议新鲸鱼都问你，拒绝了就没有，点头了才有。
func TestWindowNothingNewWithoutYou(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		dir, err := filepath.EvalSymlinks(t.TempDir())
		d.must(err)
		folder := func(t *enginetest.Turn) {
			t.Ours("folder_request", map[string]any{"path": dir, "reason": "发票都在那"})
		}
		whale := func(t *enginetest.Turn) {
			t.Ours("whale_propose", map[string]any{"codename": "每月对账", "duty": "每个月底对一遍账", "message": "每个月底对一遍账"})
		}
		for _, c := range []struct {
			ask             enginetest.Scene
			press           string
			folders, whales int
		}{{folder, "拒绝", 0, 1}, {folder, "批准", 1, 1}, {whale, "不建了", 1, 1}, {whale, "创建", 1, 2}} {
			was := [2]int{len(d.sv.Folders.Folders()), len(d.sv.Whales.Whales())}
			d.Dsh.Play(id, c.ask)
			d.must(d.ui.Focus("跟小鲸说"))
			d.say("整理")
			d.pass(time.Second)
			if now := [2]int{len(d.sv.Folders.Folders()), len(d.sv.Whales.Whales())}; now != was {
				t.Fatalf("还没点头，文件夹和鲸鱼就从 %v 变成了 %v", was, now)
			}
			d.press(c.press)
			d.pass(time.Minute)
			if f, w := len(d.sv.Folders.Folders()), len(d.sv.Whales.Whales()); f != c.folders || w != c.whales {
				t.Errorf("点了%s，文件夹 %d 个，鲸鱼 %d 头，应当是 %d 和 %d", c.press, f, w, c.folders, c.whales)
			}
		}
		d.shows("跟小鲸说") // 建好了人还在小鲸这里
	})
}

// 通知：窗口在最前面又正看着它就不弹，别的时候弹，静音了也不弹。点了回到那条支线的卡片。
func TestWindowAndNotifications(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.back()
		ask := func() []engine.Notification {
			d.Notifications()
			d.hands(id, "整理发票", func(t *enginetest.Turn) { t.Done("好了") })
			d.pass(5 * time.Minute)
			return d.Notifications()
		}
		d.ui.SetWindowActive(true)
		d.pass(time.Second)
		if n := ask(); len(n) != 0 {
			t.Errorf("正看着它，弹了 %+v", n)
		}
		d.ui.SetWindowActive(false)
		d.pass(time.Second)
		got := ask()
		if len(got) != 1 || got[0].WhaleID != id || got[0].Kind != engine.NotifyTaskDone {
			t.Fatalf("窗口在后面，弹了 %+v", got)
		}
		d.ui.SetWindowActive(true)
		d.inbox()
		if n := unseen(d, id); len(n) != 1 {
			t.Errorf("在看「需要你的」，弹了 %+v", n)
		}
		d.must(d.sv.Notices.Mute(notices.TaskDone, true))
		if n := unseen(d, id); len(n) != 0 {
			t.Errorf("静音了，弹了 %+v", n)
		}

		d.win.Visit(got[0].WhaleID, got[0].MessageID, got[0].TaskID)
		d.pass(time.Second)
		d.shows("放后台了")
		d.inbox()
		d.win.Visit(id, 0, got[0].TaskID) // 没说哪一条，就去卡片
		d.pass(time.Second)
		d.grouped("支线：整理发票，它说做完了")
		d.win.Visit(id+99, 0, 0) // 那头鲸鱼不在了
		d.pass(time.Second)
		d.shows("没有需要你的事")
	})
}

// unseen 不经过窗口起一条支线，给没在看对话的时候用。
func unseen(d *desk, whale int64) []engine.Notification {
	d.T.Helper()
	d.Notifications()
	d.StartTask(whale, "整理发票", func(t *enginetest.Turn) { t.Done("好了") })
	d.pass(5 * time.Minute)
	return d.Notifications()
}

// 支线交上来的文件，右栏里有，点得开。
func TestWindowFiles(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		var looked []string
		d.win.Peek.Show = func(paths []string, _ int, _ func(int) (ui.Rect, bool)) error {
			looked = paths
			return nil
		}
		d.Dsh.Play(id, func(t *enginetest.Turn) {
			var paths []string
			for _, name := range []string{"发票.md", "汇总.csv"} {
				p := filepath.Join(t.Dir(), name)
				if err := os.WriteFile(p, []byte("一"), 0o600); err != nil {
					panic(err)
				}
				paths = append(paths, p)
			}
			t.Ours("present", map[string]any{"paths": paths, "note": "都在这"})
		})
		d.say("交")
		d.pass(time.Second)
		d.shows("都在这")
		d.grouped("产物")
		for _, name := range []string{"快速查看 发票.md", "快速查看 汇总.csv"} { // 对话里一张卡，右栏里一行
			if n := len(slices.DeleteFunc(d.ui.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleButton || a.Name != name })); n != 2 {
				t.Errorf("「%s」有 %d 处", name, n)
			}
		}
		d.must(d.ui.Click("发票.md"))
		d.pass(time.Second)
		if len(looked) != 2 || !strings.HasSuffix(looked[0], "发票.md") {
			t.Errorf("点了文件，看的是 %q", looked)
		}
	})
}

// 搜到的话是支线经过里的，要落到那一条上：主对话停在它的卡片，经过打开，停在搜到的那句。
func TestWindowSearchGoesInsideATask(t *testing.T) {
	const word = "暗号是向日葵"
	work := func(t *enginetest.Turn) {
		for i := range 60 {
			if i == 5 {
				t.Say(word)
			}
			t.Say(fmt.Sprintf("看完第 %d 张", i+1))
		}
		t.Done("整理好了")
	}
	for name, start := range map[string]func(d *desk, id int64){
		"交代的": func(d *desk, id int64) { d.hands(id, "整理发票", work) },
		"自动化": func(d *desk, id int64) {
			d.Dsh.PlayTask(id, work)
			r, err := d.CreateRoutine(context.Background(), id, engine.RoutineSpec{Title: "整理发票", Prompt: "整理", Trigger: engine.RoutineTrigger{Cron: "0 9 * * *"}})
			d.must(err)
			_, err = d.RunRoutine(context.Background(), r.ID)
			d.must(err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			window(t, func(d *desk) {
				id := d.main()
				d.say("早")
				start(d, id)
				d.pass(time.Minute)
				for i := range 20 { // 把卡片顶出去
					d.say(fmt.Sprintf("闲聊 %d", i))
				}
				d.hides(word)
				if d.group("支线：整理发票，它说做完了") {
					t.Fatal("卡片还在眼前，试不出来")
				}
				d.inbox()
				for range 2 { // 已经开着，再搜一次也一样
					d.ui.Key(ui.Cmd, ui.KeyK)
					d.ui.Type("向日葵")
					d.enter()
					d.pass(time.Second)
					d.grouped("支线里的对话：整理发票")
					d.shows(word)
					d.grouped("支线：整理发票，它说做完了")
				}
			})
		})
	}
}

// 在支线那一页说的话交给引擎里的那条支线，它在手上这一回合里就听到，话留在它的经过里。
func TestWindowTalksToATask(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		heard := make(chan string, 1)
		d.hands(id, "整理照片", func(t *enginetest.Turn) {
			t.Say("在干")
			heard <- t.Steered().Text
			t.Done("好了")
		})
		d.press("整理照片，在做")
		d.ui.Type("先做 12 月的")
		d.ui.Key(0, ui.KeyEnter)
		d.pass(time.Second)
		select {
		case got := <-heard:
			if !strings.Contains(got, "先做 12 月的") {
				t.Errorf("支线听到的是 %q", got)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("支线没听到")
		}
		d.pass(time.Second)
		d.shows("先做 12 月的")
	})
}

// Cmd+K 搜到支线经过里的话，推进来的支线那一页停在写着那几个字的地方。一条话常常比一屏高，
// 停在这一条上不够。
func TestWindowSearchLandsOnTheLine(t *testing.T) {
	const word = "灯塔那张发票少了抬头。"
	more := strings.Repeat("还有很多话要说，一段接一段。\n\n", 60)
	for name, c := range map[string]struct {
		said   string
		before func(d *desk)
	}{
		"at the start of a long message": {word + "\n\n" + more, func(*desk) {}},
		"at the end of a long message":   {more + word, func(*desk) {}},
		"with the right column closed":   {more + word, func(d *desk) { d.ui.Key(ui.Cmd|ui.Alt, ui.KeyI); d.pass(time.Second) }},
	} {
		t.Run(name, func(t *testing.T) {
			window(t, func(d *desk) {
				d.hands(d.main(), "整理发票", func(t *enginetest.Turn) {
					t.Say(c.said)
					for i := range 30 {
						t.Use("bash", `{"command":"ls"}`, "好")
						t.Say(fmt.Sprintf("第 %d 张看过了。", i+1))
					}
					t.Done("整理好了")
				})
				d.pass(time.Minute)
				c.before(d)
				d.ui.Key(ui.Cmd, ui.KeyK)
				d.ui.Type("灯塔")
				d.enter()
				d.pass(time.Second)
				for _, a := range d.ui.AccessAll() {
					b := a.Bounds
					if strings.HasSuffix(a.Name, word) && b.H > 0 && b.H < 40 && b.X >= theme.SidebarWidth && b.Y >= theme.BarHeight && b.Y+b.H <= theme.WindowHeight {
						return
					}
				}
				t.Error("应当看得到搜到的那一行")
			})
		})
	}
}

// 你和那句话一起给的文件跟着转发过去：那头那一行底下，你的原话下面就是它。
func TestWindowForwardTakesTheFiles(t *testing.T) {
	window(t, func(d *desk) {
		one := d.main()
		two := d.begin("每月对账")
		d.back()
		bill := filepath.Join(t.TempDir(), "三月房租.txt")
		d.must(os.WriteFile(bill, []byte("pdf"), 0o600))
		d.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Ours("whale_ask", map[string]any{"whale_id": two, "message": "房租交了 3200", "forward": true})
			t.Say("这是「每月对账」那边的事，我把这句转发过去了")
		})
		d.Dsh.Play(two, func(t *enginetest.Turn) { t.Say("记进三月的账了") })
		d.must(d.sv.Conversations.Send(one, chat.Draft{Text: "房租交了 3200", Attachments: []chat.Attachment{{Name: "三月房租.txt", Path: bill, Size: 3}}}))
		d.pass(time.Minute)
		d.win.Go(two)
		d.pass(time.Second)
		d.shows("转发来")
		d.shows("三月房租.txt")
	})
}
