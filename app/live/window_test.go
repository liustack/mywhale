package live_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/theme"
)

// 从窗口一直走到假的 dsh：真的窗口、真的适配、真的引擎、真的数据库。

// desk 是开在 rig 上的主窗口，不真的显示出来。
type desk struct {
	*rig
	win   *app.Window
	ui    *ui.Tester
	saved app.Saved
}

func window(t *testing.T, f func(d *desk)) {
	t.Helper()
	run(t, func(r *rig) {
		d := &desk{rig: r}
		d.open()
		defer func() { d.shut() }()
		f(d)
	}, func(c *engine.Config) { c.FirstWhale = "小鲸" })
}

// shut 关掉窗口。它定的语言要还回去，不然后面没有窗口的测试也跟着说它的。
func (d *desk) shut() {
	d.ui.SetLocale("")
	d.ui.Close()
}

func (d *desk) open() {
	d.win = app.NewWindow(d.sv, d.saved)
	d.ui = ui.NewTesterWith(d.win.View, theme.WindowWidth, theme.WindowHeight, ui.TesterOptions{Now: time.Now()})
	d.ui.SetLocale("zh-CN")
	d.pass(time.Second)
}

// pass 让引擎和窗口一起过这么久。
func (d *desk) pass(t time.Duration) {
	d.Sleep(t)
	d.ui.Advance(t)
	d.ui.Advance(600 * time.Millisecond) // 动画走完
	d.Settle()                           // 窗口刚交出去的，引擎收下
}

// reopen 关掉窗口和引擎，再用同一个数据库开起来。how 是怎么关的。
func (d *desk) reopen(how func()) {
	d.saved = d.win.Now()
	d.ui.Close()
	d.again(how)
	d.open()
}

func (d *desk) say(text string) {
	d.T.Helper()
	d.ui.Type(text)
	d.enter()
}

func (d *desk) enter() {
	d.ui.Key(0, ui.KeyEnter)
	d.pass(50 * time.Millisecond)
}

func (d *desk) press(name string) {
	d.T.Helper()
	at := slices.DeleteFunc(d.ui.AccessAll(), func(a ui.AccessInfo) bool { return a.Role != ui.RoleButton || a.Name != name })
	if len(at) == 0 {
		d.T.Fatalf("没有「%s」这个按钮，窗口里是 %q", name, d.ui.Texts())
	}
	b := at[len(at)-1].Bounds
	d.ui.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	d.pass(50 * time.Millisecond)
}

func (d *desk) shows(what string) {
	d.T.Helper()
	if !d.ui.HasText(what) {
		d.T.Fatalf("窗口里没有「%s」，有的是 %q", what, d.ui.Texts())
	}
}

func (d *desk) hides(what string) {
	d.T.Helper()
	if d.ui.HasText(what) {
		d.T.Fatalf("窗口里不该有「%s」：%q", what, d.ui.Texts())
	}
}

// main 是小鲸的号，窗口一打开就在它的对话里。
func (d *desk) main() int64 {
	d.T.Helper()
	d.shows("跟小鲸说")
	return d.sv.Whales.Whales()[0].ID
}

// begin 翻到空白页，用一句话建一头，返回它的号。名字先用这句话的开头。
func (d *desk) begin(text string) int64 {
	d.T.Helper()
	d.ui.Key(ui.Cmd, ui.KeyN)
	d.pass(time.Second)
	d.shows("心里在想什么事？")
	was := len(d.sv.Whales.Whales())
	d.say(text)
	all := d.sv.Whales.Whales()
	if len(all) != was+1 {
		d.T.Fatalf("发出去以后有 %d 头，原来 %d 头：%q", len(all), was, d.ui.Texts())
	}
	d.pass(5 * time.Second) // dsh 认识它
	return all[was].ID
}

func (d *desk) mine(whale int64) (said []string) {
	for _, l := range d.Lines(whale) {
		if strings.HasPrefix(l, "user") {
			said = append(said, l)
		}
	}
	return said
}

