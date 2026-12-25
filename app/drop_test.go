package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 开着一串时，文件拖到哪边就进哪边，只有那一边说会怎样。
func TestDroppedFilesGoWhereYouLetGo(t *testing.T) {
	d := open(t, setup{})
	d.tap(t, aThread)
	path := filepath.Join(t.TempDir(), "报价.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)
	const toThread, toWhale = "放开就放进这一串", "放开就给小鲸"
	talk, side := ui.Point{X: 500, Y: 400}, ui.Point{X: theme.WindowWidth - 150, Y: 400}
	for _, at := range []struct {
		p        ui.Point
		say, not string
	}{{side, toThread, toWhale}, {talk, toWhale, toThread}, {side, toThread, toWhale}} {
		if !d.DragFiles(at.p) {
			t.Fatalf("拖到 %v 不接", at.p)
		}
		d.Advance(300 * time.Millisecond)
		if !d.HasText(at.say) || d.HasText(at.not) {
			t.Errorf("拖到 %v 应当只说「%s」：%q", at.p, at.say, d.Texts())
		}
	}
	d.DropFiles(side, path)
	d.Advance(300 * time.Millisecond)
	if d.HasText(toThread) {
		t.Error("放开了还亮着")
	}
	r, ok := d.Find("报价.xlsx")
	if !ok || r.X < theme.WindowWidth-theme.InspectorWidth {
		t.Errorf("文件应当在串的输入框上，现在在 %v（%v）", r, ok)
	}
}
