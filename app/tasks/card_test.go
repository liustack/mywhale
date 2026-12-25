package tasks_test

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	_ "github.com/egoist/mygo/locales/zh-Hans"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/theme"
)

var noon = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)

// hands 记下卡片叫了谁。
type hands struct {
	tasks.Board
	approvals.Desk
	did    []string
	limits []int64
	refuse error
	looked int64
}

func (h *hands) Stop(int64) error { h.did = append(h.did, "停"); return h.refuse }
func (h *hands) Continue(_, limit int64) error {
	h.did, h.limits = append(h.did, "接着做"), append(h.limits, limit)
	return h.refuse
}
func (h *hands) Approve(int64) error { h.did = append(h.did, "批准"); return nil }
func (h *hands) Deny(int64) error    { h.did = append(h.did, "拒绝"); return nil }
func (h *hands) Answer(_ int64, picked []int, _ string) error {
	h.did = append(h.did, "回答")
	return nil
}

// card 单独画一张卡片。
func card(t *testing.T, h *hands, k tasks.Task, dark bool) (*ui.Tester, *ui.Signal[tasks.Task]) {
	t.Helper()
	var now *ui.Signal[tasks.Task]
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c)
		now = ui.NewSignalFunc(k, nil)
		rs := approvals.NewReplies(h, c.Post)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Card(now.Get, tasks.Hands{Board: h, Desk: h, Replies: rs, Now: func() time.Time { return noon }, Look: func(id int64) { h.looked = id }}, ui.NewSignal(false), func() {})
		})
		ui.ToastViewportBase(func(ui.Element) {}, func(p ui.ToastParts) { p.Root.Children(func() { ui.Text(p.Title + p.Description) }) })
	}, 680, 420, ui.TesterOptions{Dark: dark, Now: noon})
	tt.SetLocale("zh-CN")
	tt.SetScale(2)
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt, now
}

func seeded(id int64) tasks.Task {
	k, ok := fake.New(func() time.Time { return noon }, 0).Services().Tasks.Task(id)
	if !ok {
		panic("没有这件长活")
	}
	return k
}

func press(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if err := tt.Click(name); err != nil {
		t.Fatalf("按不到「%s」：%v，有的是 %q", name, err, tt.Texts())
	}
	tt.Advance(time.Second)
}

// 每个阶段说的都是真话，也只给走得通的按钮。
func TestEveryStateOfATask(t *testing.T) {
	for id, c := range map[int64]struct{ says, buttons, never []string }{
		fake.TaskSurvey:  {[]string{"在读第 14 份", "在做 · 1 小时 31 分 · 86 万 token，上限 300 万 token"}, []string{"停下这件长活", "看它在做什么"}, []string{"接着做"}},
		fake.TaskAsking:  {[]string{"等你批准 · 6 小时 · 31 万 token，上限 100 万 token", "find .cache/build -mtime +30 -delete"}, []string{"停下这件长活", "拒绝", "批准"}, []string{"通过", "退回"}},
		fake.TaskStuck:   {[]string{"停不掉，还在跑", "wget --mirror --wait=1 https://archive.example.com/release-notes/2019-2026/"}, []string{"再停一次"}, []string{"接着做", "停下这件长活"}},
		fake.TaskClaimed: {[]string{"它说做完了 · 1 小时 · 18 万 token", "没找到这个文件"}, []string{"看经过"}, []string{"已核对"}},
		fake.TaskFailed:  {[]string{"没做成 · 17 分钟 · 5 万 token", "对账单加了密码，打不开"}, []string{"看经过"}, []string{"接着做"}},
		fake.TaskStopped: {[]string{"已停 · 1 小时 · 7 万 token（2 万是估的）", "你让它停了", "停之前做了", "读 截图清单.txt"}, []string{"看经过"}, []string{"接着做"}},
		fake.TaskSpent:   {[]string{"到上限了", "写 归类.csv"}, []string{"不做了", "放宽上限"}, []string{"接着做", "它不记得做到哪了，接着做会从头看起"}},
		fake.TaskLost:    {[]string{"停之前还没动手", "它不记得做到哪了，接着做会从头看起"}, []string{"不做了", "接着做"}, []string{"放宽上限"}},
	} {
		for _, dark := range []bool{false, true} {
			tt, _ := card(t, &hands{}, seeded(id), dark)
			shoot(t, tt, "task-"+string(seeded(id).Phase)+"-"+string(rune('0'+id%10)), dark)
			for _, w := range c.says {
				if !tt.HasText(w) {
					t.Errorf("%d：没说「%s」，说的是 %q", id, w, tt.Texts())
				}
			}
			for _, b := range c.buttons {
				if _, ok := tt.AccessNamed(b); !ok {
					t.Errorf("%d：没有「%s」", id, b)
				}
			}
			for _, w := range c.never {
				if _, ok := tt.AccessNamed(w); ok || tt.HasText(w) {
					t.Errorf("%d：不该有「%s」", id, w)
				}
			}
		}
	}
}