// 第一次打开：直接在小鲸的对话里，说一句，看着回复一个字一个字出来。
func TestWindowFirstWords(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Pause(time.Second)
			t.Say("早")
			t.Pause(time.Second)
			t.Say("上好，")
			t.Pause(time.Second)
			t.Say("今天做什么？")
		})
		d.say("你好")
		d.shows("你好")
		d.shows("已送达")
		d.hides("早")
		d.pass(time.Second)
		d.shows("早")
		d.hides("早上好")
		d.pass(time.Second)
		d.shows("早上好，")
		d.hides("今天做什么")
		d.pass(time.Second)
		d.shows("早上好，今天做什么？")
	})
}

func TestWindowRetriesWithoutSayingTwice(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.Dsh.Do(func(f *enginetest.Faults) { f.Send = []error{errors.New("no")} })
		d.say("你好")
		d.shows("没发出去")
		d.press("重试")
		d.hides("没发出去")
		d.shows("ok")
		if got := d.mine(id); !slices.Equal(got, []string{"user sent: 你好"}) {
			t.Errorf("重试以后存着 %q", got)
		}
		if n := len(d.Dsh.Chat(id)); n != 1 {
			t.Errorf("dsh 收到了 %d 次", n)
		}
		d.Logged()
	})
}

// 它正忙着，你插一句，它当场就听见。
func TestWindowSpeaksUpWhileBusy(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Settle("我先整理照片。")
			t.Settle("好，改成" + t.Steered().Text)
		})
		d.say("整理照片")
		d.shows("我先整理照片。")
		d.say("先整理发票")
		d.shows("好，改成先整理发票")
		if got := d.Dsh.Chat(id); len(got) != 2 || got[1].Mode != engine.Steer {
			t.Errorf("插话没有插进这一回合：%+v", got)
		}
	})
}

// 能选好几个的，数字键勾，Return 交，过了能反悔的那一会儿鲸鱼就收到。
func TestWindowAnswersWithSeveral(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		var got []engine.Answer
		d.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Question(engine.Question{ID: "q", Text: "写哪几样？", Choices: []engine.Choice{{Label: "甲"}, {Label: "乙"}, {Label: "丙"}}, Multi: true})
		})
		d.say("写发布说明")
		d.ui.ClickAt(ui.Point{X: 620, Y: 60}) // 点空白处，不在打字了
		for _, k := range []ui.Key{ui.Key3, ui.Key1, ui.KeyEnter} {
			d.ui.Key(0, k)
			d.pass(50 * time.Millisecond)
		}
		d.shows("甲、丙")
		if got != nil {
			t.Error("还能反悔就交出去了")
		}
		d.pass(6 * time.Second)
		d.Settle() // 答案这时才从窗口交出去，等它走到
		if len(got) != 1 || !slices.Equal(got[0].Choices, []string{"甲", "丙"}) {
			t.Errorf("鲸鱼收到 %+v", got)
		}
	})
}

func TestWindowApprovesAndDenies(t *testing.T) {
	for _, c := range []struct {
		button, after string
		done          bool
	}{{"批准", "已批准", true}, {"拒绝", "已拒绝", false}} {
		t.Run(c.after, func(t *testing.T) {
			window(t, func(d *desk) {
				id := d.main()
				var done bool
				d.Dsh.Play(id, func(t *enginetest.Turn) {
					done = t.Do("bash", `{"command":"git push --tags"}`, "要推标签")
					t.Say("说完了")
				})
				d.say("发版")
				d.shows("运行一条命令")
				d.shows("git push --tags")
				d.hides("说完了")
				if n := len(d.sv.Pending.Items()); n != 1 {
					t.Errorf("待处理里有 %d 件，应当有 1 件", n)
				}
				d.press(c.button)
				d.shows(c.after)
				d.shows("说完了")
				if done != c.done {
					t.Errorf("点了%s，dsh 那边做没做：%v", c.button, done)
				}
				if n := len(d.sv.Pending.Items()); n != 0 {
					t.Errorf("定完了，待处理里还有 %d 件", n)
				}
			})
		})
	}
}

