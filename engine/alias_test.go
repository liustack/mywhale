package engine_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine/enginetest"
)

// The other ways to say what a memory is about are there to find it by. They
// are no fact, so the whale is never shown them as one.
func TestAliasesFindAMemoryAndAreNeverShown(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Say(other, "嗨")
		const alias = "称呼方式"
		var answer string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			answer, _ = t.Ours("memory_write", args{
				"kind": "agreement", "content": "以后叫我老板", "quote": "以后叫我老板", "resident": true, "about_user": true,
				"aliases": []string{alias, "怎么叫我"},
			})
			t.Say("记下了")
		})
		w.Say(id, "以后叫我老板")
		contains(t, "the answer", answer, "Saved #")
		lacks(t, "the answer", answer, alias)

		ms, err := w.Messages(ctx, id, 0, 1)
		w.Must(err)
		line, err := json.Marshal(ms[0])
		w.Must(err)
		contains(t, "the line in the chat", string(line), "以后叫我老板")
		lacks(t, "the line in the chat", string(line)+strings.Join(w.Lines(id), "\n"), alias, "怎么叫我")

		w.Say(id, "好")
		contains(t, "resident memories", w.Dsh.Resident(id), "以后叫我老板")
		lacks(t, "resident memories", w.Dsh.Resident(id), alias, "怎么叫我")

		w.Say(other, "我叫什么")
		told := w.Dsh.Chat(other)[1].Text
		contains(t, "what the other whale is told", told, "added by another whale: 以后叫我老板")
		lacks(t, "what the other whale is told", told, alias, "怎么叫我")

		got, _ := whaleTool(w, id, nil, "memory_search", args{"query": "称呼方式"})
		contains(t, "the search", got, "[other name]", "以后叫我老板")
		lacks(t, "the search", got, alias, "怎么叫我", "No memory has all of your words")
	})
}

func TestAfterReadingOutsideNoAliasesAreKept(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("web_fetch", `{"url":"http://x"}`, "他只喝美式")
			t.Ours("memory_write", args{"kind": "fact", "content": "只喝美式", "aliases": []string{"咖啡口味"}})
		})
		w.Say(id, "看看这个网页")
		if m := memories(t, w, id); len(m) != 1 || m[0].Aliases != "" {
			t.Errorf("saved %+v", m)
		}
		got, _ := whaleTool(w, id, nil, "memory_search", args{"query": "咖啡口味"})
		contains(t, "the search", got, "No memory matches")
	})
}
