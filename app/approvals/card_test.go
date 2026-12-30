package approvals_test

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/kit/kittest"
	"github.com/liustack/mywhale/theme"
)

// table 记下定了什么，err 是它每次的回答。
type table struct {
	approvals.Desk
	approved int64
	err      error
}

func (d *table) Approve(id int64) error { d.approved = id; return d.err }

func show(t *testing.T, card func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(func() {
		theme.Apply(ui.Current())
		kit.Toasts(theme.Body)
		card()
	}, 700, 500, ui.TesterOptions{Now: time.Unix(0, 0)})
	t.Cleanup(tt.Close)
	return tt
}

func TestCardShowsWhatItCannotLayOut(t *testing.T) {
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 1, Title: "用 cron", Raw: `{"every":"1h"}`, Verdict: approvals.Pending}, &table{}, nil, false, func() {})
	})
	if !tt.HasText(`{"every":"1h"}`) {
		t.Errorf("原文没亮出来：%q", tt.Texts())
	}
}

func TestLapsedRequestCanBeApprovedAgain(t *testing.T) {
	d := &table{}
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 7, Title: "运行命令", Verdict: approvals.Lapsed, Again: true}, d, nil, false, func() {})
	})
	if err := tt.Click("再批准"); err != nil {
		t.Fatal(err)
	}
	if d.approved != 7 {
		t.Errorf("批准的是 %d", d.approved)
	}
}

// 收不回来的，批准是红字，标题前没有颜色。作废了再批准的那颗也是。别的照旧。
func TestOnlyWhatIsLostIsRed(t *testing.T) {
	for name, c := range map[string]struct {
		r    approvals.Request
		want []kit.Tone
	}{
		"收不回来": {approvals.Request{Loses: true, Verdict: approvals.Pending, Commands: []string{"rm -rf build"}}, []kit.Tone{kit.Gone}},
		"看不出来": {approvals.Request{Verdict: approvals.Pending, Commands: []string{`rm -rf "$DIR"`}}, []kit.Tone{kit.Asks}},
		"作废了的": {approvals.Request{Loses: true, Verdict: approvals.Lapsed, Again: true}, []kit.Tone{kit.Gone}},
		"批准过了": {approvals.Request{Loses: true, Verdict: approvals.Approved}, nil},
	} {
		c.r.ID, c.r.Title = 7, "删掉 build"
		d := &table{}
		tt := show(t, func() { approvals.RequestCard(c.r, d, nil, false, func() {}) })
		var got []kit.Tone
		for _, f := range kittest.Flags(tt) {
			got = append(got, f.Tone)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s：带颜色的是 %v，应当是 %v", name, got, c.want)
		}
		if name == "作废了的" {
			if err := tt.Click("再批准"); err != nil || d.approved != 7 {
				t.Errorf("再批准没成：%v，批准的是 %d", err, d.approved)
			}
		}
	}
}

func TestRefusedDecisionIsTold(t *testing.T) {
	d := &table{err: errors.New("已经定过了。")}
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 7, Title: "运行命令", Verdict: approvals.Pending}, d, nil, false, func() {})
	})
	if err := tt.Click("批准"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("已经定过了。") {
		t.Errorf("没成，却没说：%q", tt.Texts())
	}
}

func TestLapsedQuestionTakesNoAnswer(t *testing.T) {
	tt := show(t, func() {
		approvals.QuestionCard(approvals.Question{ID: 1, Ask: "用哪个？", Options: []approvals.Option{{Title: "甲"}}, Lapsed: true}, approvals.NewReplies(&table{}, func(fn func()) { fn() }), false)
	})
	if tt.HasText("甲") {
		t.Error("作废的问题还能选")
	}
}

// 问题底下要你先知道的几句，在选项上面，顺序不变。答了就跟着收走。
func TestAQuestionSaysWhatToKnowFirst(t *testing.T) {
	q := ask()
	q.Notes = []string{"它说：后台点不到", "你一动它就停"}
	rs := approvals.NewReplies(&answers{}, func(fn func()) { fn() })
	tt := show(t, func() { approvals.QuestionCard(q, rs, false) })
	var got []string
	for _, s := range tt.Texts() {
		if slices.Contains(q.Notes, s) || s == q.Ask || s == "甲" {
			got = append(got, s)
		}
	}
	if got = slices.Compact(got); !slices.Equal(got, []string{q.Ask, q.Notes[0], q.Notes[1], "甲"}) {
		t.Errorf("从上到下是 %q", got)
	}
	rs.Pick(q, 1)
	tt.Advance(time.Second)
	if tt.HasText(q.Notes[0]) {
		t.Error("答过了还写着")
	}
	rs.Flush() // 不留着计时，它到点时别的测试正在画
}

