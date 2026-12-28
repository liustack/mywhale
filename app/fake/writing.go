package fake

import (
	"strings"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
)

// drawing 是哪句话让它去写一个很长的网页。
const drawing = "鹈鹕"

// Write 演示一头鲸鱼写一个很长的网页：说一句，看一眼文件夹，然后埋头写。写到一半才说得出是哪个文件，
// 写完了交代一句。
func (w *World) Write(whale int64) {
	const page = "鹈鹕骑自行车.html"
	step := func(do chat.Deed, object string) chat.Entry {
		return chat.Entry{Kind: chat.Tool, Activity: &chat.Activity{Steps: []chat.Step{{Do: do, Object: object, Took: 100 * time.Millisecond}}}}
	}
	tell := func(evs ...chat.Event) {
		for _, ev := range evs {
			w.emit(whale, ev)
		}
		w.changed()
	}

	w.mu.Lock()
	said := w.add(whale, chat.Entry{Kind: chat.Whale, Text: "好，画一只会蹬车的，轮子和脚蹬都转起来。"})
	looked := w.add(whale, step(chat.DeedRun, "ls"))
	w.paces[whale] = chat.Busy
	w.state(whale, whales.Thinking, locales.ChatThinking())
	w.mu.Unlock()
	tell(chat.Event{What: chat.Added, Entry: said}, chat.Event{What: chat.Added, Entry: looked}, chat.Event{What: chat.Paced, Pace: chat.Busy})

	drafting := func(st chat.Step) {
		w.mu.Lock()
		w.drafting[whale] = st
		w.mu.Unlock()
		tell(chat.Event{What: chat.Drafting, Step: st})
	}
	w.after(240, func() { drafting(chat.Step{Do: chat.DeedWrite, Object: page}) })
	w.after(900, func() {
		w.mu.Lock()
		if w.drafting[whale].Do == "" { // 你让它停了
			w.mu.Unlock()
			return
		}
		e := w.entry(whale, looked.ID)
		e.Activity = &chat.Activity{Steps: append(looked.Activity.Steps[:1:1], step(chat.DeedWrite, page).Activity.Steps...)}
		wrote := *e
		w.mu.Unlock()
		tell(chat.Event{What: chat.Changed, Entry: wrote})
		drafting(chat.Step{})
		w.Reply(whale, "画好了，在 `"+page+"` 里。点一下它会按铃。")
	})
}

// writes 报告一句话是不是让它去写那个网页。
func writes(text string) bool { return strings.Contains(text, drawing) }
