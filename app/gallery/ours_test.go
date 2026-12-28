package gallery

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Each file goes to the kind that shows it best.
func TestTheKindOfAFile(t *testing.T) {
	for name, want := range map[string]string{
		"a.png": "picture", "a.HEIC": "picture", "a.pdf": "pdf", "a.md": "markdown", "a.csv": "table", "a.tsv": "table",
		"a.zip": "archive", "a.go": "text", "a.txt": "text", "a.json": "text", "Makefile": "text", "a.mov": "film", "a.mp4": "film",
		"a.mp3": "sound", "a.m4a": "sound", "a.docx": "document", "a.numbers": "document", "a.xyz": "unknown", "a": "unknown", "a.html": "text",
	} {
		if got := System(name).Name; got != want {
			t.Errorf("%s is shown as a %s, want a %s", name, got, want)
		}
	}
}

func file(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// What reads a file of ours reads its start, says when there is more, and
// says when it is not what it says it is.
func TestReadingFilesOfOurs(t *testing.T) {
	long := strings.Repeat("一行字。\n", theme.MarkdownMost/10)
	page, err := readMarkdown(file(t, "长.md", long))
	if err != nil {
		t.Fatal(err)
	}
	if m := page.(*markdownPage); !m.cut || len(m.text) > theme.MarkdownMost || !strings.HasSuffix(m.text, "") {
		t.Errorf("a Markdown file past the most read %d bytes, cut %v", len(m.text), m.cut)
	}
	if _, err := ReadText(file(t, "二进制.txt", "a\x00b")); err != errNotText {
		t.Errorf("a file with a NUL in it read as text: %v", err)
	}
	if got := reading("这是一段中文，很长很长。"); got != theme.ReadCJK {
		t.Errorf("Chinese reads %v wide", got)
	}
	if got := reading("This is English, all of it."); got != theme.ReadLatin {
		t.Errorf("English reads %v wide", got)
	}
	csv := file(t, "表.csv", "名字,数量,备注\n苹果,3,\"甜, 脆\"\n梨,12,\n桃,\"1,200\",软\n半行")
	if _, err := readTable(csv); err != errWriting {
		t.Errorf("a table that just changed, its last row short, read as whole: %v", err)
	}
	if err := os.Chtimes(csv, time.Now().Add(-time.Hour), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	tp, err := readTable(csv) // as it was left
	if err != nil {
		t.Fatal(err)
	}
	tb := tp.(*tablePage)
	if strings.Join(tb.head, "|") != "名字|数量|备注" || len(tb.rows) != 4 || tb.rows[0][2] != "甜, 脆" {
		t.Errorf("the table read %q and %q", tb.head, tb.rows)
	}
	if !numeric(tb.rows, 1) || numeric(tb.rows, 0) {
		t.Error("the column of counts is not told numbers, or the names are")
	}
	tsv, err := readTable(file(t, "表.tsv", "a\tb\n1\t2\n"))
	if err != nil || len(tsv.(*tablePage).head) != 2 {
		t.Errorf("a TSV read %v, %v", tsv, err)
	}

	zp := filepath.Join(t.TempDir(), "包.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, name := range []string{"文档/报告.md", "文档/图/一.png", "说明.txt"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte("hello"))
	}
	z.Close()
	f.Close()
	ap, err := readArchive(zp)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ap.(*archivePage).rows {
		got = append(got, e.path)
	}
	if want := "文档|文档/图|文档/图/一.png|文档/报告.md|说明.txt"; strings.Join(got, "|") != want {
		t.Errorf("the archive lists %q, want %q: the folders a file is in, too", got, want)
	}
	if _, err := readArchive(file(t, "坏.zip", "not a zip")); err == nil {
		t.Error("a broken archive read")
	}
	up, err := readUnknown(file(t, "什么.xyz", "?"))
	if err != nil {
		t.Fatal(err)
	}
	if u := up.(*unknownPage); u.symbol != kit.SymFile || u.size != 1 {
		t.Errorf("a file of no kind read %+v", u)
	}
}

// The files of ours show on their sheets: Markdown formatted and, with
// Command-/, its source; a table's rows, which Command-F filters; text with
// its lines wrapped or not; a card of a file of no kind.
func TestFilesOfOursShow(t *testing.T) {
	r := enter(t, Trial{})
	md := file(t, "说明.md", "# 标题一\n\n一段**粗**字。\n")
	csv := file(t, "表.csv", "名字,数量\n苹果,3\n梨,12\n")
	txt := file(t, "笔记.txt", "第一行\n第二行\n")
	odd := file(t, "什么.xyz", "?")
	r.show([]string{md, csv, txt, odd}, 0, nil)
	if !r.HasText("标题一") || r.HasText("# 标题一") {
		t.Error("the Markdown does not show formatted")
	}
	if !ui.Untrack(r.v.CanSource) || ui.Untrack(r.v.Source) {
		t.Fatal("Markdown has no source to show, or shows it at first")
	}
	r.Key(ui.Cmd, ui.KeySlash)
	r.Advance(time.Second)
	if !ui.Untrack(r.v.Source) {
		t.Error("Command-/ did not show the source")
	}
	r.Key(ui.Cmd, ui.KeySlash)
	r.Advance(time.Second)
	if ui.Untrack(r.v.Source) || !r.HasText("标题一") {
		t.Error("Command-/ again did not show it formatted")
	}

	r.Key(0, ui.KeyRight)
	r.settle()
	if !r.HasText("苹果") || !r.HasText("梨") {
		t.Fatal("the table's rows do not show")
	}
	if ui.Untrack(r.v.CanSource) {
		t.Error("a table has a source to show")
	}
	r.Key(ui.Cmd, ui.KeyF)
	r.Advance(time.Second)
	sit := r.v.now.Peek()
	tb := sit.pages[1].drawn.Peek().(*tablePage)
	if !tb.find.Peek() {
		t.Fatal("Command-F did not open the filter")
	}
	r.post(func() { tb.query.Set("梨") })
	r.Advance(time.Second)
	if r.HasText("苹果") || !r.HasText("梨") {
		t.Error("filtered by 梨, the rows are not just its")
	}

	for _, k := range []ui.Key{ui.KeySpace, ui.KeyRight, ui.KeyZ} { // typed, and no keys of the gallery
		r.Key(0, k)
		r.settle()
	}
	if !r.v.Showing() || r.at() != 1 {
		t.Fatalf("keys typed in the filter: gallery open %v, at %d", r.v.Showing(), r.at())
	}
	r.Key(0, ui.KeyEscape) // the field's: it clears and goes, and the gallery stays
	r.Advance(time.Second)
	if !r.v.Showing() || tb.find.Peek() {
		t.Errorf("Escape in the filter: gallery open %v, filter open %v", r.v.Showing(), tb.find.Peek())
	}
	r.Key(0, ui.KeyRight)
	r.settle()
	if r.at() != 2 {
		t.Fatalf("after the filter closed, the right arrow went to %d", r.at())
	}
	if !ui.Untrack(r.v.CanWrap) || !ui.Untrack(r.v.Wraps) {
		t.Fatal("text does not wrap its lines at first")
	}
	r.do(r.v.ToggleWrap)
	if ui.Untrack(r.v.Wraps) {
		t.Error("the lines still wrap")
	}
	r.Key(0, ui.KeyRight)
	r.settle()
	if !r.HasText("什么.xyz") || !r.HasText("用默认应用打开") {
		t.Error("a file of no kind shows no card with the way out")
	}
	r.Click("用默认应用打开")
	if len(r.opened) != 1 || r.opened[0] != odd {
		t.Errorf("the card's button opened %q", r.opened)
	}
}

// A video does not play as it comes: Option-Space plays it and pauses it,
// and it stops as it turns away.
func TestAVideoPlaysWhenAsked(t *testing.T) {
	r := enter(t, Trial{})
	r.show(written(t, "片.mov", "图.png"), 0, nil)
	if len(r.tapes) == 0 {
		t.Fatal("the video has no view")
	}
	tp := r.tapes[0]
	if tp.on {
		t.Error("the video played as it came")
	}
	r.Key(ui.Alt, ui.KeySpace)
	if !tp.on {
		t.Error("Option-Space did not play it")
	}
	r.Key(ui.Alt, ui.KeySpace)
	if tp.on {
		t.Error("Option-Space again did not pause it")
	}
	r.Key(ui.Alt, ui.KeySpace)
	r.Key(0, ui.KeyRight)
	r.Advance(time.Second)
	if tp.on {
		t.Error("turned away, the video plays on")
	}
	sit := r.v.now.Peek()
	l := sit.pages[0]
	if b := ui.Untrack(func() ui.Rect { return sit.box(l) }); b.W/b.H < 1.7 || b.W/b.H > 1.8 {
		t.Errorf("the video's box is %+v, not of its shape", b)
	}
}

// A video's box is its own shape only once it is measured: the stage waits
// for that, as for a picture, or its bar would jump up the frame.
func TestTheStageWaitsForTheVideo(t *testing.T) {
	r := enter(t, Trial{})
	r.wait = make(chan struct{})
	r.post(func() { r.v.Show(written(t, "片.mov"), 0, nil) })
	r.Advance(theme.OpenWait / 2)
	sit := r.v.now.Peek()
	if got := sit.light.Target(); got != 0 {
		t.Errorf("before the video's still, the stage heads for %v", got)
	}
	close(r.wait)
	r.settle()
	if got := sit.light.Target(); got != 1 {
		t.Errorf("with the still there, the stage heads for %v", got)
	}
}

// A video waits, paused, with the bar it plays on in sight: the controls do
// not go while it is paused, and go once it plays. A click on its picture
// plays it, and another pauses it, as in a player.
func TestAPausedVideoKeepsItsBar(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "片.mov", "图.png"), 0, nil)
	tp := r.tapes[0]
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if got := sit.shown.Target(); got != 1 {
		t.Errorf("paused, the video's bar heads for %v, want to stay", got)
	}
	l := sit.pages[0]
	b := ui.Untrack(func() ui.Rect { return sit.box(l) })
	middle := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	r.ClickAt(middle)
	r.Advance(time.Second)
	if !tp.on {
		t.Fatal("a click on the video did not play it")
	}
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if got := sit.shown.Target(); got != 0 {
		t.Errorf("playing, the controls head for %v, want to go", got)
	}
	r.ClickAt(middle)
	r.Advance(time.Second)
	if tp.on {
		t.Error("a click on the playing video did not pause it")
	}
	if r.at() != 0 {
		t.Errorf("the clicks went to file %d", r.at())
	}
}

