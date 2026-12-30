package live_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	page "github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/theme"
)

func on(system string) func(*engine.Config) { return func(c *engine.Config) { c.MacOS = system } }

func TestTheComputerSwitch(t *testing.T) {
	run(t, func(r *rig) {
		one, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		sw := r.sv.Computer
		if u := sw.Computer(); u.On || !u.Open() || u.Has(one) || u.Control != page.Looking || u.Screen != page.Looking {
			t.Errorf("一开始 %+v", u)
		}
		r.must(sw.Set(true))
		r.Sleep(3 * time.Second)
		if u := sw.Computer(); !u.On || u.Pending || !u.Has(one) || !u.Has(other) {
			t.Errorf("打开以后 %+v", u)
		}
		r.must(sw.LetWhale(one, false))
		r.Sleep(3 * time.Second)
		if u := sw.Computer(); u.Has(one) || !u.Has(other) || u.Pending {
			t.Errorf("关掉一头以后 %+v", u)
		}
		r.must(sw.SetEveryone(false))
		r.must(sw.LetWhale(one, true))
		r.Sleep(3 * time.Second)
		if u := sw.Computer(); !u.On || u.Everyone || !u.Has(one) || u.Has(other) {
			t.Errorf("改成点名以后 %+v", u)
		}
	}, on("15.1"))
	run(t, func(r *rig) {
		if u := r.sv.Computer.Computer(); u.Supported {
			t.Errorf("系统太旧还说能开 %+v", u)
		}
		if err := r.sv.Computer.Set(true); err == nil || err.Error() != "要 macOS 14 或更新，才能让它操作电脑。" {
			t.Errorf("得到 %v", err)
		}
	}, on("13.6"))
	run(t, func(r *rig) {
		if u := r.sv.Computer.Computer(); u.Usable {
			t.Errorf("小程序不在还说能用 %+v", u)
		}
		if err := r.sv.Computer.Set(true); err == nil || err.Error() != "这会儿操作不了电脑。" {
			t.Errorf("得到 %v", err)
		}
	}, on("27.3"), func(c *engine.Config) { c.Operator = nil })
}

// inside 是开着的连接器窗口，停在操作电脑上。
func (r *rig) inside() (d *desk, shut func()) {
	v := app.NewConnectorsWindow(r.sv, ui.NewSignal[float32](theme.SizeBody))
	v.Show(connectors.At{ID: connectors.ComputerID})
	d = &desk{rig: r, ui: ui.NewTesterWith(v.View, theme.LibraryWidth, 900, ui.TesterOptions{Now: time.Now()})}
	d.ui.SetLocale("zh-CN")
	d.pass(time.Second)
	return d, d.shut
}

// 你在系统设置里做到哪一步，页上自己跟着变，不用回来点什么。四种样子都走一遍：真的窗口、
// 真的引擎、假的小程序。哪一种都不提底下的程序叫什么。
func TestWhatTheUserAllowsReachesThePage(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		r.Operator.Allow(computer.None, false)
		r.must(r.sv.Computer.Set(true))
		r.Sleep(3 * time.Second)
		d, shut := r.inside()
		defer shut()
		see := func(state string, want, not []string) {
			t.Helper()
			d.pass(11 * time.Second)
			for _, s := range want {
				if !d.ui.HasText(s) {
					t.Errorf("%s，没写「%s」：%q", state, s, d.ui.Texts())
				}
			}
			for _, s := range not {
				if d.ui.HasText(s) {
					t.Errorf("%s，还写着「%s」", state, s)
				}
			}
			for _, s := range d.ui.Texts() {
				if low := strings.ToLower(s); strings.Contains(low, "dsh") || strings.Contains(low, "deepseek") || strings.Contains(low, "node") {
					t.Errorf("%s，页上写着「%s」", state, s)
				}
			}
		}
		asks := func() (n int) {
			for _, s := range d.ui.Texts() {
				if s == "去允许…" {
					n++
				}
			}
			return n
		}
		see("都没给", []string{"动手", "看屏幕", "允许了，它才能在你的应用里点击和打字。"}, []string{"好了", "正在查看"})
		if asks() != 2 {
			t.Errorf("都没给，去允许有 %d 个", asks())
		}
		r.Operator.Allow(computer.Some, false)
		see("只给了几个应用", []string{"你只选了几个应用。别的它动不了，鼠标和键盘也用不上。"}, []string{"好了"})
		if asks() != 2 {
			t.Errorf("只给了几个，去允许有 %d 个", asks())
		}
		r.Operator.Allow(computer.All, false)
		see("能动手了", []string{"好了", "去允许…"}, []string{"你只选了几个应用。别的它动不了，鼠标和键盘也用不上。"})
		r.Operator.Allow(computer.All, true)
		see("都给了", []string{"好了"}, []string{"去允许…"})
		r.Logged()
		r.Operator.Break(errors.New("the helper hangs"))
		see("查不到", []string{"这会儿查不到你允许了没有。"}, []string{"好了"})
		r.Logged()
		r.Operator.Break(nil)
	}, on("27.3"))
}

