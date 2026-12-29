package app_test

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// calmAt 打开平常的一天，停在小鲸那张回复卡上。
func calmAt(t *testing.T) *desk {
	t.Helper()
	d := open(t, setup{still: true, world: fake.Calm(func() time.Time { return noon }, 0)})
	d.win.Visit(fake.Main, forwardIn(t, d, fake.Main), 0)
	d.Advance(time.Second)
	return d
}

// peeking 是眼下开着的概览有几张。
func (d *desk) peeking() (n int) {
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == locales.PeekOpen() {
			n++
		}
	}
	return n
}

// card 是小鲸对话里那张回复卡此刻的样子。
func (d *desk) card(t *testing.T) chat.Reply {
	t.Helper()
	for _, e := range d.world.Services().Conversations.Entries(fake.Main, 0, 500) {
		if e.Kind == chat.Handoff && e.Handover.Reply != nil {
			return *e.Handover.Reply
		}
	}
	t.Fatal("小鲸的对话里没有回复卡")
	return chat.Reply{}
}

// 别的鲸鱼的头像点了弹出它的概览，Esc 关掉。聚焦时空格也打开。点「打开」才去那头。
func TestPeekAtAnotherWhale(t *testing.T) {
	d := calmAt(t)
	if n := d.peeking(); n != 0 {
		t.Fatalf("还没点就有 %d 张概览", n)
	}
	d.peekAt(t, fake.Tokyo)
	if n := d.peeking(); n != 1 {
		t.Fatalf("点了东京之行的头像，有 %d 张概览", n)
	}
	if d.win.Now().Whale != fake.Main {
		t.Errorf("看一眼就离开了小鲸，到了 %d", d.win.Now().Whale)
	}
	d.Key(0, ui.KeyEscape)
	d.Advance(time.Second)
	if n := d.peeking(); n != 0 {
		t.Fatalf("Esc 以后还有 %d 张概览", n)
	}

	if err := d.Focus(peekLabel(d.whale(fake.Tokyo).Name)); err != nil {
		t.Fatal(err)
	}
	d.Key(0, ui.KeySpace)
	d.Advance(time.Second)
	if n := d.peeking(); n != 1 {
		t.Fatalf("聚焦头像按空格，有 %d 张概览", n)
	}
	d.tap(t, locales.PeekOpen())
	d.Advance(time.Second)
	if d.win.Now().Whale != fake.Tokyo || d.peeking() != 0 {
		t.Errorf("点了「打开」在 %d，概览 %d 张", d.win.Now().Whale, d.peeking())
	}
}

// 眼前这头鲸鱼自己的头像不弹概览，看别人的照旧能看。
func TestNoPeekAtTheWhaleHere(t *testing.T) {
	d := calmAt(t)
	d.win.Visit(fake.Tokyo, forwardIn(t, d, fake.Tokyo), 0)
	d.Advance(time.Second)
	if _, ok := d.AccessByRole(ui.RoleButton, peekLabel(d.whale(fake.Tokyo).Name)); ok {
		t.Error("在东京之行里，它自己的名字也能看一眼")
	}
	if _, ok := d.AccessByRole(ui.RoleButton, peekLabel(d.whale(fake.Main).Name)); !ok {
		t.Error("东京之行里转发来的那一行，小鲸的名字点不了")
	}
}

// 同时只开一张。开着一张点另一头，直接换成那一头的。
func TestOnePeekAtATime(t *testing.T) {
	d := open(t, setup{still: true})
	d.press(ui.Cmd|ui.Shift, ui.KeyI)
	d.Advance(time.Second)
	var faces []ui.AccessInfo
	seen := map[string]bool{}
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasSuffix(a.Name, peekLabel("")) && !seen[a.Name] && a.Bounds.H > 0 {
			seen[a.Name] = true
			faces = append(faces, a)
		}
	}
	if len(faces) < 2 {
		t.Fatalf("「需要你的」里能看一眼的鲸鱼只有 %d 头", len(faces))
	}
	d.ClickAt(center(faces[0].Bounds))
	d.Advance(time.Second)
	d.ClickAt(center(faces[1].Bounds))
	d.Advance(time.Second)
	if n := d.peeking(); n != 1 {
		t.Fatalf("点了两头的头像，开着 %d 张概览", n)
	}
	duty := func(face ui.AccessInfo) string {
		for _, w := range d.pod() {
			if peekLabel(w.Name) == face.Name {
				return w.Duty
			}
		}
		t.Fatalf("没有叫「%s」的鲸鱼", face.Name)
		return ""
	}
	if !d.HasText(duty(faces[1])) || d.HasText(duty(faces[0])) {
		t.Errorf("开着的不是后点的「%s」", faces[1].Name)
	}
}

// 卡片上已经有那头的回答。回复框里写的交给那头，不进小鲸的对话，卡片先写正在回，回完换成新的回答。
func TestAReplyOnTheCardGoesOver(t *testing.T) {
	d := calmAt(t)
	if r := d.card(t); r.State != chat.ReplyGiven || !d.HasText(strings.SplitN(r.Text, "\n", 2)[0]) {
		t.Fatalf("回复卡上没有东京之行的回答：%+v", r)
	}
	mine := len(d.world.Services().Conversations.Entries(fake.Main, 0, 500))
	theirs := len(d.world.Services().Conversations.Entries(fake.Tokyo, 0, 500))
	if err := d.Focus(locales.ReplyField(d.whale(fake.Tokyo).Name)); err != nil {
		t.Fatal(err)
	}
	d.Type("酒店改成两晚")
	d.Key(0, ui.KeyEnter)
	d.step(20)
	if r := d.card(t); r.State != chat.ReplyComing {
		t.Errorf("回了一句，卡片是 %+v", r)
	}
	tokyo := d.world.Services().Conversations.Entries(fake.Tokyo, 0, 500)
	if len(tokyo) <= theirs || tokyo[theirs].Kind != chat.User || tokyo[theirs].Text != "酒店改成两晚" {
		t.Errorf("东京之行没收到卡片上回的那句：%+v", tokyo[theirs:])
	}
	if now := len(d.world.Services().Conversations.Entries(fake.Main, 0, 500)); now != mine {
		t.Errorf("卡片上回的那句进了小鲸的对话，%d 条变成 %d 条", mine, now)
	}
	d.step(600)
	if r := d.card(t); r.State != chat.ReplyGiven || r.Text == "" || strings.Contains(r.Text, "4 家") {
		t.Errorf("东京之行回完，卡片是 %+v", r)
	}
}

