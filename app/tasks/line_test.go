package tasks_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

// 每一种样子都照实说：在做、排在谁后面、等你、做完了改了几个文件、断了、停了。
// 没核对上的从不说成做完了，没改文件的不提文件。
func TestEveryTaskSaysHowItStands(t *testing.T) {
	lined(t, tasks.Task{}) // 界面是中文
	proof := []tasks.Evidence{{Kind: "file", Title: "a.md", Verified: false}}
	for want, k := range map[string]tasks.Task{
		"在做":        {Phase: tasks.Running, Changed: -1},
		"排在「修登录」后面": {Phase: tasks.Running, Behind: "修登录", Changed: -1},
		"等你批准":      {Phase: tasks.AwaitingApproval, Changed: -1},
		"等你回答":      {Phase: tasks.AwaitingAnswer, Changed: -1},
		"做完了，已核对 · 改了 3 个文件":    {Phase: tasks.Verified, Changed: 3},
		"做完了，已核对":               {Phase: tasks.Verified, Changed: 0},
		"它说做完了，没核对上 · 改了 1 个文件": {Phase: tasks.Claimed, Changed: 1, Evidence: proof},
		"它说做完了":                 {Phase: tasks.Claimed, Changed: -1},
		"没做成":                   {Phase: tasks.Failed, Changed: -1},
		"中断了":                   {Phase: tasks.Interrupted, Changed: 2},
		"已停":                    {Phase: tasks.Stopped, Changed: 2},
		"正在停":                   {Phase: tasks.Running, Stopping: true, Changed: -1},
		"停不掉，还在跑":               {Phase: tasks.Running, Stopping: true, Left: []string{"wget"}, Changed: -1},
	} {
		if got := tasks.Status(k); got != want {
			t.Errorf("说的是「%s」，应当是「%s」", got, want)
		}
	}
}

// 对话里一条支线只占一行：在哪个文件夹做什么，后面是此刻怎么样了。点它推进来它自己的那一页。
// 它要批准、回答的卡片由对话摆在这一行底下，这一行自己不画。
func TestATaskInTheChatIsOneLine(t *testing.T) {
	looked := int64(0)
	k := tasks.Task{ID: 7, Title: "修登录", Phase: tasks.AwaitingApproval, Folder: "/Users/me/项目/航海图", Changed: -1, Started: noon,
		Requests: []approvals.Request{{ID: 1, Title: "删掉缓存", Verdict: approvals.Pending}}}
	tt := lineWith(t, k, func(id int64) { looked = id })
	for _, w := range []string{"修登录", "航海图 · 等你批准"} {
		if !tt.HasText(w) {
			t.Errorf("没写「%s」，写的是 %q", w, tt.Texts())
		}
	}
	var buttons []string
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton {
			buttons = append(buttons, a.Name)
		}
	}
	if len(buttons) != 1 || buttons[0] != "修登录，航海图，等你批准" {
		t.Fatalf("按钮是 %q", buttons)
	}
	press(t, tt, buttons[0])
	if looked != 7 {
		t.Error("点这一行没有打开它自己的那一页")
	}
	// 在它自己的文件夹里做的，不写是哪个文件夹。
	k.Folder, k.Phase, k.Requests = "", tasks.Running, nil
	tt = lineWith(t, k, func(int64) {})
	if !tt.HasText("在做") || strings.Contains(strings.Join(tt.Texts(), "\n"), " · 在做") {
		t.Errorf("没有文件夹时写的是 %q", tt.Texts())
	}
}

func lined(t *testing.T, k tasks.Task) *ui.Tester { return lineWith(t, k, func(int64) {}) }

func lineWith(t *testing.T, k tasks.Task, look func(int64)) *ui.Tester {
	return lineOn(t, k, &hands{}, look)
}

func lineOn(t *testing.T, k tasks.Task, b tasks.Board, look func(int64)) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Line(func() tasks.Task { return k }, b, look)
		})
		ui.ToastViewportBase(func(ui.Element) {}, func(p ui.ToastParts) { p.Root.Children(func() { ui.Text(p.Title + p.Description) }) })
	}, 680, 320, ui.TesterOptions{Now: noon})
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt
}

