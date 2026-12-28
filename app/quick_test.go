package app_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/golden"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/theme"
)

// small 是开着的小面板，和它背后的主窗口（没画出来，和收起来时一样）。
type small struct {
	*desk
	q       *app.Quick
	away    int
	opened  []int64
	stayed  int
	heights []float32
}

func openSmall(t testing.TB, o setup) *small {
	t.Helper()
	if o.world == nil {
		o.world = fake.Calm(func() time.Time { return noon }, 0)
	}
	v := &small{desk: &desk{world: o.world, win: app.NewWindow(o.world.Services(), o.saved)}}
	v.q = v.win.Quick()
	v.q.Away = func() { v.away++ }
	v.q.Open = func(whale int64) { v.opened = append(v.opened, whale) }
	v.q.Stay = func() { v.stayed++ }
	v.q.Fit = func(h float32) { v.heights = append(v.heights, h) }
	v.Tester = enter(v.q.View, theme.QuickWidth, 600, o.lang, ui.TesterOptions{Dark: o.dark, ReduceMotion: o.still, Now: noon})
	t.Cleanup(v.Close)
	v.come()
	return v
}

// come 是又按了一次快捷键，面板出来了。
func (v *small) come() {
	v.q.Come()
	v.Advance(settle)
}

// said 是一头鲸鱼那里最新的一句你说的话。
func (v *small) said(whale int64) chat.Entry {
	all := v.world.Services().Conversations.Entries(whale, 0, 200)
	for _, e := range slices.Backward(all) {
		if e.Kind == chat.User {
			return e
		}
	}
	return chat.Entry{}
}

func (v *small) goesTo(t *testing.T, name string) {
	t.Helper()
	if _, ok := v.AccessNamed("发给" + name); !ok {
		t.Fatalf("应当是发给「%s」：%q", name, v.Texts())
	}
}

// 写一句，回车就发出去，面板收起来，主窗口不出来。
func TestASmallThingIsSentWithoutTheMainWindow(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Whale: fake.Release, Talked: fake.Tokyo}})
	v.goesTo(t, "东京之行")
	v.Type("帮我看看天气")
	v.press(0, ui.KeyEnter)
	if got := v.said(fake.Tokyo).Text; got != "帮我看看天气" {
		t.Errorf("东京之行收到的是 %q", got)
	}
	if v.away != 1 || len(v.opened) != 0 {
		t.Errorf("发完收起了 %d 次，打开主窗口 %v", v.away, v.opened)
	}
	v.come()
	if v.HasText("帮我看看天气") {
		t.Error("发出去了，再叫出来还在")
	}
	v.press(0, ui.KeyEnter)
	if v.away != 1 || v.said(fake.Tokyo).Text != "帮我看看天气" {
		t.Error("什么都没写，回车不该做什么")
	}
	v.Type("再来一句")
	if err := v.Click("发送"); err != nil {
		t.Fatal(err)
	}
	if v.said(fake.Tokyo).Text != "再来一句" || v.away != 2 {
		t.Error("点发送和按回车不一样")
	}
	v.tidy(t)
}

// Cmd+回车发完打开主窗口，停在那头鲸鱼。什么都没写就只是打开。
func TestSendingAndOpeningTheMainWindow(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
	v.press(ui.Cmd, ui.KeyEnter)
	if v.said(fake.Tokyo).Text == "" || !slices.Equal(v.opened, []int64{fake.Tokyo}) {
		t.Fatalf("什么都没写时打开的是 %v", v.opened)
	}
	v.Type("我来看着")
	v.press(ui.Cmd, ui.KeyEnter)
	if v.said(fake.Tokyo).Text != "我来看着" || !slices.Equal(v.opened, []int64{fake.Tokyo, fake.Tokyo}) {
		t.Errorf("收到 %q，打开 %v", v.said(fake.Tokyo).Text, v.opened)
	}
}

