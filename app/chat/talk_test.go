package chat_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/theme"
)

var noon = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)

type talk struct {
	again *ui.Signal[int] // 换一个数，对话就重画一遍
	*ui.Tester
	world  *fake.World
	thread *chat.Thread
	whale  int64
	peek   *files.Peek
	back   func() // 窗口又回到前面
}

// start 打开一头鲸鱼的对话，带输入区。
func start(t *testing.T, whale int64, history int) *talk {
	t.Helper()
	world := fake.New(func() time.Time { return noon }, history)
	return startOn(t, world, world.Services().Conversations, whale)
}

// startOn 是 start，对话从 src 来。
func startOn(t *testing.T, world *fake.World, src chat.Conversations, whale int64) *talk {
	t.Helper()
	return startIn(t, world, src, whale, "")
}

// startIn 是 startOn，鲸鱼的文件夹是 dir。
func startIn(t *testing.T, world *fake.World, src chat.Conversations, whale int64, dir string) *talk {
	t.Helper()
	return openIn(t, world, src, whale, dir, 720, 640, ui.TesterOptions{Now: noon}, func(*talk) {})
}

// openIn is startIn in a window of a size, after ready has had its say.
func openIn(t *testing.T, world *fake.World, src chat.Conversations, whale int64, dir string, w, h float32, o ui.TesterOptions, ready func(k *talk)) *talk {
	t.Helper()
	k := &talk{again: ui.NewSignal(0), world: world, whale: whale, peek: &files.Peek{Aside: func(f func()) { f() }}}
	ready(k)
	sv := k.world.Services()
	k.Tester = ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c)
		k.thread, _ = chat.NewThread(src, whale, c.Post)
		k.back = func() { c.Post(k.peek.Again) }
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.DynamicOn(k.again.Get, func(int) {
					chat.Timeline(k.thread, &chat.Stage{Peek: k.peek, Desk: sv.Desk, Board: sv.Tasks, Now: sv.Now,
						Whale: func(int64) whales.Whale { return whales.Whale{Name: "东京之行", Dir: dir} }, Visit: func(int64) {}, Foot: ui.NewSignal[float32](60), Replies: approvals.NewReplies(sv.Desk, c.Post)}, func() float32 { return 0 })
				})
			})
			ui.Column().Style(s.Position(s.Absolute), s.Bottom(theme.LG), s.Left(theme.LG), s.Right(theme.LG)).Children(func() {
				chat.Latest(k.thread)
				chat.Composer(k.thread, k.peek, func() string { return "跟小鲸说" }, chat.Adds{Files: func() {}, Folder: func() {}}, func(ui.TextKey) bool { return false })
			})
		})
	}, w, h, o)
	k.Advance(time.Second)
	t.Cleanup(k.Close)
	return k
}

func (k *talk) entries(n int) []chat.Entry {
	return k.world.Services().Conversations.Entries(k.whale, 0, n)
}

func (k *talk) last() chat.Entry { return k.entries(1)[0] }

func (k *talk) step(n int) {
	for range n {
		k.world.Step()
		k.Frame()
	}
}

func TestEnterSendsAndShiftEnterBreaksTheLine(t *testing.T) {
	k := start(t, fake.Builds, 0)
	k.Type("先看第一条")
	k.Key(ui.Shift, ui.KeyEnter)
	k.Type("再看第二条")
	k.Key(0, ui.KeyEnter)
	if got, want := k.last().Text, "先看第一条\n再看第二条"; got != want {
		t.Fatalf("发出去的是 %q，期望 %q", got, want)
	}
	if got := k.thread.Text.Peek(); got != "" {
		t.Errorf("发完草稿还剩 %q", got)
	}
}

func TestEnterWhileComposingBelongsToTheInputMethod(t *testing.T) {
	k := start(t, fake.Builds, 0)
	before := len(k.entries(100))
	k.Compose("nihao", 5)
	k.Key(0, ui.KeyEnter)
	if got := len(k.entries(100)); got != before {
		t.Fatalf("组字时回车发出了 %d 条", got-before)
	}
	k.Type("你好")
	k.Key(0, ui.KeyEnter)
	if got := k.last().Text; got != "你好" {
		t.Fatalf("上屏以后回车应当发送，最后一条是 %q", got)
	}
}

