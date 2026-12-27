package tasks_test

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/fake"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/kit/kittest"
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

	said           []string
	given          string
	kept, repeated int64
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
			tasks.Card(now.Get, tasks.Hands{Board: h, Desk: h, Replies: rs, Peek: &files.Peek{Aside: func(f func()) { f() }}, Now: func() time.Time { return noon }, Look: func(id int64) { h.looked = id },
				Say: func(w string) bool { h.said = append(h.said, w); return true }, Give: func(w string) { h.given = w },
				Keep: func(k tasks.Task) { h.kept = k.ID }, Repeat: func(k tasks.Task) { h.repeated = k.ID }}, ui.NewSignal(false), func() {})
		})
		ui.ToastViewportBase(func(ui.Element) {}, func(p ui.ToastParts) { p.Root.Children(func() { ui.Text(p.Title + p.Description) }) })
	}, 680, 560, ui.TesterOptions{Dark: dark, Now: noon})
	tt.SetLocale("zh-CN")
	tt.SetScale(2)
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt, now
}

func seeded(id int64) tasks.Task {
	k, ok := fake.New(func() time.Time { return noon }, 0).Services().Tasks.Task(id)
	if !ok {
		panic("没有这个任务")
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
		fake.TaskSurvey:  {[]string{"在看第 14 家", "在做 · 1 小时 31 分钟"}, []string{"停下这个任务", "看它做到哪了"}, []string{"接着做", "看经过"}},
		fake.TaskAsking:  {[]string{"等你批准 · 6 小时", "find .cache/build -mtime +30 -delete"}, []string{"停下这个任务", "拒绝", "批准"}, []string{"通过", "退回"}},
		fake.TaskStuck:   {[]string{"停不掉，还在跑", "wget --mirror --wait=1 https://timetables.example.com/tokyo/2027-spring/"}, []string{"再停一次"}, []string{"接着做", "停下这个任务"}},
		fake.TaskClaimed: {[]string{"它说做完了，错句本.md 没核对上", "1 小时", "没找到这个文件", "41 句，按原因分成 5 类"}, []string{"看经过", "让它再查一遍"}, []string{"已核对"}},
		fake.TaskFailed:  {[]string{"没做成：对账单加了密码，打不开", "17 分钟"}, []string{"看经过", "给它一份新的…"}, []string{"接着做", "再做一次"}},
		fake.TaskStopped: {[]string{"已停", "1 小时", "停之前做了", "读 截图清单.txt"}, []string{"看经过"}, []string{"接着做"}},
		fake.TaskSpent:   {[]string{"中断了：到上限了", "2 小时", "写 归类.csv"}, []string{"不做了", "放宽上限"}, []string{"接着做", "它不记得做到哪了，接着做会从头看起"}},
		fake.TaskLost:    {[]string{"停之前还没动手", "它不记得做到哪了，接着做会从头看起"}, []string{"不做了", "接着做"}, []string{"放宽上限"}},
	} {
		for _, dark := range []bool{false, true} {
			k := seeded(id)
			tt, _ := card(t, &hands{}, k, dark)
			if k.Phase.Over() { // 完了的收成一行，点开才有这些
				press(t, tt, k.Title+"，"+k.Word())
			}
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

// 完了的只占一行，说清怎么样了，一处颜色都没有。断了的那种还等你说接不接着做，按钮一直露着。
// 核对过的点开看证据，那时章才是绿的。
func TestWhatIsOverTakesOneLine(t *testing.T) {
	for id, c := range map[int64]struct {
		says    string
		buttons []string
		open    []kit.Tone
	}{
		fake.TaskReadme:  {"做完了，已核对：186 行都译了，数字都来自测试报告", nil, []kit.Tone{kit.Checked}},
		fake.TaskClaimed: {"它说做完了，错句本.md 没核对上", nil, nil},
		fake.TaskFailed:  {"没做成：对账单加了密码，打不开", nil, nil},
		fake.TaskStopped: {"已停", nil, nil},
		fake.TaskSpent:   {"中断了：到上限了", []string{"不做了", "放宽上限"}, nil},
		fake.TaskLost:    {"中断了：应用关过一次，做到一半断了", []string{"不做了", "接着做"}, nil},
	} {
		k := seeded(id)
		tt, _ := card(t, &hands{}, k, false)
		line := k.Title + "，" + k.Word()
		if !tt.HasText(c.says) {
			t.Errorf("%d：说的是 %q", id, tt.Texts())
		}
		for _, b := range []string{"不做了", "接着做", "放宽上限", "看经过", "看它做到哪了", "再做一次", "让它再查一遍"} {
			if _, ok := tt.AccessNamed(b); ok != slices.Contains(c.buttons, b) {
				t.Errorf("%d：收着的时候「%s」在不在：%v", id, b, ok)
			}
		}
		tones := func() (out []kit.Tone) {
			for _, f := range kittest.Flags(tt) {
				out = append(out, f.Tone)
			}
			return out
		}
		if got := tones(); len(got) > 0 {
			t.Errorf("%d：收着的时候有带颜色的标记 %v", id, got)
		}
		press(t, tt, line)
		if got := tones(); !slices.Equal(got, c.open) {
			t.Errorf("%d：点开以后带颜色的是 %v，应当是 %v", id, got, c.open)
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
		t.Error("点那一行没有打开任务里的对话")
	}
}

// 花到上限的要先放宽。照原来的接不上，也换成放宽。
func TestGoingOnPastTheLimit(t *testing.T) {
	h := &hands{}
	tt, _ := card(t, h, seeded(fake.TaskSpent), false)
	press(t, tt, "放宽上限")
	if err := tt.ChooseMenuItem("放宽到 160 万 token，多一半"); err != nil {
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

// 快到上限才说用了几成，平常不拿 token 吓人。
func TestCostIsOnlyToldNearTheLimit(t *testing.T) {
	k := seeded(fake.TaskSurvey)
	for _, c := range []struct {
		spent, limit int64
		want         string
	}{{790, 1000, ""}, {800, 1000, "用了上限的八成"}, {950, 1000, "用了上限的九成"}, {1000, 1000, "到上限了"}, {9_000_000, 0, ""}} {
		k.Spent, k.Limit = c.spent*1000, c.limit*1000
		got, _ := strings.CutPrefix(tasks.Meta(k, noon), "1 小时 31 分钟")
		if strings.TrimPrefix(got, " · ") != c.want {
			t.Errorf("花了 %d，上限 %d：%q", c.spent, c.limit, got)
		}
	}
}

// 没做成的、没核对上的、做成了的，各有各的下一步，说出去的话讲清是哪件事。
func TestWhatComesNext(t *testing.T) {
	h := &hands{}
	k := seeded(fake.TaskFailed)
	tt, _ := card(t, h, k, false)
	press(t, tt, "核对 12 月的账，没做成")
	press(t, tt, "给它一份新的…")
	if !strings.Contains(h.given, "核对 12 月的账") || len(h.said) != 0 {
		t.Errorf("写进输入框的是 %q，发出去的是 %q", h.given, h.said)
	}
	k.Summary = "网断了三次"
	tt, _ = card(t, h, k, false)
	press(t, tt, "核对 12 月的账，没做成")
	press(t, tt, "再做一次")
	if len(h.said) != 1 || !strings.Contains(h.said[0], "核对 12 月的账") {
		t.Fatalf("说的是 %q", h.said)
	}
	if a, _ := tt.AccessNamed("再做一次"); !a.Disabled {
		t.Error("说过了还能再按")
	}
	tt, _ = card(t, h, seeded(fake.TaskClaimed), false)
	press(t, tt, "把这周说错的句子整理成一本，它说做完了，没核对上")
	press(t, tt, "让它再查一遍")
	if len(h.said) != 2 || !strings.Contains(h.said[1], "错句本.md（没找到这个文件）") {
		t.Errorf("说的是 %q", h.said)
	}
	tt, _ = card(t, h, seeded(fake.TaskReadme), false)
	if _, ok := tt.AccessNamed("存成技能…"); ok {
		t.Error("收着的时候不该有")
	}
	press(t, tt, "把 README 译成英文，做完了，已核对")
	press(t, tt, "存成技能…")
	press(t, tt, "设成自动化…")
	if h.kept != fake.TaskReadme || h.repeated != fake.TaskReadme {
		t.Errorf("存的是 %d，定时的是 %d", h.kept, h.repeated)
	}
}

// 鲸鱼说英文的时候，缺东西的原因也认得出，不让它白做一次。
func TestLackingSomethingIsKnownInEnglishToo(t *testing.T) {
	for said, lacking := range map[string]bool{
		"The statement is Password protected": true, "I can’t open the archive": true, "Couldn't read the sheet, it looks corrupted": true,
		"report.csv was not found": true, "The scan is too blurry to make out": true, "The receipt is missing": true,
		"The network dropped three times": false, "The tests failed": false,
	} {
		k := seeded(fake.TaskFailed)
		k.Summary = said
		tt, _ := card(t, &hands{}, k, false)
		press(t, tt, k.Title+"，"+k.Word())
		if _, ok := tt.AccessNamed("给它一份新的…"); ok != lacking {
			t.Errorf("%q：认作缺东西的是 %v，应当是 %v", said, ok, lacking)
		}
	}
}

// 按了停就看得出正在停，不能再按第二下。
func TestStoppingShows(t *testing.T) {
	h := &hands{}
	tt, now := card(t, h, seeded(fake.TaskSurvey), false)
	press(t, tt, "停下这个任务")
	k := seeded(fake.TaskSurvey)
	k.Stopping = true
	now.Set(k)
	tt.Advance(time.Second)
	if _, ok := tt.AccessByRole(ui.RoleButton, "停下这个任务"); ok || !tt.HasText("正在停 · 1 小时 31 分钟") {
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

// 点开是菜单的那颗和旁边的按钮一样高。
func TestRaisingTheLimitIsAsTallAsGivingUp(t *testing.T) {
	tt, _ := card(t, &hands{}, seeded(fake.TaskSpent), false)
	for _, name := range []string{"不做了", "放宽上限"} {
		if a, ok := tt.AccessNamed(name); !ok || a.Bounds.H != theme.HeightRegular {
			t.Errorf("「%s」高 %v，应当是 %v", name, a.Bounds.H, theme.HeightRegular)
		}
	}
}

// pageCard 画任务那一页底下的那张卡片。
func pageCard(t *testing.T, k tasks.Task) *ui.Tester {
	t.Helper()
	h := &hands{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c)
		rs := approvals.NewReplies(h, c.Post)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Card(func() tasks.Task { return k }, tasks.Hands{Board: h, Desk: h, Replies: rs, Peek: &files.Peek{Aside: func(f func()) { f() }}, Now: func() time.Time { return noon }, Page: true,
				Say: func(string) bool { return true }, Give: func(string) {}, Keep: func(tasks.Task) {}, Repeat: func(tasks.Task) {}}, ui.NewSignal(true), func() {})
		})
	}, 680, 560, ui.TesterOptions{Now: noon})
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	t.Cleanup(tt.Close)
	return tt
}

// 任务那一页上名字写在页头，卡片头上写此刻怎么样了。要你定的事在经过里，停在输入框右端，
// 卡片上都不再有一份。完了的直接摊开，证据和下一步一眼看得到。
func TestTheCardOnATasksPage(t *testing.T) {
	asking := seeded(fake.TaskAsking)
	tt := pageCard(t, asking)
	if _, heading := tt.AccessByRole(ui.RoleHeading, asking.Title); !tt.HasText("等你批准") || heading {
		t.Errorf("等你批准的那张写着 %q", tt.Texts())
	}
	for _, b := range []string{"批准", "拒绝", "停下这个任务", "看它做到哪了"} {
		if _, ok := tt.AccessNamed(b); ok {
			t.Errorf("不该有「%s」", b)
		}
	}
	tt = pageCard(t, seeded(fake.TaskStuck))
	if _, ok := tt.AccessNamed("再停一次"); !ok {
		t.Error("停不掉的要能再停一次")
	}
	readme := seeded(fake.TaskReadme)
	tt = pageCard(t, readme)
	for _, w := range []string{"做完了，已核对：186 行都译了，数字都来自测试报告", "改了 2 个文件", "README.en.md"} {
		if !strings.Contains(strings.Join(tt.Texts(), "\n"), w) {
			t.Errorf("做完的那张没写「%s」：%q", w, tt.Texts())
		}
	}
	if _, ok := tt.AccessNamed("存成技能…"); !ok {
		t.Error("做完的那张直接有下一步")
	}
}
