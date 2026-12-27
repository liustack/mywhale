package whale_test

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/liustack/mywhale/whale"
)

// What a goal is and how it counts are kept with it. Agreeing that it is reached
// and the request that asked for it are one: when the other part fails, nothing
// is written.
func TestReachingAndAgreeingAreOne(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	w, err := s.CreateWhale(ctx, whale.NewWhale{Name: "发 1.4", Duty: "把 1.4 发出去"})
	must(t, err)
	if w.DutyKind != "" || w.DoneWhen != "" || w.CountsByUser || w.Reached() {
		t.Errorf("a new one: %+v", w)
	}
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{DutyKind: ptr(whale.DutyEvidence), DoneWhen: ptr("tag 打好，安装包在 Releases 上")}))
	w, err = s.Whale(ctx, w.ID)
	if must(t, err); w.DutyKind != whale.DutyEvidence || w.DoneWhen != "tag 打好，安装包在 Releases 上" || !w.CountsByUser {
		t.Errorf("how it counts: %+v", w)
	}
	if err := s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{DutyKind: ptr(whale.DutyKind("kpi"))}); !errors.Is(err, whale.ErrBadDutyKind) {
		t.Errorf("an unknown kind: %v", err)
	}

	failed := errors.New("the request is gone")
	if _, err := s.Reach(ctx, w.ID, 7, func(*sql.Tx) error { return failed }); !errors.Is(err, failed) {
		t.Fatalf("reached without the request: %v", err)
	}
	if got, _ := s.Whale(ctx, w.ID); got.Reached() {
		t.Error("reached though the request was not agreed to")
	}
	got, err := s.Reach(ctx, w.ID, 7, nothing)
	if must(t, err); !got.Reached() || got.ReachedBy != 7 {
		t.Errorf("reached: %+v", got)
	}
	if stored, _ := s.Whale(ctx, w.ID); !stored.ReachedAt.Equal(got.ReachedAt) || stored.ReachedBy != 7 {
		t.Errorf("stored %v by %d, given %v", stored.ReachedAt, stored.ReachedBy, got.ReachedAt)
	}
	if _, err := s.Reach(ctx, w.ID, 8, nothing); !errors.Is(err, whale.ErrReached) {
		t.Errorf("reached twice: %v", err)
	}
	if _, err := s.Reach(ctx, main.ID, 9, nothing); !errors.Is(err, whale.ErrNoGoal) {
		t.Errorf("the main whale reached with no goal: %v", err)
	}
	must(t, s.UpdateWhale(ctx, main.ID, whale.WhaleUpdate{Duty: ptr("我日常的事")}))
	if _, err := s.Reach(ctx, main.ID, 9, nothing); !errors.Is(err, whale.ErrKept) {
		t.Errorf("the main whale reached: %v", err)
	}
	wantErr(t, s.UpdateWhale(ctx, main.ID, whale.WhaleUpdate{DutyKind: ptr(whale.DutyEvidence)}), whale.ErrPrimaryKept)
	wantErr(t, s.UpdateWhale(ctx, main.ID, whale.WhaleUpdate{DoneWhen: ptr("都好了")}), whale.ErrPrimaryKept)
	keep, err := s.CreateWhale(ctx, whale.NewWhale{Name: "对账", Duty: "每月账对上"})
	must(t, err)
	must(t, s.UpdateWhale(ctx, keep.ID, whale.WhaleUpdate{DutyKind: ptr(whale.DutyKeep)}))
	if _, err := s.Reach(ctx, keep.ID, 10, nothing); !errors.Is(err, whale.ErrKept) {
		t.Errorf("a goal that is kept reached: %v", err)
	}
	// Coming back changes nothing of it.
	must(t, s.WrapUp(ctx, w.ID, false, 0, nothing))
	_, err = s.ComeBack(ctx, w.ID)
	must(t, err)
	if got, _ := s.Whale(ctx, w.ID); !got.Reached() {
		t.Error("coming back took away that it was reached")
	}
}