func TestBlankDraftIsNotSent(t *testing.T) {
	k := start(t, fake.Builds, 0)
	before := len(k.entries(100))
	k.Type("  ")
	k.Key(0, ui.KeyEnter)
	if got := len(k.entries(100)); got != before {
		t.Fatal("只有空格也发出去了")
	}
}

func TestBusyWhaleCanBeStoppedOrInterrupted(t *testing.T) {
	for _, c := range []struct{ tag, stop, send, stopping string }{{"zh-CN", "停下", "发送", "正在停"}, {"en", "Stop", "Send", "Stopping"}} {
		t.Run(c.tag, func(t *testing.T) {
			apptest.In(t, c.tag)
			k := start(t, fake.Main, 0)
			k.SetLocale(c.tag)
			k.Frame()
			if _, ok := k.AccessByRole(ui.RoleButton, c.stop); !ok {
				t.Fatal("鲸鱼忙着，应当有停下")
			}
			if _, ok := k.AccessByRole(ui.RoleButton, c.send); ok {
				t.Fatal("什么都没写，不该有发送")
			}
			k.Type("等等，先别动那个文件")
			k.Advance(time.Second)
			for _, name := range []string{c.stop, c.send} {
				if _, ok := k.AccessByRole(ui.RoleButton, name); !ok {
					t.Errorf("写了字以后应当有%s", name)
				}
			}
			if err := k.Click(c.stop); err != nil {
				t.Fatal(err)
			}
			if _, ok := k.AccessByRole(ui.RoleButton, c.stopping); !ok {
				t.Error("按了停下，应当看得出正在停")
			}
			k.step(400)
			k.Advance(time.Second)
			if k.HasText(c.stopping) {
				t.Error("已经停了，还写着正在停")
			}
			if e := k.last(); e.Kind != chat.Notice || e.Notice != chat.NoticeStopped {
				t.Errorf("停下以后对话里应当有一句说明，最后一条是 %+v", e)
			}
			if got := k.thread.Text.Peek(); got != "等等，先别动那个文件" {
				t.Errorf("停下把草稿弄丢了，剩 %q", got)
			}
		})
	}
}

func TestUpArrowInAnEmptyBoxAmendsTheLastThingYouSaid(t *testing.T) {
	k := start(t, fake.Accounts, 0)
	k.Key(0, ui.KeyUp)
	if got := k.thread.Text.Peek(); got != "12 月的账对一下。" {
		t.Fatalf("拿回来的是 %q", got)
	}
	k.Type("连 11 月一起。")
	k.Key(0, ui.KeyEnter)
	n := 0
	for _, e := range k.entries(100) {
		if e.Kind == chat.User {
			n++
			if e.Text != "12 月的账对一下。连 11 月一起。" {
				t.Errorf("改完是 %q", e.Text)
			}
		}
	}
	if n != 1 {
		t.Errorf("改一句应当还是一句，现在有 %d 句", n)
	}
}

func TestPastedPictureAndFilesBecomeAttachments(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()) // 贴进来的图会落在临时文件夹里
	k := start(t, fake.Builds, 0)
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 30)))
	k.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, buf.Bytes()))))
	k.Command("paste")
	path := filepath.Join(t.TempDir(), "对账单.csv")
	if err := os.WriteFile(path, []byte("a,b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k.thread.Attach(path)
	k.Advance(time.Second)
	if !k.HasText("对账单.csv") || !k.HasText("粘贴的图片 1.png") {
		t.Fatalf("附件条上没有两个附件：%q", k.Texts())
	}
	if err := k.Click("移除 对账单.csv"); err != nil {
		t.Fatal(err)
	}
	if got := k.thread.Files.Peek(); len(got) != 1 || got[0].Shape != (files.Shape{W: 40, H: 30}) {
		t.Fatalf("应当只剩图片，有 %d 个", len(got))
	}
	k.Key(0, ui.KeyEnter)
	if e := k.last(); len(e.Attachments) != 1 {
		t.Errorf("只有附件没有字也该能发，最后一条 %+v", e.Kind)
	}
}

// 文件夹放得上输入区，一眼看得出不是文件。应用自己的东西放不上。
func TestAFolderIsAttachedAndOurOwnThingsAreNot(t *testing.T) {
	k := start(t, fake.Builds, 0)
	own, dir := t.TempDir(), filepath.Join(t.TempDir(), "报销.pages")
	k.world.Keep(own)
	mine := filepath.Join(own, "mywhale.db")
	if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(mine, []byte("x"), 0o600)); err != nil {
		t.Fatal(err)
	}
	said := k.last()
	if n := k.thread.Attach(own, dir, mine); n != 2 {
		t.Errorf("跳过了 %d 个，期望应用自己的那两个", n)
	}
	k.Advance(time.Second)
	if got := k.thread.Files.Peek(); len(got) != 1 || got[0].Path != dir || !got[0].Folder {
		t.Fatalf("输入区上是 %+v", got)
	}
	if !k.HasText("报销.pages") || k.HasText(kit.Bytes(0)) {
		t.Errorf("文件夹应当只有名字：%q", k.Texts())
	}
	if k.last().ID != said.ID {
		t.Error("还没按发送就发出去了")
	}
	k.Key(0, ui.KeyEnter)
	if e := k.last(); len(e.Attachments) != 1 || !e.Attachments[0].Folder {
		t.Errorf("发出去的是 %+v", e)
	}
}