// 默认是最近说过话的那头：在主窗口里说的，在小面板里说的都算。还没说过话，就是主窗口里看着的那头。
func TestItGoesToTheWhaleYouLastTalkedTo(t *testing.T) {
	d := open(t, setup{world: fake.Calm(func() time.Time { return noon }, 0), saved: app.Saved{Whale: fake.Accounts}})
	next := func() *small { return openSmall(t, setup{world: d.world, saved: d.win.Now()}) }
	next().goesTo(t, "每月对账")
	d.win.Go(fake.Tokyo)
	d.Advance(settle)
	d.Type("看看天气")
	d.press(0, ui.KeyEnter)
	d.win.Go(fake.Practice) // 只是翻过去看看，没说话
	d.Advance(settle)
	next().goesTo(t, "东京之行")

	v := next()
	v.press(ui.Cmd, ui.Key1)
	v.Type("你好")
	v.press(0, ui.KeyEnter)
	v.come()
	v.goesTo(t, "小鲸")
}

// Esc 收起来，写了一半的留着，发给谁也留着。关了应用再开还在。没写东西的话，下次还是对准最近说过话的那头。
func TestTheDraftWaitsForNextTime(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
	v.press(ui.Cmd, ui.Key1)
	v.goesTo(t, "小鲸")
	v.press(0, ui.KeyEscape)
	v.come()
	v.goesTo(t, "东京之行")

	v.press(ui.Cmd, ui.Key1)
	v.Type("写了一半")
	v.press(0, ui.KeyEscape)
	if v.away != 2 {
		t.Errorf("Esc 收起了 %d 次", v.away)
	}
	v.come()
	v.goesTo(t, "小鲸")
	path := filepath.Join(t.TempDir(), "window.json")
	if err := v.win.Now().Save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := app.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	again := openSmall(t, setup{saved: saved})
	again.goesTo(t, "小鲸")
	if !again.HasText("写了一半") {
		t.Errorf("重开以后没了：%q", again.Texts())
	}
	again.Type("，写完了")
	again.press(0, ui.KeyEnter)
	if got := again.said(fake.Main).Text; got != "写了一半，写完了" {
		t.Errorf("光标没停在写到的地方：%q", got)
	}
}

// 不碰鼠标换一头：Cmd+K 列出来，打字筛，上下键挑，回车定，写好的字都在。
func TestAnotherWhaleIsChosenWithTheKeyboard(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
	v.Type("对一下账")
	v.press(ui.Cmd, ui.KeyK)
	if !v.HasText("每月对账") || !v.HasText("练口语") {
		t.Fatalf("没列出来：%q", v.Texts())
	}
	v.Type("对账")
	v.Advance(settle)
	if v.HasText("练口语") {
		t.Error("没筛掉")
	}
	v.press(0, ui.KeyEnter)
	v.goesTo(t, "每月对账")
	if !v.HasText("对一下账") {
		t.Error("换了一头，写好的没了")
	}
	v.press(0, ui.KeyEnter)
	if v.said(fake.Accounts).Text != "对一下账" {
		t.Error("没发给换过去的那头")
	}

	v.come()
	v.press(ui.Cmd, ui.Key1)
	v.goesTo(t, "小鲸")
	v.press(ui.Cmd, ui.KeyK)
	v.press(0, ui.KeyDown)
	v.press(0, ui.KeyEnter)
	v.goesTo(t, "1.4 发版")
	v.press(ui.Cmd, ui.KeyK)
	v.Type("没有这一头")
	v.press(0, ui.KeyEnter)
	if !v.HasText("没找到") {
		t.Errorf("没说找不到：%q", v.Texts())
	}
	away := v.away
	v.press(0, ui.KeyEscape)
	if v.goesTo(t, "1.4 发版"); v.away != away {
		t.Error("在挑的时候按 Esc 该回到那一行字，不是收起面板")
	}
	v.tidy(t)
}