// 要你定的事在卡片里就能定，定完那几行收走，卡片还在。
func TestDecideInsideTheCard(t *testing.T) {
	h := &hands{}
	k := seeded(fake.TaskAsking)
	k.Questions = []approvals.Question{{ID: 7, Ask: "旧日志留多久？", Options: []approvals.Option{{Title: "一个月"}, {Title: "半年"}}}}
	tt, now := card(t, h, k, false)
	press(t, tt, "批准")
	press(t, tt, "半年")
	if !tt.HasText("撤销") {
		t.Error("答了应当能反悔")
	}
	tt.Advance(approvals.Regret + time.Second)
	if !slices.Contains(h.did, "批准") {
		t.Errorf("叫了 %q", h.did)
	}
	k.Phase, k.Requests, k.Questions, k.Doing = tasks.Running, nil, nil, "接着做"
	now.Set(k)
	tt.Advance(time.Second)
	if tt.HasText("批准") || !tt.HasText("接着做") {
		t.Errorf("定完以后是 %q", tt.Texts())
	}
	if h.looked != 0 {
		t.Error("没点就打开了里面的对话")
	}
	press(t, tt, "接着做")
	if h.looked != k.ID {
		t.Error("点那一行没有打开长活里的对话")
	}
}

// 花到上限的要先放宽。照原来的接不上，也换成放宽。
func TestGoingOnPastTheLimit(t *testing.T) {
	h := &hands{}
	tt, _ := card(t, h, seeded(fake.TaskSpent), false)
	press(t, tt, "放宽上限")
	if err := tt.ChooseMenuItem("放宽到 160 万 token"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.limits, []int64{1_600_000}) {
		t.Errorf("接着做给的上限是 %v", h.limits)
	}

	h = &hands{refuse: errors.New("花到上限了，放宽一点再接着做")}
	tt, _ = card(t, h, seeded(fake.TaskLost), false)
	press(t, tt, "接着做")
	if _, ok := tt.AccessNamed("放宽上限"); !ok || !slices.Equal(h.limits, []int64{0}) {
		t.Errorf("接不上时应当换成放宽，给的上限是 %v", h.limits)
	}
	press(t, tt, "不做了")
	if h.did[len(h.did)-1] != "停" {
		t.Errorf("叫了 %q", h.did)
	}
}

// 按了停就看得出正在停，不能再按第二下。
func TestStoppingShows(t *testing.T) {
	h := &hands{}
	tt, now := card(t, h, seeded(fake.TaskSurvey), false)
	press(t, tt, "停下这件长活")
	k := seeded(fake.TaskSurvey)
	k.Stopping = true
	now.Set(k)
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleButton, "停下这件长活"); ok || !tt.HasText("正在停") {
		t.Errorf("正在停的时候是 %q", tt.Texts())
	}
	shoot(t, tt, "task-stopping", false)
}

func shoot(t *testing.T, tt *ui.Tester, name string, dark bool) {
	t.Helper()
	dir := os.Getenv("MYWHALE_SHOTS")
	if dir == "" {
		return
	}
	if dark {
		name += "-dark"
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