func TestPastingTextStillPastesText(t *testing.T) {
	k := start(t, fake.Builds, 0)
	k.SetClipboard("一段话")
	k.Command("paste")
	if got := k.thread.Text.Peek(); got != "一段话" {
		t.Fatalf("粘贴出 %q", got)
	}
}

func TestReadingBackIsNotDisturbedByNewWords(t *testing.T) {
	k := start(t, fake.Main, 200)
	mid := ui.Point{X: 360, Y: 300}
	k.Scroll(mid, 0, -1500)
	k.Advance(time.Second)
	mark := k.shown(t)
	k.world.Stream()
	k.step(200)
	k.Advance(time.Second)
	if now := k.shown(t); now != mark {
		t.Fatalf("翻在上面时画面动了：%v 变成 %v", mark, now)
	}
	if k.thread.News.Peek() == 0 || !k.HasText("条新的") {
		t.Fatal("底下来了新的，应当说有几条")
	}
	if err := k.Click("回到最新，" + strconv.Itoa(k.thread.News.Peek()) + " 条没看"); err != nil {
		t.Fatal(err)
	}
	k.Advance(time.Second)
	if k.thread.News.Peek() != 0 || k.HasText("条新的") {
		t.Error("回到最新以后不该还有未读")
	}
}

type place struct {
	text string
	y    float32
}

// shown 找画面中间的一条你说过的话和它的位置。
func (k *talk) shown(t *testing.T) place {
	t.Helper()
	for _, a := range k.AccessAll() {
		if a.Role == ui.RoleListItem && a.Bounds.Y > 60 && a.Bounds.Y < 400 {
			return place{a.Name, a.Bounds.Y}
		}
	}
	t.Fatal("画面里没有一行")
	return place{}
}

func TestOlderWordsLoadWithoutMovingWhatYouRead(t *testing.T) {
	k := start(t, fake.Main, 1000)
	mid := ui.Point{X: 360, Y: 300}
	for range 60 {
		k.Scroll(mid, 0, -400)
		was := k.shown(t)
		k.Advance(100 * time.Millisecond)
		if now := k.shown(t); now != was {
			t.Fatalf("取旧消息时画面动了：%v 变成 %v", was, now)
		}
	}
}

// frozen 里只有这几条。
type frozen struct {
	chat.Conversations
	all []chat.Entry
}

func (f frozen) Watch(int64, int, func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	return f.all, chat.Resting, func() {}
}

func (f frozen) Entries(int64, int64, int) []chat.Entry { return nil }

// working 是 frozen，支线还在做。
type working struct{ frozen }

func (w working) Watch(int64, int, func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	return w.all, chat.Busy, func() {}
}

