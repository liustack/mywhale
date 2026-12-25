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
		kit.Toasts(theme.Label)
		card()
	}, 700, 500, ui.TesterOptions{Now: time.Unix(0, 0)})
	t.Cleanup(tt.Close)
	return tt
}

func no() bool { return false }

func TestCardShowsWhatItCannotLayOut(t *testing.T) {
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 1, Title: "用 cron", Raw: `{"every":"1h"}`, Verdict: approvals.Pending}, &table{}, false, no, func() {})
	})
	if !tt.HasText(`{"every":"1h"}`) {
		t.Errorf("原文没亮出来：%q", tt.Texts())
	}
}

func TestLapsedRequestCanBeApprovedAgain(t *testing.T) {
	d := &table{}
	tt := show(t, func() {
		approvals.RequestCard(approvals.Request{ID: 7, Title: "运行命令", Verdict: approvals.Lapsed, Again: true}, d, false, no, func() {})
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
		approvals.RequestCard(approvals.Request{ID: 7, Title: "运行命令", Verdict: approvals.Pending}, d, false, no, func() {})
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
		approvals.QuestionCard(approvals.Question{ID: 1, Ask: "用哪个？", Options: []approvals.Option{{Title: "甲"}}, Picked: -1, Lapsed: true}, &table{}, false)
	})
	if tt.HasText("甲") {
		t.Error("作废的问题还能选")
	}
}
