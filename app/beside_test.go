package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/locales"
)

const askAbout = "跟东京之行说说这个文件"

// sent 是这条对话里最新的那一句你说的话。
func (v *viewing) sent(t *testing.T) chat.Entry {
	t.Helper()
	es := v.world.Services().Conversations.Entries(fake.Tokyo, 0, 200)
	for i := len(es) - 1; i >= 0; i-- {
		if es[i].Kind == chat.User {
			return es[i]
		}
	}
	t.Fatal("一句话都没说过")
	return chat.Entry{}
}

// write 在 field 那个输入框里打字。
func (v *viewing) write(t *testing.T, field, text string) {
	t.Helper()
	if err := v.Click(field); err != nil {
		t.Fatal(err)
	}
	v.Type(text)
	v.Frame()
}

// 两种打开法，画廊里和单独一页，底下都有输入框：话进那头鲸鱼的对话，带着正看着的文件，那一页还开着。
// 说完头上有一颗小按钮，说它在回，回完了也说，点它回对话。
func TestTalkingAboutThePageYouLookAt(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			world, _ := owned(t)
			// 东京之行那条停不掉的支线也在等你，等你的先说。这里看的是它回没回你，先让那条停下来。
			world.Work(fake.TaskStuck, func(k *tasks.Task) { k.Left = nil })
			v := atLantern(t, setup{gallery: inGallery, world: world}, nil)
			draft := "先别发出去"
			v.Type(draft)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			v.draws(t)
			if _, ok := v.AccessNamed("东京之行正在回你"); ok {
				t.Error("还没说话，头上就有按钮了")
			}
			v.write(t, askAbout, "灯笼再红一点")
			v.press(0, ui.KeyEnter)
			said := v.sent(t)
			if said.Text != "灯笼再红一点" || len(said.Attachments) != 1 || !said.Attachments[0].InPlace || said.Attachments[0].Path != v.last().path {
				t.Fatalf("进了对话的是 %+v", said)
			}
			if v.last().closed != 0 {
				t.Error("说完话，网页关了")
			}
			if _, ok := v.AccessNamed("东京之行正在回你"); !ok {
				t.Error("头上没说它在回")
			}
			v.shoot(t, "answering-"+map[bool]string{true: "gallery", false: "page"}[inGallery])
			for range 400 {
				if _, ok := v.AccessNamed("东京之行回你了"); ok {
					break
				}
				v.step(1)
			}
			v.tidy(t)
			if err := v.Click("东京之行回你了"); err != nil {
				t.Fatal(err)
			}
			v.Advance(settle)
			if v.here() || v.last().closed != 1 {
				t.Error("点了头上的按钮，没有回到对话")
			}
			if !v.HasText(draft) {
				t.Error("对话里写了一半的话没了")
			}
		})
	}
}

// 键盘先归文件。点了输入框才打字，Esc 先把键盘还给文件，再按一下才退这一页。写了一半的话，关了再开还在。
func TestTheKeyboardUnderAPage(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.press1(t)
	v.draws(t)
	v.write(t, askAbout, "写了一半")
	v.press(0, ui.KeyEscape)
	v.Advance(settle)
	if !v.here() {
		t.Fatal("在输入框里按 Esc，这一页关了")
	}
	v.press(0, ui.KeyEscape)
	v.Advance(settle)
	if v.here() {
		t.Fatal("再按 Esc，这一页还开着")
	}
	v.press1(t)
	v.Advance(settle)
	if !v.HasText("写了一半") {
		t.Error("写了一半的话没了")
	}
}

// 字是一个键一个键打的：按下去的键外面有谁拿走，系统就当它已经用掉了，不再变成字。所以在输入框里打字，
// 外面一圈都不能拿，也不能当成画廊的键去翻文件、缩放、关掉。查找这一页源码的那个框也一样。
func TestKeysTypedUnderAPageBecomeWords(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			var free []ui.Key
			v := atLantern(t, setup{gallery: inGallery, heard: func(k ui.KeyEvent) { free = append(free, k.Key) }}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			v.draws(t)
			types := func(where string) {
				t.Helper()
				free = nil
				keys := []ui.Key{ui.KeyA, ui.KeyZ, ui.KeySpace, ui.Key1, ui.KeySlash}
				for _, k := range keys {
					v.press(0, k)
				}
				v.press(ui.Shift, ui.KeyA)
				if want := append(keys, ui.KeyA); !slices.Equal(free, want) {
					t.Errorf("在%s里打 %v，能变成字的只有 %v", where, want, free)
				}
				v.press(0, ui.KeyRight)
				v.Advance(settle)
				if !v.here() || v.last().closed != 0 {
					t.Fatalf("在%s里打字，这一页关了", where)
				}
			}
			if err := v.Click(askAbout); err != nil {
				t.Fatal(err)
			}
			types("输入框")
			v.press(ui.Cmd, ui.KeySlash)
			v.Advance(settle)
			v.press(ui.Cmd, ui.KeyF)
			v.Advance(settle)
			types("查找框")
		})
	}
}