// 支线报的进度就写在经过里，按先后一句一行，不用点开。最近那句是活的，等你定事和做完了就不再是。
func TestProgressIsReadWithoutOpeningAnything(t *testing.T) {
	note := func(id int64, text string) chat.Entry {
		return chat.Entry{ID: id, Kind: chat.Progress, At: noon, Text: text}
	}
	all := []chat.Entry{note(1, "在找酒店"), {ID: 2, Kind: chat.Tool, At: noon, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "a"}}}}, note(3, "在看第 14 家")}
	asks := chat.Entry{ID: 4, Kind: chat.Approval, At: noon, Request: &approvals.Request{ID: 9, Title: "删掉旧的", Commands: []string{"rm a"}, Verdict: approvals.Pending}}
	for name, c := range map[string]struct {
		all  []chat.Entry
		busy bool
		live []string
	}{
		"在做":  {all, true, []string{"在看第 14 家"}},
		"在等你": {append(slices.Clone(all), asks), true, nil},
		"完了":  {all, false, nil},
	} {
		world := fake.New(func() time.Time { return noon }, 0)
		var src chat.Conversations = frozen{world.Services().Conversations, c.all}
		if c.busy {
			src = working{src.(frozen)}
		}
		k := startOn(t, world, src, fake.Newborn)
		var live []string
		y := map[string]float32{}
		for _, a := range k.AccessAll() {
			if a.Role == ui.RoleStatus {
				live = append(live, a.Name)
			}
			y[a.Name] = a.Bounds.Y
		}
		if !slices.Equal(live, c.live) {
			t.Errorf("%s：活着的是 %q，应当是 %q", name, live, c.live)
		}
		if a, b := y["在找酒店"], y["在看第 14 家"]; a == 0 || b <= a {
			t.Errorf("%s：两句进度没按先后写着：%q", name, k.Texts())
		}
	}
}

// 停到等你定的那一件上：它后面又来了很多话，也停在它那里。批准和提问都算，定过的不算。
func TestLandingOnWhatWaits(t *testing.T) {
	old := chat.Entry{ID: 1, Kind: chat.Approval, At: noon, Request: &approvals.Request{ID: 8, Title: "批过的", Commands: []string{"ls"}, Verdict: approvals.Approved}}
	for want, e := range map[string]chat.Entry{
		"删掉旧的": {Kind: chat.Approval, Request: &approvals.Request{ID: 9, Title: "删掉旧的", Commands: []string{"rm a"}, Verdict: approvals.Pending}},
		"留多久？": {Kind: chat.Question, Question: &approvals.Question{ID: 7, Ask: "留多久？", Options: []approvals.Option{{Title: "一个月"}, {Title: "半年"}}}},
	} {
		e.ID, e.At = 30, noon
		all := []chat.Entry{old}
		for i := range int64(60) {
			if i == 28 {
				all = append(all, e)
				continue
			}
			all = append(all, chat.Entry{ID: i + 2, Kind: chat.Whale, At: noon, Text: "又看了一家"})
		}
		world := fake.New(func() time.Time { return noon }, 0)
		k := startOn(t, world, frozen{world.Services().Conversations, all}, fake.Newborn)
		if k.HasText(want) {
			t.Fatalf("还没停过去就看得到「%s」", want)
		}
		if !k.thread.Land() {
			t.Fatalf("没找到「%s」", want)
		}
		k.Advance(time.Second)
		if !k.HasText(want) {
			t.Errorf("没停在「%s」上：%q", want, k.Texts())
		}
	}
}

// 一串动作说成一句话：没成的不能说成做了，同一个文件不算两个。
func TestActivitySaysWhatWasReallyDone(t *testing.T) {
	did := func(do chat.Deed, object string) chat.Step { return chat.Step{Do: do, Object: object} }
	failed := func(do chat.Deed, object string) chat.Step {
		return chat.Step{Do: do, Object: object, Failed: true}
	}
	skipped := chat.Step{Do: chat.DeedWrite, Object: "b.txt", Held: chat.HeldSkipped}
	for _, c := range []struct {
		zh, en string
		steps  []chat.Step
	}{
		{"读了 2 个文件，运行了 2 条命令，记了 1 次", "Read 2 files · Ran 2 commands · Remembered 1 thing",
			[]chat.Step{did(chat.DeedRead, "a"), did(chat.DeedRun, "ls"), did(chat.DeedRead, "b"), did(chat.DeedRun, "ls"), did(chat.DeedRead, "a"), did(chat.DeedRemember, "")}},
		{"没写成 b.txt", "Couldn’t write b.txt", []chat.Step{failed(chat.DeedWrite, "/a/很深的/文件夹/b.txt")}},
		{"写了 1 个文件，没写成 b.txt", "Wrote 1 file · Couldn’t write b.txt", []chat.Step{did(chat.DeedWrite, "a.txt"), failed(chat.DeedWrite, "b.txt")}},
		{"读了 1 个文件，有 2 步没成", "Read 1 file · 2 steps didn’t work",
			[]chat.Step{failed(chat.DeedWrite, "b.txt"), did(chat.DeedRead, "a.txt"), failed(chat.DeedChange, "c.txt")}},
		{"看手上的支线 没成", "Didn’t work: Check its threads", []chat.Step{failed(chat.DeedTasks, "")}},
		{"跳过了 1 次", "Skipped 1 step", []chat.Step{skipped}},
		{"写了 1 个文件，交出文件 1 次", "Wrote 1 file · Handed over files once", []chat.Step{did(chat.DeedWrite, "a.txt"), did(chat.DeedPresent, "a.txt")}},
		{"移到废纸篓 1 次，没能移到废纸篓 b.png", "Moved files to the Trash once · Couldn’t move b.png to the Trash", []chat.Step{did(chat.DeedTrash, "a.png"), failed(chat.DeedTrash, "b.png")}},
	} {
		for tag, want := range map[string]string{"zh-CN": c.zh, "en": c.en} {
			apptest.In(t, tag)
			world := fake.New(func() time.Time { return noon }, 0)
			k := startOn(t, world, frozen{world.Services().Conversations, []chat.Entry{{ID: 1, Kind: chat.Tool, At: noon, Activity: &chat.Activity{Steps: c.steps}}}}, fake.Newborn)
			k.SetLocale(tag)
			k.Frame()
			if !k.HasText(want) {
				t.Errorf("没说 %q：%q", want, k.Texts())
			}
		}
	}
}

