package tasks_test

import (
	"os"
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

// 对话里一个任务只占一行：在哪个文件夹做什么，后面是此刻怎么样了。要你定的事也不在这一行上定，
// 点它推进来它自己的那一页。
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
	t.Helper()
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Line(func() tasks.Task { return k }, tasks.Hands{Now: func() time.Time { return noon }, Look: look})
		})
	}, 680, 200, ui.TesterOptions{Now: noon})
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt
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
	}
	for _, dark := range []bool{false, true} {
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			theme.Apply(c)
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Gap(theme.SM), s.Background(theme.Canvas)).Children(func() {
				for _, k := range all {
					tasks.Line(func() tasks.Task { return k }, tasks.Hands{Now: func() time.Time { return noon }, Look: func(int64) {}})
				}
			})
		}, 600, 600, ui.TesterOptions{Dark: dark, Now: noon})
		tt.SetLocale("zh-CN")
		tt.SetScale(2)
		tt.Advance(time.Second)
		shoot(t, tt, "1-chat-lines", dark)
		tt.Close()
	}
}