// 用键盘走到输入框旁边的按钮上，空格就是按它，不是关掉这一页。
func TestAButtonUnderAPageTakesSpace(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			v := atLantern(t, setup{gallery: inGallery}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			v.draws(t)
			v.write(t, askAbout, "灯笼再红一点")
			v.press(0, ui.KeyTab)
			if !v.Focused("发送") {
				t.Fatal("往下走一格不是发送")
			}
			v.press(0, ui.KeySpace)
			if got := v.sent(t).Text; got != "灯笼再红一点" {
				t.Errorf("按空格没发出去，最新的一句是 %q", got)
			}
			if !v.here() {
				t.Error("按空格，这一页关了")
			}
		})
	}
}

// 拖到这一页上的文件进它底下的输入框，网页不关。
func TestAFileDroppedOnAPage(t *testing.T) {
	v := atLantern(t, setup{}, nil)
	v.press1(t)
	v.draws(t)
	more := filepath.Join(t.TempDir(), "配色.txt")
	if err := os.WriteFile(more, []byte("红"), 0o600); err != nil {
		t.Fatal(err)
	}
	v.DropFiles(ui.Point{X: 620, Y: 400}, more)
	v.Advance(settle)
	if !v.here() || !v.HasText("配色.txt") {
		t.Fatalf("这一页开着 %v", v.here())
	}
	// 点一下先看看它，这一页还在，照样能说。
	seen := v.watchPeeks()
	if err := v.Click("快速查看 配色.txt"); err != nil {
		t.Fatal(err)
	}
	v.Advance(settle)
	if len(*seen) != 1 || !v.here() {
		t.Fatalf("快速查看了 %d 次，这一页开着 %v", len(*seen), v.here())
	}
	v.win.Go(fake.Tokyo) // 还是这头
	v.world.Services().Whales.SetPinned(fake.Tokyo, true)
	v.Advance(settle)
	v.write(t, askAbout, "照这个改")
	v.press(0, ui.KeyEnter)
	var got []string
	for _, a := range v.sent(t).Attachments {
		got = append(got, a.Name)
	}
	if !slices.Equal(got, []string{lantern, "配色.txt"}) {
		t.Errorf("带去的是 %q", got)
	}
}

// 在这一页说过话，它回的最近一句露在输入框上面，最多三行，点了去对话。要你定的卡片也摆在这里，就地定，
// 定完这一页还开着。两种打开法一样。
func TestTheAnswerShowsUnderAPage(t *testing.T) {
	for name, inGallery := range map[string]bool{"单独一页": false, "画廊": true} {
		t.Run(name, func(t *testing.T) {
			world, _ := owned(t)
			world.Work(fake.TaskStuck, func(k *tasks.Task) { k.Left = nil })
			v := atLantern(t, setup{gallery: inGallery, world: world}, nil)
			v.press1(t)
			v.waitFor(t, "网页跑起来", func() bool { return len(v.ran) == 1 })
			v.draws(t)
			if _, ok := v.starts("东京之行的回答："); ok {
				t.Error("还没说话就露着回答")
			}
			v.write(t, askAbout, "灯笼再红一点")
			v.press(0, ui.KeyEnter)
			said := v.sent(t)
			for range 400 {
				if _, ok := v.AccessNamed("东京之行回你了"); ok {
					break
				}
				v.step(1)
			}
			var answer string
			for _, e := range v.world.Services().Conversations.Entries(fake.Tokyo, 0, 500) {
				if e.ID > said.ID && e.Kind == chat.Whale && e.Text != "" {
					answer = e.Text
				}
			}
			if answer == "" {
				t.Fatal("它没回")
			}
			if _, ok := v.AccessNamed(locales.ReplyLabel("东京之行", answer)); !ok {
				t.Errorf("没露出它回的那句「%s」：%q", answer, v.Texts())
			}

			v.world.Asks(fake.Tokyo, approvals.Request{Title: "把灯笼换成大红"})
			v.Advance(settle)
			v.shoot(t, "card-under-"+map[bool]string{true: "gallery", false: "page"}[inGallery])
			if err := v.Click("批准"); err != nil {
				t.Fatalf("要你定的卡片不在这一页：%v", err)
			}
			v.Advance(settle)
			approved := false
			for _, e := range v.world.Services().Conversations.Entries(fake.Tokyo, 0, 500) {
				approved = approved || e.Request != nil && e.Request.Title == "把灯笼换成大红" && e.Request.Verdict == approvals.Approved
			}
			if !approved || !v.here() {
				t.Errorf("批准了 %v，这一页还开着 %v", approved, v.here())
			}
			v.shoot(t, "answer-under-"+map[bool]string{true: "gallery", false: "page"}[inGallery])
			v.tidy(t)

			if err := v.Click(locales.ReplyLabel("东京之行", answer)); err != nil {
				t.Fatal(err)
			}
			v.Advance(settle)
			if v.here() {
				t.Error("点了那句回答，没有回到对话")
			}
		})
	}
}
