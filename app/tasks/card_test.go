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
	did    []string
	limits []int64
	refuse error

	said           []string
	given          string
	kept, repeated int64
}

func (h *hands) Stop(int64) error { h.did = append(h.did, "停"); return h.refuse }
func (h *hands) PutOff(int64) (time.Time, error) {
	h.did = append(h.did, "以后再说")
	return noon.Add(22 * time.Hour), h.refuse
}
func (h *hands) TakeUp(int64) error { h.did = append(h.did, "现在处理"); return h.refuse }
func (h *hands) Continue(_, limit int64) error {
	h.did, h.limits = append(h.did, "接着做"), append(h.limits, limit)
	return h.refuse
}

// card 单独画支线那一页输入框上面的那张卡片。
func card(t *testing.T, h *hands, k tasks.Task, dark bool) (*ui.Tester, *ui.Signal[tasks.Task]) {
	t.Helper()
	var now *ui.Signal[tasks.Task]
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		now = ui.NewSignalFunc(k, nil)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.LG), s.Background(theme.Canvas)).Children(func() {
			tasks.Card(now.Get, tasks.Hands{Board: h, Peek: &files.Peek{Aside: func(f func()) { f() }}, Now: func() time.Time { return noon },
				Say: func(w string) bool { h.said = append(h.said, w); return true }, Give: func(w string) { h.given = w },
				Keep: func(k tasks.Task) { h.kept = k.ID }, Repeat: func(k tasks.Task) { h.repeated = k.ID }})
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
		panic("没有这条支线")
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

// 卡片只在有东西给你的时候才有。在做的、在等你的什么都不画：经过里那一行就是它在做什么，
// 要你定的事在经过里定，花了多久写在页头。完了的直接摊开，说的都是真话，也只给走得通的按钮。
// 核对过的那枚章是绿的，别的一处颜色都没有。
func TestEveryStateOfATask(t *testing.T) {
	for id, c := range map[int64]struct {
		says, buttons, never []string
		tones                []kit.Tone
	}{
		fake.TaskSurvey:  {never: []string{"在看第 14 家", "在做", "停下这条支线", "1 小时 31 分钟"}},
		fake.TaskAsking:  {never: []string{"等你批准", "批准", "拒绝", "find .cache/build -mtime +30 -delete"}},
		fake.TaskStuck:   {says: []string{"停不掉，还在跑", "wget --mirror --wait=1 https://timetables.example.com/tokyo/2027-spring/"}, buttons: []string{"再停一次"}, never: []string{"接着做"}},
		fake.TaskReadme:  {says: []string{"做完了，已核对：186 行都译了，数字都来自测试报告", "改了 2 个文件", "README.en.md"}, buttons: []string{"以后都照这样做", "设成自动化…"}, tones: []kit.Tone{kit.Checked}},
		fake.TaskClaimed: {says: []string{"它说做完了，错句本.md 没核对上", "没找到这个文件", "41 句，按原因分成 5 类"}, buttons: []string{"让它再查一遍"}, never: []string{"已核对", "看经过"}},
		fake.TaskFailed:  {says: []string{"没做成：对账单加了密码，打不开"}, buttons: []string{"给它一份新的…"}, never: []string{"接着做", "再做一次", "17 分钟"}},
		fake.TaskStopped: {says: []string{"已停", "停之前做了", "读 截图清单.txt"}, never: []string{"接着做", "看经过"}},
		fake.TaskSpent:   {says: []string{"中断了：到上限了", "写 归类.csv"}, buttons: []string{"不做了", "放宽上限"}, never: []string{"接着做", "它不记得做到哪了，接着做会从头看起。"}},
		fake.TaskLost:    {says: []string{"停之前还没动手", "它不记得做到哪了，接着做会从头看起。"}, buttons: []string{"不做了", "接着做"}, never: []string{"放宽上限"}},
	} {
		for _, dark := range []bool{false, true} {
			k := seeded(id)
			tt, _ := card(t, &hands{}, k, dark)
			shoot(t, tt, "task-"+string(k.Phase)+"-"+string(rune('0'+id%10)), dark)
			if len(c.says) == 0 && len(tt.Texts()) > 0 {
				t.Errorf("%d：不该有卡片，写着 %q", id, tt.Texts())
			}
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
			var tones []kit.Tone
			for _, f := range kittest.Flags(tt) {
				tones = append(tones, f.Tone)
			}
			if !slices.Equal(tones, c.tones) {
				t.Errorf("%d：带颜色的是 %v，应当是 %v", id, tones, c.tones)
			}
		}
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

	h = &hands{refuse: errors.New("花到上限了，放宽一点再接着做。")}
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
	press(t, tt, "给它一份新的…")
	if !strings.Contains(h.given, "核对 12 月的账") || len(h.said) != 0 {
		t.Errorf("写进输入框的是 %q，发出去的是 %q", h.given, h.said)
	}
	k.Summary = "网断了三次"
	tt, _ = card(t, h, k, false)
	press(t, tt, "再做一次")
	if len(h.said) != 1 || !strings.Contains(h.said[0], "核对 12 月的账") {
		t.Fatalf("说的是 %q", h.said)
	}
	if a, _ := tt.AccessNamed("再做一次"); !a.Disabled {
		t.Error("说过了还能再按")
	}
	tt, _ = card(t, h, seeded(fake.TaskClaimed), false)
	press(t, tt, "让它再查一遍")
	if len(h.said) != 2 || !strings.Contains(h.said[1], "错句本.md（没找到这个文件）") {
		t.Errorf("说的是 %q", h.said)
	}
	tt, _ = card(t, h, seeded(fake.TaskReadme), false)
	press(t, tt, "以后都照这样做")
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
		if _, ok := tt.AccessNamed("给它一份新的…"); ok != lacking {
			t.Errorf("%q：认作缺东西的是 %v，应当是 %v", said, ok, lacking)
		}
	}
}

// 停在输入框右端，正在停也由它转着，卡片不多说一遍。停不掉的才有卡片，能再停一次。
func TestStoppingShows(t *testing.T) {
	h := &hands{}
	k := seeded(fake.TaskSurvey)
	tt, now := card(t, h, k, false)
	k.Stopping = true
	now.Set(k)
	tt.Advance(time.Second)
	if len(tt.Texts()) > 0 {
		t.Errorf("正在停的时候有卡片：%q", tt.Texts())
	}
	k.Left = []string{"wget --mirror"}
	now.Set(k)
	tt.Advance(time.Second)
	press(t, tt, "再停一次")
	if !slices.Equal(h.did, []string{"停"}) {
		t.Errorf("叫了 %q", h.did)
	}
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

// 应用自己找到的几样各占一行：PR 写号码和做完时怎么样，点一下在浏览器里打开。测试写过了几项，
// 提交写几个。没过的测试在标题里就说。
func TestWhatTheAppFoundIsShownAsEvidence(t *testing.T) {
	k := seeded(fake.TaskReadme)
	k.Phase, k.Evidence = tasks.Claimed, []tasks.Evidence{
		{Kind: tasks.Pull, Title: "PR #12", Detail: "liustack/mywhale", State: "做完时还开着", URL: "https://github.com/liustack/mywhale/pull/12", Verified: true},
		{Kind: tasks.Tests, Title: "npm test", Detail: "1 项没过，2 项过了", State: "没过"},
		{Kind: tasks.Commits, Title: "2 个提交", Detail: "docs: add the English README", State: "4f1c2ab", Verified: true},
	}
	h := &hands{}
	tt, _ := card(t, h, k, false)
	for _, w := range []string{"它说做完了，可是测试没过", "liustack/mywhale", "做完时还开着", "npm test", "1 项没过，2 项过了", "没过", "2 个提交", "4f1c2ab"} {
		if !tt.HasText(w) {
			t.Errorf("没写「%s」，写着 %q", w, tt.Texts())
		}
	}
	press(t, tt, "PR #12，liustack/mywhale，做完时还开着")
	if got := tt.OpenedURLs(); !slices.Equal(got, []string{"https://github.com/liustack/mywhale/pull/12"}) {
		t.Errorf("打开了 %q", got)
	}
	press(t, tt, "让它再查一遍")
	if !strings.Contains(h.said[0], "npm test（1 项没过，2 项过了）") {
		t.Errorf("说的是 %q", h.said)
	}
}
