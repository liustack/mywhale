package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/pending"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// beside 是在推进来的一页上跟鲸鱼说正看着的文件：底下的输入框，和说过话以后头上那颗小按钮。
// 话进那头鲸鱼的对话，回的话也在对话里，这里不另摆一份。
type beside struct {
	threads map[string]*chat.Thread // 每个文件底下写了一半的话，应用开着就在
	asked   *ui.Signal[asked]
}

// asked 是这一页上最近问了谁，after 是问的时候对话里最新的那一条，begun 是它动起来过。零值是没问过。
type asked struct {
	whale, after int64
	begun        bool
}

func newBeside() beside {
	return beside{threads: map[string]*chat.Thread{}, asked: ui.NewSignal(asked{})}
}

// keeper 是 path 这个文件该跟谁说：交它的那头鲸鱼，不知道是谁交的就是眼前这头。0 是没有谁可说。
func (w *Window) keeper(path string) int64 {
	id := w.Peek.Shown(path).Whale
	if id == 0 {
		id = max(w.at.Get(), 0)
	}
	if id == 0 || w.Roster.Find(id).ID == 0 || w.gone.Get()[id] || w.sick.Get().Blocking() || w.sv.Conversations.Private(path) {
		return 0
	}
	return id
}

// aside 是这会儿看着的文件底下的输入框，没开着一页、没有谁可说就是 nil。
func (w *Window) aside() *chat.Thread {
	path := w.path()
	if path == "" {
		return nil
	}
	id := w.keeper(path)
	if id == 0 {
		return nil
	}
	return w.asideOf(id, path)
}

func (w *Window) asideOf(id int64, path string) *chat.Thread {
	if t := w.side.threads[path]; t != nil && t.Whale == id {
		return t
	}
	talk := w.threadOf(id)
	t := talk.About(path, func(after int64) { w.side.asked.Set(asked{whale: id, after: after}) })
	w.side.threads[path] = t
	return t
}

// writing 是你这会儿往哪个输入框里写：文件底下的，没有就是对话的。
func (w *Window) writing() *chat.Thread {
	if t := ui.Untrack(w.aside); t != nil {
		return t
	}
	return w.thread()
}

func (w *Window) pageTalk() kit.PageTalk {
	return kit.PageTalk{Foot: w.pageFoot, Sign: w.pageSign,
		CanPoint: func(path string) bool { return w.keeper(path) != 0 },
		Point: func(path string, p kit.Pointed) {
			id := ui.Untrack(func() int64 { return w.keeper(path) })
			if id == 0 {
				return // 指着的时候那头鲸鱼删了
			}
			t := w.asideOf(id, path)
			if ui.Untrack(w.fills) { // 输入框收着，等它出来再把光标放过去
				w.unfill()
				w.c.Post(t.Focus)
			}
			t.Point(p)
		},
		Points: func(path string) []kit.Pointed {
			if id := w.keeper(path); id != 0 {
				return w.asideOf(id, path).Points.Get()
			}
			return nil
		}}
}

// pageFoot 是一页底下的输入框，和对话的是同一个，一样宽，一样离边。
func (w *Window) pageFoot(path string, back func()) {
	ui.DynamicOn(func() int64 { return w.keeper(path) }, func(id int64) {
		if id == 0 {
			return
		}
		t := w.asideOf(id, path)
		hint := func() string { return kit.Named(locales.FilesTalk, w.Roster.Find(id).Name) }
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(theme.SM, theme.LG, theme.LG, theme.LG)).
			OnKey(func(k ui.KeyEvent) bool { // 键盘先还给文件，再按一下才退这一页
				if k.Key == ui.KeyEscape && k.Mods == 0 {
					back()
					return true
				}
				return false // 说拿走了的键不会再变成字。画廊自己不要从这里来的键
			}).
			Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxWidth(theme.Pt(theme.Column))).Children(func() {
					w.answerUnder(id)
					chat.Composer(t, w.Peek, hint, chat.Adds{Files: func() { w.attachPicked(t) }, Folder: func() { w.attachFolder(t) }, CanFolder: w.PickFolder != nil}, func(ui.TextKey) bool { return false })
				})
			})
	})
}

