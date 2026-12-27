package gallery

import (
	"testing"

	"github.com/egoist/mygo/native"
	s "github.com/egoist/mygo/style"
)

// A window holds every view of the system's it showed until it is told the
// view closes: one closed and never told of stays in it, and in memory, as
// long as the window does. Each view tells as it closes, while it still is
// one.
func TestAClosedViewLeavesItsWindow(t *testing.T) {
	load()
	var told []uintptr
	was := parting
	parting = func(v native.View) { told = append(told, v.NativeView()) }
	t.Cleanup(func() { parting = was })
	for _, k := range []struct {
		name string
		make func(s.Color) Live
	}{{"PDF", newPDF}, {"document", quickLook(true)}, {"film", newFilm}} {
		told = nil
		var view uintptr
		onMain(func() {
			v := k.make(s.RGB(255, 255, 255))
			view = v.NativeView()
			v.Close()
		})
		if view == 0 {
			t.Fatalf("the %s has no view", k.name)
		}
		if len(told) != 1 || told[0] != view {
			t.Errorf("closing the %s's view %#x told the window of %#x, want of it, once", k.name, view, told)
		}
	}
}
