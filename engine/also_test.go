package engine_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
)

// A search can be given other ways of saying it. What has all the words of one
// of them, and not those of the query, is found, and not given as a match.
func TestSearchingInOtherWords(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for _, text := range []string{"只喝美式，不加糖", "周报每周五发", "我的猫是黑的了", "他的车坏了"} {
			_, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: id, Kind: memory.Fact, Content: text})
			w.Must(err)
		}
		got, _ := whaleTool(w, id, nil, "memory_search", args{"query": "咖啡 口味", "also": []string{"美式 加糖"}})
		contains(t, "by another way", got, "No memory has all of your words", "[some words] fact, said by the user, ", "只喝美式")

		// Words like 的 and 了 are in rows about anything.
		got, _ = whaleTool(w, id, nil, "memory_search", args{"query": "周报", "also": []string{"的 了"}})
		lines := strings.Split(got, "\n")
		if !strings.HasSuffix(lines[0], ": 周报每周五发") || strings.Contains(lines[0], "[") {
			t.Errorf("the query's own match is not first and unmarked:\n%s", got)
		}
		for _, l := range lines[1:] {
			if !strings.Contains(l, "[some words]") {
				t.Errorf("given as a match: %s", l)
			}
		}

		w.Say(id, "灯塔的钥匙在抽屉里")
		got, _ = whaleTool(w, id, nil, "history_search", args{"query": "门禁卡 放哪", "also": []string{"灯塔 钥匙"}})
		contains(t, "what was said", got, "No message has all of your words", "[some words]", "user: 灯塔的钥匙在抽屉里")
	})
}