// A reached goal that becomes another one is not reached: when its words change,
// by anyone, or it becomes one that is kept. Only what the user chose while
// archiving is taken back by Unreach.
func TestChangingAReachedGoalStartsItAgain(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	n := 0
	reached := func(t *testing.T) whale.Whale {
		t.Helper()
		n++
		w, err := s.CreateWhale(ctx, whale.NewWhale{Name: fmt.Sprint("发版 ", n), Duty: "把 1.4 发出去"})
		must(t, err)
		w, err = s.Reach(ctx, w.ID, 3, nothing)
		must(t, err)
		return w
	}
	for name, change := range map[string]func(w whale.Whale) error{
		"the user": func(w whale.Whale) error {
			return s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Duty: ptr("把 1.5 发出去")})
		},
		"the whale, asked": func(w whale.Whale) error {
			_, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Duty: "把 1.5 发出去", Asked: true}, noLine)
			return err
		},
		"kept from now on": func(w whale.Whale) error {
			return s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{DutyKind: ptr(whale.DutyKeep)})
		},
		"taken back": func(w whale.Whale) error {
			line, err := s.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindSystem, Body: "matter"})
			if err != nil {
				return err
			}
			_, err = s.Revert(ctx, w.ID, line.ID, whale.Change{Duty: "把 1.4 发出去", WasDuty: "把 1.3 发出去"}, nil)
			return err
		},
	} {
		w := reached(t)
		must(t, change(w))
		if got, _ := s.Whale(ctx, w.ID); got.Reached() || got.ReachedBy != 0 {
			t.Errorf("%s changed it, and it is %+v", name, got)
		}
	}
	w := reached(t)
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Duty: ptr("把 1.4 发出去"), Name: ptr("发版")}))
	if got, _ := s.Whale(ctx, w.ID); !got.Reached() {
		t.Error("the same words and another name took it away")
	}
	must(t, s.Unreach(ctx, w.ID))
	if got, _ := s.Whale(ctx, w.ID); !got.Reached() {
		t.Error("what the user agreed to on a card was taken back")
	}
	chosen, err := s.CreateWhale(ctx, whale.NewWhale{Name: "y", Duty: "把 1.6 发出去"})
	must(t, err)
	_, err = s.Reach(ctx, chosen.ID, 0, nothing)
	must(t, err)
	must(t, s.Unreach(ctx, chosen.ID))
	if got, _ := s.Whale(ctx, chosen.ID); got.Reached() {
		t.Error("what was chosen while archiving stays after it was undone")
	}
}

// How a goal counts is written with it the first time, or after, as long as it
// is not the user's. The name and the goal stay as they were without the user.
func TestAWhaleWritesHowItsGoalCounts(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	w := begin(t, s, "k", "这周五发 1.4")
	_, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "发 1.4"}, noLine)
	wantErr(t, err, whale.ErrHalf)
	_, now, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "发 1.4", Duty: "把 1.4 发出去", Kind: whale.DutyEvidence}, noLine)
	if must(t, err); now.DutyKind != whale.DutyEvidence || now.DoneWhen != "" || now.CountsByUser {
		t.Errorf("the first time: %+v", now)
	}
	// Later, by itself: how it counts, and the same name and goal again.
	_, now, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: "发 1.4", Duty: "把 1.4 发出去", DoneWhen: "tag 打好，安装包在 Releases 上"}, noLine)
	if must(t, err); now.DutyKind != whale.DutyEvidence || now.DoneWhen != "tag 打好，安装包在 Releases 上" || now.CountsByUser {
		t.Errorf("filled in later: %+v", now)
	}
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Duty: "把 1.5 发出去", Kind: whale.DutyUserSays}, noLine)
	wantErr(t, err, whale.ErrSettled)
	if got, _ := s.Whale(ctx, w.ID); got.Duty != "把 1.4 发出去" || got.DutyKind != whale.DutyEvidence {
		t.Errorf("a goal of its own the second time took: %+v", got)
	}
	// Once the user set how it counts, only they change it.
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{DutyKind: ptr(whale.DutyUserSays)}))
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Kind: whale.DutyEvidence}, noLine)
	wantErr(t, err, whale.ErrCountsByUser)
	_, now, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Kind: whale.DutyEvidence, Asked: true}, noLine)
	if must(t, err); now.DutyKind != whale.DutyEvidence || now.CountsByUser {
		t.Errorf("asked by the user: %+v", now)
	}
	// No goal, no kind of goal.
	_, _, _, err = s.TakeOn(ctx, main.ID, whale.Matter{Kind: whale.DutyKeep, Asked: true}, noLine)
	wantErr(t, err, whale.ErrNoGoal)
	empty := begin(t, s, "e", "随便聊聊")
	must(t, s.UpdateWhale(ctx, empty.ID, whale.WhaleUpdate{Duty: ptr("x")}))
	must(t, s.UpdateWhale(ctx, empty.ID, whale.WhaleUpdate{Duty: ptr("")}))
	_, _, _, err = s.TakeOn(ctx, empty.ID, whale.Matter{Kind: whale.DutyUserSays}, noLine)
	wantErr(t, err, whale.ErrNoGoal)
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Kind: "kpi", Asked: true}, noLine)
	wantErr(t, err, whale.ErrBadDutyKind)
}

