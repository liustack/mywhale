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

		// A word of another way of saying it that the query has too, 运费 of 免运费,
		// is no reason to put what has only that word before the last word on it.
		for _, text := range []string{"满 99 包邮", "运费的事先放一放", "今天聊到运费，后面再细说", "运费这块先这样吧", "快递费又涨了，包邮的门槛提到 139"} {
			w.Say(id, text)
		}
		got, _ = whaleTool(w, id, nil, "history_search", args{"query": "包邮 门槛 运费", "also": []string{"免运费 满额"}, "limit": 1})
		if hit := firstHit(got); !strings.HasSuffix(hit, "user: 快递费又涨了，包邮的门槛提到 139") {
			t.Errorf("a change of mind: found %q", hit)
		}

		w.Say(id, "灯塔的钥匙在抽屉里")
		got, _ = whaleTool(w, id, nil, "history_search", args{"query": "门禁卡 放哪", "also": []string{"灯塔 钥匙"}})
		contains(t, "what was said", got, "No message has all of your words", "[some words]", "user: 灯塔的钥匙在抽屉里")
	})
}

// firstHit is the first line of what a search found that is a result, not one
// said next to it.
func firstHit(got string) string {
	for _, l := range strings.Split(got, "\n") {
		if strings.HasPrefix(l, "#") {
			return l
		}
	}
	return ""
}
