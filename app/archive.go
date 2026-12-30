package app

import (
	"errors"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// put 是刚归档的那一头，提示条说的是 said，Cmd+Z 还能拿回来。
type put struct {
	whale int64
	said  string
	back  func()
	past  bool // 之后你又写了字，Cmd+Z 该撤的是字
}

// archive 收起一头鲸鱼，done 是它的目标做成了。人正在它那里就回到最上面那头，不停在旁边那头上，免得替你把它的新消息看过了。
func (w *Window) archive(k whales.Whale, done bool) {
	err := w.sv.Whales.Archive(k.ID, done)
	if held := (*whales.HeldBack)(nil); errors.As(err, &held) {
		w.heldBack(k, done, held)
		return
	}
	if err != nil {
		kit.Tell(locales.WhaleNotArchived(k.Name), err)
		return
	}
	w.archived(k, done)
}

// heldBack 是要归档的那头手上还有事：提示条照实说是什么事，能先停掉的给一颗「停掉并归档」。
// 停要等它停下来，不在界面的协程上等。停不下来的再照实说一次，这回没有按钮。
func (w *Window) heldBack(k whales.Whale, done bool, held *whales.HeldBack) {
	said := locales.WhaleHeldBack(k.Name, held.Why)
	if !held.Stoppable {
		w.Tell(said, "")
		return
	}
	w.c.ToastAction(said, locales.WhaleStopAndArchive(), func() {
		w.stopping = k.ID
		go func() {
			err := w.sv.Whales.StopAndArchive(k.ID, done)
			w.c.Post(func() {
				defer func() { w.stopping = 0 }()
				if again := (*whales.HeldBack)(nil); errors.As(err, &again) {
					w.Tell(locales.WhaleHeldBack(k.Name, again.Why), "")
					return
				}
				if err != nil {
					kit.Tell(locales.WhaleNotArchived(k.Name), err)
					return
				}
				w.archived(k, done)
			})
		}()
	})
}

// archived 是收好以后：人正在它那里就回到最上面那头，提示条和 Cmd+Z 能撤销。
func (w *Window) archived(k whales.Whale, done bool) {
	here := w.at.Peek() == k.ID
	if here {
		w.Go(w.Roster.All.Peek()[0].ID)
	}
	w.Roster.Refresh()
	w.home()
	said := locales.WhaleArchived(k.Name)
	if done {
		said = locales.WhaleArchivedDone(k.Name)
	}
	undo := func() {
		if err := w.sv.Whales.Settle(k.ID, true); err != nil {
			kit.Tell(locales.CommonNotRestored(), err)
			return
		}
		if done {
			if err := w.sv.Whales.Unreach(k.ID); err != nil {
				kit.Tell(locales.CommonNotRestored(), err)
			}
		}
		w.Roster.Refresh()
		if here {
			w.Go(k.ID)
		}
	}
	w.put = put{whale: k.ID, said: said, back: undo}
	w.c.ToastAction(said, locales.CommonUndo(), undo)
}

func (w *Window) unarchive(k whales.Whale) {
	if err := w.sv.Whales.Unarchive(k.ID); err != nil {
		kit.Tell(locales.CommonNotRestored(), err)
		return
	}
	w.Roster.Refresh()
}

// undo 把刚归档的拿回来，没有就是 false。
func (w *Window) undo() bool {
	if w.put.past || !w.Roster.Peek(w.put.whale).Archived {
		return false
	}
	w.put.back()
	return true
}

// minding 看着和归档有关的几件事：你又写了字，刚才的归档就不归 Cmd+Z 管了。它回来了，提示条就收走。
// 人到了一头归档了的那里，那一组就打开，看得见自己在哪。
func (w *Window) minding() {
	type words struct {
		in   *chat.Thread
		text string
	}
	ui.Watch(func() words { t := w.talking(); return words{t, t.Text.Get()} }, func(now, was words) {
		if now.in == was.in {
			w.put.past = true
		}
	})
	ui.WatchFunc(w.Roster.Archived.Get, func(_, _ []whales.Whale) { // 不管怎么回来的，「撤销」都没用了
		if w.put.whale != 0 && !w.Roster.Peek(w.put.whale).Archived {
			w.c.CloseToast(w.put.said)
			w.put = put{}
		}
	}, slices.Equal)
	there := func() bool { k := w.Roster.Find(w.at.Get()); return k.Archived && k.ID != w.stopping }
	open := func(is, _ bool) {
		if is {
			w.Roster.Shelf.Set(true)
		}
	}
	open(ui.Untrack(there), false)
	ui.Watch(there, open)
	ui.Shortcut(ui.Cmd, ui.KeyZ, func() { w.undo() })
}

// stopped 是归档时停下的例行任务接不接着，回来以后在输入框上面问一次，答了就没了。
func (w *Window) stopped(whale int64) {
	n := func() int {
		if k := w.Roster.Find(whale); !k.Archived {
			return k.Stopped
		}
		return 0
	}
	settle := func(goOn bool) func() {
		return func() {
			if err := w.sv.Whales.Settle(whale, goOn); err != nil {
				kit.Tell(locales.CommonNotChanged(), err)
				return
			}
			w.Roster.Refresh()
			w.home()
		}
	}
	ui.DynamicOn(n, func(n int) {
		if n == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(theme.Pt(theme.HeightRegular)), s.Gap(theme.SM), s.Align(s.Center), s.Padding(0, theme.MD),
			kit.Grow).
			Role(ui.RoleStatus).Children(func() {
			ui.Text(locales.WhaleStopped(n)).Style(theme.Note, s.MinWidth(0))
			kit.Button(locales.RoutineTurnOn(), kit.Quiet, settle(true))
			ui.Spacer()
			kit.QuietIcon(kit.SymClose, locales.WhaleStoppedLeave(), settle(false))
		})
	})
}