// The bar of a video comes back once the video waits: as one turns to it,
// the pointer at rest since before, and as it stops at its end by itself.
func TestTheBarComesWithAVideoThatWaits(t *testing.T) {
	r := enter(t, Trial{})
	sit := r.show(written(t, "图.png", "片.mov"), 0, nil)
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if got := sit.shown.Target(); got != 0 {
		t.Fatalf("on a picture, the pointer at rest, the controls head for %v", got)
	}
	r.Key(0, ui.KeyRight)
	r.settle()
	if got := sit.shown.Target(); got != 1 {
		t.Errorf("turned to with the keyboard, the video's bar heads for %v, want to show", got)
	}
	tp := r.tapes[0]
	r.Key(ui.Alt, ui.KeySpace)
	r.Advance(theme.ControlsRest + theme.ControlsOut + time.Second)
	if got := sit.shown.Target(); !tp.on || got != 0 {
		t.Fatalf("playing %v, the bar heads for %v, want to go", tp.on, got)
	}
	tp.on = false // it played to its end
	r.settle()
	if got := sit.shown.Target(); got != 1 {
		t.Errorf("played to its end, the video's bar heads for %v, want to show", got)
	}
}

// Text and code find as a PDF does: the same bar, Return to the next, Shift
// Return to the one before, Escape puts it away.
func TestTextFindsWithTheSameBar(t *testing.T) {
	d := lay(t, "话.txt", story, ReadText)
	text := d.page.(*textPage)
	d.act(text.Search)
	d.rest()
	in := func(want string) {
		t.Helper()
		if d.rest(); !d.HasText(want) {
			t.Errorf("the bar does not say %q: %q", want, d.Texts())
		}
	}
	if _, ok := d.AccessNamed("完成"); !ok {
		t.Fatalf("no bar of ours: %q", d.Texts())
	}
	d.Type("归还")
	in("第 1 处，共 2 处")
	d.Key(0, ui.KeyEnter)
	in("第 2 处，共 2 处")
	d.Key(ui.Shift, ui.KeyEnter)
	in("第 1 处，共 2 处")
	if err := d.Click("下一处"); err != nil {
		t.Fatal(err)
	}
	in("第 2 处，共 2 处")
	d.act(text.Search) // again: the field has the keyboard back, what it holds chosen
	d.rest()
	d.Type("没有这句")
	in("没找到")
	d.Key(0, ui.KeyEscape)
	d.rest()
	if _, ok := d.AccessNamed("完成"); ok {
		t.Error("Escape left the bar out")
	}
}
