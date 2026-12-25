package approvals_test

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/kit"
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
		approvals.RequestCard(approvals.Request{ID: 1, Title: "用 cron", Raw: `{"every":"1h"}`, Verdict: approvals.Pending}, &table{}, false, func() {})
	})
	if !tt.HasText(`{"every":"1h"}`) {
		t.Errorf("原文没亮出来：%q", tt.Texts())
	}
}

func TestLapsedRequestCanBeApprovedAgain(t *testing.T) {
	d := &table{}
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 7, Title: "运行命令", Verdict: approvals.Lapsed, Again: true}, d, false, func() {})
	})
	if err := tt.Click("再批准"); err != nil {
		t.Fatal(err)
	}
	if d.approved != 7 {
		t.Errorf("批准的是 %d", d.approved)
	}
}

func TestRefusedDecisionIsTold(t *testing.T) {
	d := &table{err: errors.New("已经定过了")}
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 7, Title: "运行命令", Verdict: approvals.Pending}, d, false, func() {})
	})
	if err := tt.Click("批准"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("已经定过了") {
		t.Errorf("没成，却没说：%q", tt.Texts())
	}
}

func TestLapsedQuestionTakesNoAnswer(t *testing.T) {
	tt := show(t, func() {
		approvals.QuestionCard(approvals.Question{ID: 1, Ask: "用哪个？", Options: []approvals.Option{{Title: "甲"}}, Picked: -1, Lapsed: true}, approvals.NewReplies(&table{}, func(fn func()) { fn() }), false)
	})
	if tt.HasText("甲") {
		t.Error("作废的问题还能选")
	}
}

// answers 记下交出去的回答。
type answers struct {
	approvals.Desk
	got []int
}

func (a *answers) Answer(_ int64, picked int, _ string) error {
	a.got = append(a.got, picked)
	return nil
}

func ask() approvals.Question {
	return approvals.Question{ID: 3, Ask: "用哪个？", Options: []approvals.Option{{Title: "甲"}, {Title: "乙"}}, Picked: -1}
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
	if len(d.got) != 1 || d.got[0] != 1 {
		t.Errorf("交出去的是 %v，应当只有乙", d.got)
	}
}