// 点「去允许」，旁边那张卡片写的照这个版本的系统来。
func TestAllowingShowsTheWayForThisSystem(t *testing.T) {
	for _, c := range []struct{ system, control string }{
		{"27.3", "点加号，在「最近请求」里选 MyWhale Computer Use，选「覆盖系统保护」，再逐条确认。没列出来就从这里拖进去。"},
		{"27.2.1", "打开 MyWhale Computer Use 后面的开关。没列出来就从这里拖进去。"},
		{"14.0", "打开 MyWhale Computer Use 后面的开关。没列出来就从这里拖进去。"},
		{"28.0", "点加号，在「最近请求」里选 MyWhale Computer Use，选「覆盖系统保护」，再逐条确认。没列出来就从这里拖进去。"},
	} {
		run(t, func(r *rig) {
			r.Operator.Allow(computer.None, false)
			r.must(r.sv.Computer.Set(true))
			r.Sleep(3 * time.Second)
			d, shut := r.inside()
			defer shut()
			d.pass(3 * time.Second)
			d.press("去允许：动手")
			d.pass(time.Second)
			asked, card, open := r.Operator.Asked()
			if !slices.Equal(asked, []computer.Permission{computer.Accessibility}) || open != 1 || card.Instruction != c.control {
				t.Errorf("%s：要了 %v，开着 %d 张，写着 %q", c.system, asked, open, card.Instruction)
			}
			for _, s := range []string{card.Instruction, card.Back, card.Finder, card.Moved, card.Shut} {
				if s == "" || strings.Contains(s, "{") || strings.Contains(strings.ToLower(s), "dsh") {
					t.Errorf("卡片上有一句是 %q", s)
				}
			}
			// 提醒系统会用红字吓人，只在会那样的系统上说，而且在点之前就说了。
			if red := "系统会用红字提醒：这样它能控制整台电脑。话没错，它干活也要这个。真正管着它的是 MyWhale：头一次动每个应用，都先问你。"; d.ui.HasText(red) != strings.HasPrefix(c.control, "点加号") {
				t.Errorf("%s：说没说红字 %v", c.system, d.ui.HasText(red))
			}
			r.Operator.Allow(computer.All, false)
			d.pass(3 * time.Second)
			if _, _, open := r.Operator.Asked(); open != 0 {
				t.Errorf("%s：给了以后卡片还开着", c.system)
			}
		}, on(c.system))
	}
}

// 头一次动一个应用，对话里问的是那个应用，只能从三种里选。选了的照着交回去。
func TestAskingAboutAnApp(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Computer.Set(true))
		r.Sleep(3 * time.Second)
		r.Operator.Install("备忘录", "com.apple.Notes")
		allowed := false
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			_, allowed = t.Operate("备忘录")
			t.Say("看过了")
		})
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "看看备忘录"}))
		r.Settle()
		all := r.sv.Pending.Items()
		if len(all) != 1 || all[0].Question == nil {
			t.Fatalf("等着的是 %+v", all)
		}
		q := all[0].Question
		if q.Ask != "让它操作「备忘录」吗？" || !q.Closed || len(q.Options) != 3 {
			t.Errorf("问的是 %+v", q)
		}
		i := slices.IndexFunc(q.Options, func(o approvals.Option) bool { return o.Title == "可以，以后再问" })
		r.must(r.sv.Desk.Answer(q.ID, []int{i}, ""))
		r.Settle()
		if !allowed {
			t.Error("答应了，它却没得到")
		}
	}, on("27.3"))
}

