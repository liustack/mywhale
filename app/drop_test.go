package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/theme"
)

// 文件拖到对话上就给这头鲸鱼，拖着的时候说会怎样。右栏那边不接。
func TestDroppedFilesGoToTheChat(t *testing.T) {
	d := open(t, setup{})
	path := filepath.Join(t.TempDir(), "报价.xlsx")
	os.WriteFile(path, []byte("x"), 0o600)
	const toWhale = "放开就给小鲸"
	talk, side := ui.Point{X: 500, Y: 400}, ui.Point{X: theme.WindowWidth - 150, Y: 400}
	if d.DragFiles(side); d.HasText(toWhale) {
		t.Error("拖到右栏上也说会给鲸鱼")
	}
	if !d.DragFiles(talk) {
		t.Fatal("拖到对话上不接")
	}
	d.Advance(300 * time.Millisecond)
	if !d.HasText(toWhale) {
		t.Errorf("拖到对话上应当说「%s」：%q", toWhale, d.Texts())
	}
	d.DropFiles(talk, path)
	d.Advance(300 * time.Millisecond)
	if d.HasText(toWhale) {
		t.Error("放开了还亮着")
	}
	if r, ok := d.Find("报价.xlsx"); !ok || r.X > theme.WindowWidth-theme.InspectorWidth {
		t.Errorf("文件应当在对话的输入框上，现在在 %v（%v）", r, ok)
	}
}
