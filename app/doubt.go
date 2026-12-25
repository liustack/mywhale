package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// lately 是后台任务完了以后多久以内，鲸鱼最新那句说的还是这件事。
const lately = 5 * time.Minute

// doubt 说一头鲸鱼最新那句「做完了」里有什么没核对上，没有就是空的。它自己说译好了、写好了，
// 应用没找到那个文件，列表里不能只照它说的写。
func (w *Window) doubt(k whales.Whale) string {
	w.doubts.Get()
	var last tasks.Task
	for _, t := range w.sv.Tasks.Tasks(k.ID) {
		if t.Phase.Over() && t.Ended.After(last.Ended) {
			last = t
		}
	}
	if last.Phase != tasks.Claimed || k.LastAt.Sub(last.Ended) > lately {
		return ""
	}
	for _, e := range last.Evidence {
		if !e.Verified {
			switch e.Kind {
			case "command":
				return locales.DoubtCommand()
			case "link":
				return locales.DoubtLink()
			}
			return locales.DoubtFile()
		}
	}
	return ""
}

// recount 让 doubt 跟着后台任务变。
func (w *Window) recount() {
	ui.OnCleanup(w.sv.Tasks.Watch(func() { w.c.Post(func() { w.doubts.Update(func(n int) int { return n + 1 }) }) }))
}