// 停下是真停：先说正在停，都停了才说已停。
func TestWindowStops(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("我说很久")
			t.Call("bash", `{"command":"sleep 99"}`)
			t.Hang()
		})
		d.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Second })
		d.say("说很久")
		d.press("停下")
		if !d.has("正在停") {
			t.Fatalf("按了停下，没说正在停：%q", d.ui.Texts())
		}
		d.hides("已停")
		d.pass(2 * time.Second)
		d.shows("已停")
		if d.has("正在停") || d.has("停下") {
			t.Errorf("停了还说在停：%q", d.ui.Texts())
		}
	})
}

// has 报告有没有叫这个名字的按钮。
func (d *desk) has(button string) bool {
	return slices.ContainsFunc(d.ui.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleButton && a.Name == button })
}

// 关掉重开和断电重开，对话都在，没做完的说得清楚。
func TestWindowComesBack(t *testing.T) {
	window(t, func(d *desk) {
		id := d.main()
		d.say("第一句")
		d.shows("ok")
		d.reopen(d.Restart)
		d.shows("第一句")
		d.shows("ok")

		d.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("说到一半")
			t.Hang()
		})
		d.say("第二句")
		d.shows("说到一半")
		d.pass(time.Second) // 每隔一会儿存一次
		d.ui.Type("没写完的草稿")
		d.pass(time.Second)
		d.reopen(d.Kill)
		d.shows("第一句")
		d.shows("说到一半")
		d.shows("没写完的草稿")
		if d.has("停下") {
			t.Error("断电前的那一回合已经没了，不该还显示在忙")
		}

		// 送到一半断电的那句，重开后送得出去，而且只有一句。
		d.ui.Key(ui.Cmd, ui.KeyA)
		d.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		d.say("第三句")
		d.hides("已送达")
		d.reopen(d.Kill)
		d.shows("第三句")
		if d.ui.HasText("没发出去") {
			d.press("重试")
		}
		d.pass(time.Second)
		d.hides("没发出去")
		got := d.mine(id)
		if n := len(got); n != 3 || got[2] != "user sent: 第三句" {
			t.Errorf("重开后存着 %q", got)
		}
		d.Logged()
	})
}

// 两头鲸鱼各说各的，切来切去不串。
func TestWindowKeepsWhalesApart(t *testing.T) {
	window(t, func(d *desk) {
		one := d.main()
		d.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Say("甲在说")
			t.Pause(time.Minute)
			t.Say("，甲说完了")
		})
		d.say("给甲的话")
		d.ui.Type("甲的草稿")

		d.ui.Key(ui.Cmd, ui.KeyN)
		d.pass(time.Second)
		d.hides("给甲的话")
		d.hides("甲的草稿")
		two := one + 1
		d.Dsh.Play(two, func(t *enginetest.Turn) { t.Say("乙在说") })
		d.say("给乙的话")
		d.hides("给甲的话")
		d.must(d.sv.Whales.Rename(two, "乙")) // 名字先用第一句顶着，换掉才看得出串没串
		d.pass(time.Minute)
		d.shows("乙在说")
		d.hides("给甲的话")

		d.ui.Key(ui.Cmd, ui.Key1)
		d.pass(time.Second)
		d.shows("甲在说，甲说完了")
		d.shows("甲的草稿")
		d.hides("给乙的话")
		if a, b := d.mine(one), d.mine(two); !slices.Equal(a, []string{"user sent: 给甲的话"}) || !slices.Equal(b, []string{"user sent: 给乙的话"}) {
			t.Errorf("存串了：%q %q", a, b)
		}
	})
}

// 用一句话建一头：等它接上的那几秒写着在等什么，接上就答，第二句接着说。
func TestWindowBeginsAWhaleWithASentence(t *testing.T) {
	window(t, func(d *desk) {
		d.ui.Key(ui.Cmd, ui.KeyN)
		d.pass(time.Second)
		d.say("排一下行程")
		d.shows("接着说")
		n := 0
		for _, s := range d.ui.Texts() {
			if s == "正在安顿它，几秒就好" {
				n++
			}
		}
		if n != 3 { // 左栏、胶囊、那句话底下
			t.Errorf("在等什么写了 %d 处：%q", n, d.ui.Texts())
		}
		d.pass(10 * time.Second)
		d.hides("正在安顿它，几秒就好")
		d.shows("ok")
		d.say("从大阪走")
		d.pass(time.Second)
		id := d.sv.Whales.Whales()[1].ID
		if got := d.mine(id); !slices.Equal(got, []string{"user sent: 排一下行程", "user sent: 从大阪走"}) {
			t.Errorf("存着 %q", got)
		}
		if n := len(d.sv.Whales.Whales()); n != 2 {
			t.Errorf("有 %d 头", n)
		}
	})
}