// 停在半路的支线，就在对话里这一行上定：中断了的接着做或不做了，到了上限的先放宽，停不掉的再停一次。
// 叫的和它那一页是同一个 Board。不停在半路的没有这几颗按钮。
func TestAHaltedTaskIsSettledOnItsLine(t *testing.T) {
	cut := tasks.Task{ID: 7, Title: "补齐发票", Phase: tasks.Interrupted, Summary: "应用关过一次，做到一半断了", Changed: -1, Started: noon}
	h := &hands{}
	tt := lineOn(t, cut, h, func(int64) {})
	if !tt.HasText("应用关过一次，做到一半断了") || !tt.HasText("它不记得做到哪了，接着做会从头看起。") {
		t.Errorf("没说为什么停在这里，写的是 %q", tt.Texts())
	}
	press(t, tt, "接着做")
	press(t, tt, "不做了")
	if !slices.Equal(h.did, []string{"接着做", "停"}) || !slices.Equal(h.limits, []int64{0}) {
		t.Errorf("叫的是 %q，上限 %v", h.did, h.limits)
	}

	over := cut
	over.Resumes, over.Spent, over.Limit = true, 1_020_000, 1_000_000
	h = &hands{}
	tt = lineOn(t, over, h, func(int64) {})
	if _, ok := tt.AccessNamed("接着做"); ok {
		t.Error("到了上限的不能照原来接着做")
	}
	press(t, tt, "放宽上限")
	if err := tt.ChooseMenuItem("放宽到 160 万 token，多一半"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.limits, []int64{1_600_000}) {
		t.Errorf("放宽到 %v", h.limits)
	}

	stuck := tasks.Task{ID: 8, Title: "下载时刻表", Phase: tasks.Running, Stopping: true, Left: []string{"wget --mirror"}, Changed: -1, Started: noon}
	h = &hands{}
	tt = lineOn(t, stuck, h, func(int64) {})
	if !tt.HasText("wget --mirror") {
		t.Errorf("没写还在跑的命令：%q", tt.Texts())
	}
	press(t, tt, "再停一次")
	if !slices.Equal(h.did, []string{"停"}) {
		t.Errorf("叫的是 %q", h.did)
	}

	for _, k := range []tasks.Task{{ID: 9, Title: "在做", Phase: tasks.Running, Changed: -1}, {ID: 10, Title: "做完", Phase: tasks.Verified, Changed: -1}, {ID: 11, Title: "停了", Phase: tasks.Stopped, Changed: -1}} {
		tt := lined(t, k)
		for _, b := range []string{"接着做", "不做了", "再停一次", "放宽上限"} {
			if _, ok := tt.AccessNamed(b); ok {
				t.Errorf("%s：不该有「%s」", k.Phase, b)
			}
		}
	}
}

// 中断了的和别的等你定的卡片一样，最左一颗「以后再说」。推迟了的只剩一行写什么时候回来，
// 行尾「现在处理」，接着做、不做了都收起来，行首也不再是等你的记号。
func TestAHaltedTaskCanBePutOff(t *testing.T) {
	cut := tasks.Task{ID: 7, Title: "补齐发票", Phase: tasks.Interrupted, Summary: "应用关过一次，做到一半断了", Resumes: true, Changed: -1, Started: noon}
	h := &hands{}
	tt := lineOn(t, cut, h, func(int64) {})
	press(t, tt, "以后再说")
	if !slices.Equal(h.did, []string{"以后再说"}) {
		t.Errorf("叫的是 %q", h.did)
	}

	away := cut
	away.Later = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	h = &hands{}
	tt = lineOn(t, away, h, func(int64) {})
	if !tt.HasText("明天 09:00 再提醒你") {
		t.Errorf("没写什么时候回来：%q", tt.Texts())
	}
	for _, b := range []string{"接着做", "不做了", "以后再说", "放宽上限"} {
		if _, ok := tt.AccessNamed(b); ok {
			t.Errorf("推迟了的不该有「%s」", b)
		}
	}
	if away.Halted() || away.Wants() != "" {
		t.Error("推迟了的还算在等你")
	}
	press(t, tt, "现在处理")
	if !slices.Equal(h.did, []string{"现在处理"}) {
		t.Errorf("叫的是 %q", h.did)
	}

	// 停不掉的也一样：命令照旧在跑，推迟了只剩那一行，再停一次也收起来。
	stuck := tasks.Task{ID: 8, Title: "下载时刻表", Phase: tasks.Running, Stopping: true, Left: []string{"wget --mirror"}, Changed: -1, Started: noon}
	h = &hands{}
	tt = lineOn(t, stuck, h, func(int64) {})
	press(t, tt, "以后再说")
	if !slices.Equal(h.did, []string{"以后再说"}) {
		t.Errorf("停不掉的叫的是 %q", h.did)
	}
	stuck.Later = away.Later
	h = &hands{}
	tt = lineOn(t, stuck, h, func(int64) {})
	if !tt.HasText("明天 09:00 再提醒你") {
		t.Errorf("停不掉的没写什么时候回来：%q", tt.Texts())
	}
	for _, b := range []string{"再停一次", "以后再说"} {
		if _, ok := tt.AccessNamed(b); ok {
			t.Errorf("推迟了的停不掉的不该有「%s」", b)
		}
	}
	if stuck.Halted() || !stuck.PutOff() || stuck.Wants() != "" {
		t.Error("推迟了的停不掉的还算在等你")
	}
	press(t, tt, "现在处理")
	if !slices.Equal(h.did, []string{"现在处理"}) {
		t.Errorf("叫的是 %q", h.did)
	}
}