// 归档了的不列，正写给它的时候它没了，就换到还在的一头，字留着。
func TestWhalesPutAwayAreNotOffered(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Accounts}})
	v.Type("写给它的")
	if err := v.world.Services().Whales.Archive(fake.Accounts, false); err != nil {
		t.Fatal(err)
	}
	v.come()
	if _, ok := v.AccessNamed("发给每月对账"); ok || !v.HasText("写给它的") {
		t.Errorf("归档了还在：%q", v.Texts())
	}
	v.press(ui.Cmd, ui.KeyK)
	if v.HasText("每月对账") {
		t.Error("归档了的列出来了")
	}
}

// 拖上来的文件和文件夹、贴进来的文件和图都跟着话走。加不进来的说一声。
func TestItCarriesWhatYouHaveAtHand(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
	dir := t.TempDir()
	sheet, note := filepath.Join(dir, "报价.xlsx"), filepath.Join(dir, "便条.txt")
	for _, p := range []string{sheet, note} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := ui.Point{X: 300, Y: 20}
	v.DropFiles(at, sheet, dir, filepath.Join(dir, "不在了"))
	v.Advance(settle)
	if !v.HasText("报价.xlsx") || !v.HasText("有 1 个加不进来") || v.stayed != 1 {
		t.Fatalf("拖上来以后，要回键盘 %d 次：%q", v.stayed, v.Texts())
	}
	v.Type("看") // 一动就收走
	v.Advance(settle)
	if v.HasText("有 1 个加不进来") {
		t.Error("接着写了还挂着那一句")
	}
	data, err := transfer.FileData(note)
	if err != nil {
		t.Fatal(err)
	}
	v.SetClipboardData(data)
	v.press(ui.Cmd, ui.KeyV)
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	v.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pic.Bytes()))))
	v.press(ui.Cmd, ui.KeyV)
	v.press(0, ui.KeyEnter)
	var names []string
	for _, a := range v.said(fake.Tokyo).Attachments {
		names = append(names, a.Name)
	}
	if want := []string{"报价.xlsx", filepath.Base(dir), "便条.txt", "粘贴的图片 1.png"}; !slices.Equal(names, want) {
		t.Errorf("跟着去的是 %q，应当是 %q", names, want)
	}
	v.come()
	if v.HasText("报价.xlsx") {
		t.Error("发出去了，文件还在")
	}
}