// answerUnder 是在这一页问过以后，输入框上面那一块：它回的最近一句露开头几行，点了去对话。
// 问过以后来的要你定的卡片也摆在这里，就地定，和对话里、「需要你的」里是同一张。没问过、问的不是它，就什么也没有。
func (w *Window) answerUnder(id int64) {
	asked := func() (int64, bool) { q := w.side.asked.Get(); return q.after, q.whale == id }
	keys := ui.NewMemoFunc(func() []pending.Key {
		after, ok := asked()
		var out []pending.Key
		for _, it := range w.items.Get() {
			if ok && it.Whale == id && it.In == 0 && it.Task == nil && it.Entry > after {
				out = append(out, it.Key())
			}
		}
		return out
	}, slices.Equal)
	said := func() string {
		after, ok := asked()
		if !ok {
			return ""
		}
		e, _ := w.threadOf(id).Latest(func(e chat.Entry) bool { return e.ID > after && e.Kind == chat.Whale && e.Text != "" })
		return e.Text
	}
	ui.Show(func() bool { return len(keys.Get()) > 0 || said() != "" }, func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(theme.Pt(theme.AnswerUnder)), s.MinHeight(0), s.Shrink(1), s.MarginBottom(theme.SM)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(theme.SM)).Children(func() {
				ui.For(keys, func(k pending.Key) pending.Key { return k }, w.inbox.Errand)
				ui.Show(func() bool { return said() != "" }, func() {
					name := func() string { return w.Roster.Find(id).Name }
					chat.Glimpse(func() string { return locales.ReplyLabel(name(), said()) }, said, w.toAnswer)
				})
			})
		})
	})
}

// sign 说问过的那头鲸鱼怎么样了，busy 是它在忙。没问过，或者停下来没回，就是空的。
type sign struct {
	words string
	busy  bool
}

func (w *Window) signed() sign {
	q := w.side.asked.Get()
	k := w.Roster.Find(q.whale)
	if k.ID == 0 {
		return sign{}
	}
	if need := w.need(k.ID); need != "" {
		return sign{words: need}
	}
	if k.State == whales.Blocked {
		return sign{words: w.stuck(k)}
	}
	t := w.threadOf(k.ID)
	newest := func(can func(chat.Entry) bool) bool { return t.Newest(can) > q.after }
	switch {
	case newest(func(e chat.Entry) bool { return e.Delivery == chat.Unsent }):
		return sign{words: locales.ChatUnsent()}
	case t.Pace.Get() != chat.Resting:
	case newest(func(e chat.Entry) bool { return e.Kind != chat.User }):
		return sign{words: kit.Named(locales.FilesAnswered, k.Name)}
	case q.begun:
		return sign{}
	}
	return sign{kit.Named(locales.FilesAnswering, k.Name), true}
}

// begins 记下问过的那头鲸鱼动起来了：动过又停下、什么都没回，才是被你停下的。
func (w *Window) begins() {
	ui.Watch(func() bool {
		q := w.side.asked.Get()
		return q.whale != 0 && w.threadOf(q.whale).Pace.Get() != chat.Resting
	}, func(busy, _ bool) {
		if busy {
			q := w.side.asked.Peek()
			q.begun = true
			w.side.asked.Set(q)
		}
	})
}

// pageSign 是头上那颗小按钮，点它回对话，停在最新。
func (w *Window) pageSign() {
	ui.DynamicOn(w.signed, func(now sign) {
		if now.words == "" {
			return
		}
		kit.ToolNews(kit.SymVisit, now.words, locales.FilesGoChat(), now.busy, w.toAnswer)
	})
}

// toAnswer 退掉推进来的一页，去问过的那头鲸鱼的对话。它在等你定事情，就停在那件事上。
func (w *Window) toAnswer() {
	id := w.side.asked.Peek().whale
	entry := ui.Untrack(func() int64 { it, _ := w.oldest(id); return it.Entry })
	w.show(id, entry)
	if entry == 0 {
		w.threadOf(id).ToLatest()
	}
}

// unfill 让铺满窗口的一页退回来。
func (w *Window) unfill() {
	switch {
	case !ui.Untrack(w.fills):
	case ui.Untrack(w.galleryOpen):
		w.Gallery.ToggleFill()
	default:
		w.Pages.ToggleFill()
	}
}
