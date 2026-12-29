package whale_test

import (
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/liustack/mywhale/whale"
)

func nothing(*sql.Tx) error { return nil }

func noLine(was, now whale.Whale) (whale.NewMessage, bool) { return whale.NewMessage{}, false }

// TestAChangeAndItsLineAreOne: what a whale writes about itself and the line in
// the chat that says so are kept together or not at all. Before, a change could
// stay while its line was lost, and the user never saw it.
func TestAChangeAndItsLineAreOne(t *testing.T) {
	s, d := openStore(t)
	newWhale(t, s, "小鲸")
	w := made(t, s, "东京之行", "三月底去东京")
	line := func(was, now whale.Whale) (whale.NewMessage, bool) {
		return whale.NewMessage{Kind: whale.KindSystem, Body: "matter", Data: []byte(`{"was":"` + was.Duty + `","now":"` + now.Duty + `"}`)}, true
	}
	_, now, m, err := s.TakeOn(ctx, w.ID, whale.Matter{Duty: "三月底去东京五天", Asked: true}, line)
	must(t, err)
	if m.ID == 0 || m.WhaleID != w.ID || m.Kind != whale.KindSystem || string(m.Data) != `{"was":"三月底去东京","now":"三月底去东京五天"}` || now.Duty != "三月底去东京五天" {
		t.Errorf("the line %+v of %+v", m, now)
	}
	if _, err := d.ExecContext(ctx, `CREATE TRIGGER lost BEFORE INSERT ON messages BEGIN SELECT RAISE(ABORT, 'the disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Duty: "改去大阪", Asked: true}, line); err == nil {
		t.Fatal("the line was lost and the change was taken")
	}
	if got, err := s.Whale(ctx, w.ID); err != nil || got.Duty != "三月底去东京五天" {
		t.Errorf("without its line the goal is %q, %v", got.Duty, err)
	}
	// Nothing to say, nothing written.
	_, _, m, err = s.TakeOn(ctx, w.ID, whale.Matter{Duty: "改去大阪", Asked: true}, noLine)
	if must(t, err); m.ID != 0 {
		t.Errorf("a line nobody asked for: %+v", m)
	}
}

// made is a goal whale as Little Whale proposes it: its codename and its goal
// are a whale's words.
func made(t *testing.T, s *whale.Store, name, duty string) whale.Whale {
	t.Helper()
	w, err := s.CreateWhale(ctx, whale.NewWhale{Name: name, Duty: duty, ByWhale: true, Seed: "seed-" + name})
	must(t, err)
	return w
}

// TestAWhaleWritesItsGoalOnlyWhenAsked: a whale comes with its codename and its
// goal, and changes them only when the user asks.
func TestAWhaleWritesItsGoalOnlyWhenAsked(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	_, _, _, err := s.TakeOn(ctx, main.ID, whale.Matter{Name: "x", Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrSettled)
	w := made(t, s, "东京之行", "三月底去东京五天")
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: "大阪之行", Duty: "x"}, noLine)
	wantErr(t, err, whale.ErrSettled)
	if errors.Is(err, whale.ErrByUser) {
		t.Error("the user is said to have settled it")
	}
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: "小鲸", Asked: true}, noLine)
	wantErr(t, err, whale.ErrNameTaken)
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: strings.Repeat("长", whale.MaxNameWidth/2+1), Asked: true}, noLine)
	wantErr(t, err, whale.ErrNameTooLong)
	// The same again is no change, and so it is not refused.
	if _, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "东京之行", Duty: "三月底去东京五天"}, noLine); err != nil {
		t.Errorf("the same goal again: %v", err)
	}
	// The user can ask for it at any time.
	_, now, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Duty: "改去大阪", Asked: true}, noLine)
	if must(t, err); now.Name != "东京之行" || now.Duty != "改去大阪" || now.NameByUser || now.DutyByUser || now.Look != w.Look {
		t.Errorf("asked for another duty: %+v", now)
	}
	if got, err := s.Whale(ctx, w.ID); err != nil || got.Name != now.Name || got.Duty != now.Duty {
		t.Errorf("stored %+v, %v", got, err)
	}
	_, now, _, err = s.TakeOn(ctx, main.ID, whale.Matter{Name: "阿蓝", Asked: true}, noLine)
	if must(t, err); now.Name != "阿蓝" || !now.NameByUser {
		t.Errorf("asked for another name: %+v", now)
	}
}

func TestWhatTheUserChangedIsTheirs(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	a, b := made(t, s, "行程", "三月底去东京"), made(t, s, "对账", "账对上")
	must(t, s.UpdateWhale(ctx, a.ID, whale.WhaleUpdate{Name: ptr("行程"), Pinned: ptr(true)}))
	if got, _ := s.Whale(ctx, a.ID); got.NameByUser || got.DutyByUser {
		t.Errorf("the same name counts as a change: %+v", got)
	}
	must(t, s.UpdateWhale(ctx, a.ID, whale.WhaleUpdate{Name: ptr("去玩")}))
	if got, _ := s.Whale(ctx, a.ID); !got.NameByUser || got.DutyByUser {
		t.Errorf("a name of the user: %+v", got)
	}
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Duty: ptr("每月对账")}))
	_, _, _, err := s.TakeOn(ctx, b.ID, whale.Matter{Name: "x", Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrByUser)
	// Emptied by the user, it is theirs too: the whale writes no goal of its own.
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Duty: ptr("")}))
	_, _, _, err = s.TakeOn(ctx, b.ID, whale.Matter{Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrByUser)
}

func TestWhoGaveNameAndDuty(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	mine, err := s.CreateWhale(ctx, whale.NewWhale{Name: "a", Duty: "d"})
	must(t, err)
	theirs, err := s.CreateWhale(ctx, whale.NewWhale{Name: "b", Duty: "d", ByWhale: true, Seed: "s"})
	must(t, err)
	if !main.NameByUser || main.DutyByUser || !mine.NameByUser || !mine.DutyByUser || theirs.NameByUser || theirs.DutyByUser || theirs.Look.Seed != "s" {
		t.Errorf("got %+v, %+v and %+v", main, mine, theirs)
	}
	_, err = s.CreateWhale(ctx, whale.NewWhale{Name: strings.Repeat("a", whale.MaxNameWidth+1)})
	wantErr(t, err, whale.ErrNameTooLong)
	wantErr(t, s.UpdateWhale(ctx, mine.ID, whale.WhaleUpdate{Name: ptr(strings.Repeat("a", whale.MaxNameWidth+1))}), whale.ErrNameTooLong)
}

// TestACodenameFillsOneLine: a codename is as wide as one line of the sidebar
// holds, a Chinese character taking two columns and a Latin letter one.
func TestACodenameFillsOneLine(t *testing.T) {
	for name, fits := range map[string]bool{
		strings.Repeat("a", 20):       true,
		strings.Repeat("a", 21):       false,
		strings.Repeat("东", 10):       true,
		strings.Repeat("东", 11):       false,
		"东京之行 Tokyo 2027":             true,
		"东京之行 Tokyo 2027年":            false,
		strings.Repeat("🐋", 10):       true,
		strings.Repeat("e\u0301", 20): true, // an accent goes with its letter
	} {
		if got := whale.NameWidth(name) <= whale.MaxNameWidth; got != fits {
			t.Errorf("%q is %d wide, fits %v", name, whale.NameWidth(name), got)
		}
	}
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	if _, err := s.CreateWhale(ctx, whale.NewWhale{Name: strings.Repeat("东", 10)}); err != nil {
		t.Errorf("ten Chinese characters: %v", err)
	}
	_, err := s.CreateWhale(ctx, whale.NewWhale{Name: strings.Repeat("西", 11)})
	wantErr(t, err, whale.ErrNameTooLong)
}

// TestAChangeIsTakenBack: what a whale changed about itself goes back to what it
// was, as long as nobody has changed that since. What is put back is the user's.
func TestAChangeIsTakenBack(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	w := made(t, s, "东京之行", "三月底去东京五天")
	_, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Duty: "改去大阪", Asked: true}, noLine)
	must(t, err)
	undone := []byte(`{"undone":true}`)
	line, err := s.Append(ctx, whale.NewMessage{WhaleID: w.ID, Kind: whale.KindSystem, Body: "matter", Data: []byte(`{}`)})
	must(t, err)

	// The name it did not change is not looked at: the user renamed it since.
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Name: ptr("去玩")}))
	now, err := s.Revert(ctx, w.ID, line.ID, whale.Change{Name: "东京之行", WasName: "东京之行", Duty: "改去大阪", WasDuty: "三月底去东京五天"}, undone)
	if must(t, err); now.Name != "去玩" || now.Duty != "三月底去东京五天" || !now.DutyByUser {
		t.Errorf("taken back to %+v", now)
	}
	if m, err := s.Message(ctx, line.ID); err != nil || string(m.Data) != string(undone) {
		t.Errorf("the line says %s, %v", m.Data, err)
	}

	// The goal was changed again since: it cannot go back, and nothing changes.
	_, err = s.Revert(ctx, w.ID, line.ID, whale.Change{Duty: "改去大阪", WasDuty: "东京"}, []byte(`{"again":true}`))
	wantErr(t, err, whale.ErrMovedOn)
	if m, _ := s.Message(ctx, line.ID); string(m.Data) != string(undone) {
		t.Errorf("a change that was not made wrote %s", m.Data)
	}

	// The name it had went to another whale.
	b := made(t, s, "每月对账", "账对上")
	_, _, _, err = s.TakeOn(ctx, b.ID, whale.Matter{Name: "对账", Asked: true}, noLine)
	must(t, err)
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Name: ptr("每月对账")}))
	_, err = s.Revert(ctx, b.ID, line.ID, whale.Change{Name: "对账", WasName: "每月对账"}, undone)
	wantErr(t, err, whale.ErrNameTaken)

	// A line of another whale is not this one's to take back.
	_, err = s.Revert(ctx, b.ID, line.ID, whale.Change{Duty: "账对上", WasDuty: "x"}, undone)
	wantErr(t, err, whale.ErrMessageNotFound)
}
