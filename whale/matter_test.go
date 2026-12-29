package whale_test

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/width"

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
	w := begin(t, s, "k", "排一下行程")
	line := func(was, now whale.Whale) (whale.NewMessage, bool) {
		return whale.NewMessage{Kind: whale.KindSystem, Body: "matter", Data: []byte(`{"was":"` + was.Duty + `","now":"` + now.Duty + `"}`)}, true
	}
	_, now, m, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "东京之行", Duty: "三月底去东京五天"}, line)
	must(t, err)
	if m.ID == 0 || m.WhaleID != w.ID || m.Kind != whale.KindSystem || string(m.Data) != `{"was":"","now":"三月底去东京五天"}` || now.Duty != "三月底去东京五天" {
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

func begin(t *testing.T, s *whale.Store, key, text string, files ...string) whale.Whale {
	t.Helper()
	id, err := s.ReserveID(ctx)
	must(t, err)
	b := whale.Beginning{ID: id, Key: key, Text: text, Seed: "seed-" + key}
	for _, f := range files {
		b.Attachments = append(b.Attachments, whale.Attachment{Name: f, Path: "/in/" + f})
	}
	w, m, err := s.Begin(ctx, b, nothing)
	must(t, err)
	if m.WhaleID != w.ID || m.Body != text || m.State != whale.StateSending || len(m.Attachments) != len(files) {
		t.Errorf("the first message: %+v", m)
	}
	return w
}

func columns(s string) int {
	n := 0
	for _, r := range s {
		if k := width.LookupRune(r).Kind(); k == width.EastAsianWide || k == width.EastAsianFullwidth {
			n++
		}
		n++
	}
	return n
}

func TestAWhaleBeginsWithAMessage(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	w := begin(t, s, "k", "排一下行程")
	if w.ID != main.ID+1 || w.Primary || w.Name != "排一下行程" || w.Duty != "" || w.NameByUser || w.DutyByUser || !w.Unsettled() || w.Look.Seed != "seed-k" {
		t.Errorf("got %+v", w)
	}
	got, m, err := s.Begun(ctx, "k")
	if must(t, err); got.ID != w.ID || m.Body != "排一下行程" {
		t.Errorf("begun with the key: %+v, %+v", got, m)
	}
	_, _, err = s.Begun(ctx, "another")
	wantErr(t, err, whale.ErrWhaleNotFound)
	_, _, err = s.Begin(ctx, whale.Beginning{ID: 9, Key: "k", Text: "x", Seed: "x"}, nothing)
	wantErr(t, err, whale.ErrBegun)
}

func TestAWhaleBeginsAsAWholeOrNotAtAll(t *testing.T) {
	s, d := openStore(t)
	broken := errors.New("broken")
	id, err := s.ReserveID(ctx)
	must(t, err)
	_, _, err = s.Begin(ctx, whale.Beginning{ID: id, Key: "k", Text: "你好", Seed: "x"}, func(*sql.Tx) error { return broken })
	wantErr(t, err, broken)
	var n int
	must(t, d.QueryRow(`SELECT (SELECT count(*) FROM whales) + (SELECT count(*) FROM messages)`).Scan(&n))
	if n != 0 {
		t.Errorf("%d rows are left of it", n)
	}
	if again, err := s.ReserveID(ctx); err != nil || again == id {
		t.Errorf("the next number is %d again, %v", again, err)
	}
}

func TestTheNameAWhaleBeginsWith(t *testing.T) {
	long := strings.Repeat("很长的一段话没有换行", 50_000)
	for _, c := range []struct {
		what, text string
		files      []string
		want       string
	}{
		{"fits", "你好！", nil, "你好"},
		{"chinese", "排一下三月底去东京的五天行程", nil, "排一下三月底…"},
		{"latin, between words", "Plan five days in Tokyo at the end of March", nil, "Plan five…"},
		{"one long word", "Donaudampfschifffahrt", nil, "Donaudampfsch…"},
		{"mixed", "把 README 翻成英文，再校对一遍", nil, "把 README 翻…"},
		{"the first line that says something", "\n  \n---\n## 周报 \n别的", nil, "周报"},
		{"a paste of one line", long, nil, "很长的一段话…"},
		{"a paste of many lines", "看看这个\n" + strings.Repeat("log line\n", 100_000), nil, "看看这个"},
		{"only blank lines and files", " \n", []string{"预算 2026.xlsx", "b.pdf"}, "预算 2026"},
		{"only a file", "", []string{"quarterly-report-final-v2.pdf"}, "quarterly-rep…"},
		{"a file without a name", "", []string{".env"}, ".env"},
		{"text counts more than files", "对一下账", []string{"a.pdf"}, "对一下账"},
		{"only a mark", "？", nil, "？"},
		{"nothing to see", "\u200b", nil, "…"},
		{"a family is one character", "👩‍👩‍👧‍👦👩‍👩‍👧‍👦", nil, ""},
	} {
		s, _ := openStore(t)
		w := begin(t, s, "k", c.text, c.files...)
		if c.want != "" && w.Name != c.want {
			t.Errorf("%s: %q, want %q", c.what, w.Name, c.want)
		}
		if columns(w.Name) > 14 || !utf8.ValidString(w.Name) || strings.Contains(w.Name, "\u200d…") {
			t.Errorf("%s: %q takes %d columns", c.what, w.Name, columns(w.Name))
		}
	}
}

func TestTheNameAWhaleBeginsWithIsItsOwn(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	var got []string
	for i := range 11 {
		w := begin(t, s, string(rune('a'+i)), "排一下三月底去东京的五天行程")
		got = append(got, w.Name)
		if columns(w.Name) > 14 {
			t.Errorf("%q takes %d columns", w.Name, columns(w.Name))
		}
	}
	if want := []string{"排一下三月底…", "排一下三月… 2", "排一下三月… 10", "排一下三月… 11"}; !slices.Equal([]string{got[0], got[1], got[9], got[10]}, want) {
		t.Errorf("names %q", got)
	}
}

func TestAWhaleTakesSomethingOnOnce(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	_, _, _, err := s.TakeOn(ctx, main.ID, whale.Matter{Name: "x", Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrSettled)
	w := begin(t, s, "k", "排一下行程")
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: "小鲸", Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrNameTaken)
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: strings.Repeat("长", whale.MaxNameWidth/2+1), Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrNameTooLong)
	was, now, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "东京之行", Duty: "三月底去东京五天"}, noLine)
	must(t, err)
	if was.Name != "排一下行程" || now.Name != "东京之行" || now.Duty != "三月底去东京五天" || now.NameByUser || now.DutyByUser || now.Unsettled() || now.Look != w.Look {
		t.Errorf("from %+v to %+v", was, now)
	}
	if got, err := s.Whale(ctx, w.ID); err != nil || got.Name != now.Name || got.Duty != now.Duty {
		t.Errorf("stored %+v, %v", got, err)
	}
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Name: "大阪之行", Duty: "x"}, noLine)
	wantErr(t, err, whale.ErrSettled)
	if errors.Is(err, whale.ErrByUser) {
		t.Error("the user is said to have settled it")
	}
	// The user can ask for it at any time.
	_, now, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Duty: "改去大阪", Asked: true}, noLine)
	if must(t, err); now.Name != "东京之行" || now.Duty != "改去大阪" || now.NameByUser || now.DutyByUser {
		t.Errorf("asked for another duty: %+v", now)
	}
	_, now, _, err = s.TakeOn(ctx, main.ID, whale.Matter{Name: "阿蓝", Asked: true}, noLine)
	if must(t, err); now.Name != "阿蓝" || !now.NameByUser {
		t.Errorf("asked for another name: %+v", now)
	}
}