// 图标宽窄不一，同一个图标换一版系统也会宽窄不一。它占的格子是定好的，名字从哪起不跟着变。
func TestTheNameOfAFileStartsAtOnePlace(t *testing.T) {
	dir := t.TempDir()
	var first float32
	for _, name := range []string{"报价.xlsx", "便条.txt", "周报.pdf", "三月发票"} {
		path := filepath.Join(dir, name)
		var err error
		if filepath.Ext(name) == "" {
			err = os.Mkdir(path, 0o700)
		} else {
			err = os.WriteFile(path, []byte("x"), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
		v.DropFiles(ui.Point{X: 300, Y: 20}, path)
		v.Advance(settle)
		at, ok := v.Find(name)
		if first == 0 {
			first = at.X
		}
		if !ok || abs(at.X-first) > 0.01 {
			t.Errorf("小面板里「%s」从 %v 起，头一个从 %v 起", name, at.X, first)
		}
		if name == "三月发票" { // 单拖一个文件夹进主窗口，是挂到那头鲸鱼上，不进输入区
			continue
		}
		d := open(t, setup{saved: app.Saved{Whale: fake.Tokyo}})
		d.DropFiles(ui.Point{X: 620, Y: 400}, path)
		d.Advance(settle)
		all := d.AccessAll()
		i := slices.IndexFunc(all, func(a ui.AccessInfo) bool { return a.Role == ui.RoleButton && strings.Contains(a.Name, name) })
		if i < 0 {
			t.Fatalf("输入框上面没有「%s」：%q", name, d.Texts())
		}
		if at, _ := d.Find(name); abs(at.X-all[i].Bounds.X-theme.Lead) > 0.01 {
			t.Errorf("输入框上面「%s」从 %v 起，那一块从 %v 起，应当隔 %v", name, at.X, all[i].Bounds.X, theme.Lead)
		}
	}
}

// 没字可删了，再按退格去掉最后放进来的那一样。
func TestBackspaceTakesBackTheLastFile(t *testing.T) {
	v := openSmall(t, setup{})
	dir := t.TempDir()
	v.DropFiles(ui.Point{X: 300, Y: 20}, dir, t.TempDir())
	v.Advance(settle)
	v.press(0, ui.KeyBackspace)
	if _, ok := v.AccessNamed("移除 " + filepath.Base(dir)); !ok {
		t.Fatalf("第一样不该没：%q", v.Texts())
	}
	v.press(0, ui.KeyBackspace)
	if _, ok := v.AccessNamed("移除 " + filepath.Base(dir)); ok {
		t.Error("第二下没去掉")
	}
}

// 要你先动手才发得出去的，就地说一句，给一颗打开主窗口的按钮。话不发，也不丢。
func TestWhatStopsItIsSaidInPlace(t *testing.T) {
	for p, says := range map[health.Problem]string{
		health.Missing: "先装 DeepSeek Harness", health.NotFound: "没问到 DeepSeek Harness 装在哪", health.Broken: "DeepSeek Harness 起不来", health.SignedOut: "在 DeepSeek Harness 里登录",
		health.OutOfCredit: "额度用完了", health.Unfamiliar: "还不认识", health.Uploaded: "已经停用",
	} {
		t.Run(string(p), func(t *testing.T) {
			v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
			v.Type("发得出去吗")
			v.world.SetProblem(p)
			v.Advance(settle)
			if !v.HasText(says) {
				t.Fatalf("没说「%s」：%q", says, v.Texts())
			}
			v.press(0, ui.KeyEnter)
			if v.said(fake.Tokyo).Text == "发得出去吗" || v.away != 0 || !v.HasText("发得出去吗") {
				t.Error("发了，或者收起来了，或者字没了")
			}
			if err := v.Click("打开 MyWhale"); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(v.opened, []int64{fake.Tokyo}) {
				t.Errorf("打开的是 %v", v.opened)
			}
			v.world.SetProblem(health.None)
			v.come()
			v.press(0, ui.KeyEnter)
			if v.said(fake.Tokyo).Text != "发得出去吗" {
				t.Error("好了以后发不出去")
			}
		})
	}
}

// 断了网会自己好：说一声，照样能发，话先存着。
func TestOfflineDoesNotStopIt(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
	v.world.SetProblem(health.Offline)
	v.Advance(settle)
	if _, button := v.AccessNamed("打开 MyWhale"); button || !v.HasText("没有网络") {
		t.Errorf("断网时：%q", v.Texts())
	}
	v.Type("连上再说")
	v.press(0, ui.KeyEnter)
	if v.said(fake.Tokyo).Text != "连上再说" || v.away != 1 {
		t.Error("断了网发不出去")
	}
}

func TestWithNoWhaleItSaysSo(t *testing.T) {
	v := openSmall(t, setup{world: fake.Nobody(func() time.Time { return noon })})
	if !v.HasText("还没有鲸鱼") {
		t.Fatalf("没说：%q", v.Texts())
	}
	v.Type("有人吗")
	v.press(0, ui.KeyEnter)
	v.press(ui.Cmd, ui.KeyK)
	if v.away != 0 || !v.HasText("有人吗") {
		t.Error("没有鲸鱼时发了，或者字没了")
	}
	v.press(ui.Cmd, ui.KeyEnter)
	if !slices.Equal(v.opened, []int64{0}) {
		t.Errorf("打开的是 %v", v.opened)
	}
	v.world.Hatch()
	v.come()
	v.press(0, ui.KeyEnter)
	if v.said(fake.Main).Text != "有人吗" {
		t.Error("鲸鱼来了还是发不出去")
	}
}

// 没交出去就地说，面板不收，字留着。
func TestWhatWasNotSentStays(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}, world: fake.Calm(func() time.Time { return noon }, 0)})
	v.win = app.NewWindow(shutting(v.world.Services()), app.Saved{Talked: fake.Tokyo})
	q := v.win.Quick()
	d := enter(q.View, theme.QuickWidth, 600, "", ui.TesterOptions{Now: noon})
	defer d.Close()
	away := 0
	q.Away = func() { away++ }
	q.Come()
	d.Advance(settle)
	d.Type("还在吗")
	d.Key(0, ui.KeyEnter)
	d.Advance(settle)
	if !d.HasText("没发出去") || !d.HasText("正在退出") || !d.HasText("还在吗") || away != 0 {
		t.Errorf("没发成以后，收起 %d 次：%q", away, d.Texts())
	}
}