// 后台做不了，它要用你的鼠标和键盘：问话写清在哪个应用、它自己怎么说、会怎么样，只有行和不行。
// 点了行才动，动的时候每一处都说用的是你的鼠标。点了不行，什么都没动。
func TestAskingForTheUsersMouseAndKeyboard(t *testing.T) {
	for _, yes := range []bool{true, false} {
		run(t, func(r *rig) {
			id := r.NewWhale("小鲸", "")
			r.must(r.sv.Computer.Set(true))
			r.Sleep(3 * time.Second)
			r.Operator.Install("备忘录", "com.apple.Notes")
			used := false
			r.Dsh.Play(id, func(t *enginetest.Turn) {
				call := t.Call("cua_run_code", `{"code":"…","description":"后台点不到「共享」"}`)
				t.Enter(call, "备忘录", "com.apple.Notes")
				used = t.Reach(call, "备忘录", "com.apple.Notes", engine.DeedClick)
				t.Hang()
			})
			r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "共享这条备忘录"}))
			r.Settle()
			r.must(r.sv.Desk.Answer(r.sv.Pending.Items()[0].Question.ID, []int{0}, ""))
			r.Settle()
			all := r.sv.Pending.Items()
			if len(all) != 1 || all[0].Question == nil {
				t.Fatalf("等着的是 %+v", all)
			}
			q := all[0].Question
			const title = "让它用你的鼠标和键盘吗？" // 答应了管的是所有答应过的应用，标题不只写一个
			if q.Ask != title || !q.Closed || len(q.Options) != 2 || q.Options[0].Title != "可以" || q.Options[1].Title != "不行" {
				t.Errorf("问的是 %+v", q)
			}
			if !slices.Equal(q.Notes, []string{"这一次要在「备忘录」里用", "它说：后台点不到「共享」", "它用的时候，鼠标会自己动，字也会自己打出来。你一动鼠标或按键，它做完手上这一下就等你停手。"}) {
				t.Errorf("底下写着 %q", q.Notes)
			}
			carded := false
			for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
				carded = carded || e.Question != nil && e.Question.Ask == title
			}
			if at := r.sv.Screen.At(); !carded || at.Pointer || used {
				t.Errorf("还没答：对话里有卡片 %v，在用的是 %+v，动了 %v", carded, at, used)
			}
			pick, line := 1, "正在操作「备忘录」"
			if yes {
				pick, line = 0, "正用你的鼠标操作「备忘录」"
			}
			r.must(r.sv.Desk.Answer(q.ID, []int{pick}, ""))
			r.Settle()
			if at := r.sv.Screen.At(); used != yes || at.Pointer != yes || at.Line() != line {
				t.Errorf("答应了 %v：动了 %v，写着「%s」", yes, used, at.Line())
			}
		}, on("27.3"))
	}
}

// 说了「以后不问」，那个应用就到了操作电脑那一页上。在那里拿掉，下一次又来问。
func TestAnAppTakenBackOnThePageIsAskedAboutAgain(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Computer.Set(true))
		r.Sleep(3 * time.Second)
		r.Operator.Install("备忘录", "com.apple.Notes")
		ask := func() []pending.Item {
			t.Helper()
			r.Dsh.Play(id, func(t *enginetest.Turn) {
				t.Operate("备忘录")
				t.Say("看过了")
			})
			r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "看看备忘录"}))
			r.Settle()
			return r.sv.Pending.Items()
		}
		q := ask()[0].Question
		i := slices.IndexFunc(q.Options, func(o approvals.Option) bool { return o.Title == "可以，以后不问" })
		r.must(r.sv.Desk.Answer(q.ID, []int{i}, ""))
		r.Settle()
		if all := ask(); len(all) != 0 {
			t.Fatalf("说了以后不问，还在问 %+v", all)
		}
		d, shut := r.inside()
		defer shut()
		if !d.ui.HasText("备忘录") {
			t.Fatalf("页上没有它：%q", d.ui.Texts())
		}
		d.press("移除 备忘录")
		d.pass(time.Second)
		if d.ui.HasText("备忘录") {
			t.Errorf("拿掉了还在页上：%q", d.ui.Texts())
		}
		if all := ask(); len(all) != 1 || all[0].Question == nil {
			t.Errorf("拿掉以后没再问：%+v", all)
		}
	}, on("27.3"))
}

// 引擎停下来说的三种话，都写清是哪一样、哪个应用。
func TestWhatStoppedItIsNamed(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Computer.Set(true))
		r.Sleep(3 * time.Second)
		r.Operator.Install("终端", "com.apple.Terminal")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Operate("终端")
			t.Say("不让我动终端")
		})
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "开终端"}))
		r.Settle()
		r.Operator.Allow(computer.None, true)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Call("cua_run_code", `{"code":"await computer.getApp()"}`)
			t.Hang()
		})
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "看看备忘录"}))
		r.Sleep(3 * time.Second)
		var said []string
		for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
			said = append(said, e.Text)
		}
		text := strings.Join(said, "\n")
		for _, want := range []string{
			"没让它碰「终端」。密码、系统设置和终端，哪头鲸鱼都不许动。",
			"系统还没允许它动手，先停下了。去「操作电脑」里允许，再叫它接着做。",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("没写「%s」：%s", want, text)
			}
		}
		if len(r.sv.Pending.Items()) != 0 {
			t.Error("终端还是问了用户")
		}
	}, on("27.3"))
}