func TestWhatTheUserChangedIsTheirs(t *testing.T) {
	s, _ := openStore(t)
	newWhale(t, s, "小鲸")
	a, b := begin(t, s, "a", "行程"), begin(t, s, "b", "对账")
	must(t, s.UpdateWhale(ctx, a.ID, whale.WhaleUpdate{Name: ptr("行程"), Pinned: ptr(true)}))
	if got, _ := s.Whale(ctx, a.ID); got.NameByUser || got.DutyByUser {
		t.Errorf("the same name counts as a change: %+v", got)
	}
	must(t, s.UpdateWhale(ctx, a.ID, whale.WhaleUpdate{Name: ptr("去玩")}))
	_, now, _, err := s.TakeOn(ctx, a.ID, whale.Matter{Name: "东京之行", Duty: "排行程"}, noLine)
	if must(t, err); now.Name != "去玩" || !now.NameByUser || now.Duty != "排行程" || now.DutyByUser {
		t.Errorf("with a name of the user: %+v", now)
	}
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Duty: ptr("每月对账")}))
	_, _, _, err = s.TakeOn(ctx, b.ID, whale.Matter{Name: "x", Duty: "y"}, noLine)
	wantErr(t, err, whale.ErrByUser)
	must(t, s.UpdateWhale(ctx, b.ID, whale.WhaleUpdate{Duty: ptr("")}))
	if got, _ := s.Whale(ctx, b.ID); got.Unsettled() {
		t.Error("the user emptied it, and it looks for something of its own again")
	}
}

func TestWhoGaveNameAndDuty(t *testing.T) {
	s, _ := openStore(t)
	main := newWhale(t, s, "小鲸")
	mine, err := s.CreateWhale(ctx, whale.NewWhale{Name: "a", Duty: "d"})
	must(t, err)
	theirs, err := s.CreateWhale(ctx, whale.NewWhale{Name: "b", Duty: "d", ByWhale: true, Seed: "s"})
	must(t, err)
	if !main.NameByUser || main.DutyByUser || !mine.NameByUser || !mine.DutyByUser || theirs.NameByUser || theirs.DutyByUser || theirs.Unsettled() || theirs.Look.Seed != "s" {
		t.Errorf("got %+v, %+v and %+v", main, mine, theirs)
	}
	must(t, s.SetPrimary(ctx, mine.ID))
	if main, err = s.Whale(ctx, main.ID); err != nil || main.Unsettled() {
		t.Errorf("the one that was the main whale looks for something of its own: %+v", main)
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
	w := begin(t, s, "k", "排一下行程")
	_, _, _, err := s.TakeOn(ctx, w.ID, whale.Matter{Name: "东京之行", Duty: "三月底去东京五天"}, noLine)
	must(t, err)
	_, _, _, err = s.TakeOn(ctx, w.ID, whale.Matter{Duty: "改去大阪", Asked: true}, noLine)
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
	b := begin(t, s, "b", "对账")
	_, _, _, err = s.TakeOn(ctx, b.ID, whale.Matter{Name: "每月对账", Duty: "账对上"}, noLine)
	must(t, err)
	_, _, _, err = s.TakeOn(ctx, b.ID, whale.Matter{Name: "对账", Asked: true}, noLine)
	must(t, err)
	must(t, s.UpdateWhale(ctx, w.ID, whale.WhaleUpdate{Name: ptr("每月对账")}))
	_, err = s.Revert(ctx, b.ID, line.ID, whale.Change{Name: "对账", WasName: "每月对账"}, undone)
	wantErr(t, err, whale.ErrNameTaken)

	// A line of another whale is not this one's to take back.
	_, err = s.Revert(ctx, b.ID, line.ID, whale.Change{Duty: "账对上", WasDuty: "x"}, undone)
	wantErr(t, err, whale.ErrMessageNotFound)
}