// How it counts goes back as one, and is the user's then.
func TestHowItCountsIsTakenBack(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	w := begin(t, s, "k", "这周五发 1.4")
	_, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "发 1.4", Duty: "把 1.4 发出去", Kind: whale.DutyUserSays}, noLine)
	must(t, err)
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Kind: whale.DutyEvidence, DoneWhen: "tag 打好"}, noLine)
	must(t, err)
	line, err := s.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindSystem, Body: "matter"})
	must(t, err)
	c := whale.Change{Duty: "把 1.4 发出去", WasDuty: "把 1.4 发出去", Kind: whale.DutyEvidence, WasKind: whale.DutyUserSays, DoneWhen: "tag 打好"}
	now, err := s.Revert(ctx, w.ID, line.ID, c, nil)
	if must(t, err); now.DutyKind != whale.DutyUserSays || now.DoneWhen != "" || !now.CountsByUser || now.DutyByUser {
		t.Errorf("taken back to %+v", now)
	}
	_, err = s.Revert(ctx, w.ID, line.ID, c, nil)
	wantErr(t, err, whale.ErrMovedOn)
}

// The main whale starts with a goal in the words of the application. Once the
// user wrote another one or emptied it, that stays.
func TestTheMainWhaleStartsWithAGoal(t *testing.T) {
	s, _ := openStore(t)
	main, other := newWhale(t, s, "小鲸"), newWhale(t, s, "别的")
	goal := func() whale.Whale {
		t.Helper()
		must(t, s.StartPrimaryGoal(ctx, "我日常的事"))
		w, err := s.Whale(ctx, main.ID)
		must(t, err)
		return w
	}
	if w := goal(); w.Duty != "我日常的事" || w.DutyByUser || !w.HasGoal() || !w.Kept() {
		t.Errorf("at the start %+v", w)
	}
	if w, _ := s.Whale(ctx, other.ID); w.Duty != "" {
		t.Errorf("another one has it too: %+v", w)
	}
	for _, mine := range []string{"管家里的事", ""} {
		must(t, s.UpdateWhale(ctx, main.ID, whale.WhaleUpdate{Duty: &mine}))
		if w := goal(); w.Duty != mine || !w.DutyByUser {
			t.Errorf("the user made it %q, and it is %+v", mine, w)
		}
	}
}

// A goal that was done has no end any more once its whale is the main one.
func TestTheGoalOfANewMainWhaleIsKept(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	w, err := s.CreateWhale(ctx, whale.NewWhale{Name: "东京之行", Duty: "三月底去东京五天"})
	must(t, err)
	_, err = s.Reach(ctx, w.ID, 7, nothing)
	must(t, err)
	must(t, s.SetPrimary(ctx, w.ID))
	if w, err = s.Whale(ctx, w.ID); err != nil || w.Reached() || w.ReachedBy != 0 || !w.Kept() {
		t.Errorf("got %+v, %v", w, err)
	}
}