// 鲸鱼要操作电脑，它却关着：和日历走同一条路，一张卡片，什么都没替你打开。
func TestAskingForTheComputerShowsTheWay(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("connector_offer", map[string]any{"which": "computer"})
			t.Say("还关着，上面那张卡片带你去打开。")
		})
		r.send(id, "帮我在备忘录里记一条")
		var cards []string
		for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
			if e.Connect != "" {
				cards = append(cards, e.Connect+"："+e.Text)
			}
		}
		if !slices.Equal(cards, []string{page.Name + "：操作不了这台电脑，去连接器里看看。"}) || r.sv.Computer.Computer().On {
			t.Errorf("卡片是 %q，开着 %v", cards, r.sv.Computer.Computer().On)
		}
	}, on("27.3"))
}

// 一头在用电脑，另一头也要用：前一头写在哪个应用里，后一头写在等谁，对话里和左栏都是。
// 前一头停下，写清哪里收不回来，后一头接着用。
func TestOneWhaleAtTheComputerShowsAndTheOtherWaits(t *testing.T) {
	run(t, func(r *rig) {
		one, other := r.NewWhale("小蓝", ""), r.NewWhale("阿白", "")
		r.must(r.sv.Computer.Set(true))
		r.Sleep(3 * time.Second)
		r.Operator.Install("备忘录", "com.apple.Notes")
		seen := encoded(t)
		r.Dsh.Play(one, func(t *enginetest.Turn) {
			call, _ := t.Operate("备忘录")
			t.Step(call, "备忘录", engine.DeedClick, nil)
			t.Step(call, "备忘录", engine.DeedLook, seen)
			t.Hang()
		})
		r.Dsh.Play(other, func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); t.Hang() })
		line := func(id int64) string { // 对话里还在做的那一步，展开前那一行的字
			for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
				if e.Activity != nil && e.Activity.Running {
					return e.Activity.Steps[len(e.Activity.Steps)-1].Now
				}
			}
			return ""
		}
		under := func(id int64) string {
			for _, k := range r.sv.Whales.Whales() {
				if k.ID == id {
					return k.Line()
				}
			}
			return ""
		}
		r.must(r.sv.Conversations.Send(one, chat.Draft{Text: "记一条"}))
		r.Settle()
		if line(one) != "正在用电脑" {
			t.Errorf("还没进应用，写着「%s」", line(one))
		}
		r.must(r.sv.Desk.Answer(r.sv.Pending.Items()[0].Question.ID, []int{0}, ""))
		r.must(r.sv.Conversations.Send(other, chat.Draft{Text: "也记一条"}))
		r.Settle()
		if got := []string{line(one), under(one), line(other), under(other)}; !slices.Equal(got, []string{
			"正在操作「备忘录」", "正在操作「备忘录」", "在等小蓝用完电脑", "在等小蓝用完电脑",
		}) {
			t.Errorf("写着 %q", got)
		}
		at := r.sv.Screen.At()
		if at.Whale != one || at.App != "备忘录" || at.Doing != page.Reading || at.Picture == 0 {
			t.Fatalf("在用的是 %+v", at)
		}
		if img, err := r.sv.Screen.Picture(at.Picture); err != nil || img == nil || img.Bounds().Dx() != 4 {
			t.Errorf("画面是 %v，%v", img, err)
		}
		r.must(r.sv.Conversations.Stop(one))
		r.Sleep(time.Minute)
		var last chat.Entry
		for _, e := range r.sv.Conversations.Entries(one, 0, 100) {
			last = e
		}
		if last.Notice != chat.NoticeStopped || !strings.HasSuffix(last.Detail, "\n在「备忘录」里点过、打过的收不回来。") {
			t.Errorf("停下以后写着 %q", last.Detail)
		}
		if at := r.sv.Screen.At(); at.Whale != other || under(one) == "正在操作「备忘录」" || line(other) != "正在用电脑" {
			t.Errorf("停下以后在用的是 %+v，写着「%s」「%s」", at, under(one), line(other))
		}
	}, on("27.3"))
}

// 支线在用电脑，同一头鲸鱼的对话也要用，说的是在等支线，不是在等它自己。
func TestAWhaleWaitsForItsOwnThread(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小蓝", "")
		r.must(r.sv.Computer.Set(true))
		r.Sleep(3 * time.Second)
		r.StartTask(id, "整理备忘录", func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); t.Hang() })
		r.Settle()
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Call("cua_run_code", `{}`); t.Hang() })
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "记一条"}))
		r.Settle()
		var got string
		for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
			if e.Activity != nil && e.Activity.Running {
				got = e.Activity.Steps[len(e.Activity.Steps)-1].Now
			}
		}
		if got != "在等一条支线用完电脑" {
			t.Errorf("写着「%s」", got)
		}
	}, on("27.3"))
}

// encoded 是一张 4 乘 3 的图。
func encoded(t *testing.T) []byte {
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