// stubborn 什么话都不收。
type stubborn struct{ chat.Conversations }

func (stubborn) Send(int64, chat.Draft) error { return errors.New("磁盘满了") }

// looks 记下看过哪几回，每一回是从哪个看起、能翻到哪些。
func (k *talk) looks() *[]string {
	var out []string
	k.peek.Show = func(paths []string, at int, _ func(int) (ui.Rect, bool)) error {
		names := []string{filepath.Base(paths[at]) + "："}
		for _, p := range paths {
			names = append(names, filepath.Base(p))
		}
		out = append(out, strings.Join(names, " "))
		return nil
	}
	return &out
}

func (k *talk) press(t *testing.T, button string) {
	t.Helper()
	b, ok := k.AccessByRole(ui.RoleButton, button)
	if !ok {
		t.Fatalf("没有「%s」，有的是 %q", button, k.Texts())
	}
	k.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
	k.Advance(time.Second)
}

// 你带来的图和文件点一下就看，左右翻的是这段对话里的：你带来的，支线拿来作证的，它交的，按先后。
func TestWhatYouSentCanBeLookedAt(t *testing.T) {
	k := start(t, fake.Main, 0)
	saw := k.looks()
	k.thread.Reveal(k.entries(100)[0].ID)
	k.Advance(time.Second)
	const all = "上一版.png README.md 测试报告.pdf README.en.md"
	k.press(t, "快速查看 上一版.png")
	k.press(t, "快速查看 测试报告.pdf")
	if want := []string{"上一版.png： " + all, "测试报告.pdf： " + all}; !slices.Equal(*saw, want) {
		t.Errorf("看的是 %q", *saw)
	}
}