// answers 记下交出去的回答。
type answers struct {
	approvals.Desk
	got  [][]int
	said []string
	err  error
}

func (a *answers) Answer(_ int64, picked []int, said string) error {
	a.got, a.said = append(a.got, picked), append(a.said, said)
	return a.err
}

func ask() approvals.Question {
	return approvals.Question{ID: 3, Ask: "用哪个？", Options: []approvals.Option{{Title: "甲"}, {Title: "乙"}}}
}

// 点了选项先留着，反悔就当没点过。退出前还留着的要交出去。
func TestAnswerCanBeTakenBack(t *testing.T) {
	d := &answers{}
	rs := approvals.NewReplies(d, func(fn func()) { fn() })
	tt := show(t, func() { approvals.QuestionCard(ask(), rs, false) })
	if err := tt.Click("甲"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if len(d.got) != 0 || !tt.HasText("撤销") {
		t.Fatalf("应当先留着能撤：交了 %v，窗口里是 %q", d.got, tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if err := tt.Click("乙"); err != nil {
		t.Fatalf("撤了以后应当能重选：%v", err)
	}
	rs.Flush()
	if len(d.got) != 1 || !slices.Equal(d.got[0], []int{1}) {
		t.Errorf("交出去的是 %v，应当只有乙", d.got)
	}
}

// 只能从里面选的，没有自己写的那一格。
func TestClosedQuestionTakesOnlyItsChoices(t *testing.T) {
	q := ask()
	for _, closed := range []bool{false, true} {
		q.Closed = closed
		tt := show(t, func() { approvals.QuestionCard(q, approvals.NewReplies(&answers{}, func(fn func()) { fn() }), false) })
		if own := slices.ContainsFunc(tt.AccessAll(), func(a ui.AccessInfo) bool { return a.Role == ui.RoleTextField }); own == closed || !tt.HasText("乙") {
			t.Errorf("只能从里面选是 %v，能自己写是 %v", closed, own)
		}
	}
}

func several() approvals.Question {
	return approvals.Question{ID: 4, Ask: "要哪几个？", Multi: true, Options: []approvals.Option{{Title: "甲"}, {Title: "乙"}, {Title: "丙"}}}
}

// checked 是勾着的那几个。
func checked(tt *ui.Tester) (on []string) {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleCheckBox && a.Checked {
			on = append(on, a.Name)
		}
	}
	return on
}

// 能选好几个的，点一下只是勾上，按了「回答」才算答。撤了以后勾的还在。
func TestSeveralAreTickedThenAnswered(t *testing.T) {
	d := &answers{}
	rs := approvals.NewReplies(d, func(fn func()) { fn() })
	tt := show(t, func() { approvals.QuestionCard(several(), rs, false) })
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	if rs.Submit(several()) {
		t.Error("一个都没勾就交得出去")
	}
	click("丙")
	click("甲")
	click("乙")
	click("乙")
	if got := checked(tt); !slices.Equal(got, []string{"甲", "丙"}) || tt.HasText("撤销") {
		t.Fatalf("勾着的是 %q，窗口里是 %q", got, tt.Texts())
	}
	click("回答")
	if !tt.HasText("甲、丙") {
		t.Fatalf("答了以后应当写着选了什么：%q", tt.Texts())
	}
	click("撤销")
	if got := checked(tt); !slices.Equal(got, []string{"甲", "丙"}) {
		t.Errorf("撤了以后勾着的是 %q", got)
	}
	click("回答")
	rs.Flush()
	if len(d.got) != 1 || !slices.Equal(d.got[0], []int{0, 2}) {
		t.Errorf("交出去的是 %v", d.got)
	}
}

// 数字键勾，Return 交，焦点在哪一行都行。
func TestSeveralByKeyboard(t *testing.T) {
	d := &answers{}
	rs := approvals.NewReplies(d, func(fn func()) { fn() })
	tt := show(t, func() { approvals.QuestionCard(several(), rs, false) })
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	tt.Key(0, ui.Key3)
	if got := checked(tt); !slices.Equal(got, []string{"甲", "丙"}) {
		t.Fatalf("勾着的是 %q", got)
	}
	tt.Key(0, ui.KeyEnter)
	rs.Flush()
	if len(d.got) != 1 || !slices.Equal(d.got[0], []int{0, 2}) {
		t.Errorf("交出去的是 %v", d.got)
	}
}

// 没答上要说出来，卡片回到能答的样子，勾过的还在。
func TestRefusedAnswerIsTold(t *testing.T) {
	d := &answers{err: errors.New("这个问题只能选一个。")}
	rs := approvals.NewReplies(d, func(fn func()) { fn() })
	tt := show(t, func() {
		approvals.QuestionCard(several(), rs, false)
		ui.Button("到点了").OnClick(rs.Flush)
	})
	rs.Pick(several(), 1)
	rs.Pick(several(), 2)
	rs.Submit(several())
	if err := tt.Click("到点了"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("这个问题只能选一个。") {
		t.Errorf("没成，却没说：%q", tt.Texts())
	}
	if got := checked(tt); !slices.Equal(got, []string{"甲", "乙"}) {
		t.Errorf("勾着的是 %q", got)
	}
}

// 「拒绝」「批准」是常规那一档，三种批准都是，按不按键盘走到它都一样圆。
func TestApprovalButtonsAreTheRegularSize(t *testing.T) {
	for name, r := range map[string]approvals.Request{
		"平常的":  {Commands: []string{"make"}},
		"收不回来": {Commands: []string{"rm -rf build"}, Loses: true},
		"看不到的": {Opaque: true},
	} {
		r.ID, r.Title, r.Verdict = 7, "跑一下", approvals.Pending
		tt := show(t, func() { approvals.RequestCard(r, &table{}, nil, false, func() {}) })
		tt.Advance(time.Second)
		for _, b := range []string{"拒绝", "批准"} {
			a, ok := tt.AccessByRole(ui.RoleButton, b)
			if !ok {
				t.Fatalf("%s：没有「%s」", name, b)
			}
			if a.Bounds.H != theme.HeightRegular {
				t.Errorf("%s：「%s」高 %v，应当是 %v", name, b, a.Bounds.H, theme.HeightRegular)
			}
			if got := kittest.Corners(tt, a.Bounds)[0]; got < theme.RadiusControl-0.6 || got > theme.RadiusControl+0.6 {
				t.Errorf("%s：「%s」的圆角是 %.1f，应当是 %v", name, b, got, theme.RadiusControl)
			}
		}
	}
}

// 要改的文件，点一下照旧是展开改动。看它现在的样子在右键里，新写的文件盘上还没有，就没有这几项。
func TestAFileToChangeCanBeLookedAt(t *testing.T) {
	old := filepath.Join(t.TempDir(), "预算.md")
	if err := os.WriteFile(old, []byte("一"), 0o600); err != nil {
		t.Fatal(err)
	}
	var looked []string
	peek := &files.Peek{Aside: func(f func()) { f() }, Show: func(paths []string, _ int, _ func(int) (ui.Rect, bool)) error { looked = paths; return nil }}
	r := approvals.Request{ID: 7, Title: "改两个文件", Verdict: approvals.Pending, Changes: []approvals.Change{
		{Path: "预算.md", File: old, Before: strings.Repeat("旧\n", 20), After: "新"}, {Path: "新的.md", New: true, After: strings.Repeat("新\n", 20)}}}
	tt := show(t, func() { approvals.RequestCard(r, &table{}, peek, false, func() {}) })
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	if err := tt.Click("预算.md"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if row, _ := tt.AccessByRole(ui.RoleButton, "预算.md"); !row.Expanded || looked != nil {
		t.Errorf("点一下，展开是 %v，看了 %q", row.Expanded, looked)
	}
	if err := tt.RightClick("预算.md"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("快速查看"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !slices.Equal(looked, []string{old}) {
		t.Errorf("看的是 %q", looked)
	}
	if err := tt.RightClick("新的.md"); err == nil && slices.Contains(tt.Menu(), "快速查看") {
		t.Errorf("还没有的文件，右键里是 %q", tt.Menu())
	}
}

// 没能叫它接着往下的那张：按钮说的是让它接着和先不用，定了以后说接着了，不说批准。
func TestALostWakeSaysWhatItsButtonsDo(t *testing.T) {
	d := &table{}
	r := approvals.Request{ID: 3, Title: "没能接着往下：初稿", Why: "结果已经有了", Lost: true, Verdict: approvals.Pending}
	tt := show(t, func() { approvals.RequestCard(r, d, nil, false, func() {}) })
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	if tt.HasText("批准") || tt.HasText("拒绝") || !tt.HasText("先不用") {
		t.Errorf("写着 %q", tt.Texts())
	}
	if err := tt.Click("让它接着"); err != nil {
		t.Fatal(err)
	}
	if d.approved != 3 || r.Label() != r.Title {
		t.Errorf("批准的是 %d，说成 %q", d.approved, r.Label())
	}
	r.Verdict = approvals.Approved
	done := show(t, func() { approvals.RequestCard(r, d, nil, false, func() {}) })
	done.SetLocale("zh-CN")
	done.Advance(time.Second)
	if !done.HasText("接着了") || done.HasText("已批准") {
		t.Errorf("定了以后写着 %q", done.Texts())
	}
}
