package memories_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	_ "github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/theme"
)

var noon = time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)

// one 是只记着一件事的本子。
type one struct {
	memories.Book
	m memories.Memory
}

func (b one) Memories(int64) []memories.Memory { return []memories.Memory{b.m} }
func (b one) Watch(func()) func()              { return func() {} }

// 不是用户说的，不能写成用户说的。
func TestPanelSaysWhereAMemoryCameFrom(t *testing.T) {
	for _, c := range []struct {
		m    memories.Memory
		want string
	}{
		{memories.Memory{Origin: memories.Said, Source: "周五发"}, "你今天说的"},
		{memories.Memory{Origin: memories.Said}, "你今天写的"},
		{memories.Memory{Origin: memories.Inferred}, "它今天自己推断的"},
		{memories.Memory{Origin: memories.Inferred, Confirmed: true}, "它今天自己推断的，你确认过"},
		{memories.Memory{Origin: memories.External}, "它今天记下的，不一定是你说的"},
	} {
		c.m.ID, c.m.Text, c.m.At = 1, "周五发版", noon
		tt := ui.NewTesterWith(func() {
			theme.Apply(ui.Current())
			memories.Page(1, 0, one{m: c.m}, func() time.Time { return noon }, func(int64) {}, func(int64) {}, func() float32 { return 0 })
		}, 300, 400, ui.TesterOptions{Now: noon})
		if err := tt.Click("周五发版"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if !tt.HasText(c.want) {
			t.Errorf("期望写着 %q，得到 %q", c.want, tt.Texts())
		}
		if c.m.Source == "" && tt.HasText("「」") {
			t.Error("没有原话，不该画一对空引号")
		}
		tt.Close()
	}
}