// 面板有多高由里面的东西定，请窗口跟着变。
func TestThePanelIsAsTallAsWhatIsInIt(t *testing.T) {
	v := openSmall(t, setup{saved: app.Saved{Talked: fake.Tokyo}})
	last := func() float32 { return v.heights[len(v.heights)-1] }
	one := last()
	if one < 55 || one > 58 {
		t.Errorf("一行字高 %v，应当是 56 上下，两头才是圆的", one)
	}
	v.Type(strings.Repeat("写长一点就会折行", 12))
	v.Advance(settle)
	if last() <= one {
		t.Error("折行了没长高")
	}
	v.press(ui.Cmd, ui.KeyA)
	v.press(0, ui.KeyBackspace)
	if last() != one {
		t.Errorf("删光了还是 %v 高，原来 %v", last(), one)
	}
	v.press(ui.Cmd, ui.KeyK)
	if last() < one+4*theme.JumpRow {
		t.Errorf("列出鲸鱼时只有 %v 高", last())
	}
}

// TestQuickPanelLooks 对着样图比。
func TestQuickPanelLooks(t *testing.T) {
	scenes := map[string]func(v *small){
		"empty": func(*small) {},
		"text":  func(v *small) { v.Type("把昨天那份报价翻成英文，发我看一眼再寄") },
		"files": func(v *small) {
			dir := filepath.Join(t.TempDir(), "三月发票")
			sheet := filepath.Join(filepath.Dir(dir), "报价.xlsx")
			if os.Mkdir(dir, 0o700) != nil || os.WriteFile(sheet, make([]byte, 24_000), 0o600) != nil {
				t.Fatal("放不下文件")
			}
			v.DropFiles(ui.Point{X: 300, Y: 20}, sheet, dir)
			v.Type("对一下这几张，哪张没开\n少了的列给我")
		},
		"whales":  func(v *small) { v.press(ui.Cmd, ui.KeyK) },
		"stopped": func(v *small) { v.Type("把昨天那份报价翻成英文"); v.world.SetProblem(health.SignedOut) },
	}
	for name, do := range scenes {
		for tag, dark := range map[string]bool{"light": false, "dark": true} {
			for _, lang := range []string{"zh-Hans", "en"} {
				if lang == "en" && shots() == "" {
					continue
				}
				t.Run(name+"-"+tag+"-"+lang, func(t *testing.T) {
					v := openSmall(t, setup{dark: dark, still: true, lang: lang, saved: app.Saved{Talked: fake.Tokyo}})
					do(v)
					v.Advance(settle)
					v.Resize(theme.QuickWidth, float32(math.Ceil(float64(v.heights[len(v.heights)-1])))) // 窗口的高是整数
					v.Advance(settle)
					v.shoot(t, "quick-"+name+"-"+lang+"-"+tag)
					if lang == "zh-Hans" {
						apptest.Match(t, v.Tester, "testdata/quick-"+name+"-"+tag+".png", golden.Tolerance{Channel: 6, PerMille: 2})
					}
				})
			}
		}
	}
}

// shutting 是什么话都收不下的那一刻，比如正在退出。
func shutting(sv app.Services) app.Services {
	sv.Conversations = closed{sv.Conversations}
	return sv
}

type closed struct{ chat.Conversations }

func (closed) Send(int64, chat.Draft) error { return errors.New("正在退出") }