// TestTourLines 把对话里那一行的每一种样子排在一起拍一张，浅色深色各一张。设了 MYWHALE_SHOTS 才跑。
func TestTourLines(t *testing.T) {
	if os.Getenv("MYWHALE_SHOTS") == "" {
		t.Skip("要看图才跑")
	}
	at := "/Users/me/项目/航海图"
	all := []tasks.Task{
		{ID: 1, Title: "修登录页的跳转", Phase: tasks.Running, Folder: at, Changed: -1},
		{ID: 2, Title: "给注册页加验证码", Phase: tasks.Running, Folder: at, Behind: "修登录页的跳转", Changed: -1},
		{ID: 3, Title: "删掉 30 天前的构建缓存", Phase: tasks.AwaitingApproval, Folder: at, Changed: -1},
		{ID: 4, Title: "把 README 译成英文", Phase: tasks.Verified, Folder: "/Users/me/项目/MyWhale", Changed: 2},
		{ID: 5, Title: "把这周说错的句子整理成一本", Phase: tasks.Claimed, Changed: -1, Evidence: []tasks.Evidence{{Kind: "file", Title: "错句本.md"}}},
		{ID: 6, Title: "核对 12 月的账", Phase: tasks.Failed, Folder: "/Users/me/文稿/对账", Changed: 0},
		{ID: 7, Title: "把一年的构建日志按失败原因归类", Phase: tasks.Interrupted, Folder: at, Changed: -1},
		{ID: 8, Title: "给旧截图统一裁边", Phase: tasks.Stopped, Changed: -1},
		{ID: 9, Title: "看 20 家酒店，挑出 3 家", Phase: tasks.Running, Stopping: true, Changed: -1},
		{ID: 10, Title: "补齐 11 月缺的发票", Phase: tasks.Interrupted, Summary: "应用关过一次，做到一半断了", Changed: -1},
		{ID: 11, Title: "整站下载时刻表", Phase: tasks.Running, Stopping: true, Left: []string{"wget --mirror"}, Changed: -1},
		{ID: 12, Title: "补齐 12 月缺的发票", Phase: tasks.Interrupted, Summary: "断网了", Changed: -1, Later: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)},
		{ID: 13, Title: "整站下载航班表", Phase: tasks.Running, Stopping: true, Left: []string{"wget --mirror"}, Changed: -1, Later: time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)},
	}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			theme.Apply(c)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Gap(theme.SM), s.Background(theme.Canvas)).Children(func() {
				for _, k := range all {
					tasks.Line(func() tasks.Task { return k }, &hands{}, func(int64) {})
				}
			})
		}, 600, 1200, ui.TesterOptions{Dark: dark, Now: noon})
		tt.SetLocale("zh-CN")
		tt.SetScale(2)
		tt.Advance(time.Second)
		shoot(t, tt, "1-chat-lines", dark)
		tt.Close()
	}
}