// tokyoLine 停在东京之行转发来的那一行上，给那一行的读屏名字。
func tokyoLine(t *testing.T) (*desk, string) {
	t.Helper()
	d := calmAt(t)
	d.win.Visit(fake.Tokyo, forwardIn(t, d, fake.Tokyo), 0)
	d.Advance(time.Second)
	for _, a := range d.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, locales.ForwardFromLabel(d.whale(fake.Main).Name, "")) {
			return d, a.Name
		}
	}
	t.Fatalf("东京之行里没有转发来的那一行：%q", d.Texts())
	return nil, ""
}

// 转发来的那一行，名字那一小块点了看一眼，指针还是箭头。这一行别处点一下就回小鲸，不用点两下。
func TestATokenPeeksAndTheLineJumps(t *testing.T) {
	d, line := tokyoLine(t)
	token := peekLabel(d.whale(fake.Main).Name)
	if err := d.Hover(token); err != nil {
		t.Fatal(err)
	}
	d.Advance(time.Second)
	if c := d.Cursor(); c == s.CursorPointer {
		t.Error("指针停在名字上变成了手形，「邮件」里是箭头")
	}
	d.tap(t, token)
	if d.peeking() != 1 || d.win.Now().Whale != fake.Tokyo {
		t.Fatalf("点了名字那一小块，概览 %d 张，在 %d", d.peeking(), d.win.Now().Whale)
	}
	d.Key(0, ui.KeyEscape)
	d.Advance(time.Second)
	a, _ := d.AccessByRole(ui.RoleButton, line)
	d.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.H/2, Y: a.Bounds.Y + a.Bounds.H/2})
	d.Advance(time.Second)
	if d.win.Now().Whale != fake.Main || d.peeking() != 0 {
		t.Errorf("点了这一行别处，在 %d，概览 %d 张", d.win.Now().Whale, d.peeking())
	}
}

// 在那一行上右键，菜单里有「看一眼」，挑了弹出概览。
func TestPeekFromTheMenuOfALine(t *testing.T) {
	d, line := tokyoLine(t)
	for _, at := range []string{line, peekLabel(d.whale(fake.Main).Name)} {
		a, ok := d.AccessByRole(ui.RoleButton, at)
		if !ok {
			t.Fatalf("没有「%s」", at)
		}
		d.RightClickAt(ui.Point{X: a.Bounds.X + a.Bounds.H/2, Y: a.Bounds.Y + a.Bounds.H/2}) // 那一行中间是名字，点靠左头的地方
		if err := d.ChooseMenuItem(locales.PeekMenu()); err != nil {
			t.Fatalf("在「%s」上右键没有「%s」：%v，菜单是 %q", at, locales.PeekMenu(), err, d.Menu())
		}
		d.Advance(time.Second)
		if d.peeking() != 1 || d.win.Now().Whale != fake.Tokyo {
			t.Errorf("从菜单看一眼，概览 %d 张，在 %d", d.peeking(), d.win.Now().Whale)
		}
		d.Key(0, ui.KeyEscape)
		d.Advance(time.Second)
	}
}

// 点概览外面，概览关掉，点的那一处照常收到。
func TestAPeekClosesOnAClickOutside(t *testing.T) {
	d, _ := tokyoLine(t)
	d.tap(t, peekLabel(d.whale(fake.Main).Name))
	if d.peeking() != 1 {
		t.Fatalf("点了名字，概览 %d 张", d.peeking())
	}
	r, ok := d.Find(kit.Named(locales.ChatHint, d.whale(fake.Tokyo).Name))
	if !ok {
		t.Fatalf("找不到输入框：%q", d.Texts())
	}
	d.ClickAt(center(r))
	d.Advance(time.Second)
	if n := d.peeking(); n != 0 {
		t.Errorf("点了外面，还开着 %d 张概览", n)
	}
	if d.win.Now().Whale != fake.Tokyo {
		t.Errorf("点了外面，跑到了 %d", d.win.Now().Whale)
	}
}

// 那头在回卡片上回的话时，卡片照旧露着上一次的回答，上面一行写正在回。回完再换。
func TestACardKeepsTheLastAnswerWhileTheNextComes(t *testing.T) {
	d := calmAt(t)
	last := strings.SplitN(d.card(t).Text, "\n", 2)[0]
	if err := d.Focus(locales.ReplyField(d.whale(fake.Tokyo).Name)); err != nil {
		t.Fatal(err)
	}
	d.Type("酒店改成两晚")
	d.Key(0, ui.KeyEnter)
	d.step(20)
	coming := kit.Named(locales.ReplyComing, d.whale(fake.Tokyo).Name)
	if !d.HasText(coming) || !d.HasText(last) {
		t.Errorf("在回的时候，「%s」和上一次的「%s」该都在：%q", coming, last, d.Texts())
	}
	d.step(600)
	if d.HasText(coming) || d.HasText(last) {
		t.Errorf("回完了，「%s」和上一次的回答该都换掉：%q", coming, d.Texts())
	}
}