// dsh 挂了：说出来，自己起得来就自己起，起不来点一下再试。
func TestWindowSurvivesDshGoingAway(t *testing.T) {
	window(t, func(d *desk) {
		d.main()
		d.say("你好")
		d.Dsh.Do(func(f *enginetest.Faults) {
			for range 10 {
				f.Start = append(f.Start, &engine.StartError{Problem: engine.Broken, Detail: "no"})
			}
		})
		d.Dsh.Crash()
		d.pass(2 * time.Minute)
		d.shows("DeepSeek Harness 起不来")
		d.Dsh.Do(func(f *enginetest.Faults) { f.Start = nil })
		d.press("再试一次")
		d.pass(5 * time.Second)
		d.hides("DeepSeek Harness 起不来")
		d.say("还在吗")
		d.pass(time.Second)
		d.hides("没发出去")
		d.Logged()
	})
}

// 还没有的部分是空的，不是报错，也不是假的。
func TestWindowLeavesOutWhatIsNotThere(t *testing.T) {
	window(t, func(d *desk) {
		d.main()
		d.say("你好")
		for _, s := range []string{"任务", "产物", "出错了"} {
			for _, a := range d.ui.AccessAll() {
				if a.Role == ui.RoleGroup && a.Name == s {
					t.Errorf("还没有%s，右栏里却有这一组", s)
				}
			}
		}
		d.hides("出错了")
		d.shows("新建自动化…") // 例行任务一件都没有，留着新建的那一行
	})
}

// 从没开过浏览器的库里，在连接器窗口里挑一头就开了。操作电脑也是，都只开给挑的那一头。
// 右栏那一行照实说浏览器连不上。
func TestTheBrowserOpensFromItsPage(t *testing.T) {
	window(t, func(d *desk) {
		id, other := d.main(), d.NewWhale("阿白", "")
		d.Browser.Miss(errors.New(connector.NoChrome))
		if n := len(d.sv.Connectors.Connectors()); n != 0 {
			d.T.Fatalf("库里已经有 %d 个连接器", n)
		}
		plugs := app.NewConnectorsWindow(d.sv, ui.NewSignal[float32](theme.SizeBody))
		w := ui.NewTesterWith(plugs.View, theme.LibraryWidth, theme.LibraryHeight, ui.TesterOptions{Now: time.Now()})
		defer w.Close()
		w.SetLocale("zh-CN")
		give := func() {
			d.T.Helper()
			at := slices.DeleteFunc(w.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleText || !strings.HasPrefix(a.Name, "谁能用，") })
			if len(at) != 1 {
				d.T.Fatalf("没有「谁能用」：%q", w.Texts())
			}
			b := at[0].Bounds
			w.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			if err := w.ChooseMenuItem("小鲸"); err != nil {
				d.T.Fatal(err)
			}
			d.Sleep(3 * time.Second)
			w.Advance(time.Second)
			d.Settle()
		}
		w.Advance(time.Second)
		give()
		row := slices.IndexFunc(w.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleListItem && a.Name == "操作电脑" })
		if row < 0 {
			d.T.Fatalf("左边没有操作电脑：%q", w.Texts())
		}
		b := w.AccessAll()[row].Bounds
		w.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		w.Advance(time.Second)
		give()
		if !d.sv.Connectors.Browser(id).On || !d.sv.Computer.Computer(id).On {
			d.T.Errorf("挑了小鲸以后，浏览器 %+v，操作电脑 %+v", d.sv.Connectors.Browser(id), d.sv.Computer.Computer(id))
		}
		if d.sv.Connectors.Browser(other).On || d.sv.Computer.Computer(other).On {
			d.T.Error("另一头也开了")
		}
		d.pass(time.Second)
		d.shows("「浏览器」连不上")
	})
}