// 它读写过的文件，展开了点名字就看，左右翻的只有这一步里的。盘上没有的只是几个字，点不动。
func TestFilesOfAStepCanBeLookedAt(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"甲.md", "乙.md"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("一"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := func(names ...string) (out []string) {
		for _, n := range names {
			out = append(out, filepath.Join(dir, n))
		}
		return out
	}
	world := fake.New(func() time.Time { return noon }, 0)
	src := frozen{world.Services().Conversations, []chat.Entry{{ID: 1, Kind: chat.Tool, At: noon, Activity: &chat.Activity{Steps: []chat.Step{
		{Do: chat.DeedChange, Object: "甲.md, 没了.md, 乙.md", Files: at("甲.md", "没了.md", "乙.md")},
		{Do: chat.DeedWrite, Object: "/很深/丙.md", Files: at("丙.md"), Held: chat.HeldSkipped},
	}}}}}
	k := startOn(t, world, src, fake.Newborn)
	saw := k.looks()
	k.press(t, "改了 1 个文件，跳过了 1 次")
	k.press(t, "快速查看 乙.md")
	if want := []string{"乙.md： 甲.md 乙.md"}; !slices.Equal(*saw, want) {
		t.Errorf("看的是 %q", *saw)
	}
	for _, name := range []string{"没了.md", "丙.md"} {
		if !k.HasText(name) {
			t.Errorf("没写 %s：%q", name, k.Texts())
		}
		if _, ok := k.AccessByRole(ui.RoleButton, "快速查看 "+name); ok {
			t.Errorf("%s 盘上没有，却能点", name)
		}
	}
	if k.HasText("/很深/丙.md") {
		t.Error("路径露出来了")
	}
}

// 话里点到的文件，查实了才能点。同名的有两份不猜，写了路径却没有的、还在写的、代码块里的都点不动。
func TestFilesItNamesCanBeLookedAt(t *testing.T) {
	dir, away := t.TempDir(), t.TempDir()
	write := func(path string) string {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(path), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write(filepath.Join(dir, "预算.md"))
	write(filepath.Join(dir, "a b", "图.png"))
	write(filepath.Join(dir, "同名.md"))
	write(filepath.Join(dir, "块.md"))
	write(filepath.Join(dir, "跑.sh"))
	write(filepath.Join(dir, "夹", "里.md"))
	outside, twin := write(filepath.Join(away, "外面.csv")), write(filepath.Join(away, "同名.md"))
	step := write(filepath.Join(away, "读过.txt"))
	whole := "看 `预算.md`、`外面.csv`、`读过.txt` 和 [那张图](a%20b/图.png)。`" + outside + "` 也是它。`跑.sh` 在这。" +
		"别的：`同名.md`，`没有/预算.md`，`编的.md`，`夹`，`里.md`，[编的](docs/编的.md)，[网上](https://example.com/预算.md)。\n\n```\n`块.md`\n```\n"
	world := fake.New(func() time.Time { return noon }, 0)
	src := frozen{world.Services().Conversations, []chat.Entry{
		{ID: 1, Kind: chat.User, At: noon, Text: "看看", Attachments: []chat.Attachment{{Name: "外面.csv", Path: outside}, {Name: "同名.md", Path: twin}}},
		{ID: 2, Kind: chat.Tool, At: noon, Activity: &chat.Activity{Steps: []chat.Step{{Do: chat.DeedRead, Object: "读过.txt", Files: []string{step}}}}},
		{ID: 3, Kind: chat.Whale, At: noon, Text: whole},
		{ID: 4, Kind: chat.Whale, At: noon, Text: "还在写 `块.md` 和", Writing: true},
	}}
	k := startIn(t, world, src, fake.Newborn, dir)
	k.Advance(time.Second)
	saw := k.looks()
	var shown []string
	k.peek.Reveal = func(path string) error { shown = append(shown, filepath.Base(path)); return nil }
	links := map[string]ui.AccessInfo{}
	for _, a := range k.AccessAll() {
		if a.Role == ui.RoleLink {
			links[a.Name] = a
		}
	}
	const all = "外面.csv 同名.md 预算.md 读过.txt 图.png"
	for name, want := range map[string]string{"预算.md": "预算.md： " + all, "外面.csv": "外面.csv： " + all, "读过.txt": "读过.txt： " + all, "那张图": "图.png： " + all, outside: "外面.csv： " + all,
		"编的": "", "同名.md": "", "没有/预算.md": "", "编的.md": "", "夹": "", "里.md": "", "块.md": ""} {
		*saw = nil
		a, ok := links[name]
		if ok && want == "" && name != "编的" { // 写成链接的那个还是链接，只是点了没反应
			t.Errorf("「%s」没查实，却是链接", name)
		}
		if ok {
			k.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
			k.Advance(time.Second)
		} else if want != "" {
			t.Errorf("「%s」不是链接，是链接的有 %v", name, slices.Collect(maps.Keys(links)))
			continue
		}
		if got := strings.Join(*saw, "，"); got != want {
			t.Errorf("点「%s」，看的是 %q，期望 %q", name, got, want)
		}
	}
	*saw = nil
	a := links["跑.sh"]
	k.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
	k.Advance(time.Second)
	if !slices.Equal(shown, []string{"跑.sh"}) || len(*saw) != 0 {
		t.Errorf("点脚本，看了 %q，亮出了 %q", *saw, shown)
	}
	if k.HasText("找不到「编的.md」") {
		t.Error("点没查实的链接，去找文件了")
	}
	if urls := k.OpenedURLs(); len(urls) != 0 {
		t.Errorf("点文件打开了网址 %q", urls)
	}

	a = links["预算.md"]
	k.RightClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
	if got := k.Menu(); !slices.Contains(got, "快速查看") || !slices.Contains(got, "拷贝路径") {
		t.Errorf("话里的文件右键是 %q", got)
	}
	k.Key(0, ui.KeyEscape)

	// 挪走了再回到窗口，那几个字就不再是链接。
	if err := os.Remove(filepath.Join(dir, "预算.md")); err != nil {
		t.Fatal(err)
	}
	k.back()
	k.Advance(time.Second)
	for _, a := range k.AccessAll() {
		if a.Role == ui.RoleLink && a.Name == "预算.md" {
			t.Error("文件没了，那几个字还能点")
		}
	}
}

// 还没发出去的只在它们自己之间翻。贴进来的图没有文件，要先落在盘上才看得了。
func TestWhatWaitsToBeSentCanBeLookedAt(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()) // 贴进来的图会落在临时文件夹里
	k := start(t, fake.Newborn, 0)
	saw := k.looks()
	note := filepath.Join(t.TempDir(), "说明.txt")
	if err := os.WriteFile(note, []byte("一"), 0o600); err != nil {
		t.Fatal(err)
	}
	k.thread.Attach(note)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	k.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, buf.Bytes()))))
	k.Command("paste")
	k.Advance(time.Second)
	pasted := k.thread.Files.Peek()[1]
	k.press(t, "快速查看 "+pasted.Name)
	if want := []string{pasted.Name + "： 说明.txt " + pasted.Name}; !slices.Equal(*saw, want) {
		t.Errorf("看的是 %q，期望 %q", *saw, want)
	}
	if got, err := os.ReadFile(pasted.Path); err != nil || !bytes.Equal(got, buf.Bytes()) {
		t.Errorf("落在盘上的不是贴进来的那张：%v", err)
	}
}

// 没交出去的话不能跟着草稿一起没了。
func TestRefusedWordsStayInTheField(t *testing.T) {
	src := stubborn{fake.New(func() time.Time { return noon }, 0).Services().Conversations}
	var th *chat.Thread
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c)
		kit.Toasts(theme.Body)
		th, _ = chat.NewThread(src, fake.Newborn, c.Post)
		chat.Composer(th, &files.Peek{}, func() string { return "跟小鲸说" }, chat.Adds{Files: func() {}, Folder: func() {}}, func(ui.TextKey) bool { return false })
	}, 720, 640, ui.TesterOptions{Now: noon})
	defer tt.Close()
	tt.Type("别丢了这句")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if got := th.Text.Peek(); got != "别丢了这句" {
		t.Errorf("没发出去，草稿变成了 %q", got)
	}
	if !tt.HasText("磁盘满了") {
		t.Errorf("没说为什么：%q", tt.Texts())
	}
}

// 同一条对话重画一遍，先画上新的再收掉旧的，收旧的不把新的也带走。换语言时就是这样。
func TestTimelineIsDrawnAnew(t *testing.T) {
	k := start(t, fake.Main, 0)
	before := k.Texts()
	k.again.Set(1)
	k.Advance(time.Second)
	k.thread.ToLatest()
	k.Advance(time.Second)
	if after := k.Texts(); len(after) != len(before) {
		t.Errorf("重画以后是 %q，原来是 %q", after, before)
	}
}

// boxing 是应用自己往输入框里放了东西的那一边：Draft 给放进去的，Watch 留下叫对话重读的口子。
type boxing struct {
	frozen
	box  *chat.Draft
	tell *func(chat.Event)
}

func (b boxing) Watch(_ int64, _ int, fn func(chat.Event)) ([]chat.Entry, chat.Pace, func()) {
	*b.tell = fn
	return nil, chat.Resting, func() {}
}

func (b boxing) Draft(int64) chat.Draft { return *b.box }

func (b boxing) SaveDraft(_ int64, d chat.Draft) { *b.box = d }

// 新鲸鱼的开头没交过去，应用把它放进输入框，开着的对话照着重读。你自己写了字的不动。
func TestWhatTheAppPutsIntoTheBoxShows(t *testing.T) {
	for _, typed := range []string{"", "我自己写的"} {
		box, tell := chat.Draft{}, func(chat.Event) {}
		src := boxing{box: &box, tell: &tell}
		th, _ := chat.NewThread(src, 7, func(f func()) { f() })
		th.Text.Set(typed)
		box = chat.Draft{Text: "排一下三月底去东京的五天行程"}
		tell(chat.Event{What: chat.Boxed})
		want := typed
		if typed == "" {
			want = "排一下三月底去东京的五天行程"
		}
		if got := th.Text.Peek(); got != want {
			t.Errorf("typed %q, the box holds %q, want %q", typed, got, want)
		}
	}
}
