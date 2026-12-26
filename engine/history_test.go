package engine_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// chatter puts messages into the chat as if they had been said, and gives their
// numbers. A line starts with who said it.
func chatter(w *enginetest.World, whaleID int64, lines ...string) []int64 {
	w.T.Helper()
	s := whale.NewStore(w.DB, time.Now)
	var ids []int64
	for _, l := range lines {
		who, text, _ := strings.Cut(l, ": ")
		n := whale.NewMessage{WhaleID: whaleID, Kind: whale.KindUser, State: whale.StateSent, Body: text}
		switch who {
		case "whale":
			n.Kind, n.State = whale.KindWhale, whale.StateDone
		case "writing":
			n.Kind, n.State = whale.KindWhale, whale.StateStreaming
		case "tool":
			n.Kind, n.State = whale.KindTool, whale.StateDone
		}
		m, err := s.Append(ctx, n)
		w.Must(err)
		ids = append(ids, m.ID)
	}
	return ids
}

// numbers gives a result line by line without the time: a line of what was only
// said around a result keeps its indent.
func numbers(text string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if at := strings.Index(l, "#"); at >= 0 {
			n, _, _ := strings.Cut(l[at:], " ")
			l = l[:at] + n
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

func TestASearchShowsWhereALongMessageMatches(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		short := "灯塔的钥匙在抽屉里" + strings.Repeat("，再说一句", 50)
		chatter(w, id, "user: "+strings.Repeat("前面都是别的事。\n", 200)+"灯塔的密码\n#7 是 4417。\n"+strings.Repeat("后面也是别的事。\n", 200), "user: "+short)
		got, _ := whaleTool(w, id, nil, "history_search", args{"query": "灯塔 密码"})
		contains(t, "the long one", got, "灯塔的密码 #7 是 4417", "… [part]")
		contains(t, "the short one", got, short)
		lacks(t, "the result", got, "\n#7")
		if n := len([]rune(got)); n > 900 {
			t.Errorf("%d characters for two results:\n%s", n, got)
		}
	})
}

func TestASearchShowsWhatWasSaidAround(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ids := chatter(w, id,
			"user: 一", "whale: 二", "tool: ls", "whale: 灯塔的音乐放什么？", "tool: ls", "user: 钢琴曲", "whale: 好", "user: 三",
			"user: 四", "user: 五", "user: 六", "user: 灯塔要刷漆", "whale: 灯塔刷白的吧", "writing: 灯塔写到一半", "user: 七", "whale: 八")
		got, _ := whaleTool(w, id, nil, "history_search", args{"query": "灯塔"})
		want := func(marks string) string { // the numbers of ids, - for one around, + for a result
			var out []string
			for i, m := range marks {
				switch m {
				case '-':
					out = append(out, fmt.Sprintf("  #%d", ids[i]))
				case '+':
					out = append(out, fmt.Sprintf("#%d", ids[i]))
				}
			}
			return strings.Join(out, "\n")
		}
		// Two results close to each other are one passage.
		_, found, _ := strings.Cut(got, "\n\n") // the first line says how they are sorted
		if a, b := want("--.+.--"), want(".........--++.--"); numbers(found) != b+"\n\n"+a && numbers(found) != a+"\n\n"+b {
			t.Errorf("got\n%s\nwant\n%s\n\n%s", got, b, a)
		}
		contains(t, "the answer to it", got, "user: 钢琴曲")
	})
}

func TestOnlyTheFirstResultsComeWithWhatWasSaidAround(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for range 5 {
			chatter(w, id, "user: 一", "user: 二", "user: 灯塔", "user: 三", "user: 四")
		}
		got, _ := whaleTool(w, id, nil, "history_search", args{"query": "灯塔"})
		if n := strings.Count(numbers(got), "  #"); n != 12 {
			t.Errorf("%d messages around the results, want 4 for each of the first three:\n%s", n, got)
		}
	})
}

func TestASearchOfAWhalePutsTheBestMatchFirst(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		lines := []string{"user: 码头那座灯塔下个月刷漆"}
		for range 20 {
			lines = append(lines, "whale: 灯塔的事先放着", "user: 码头的事先放着", "whale: 好")
		}
		ids := chatter(w, id, lines...)
		best := fmt.Sprintf("#%d ", ids[0])
		got, _ := whaleTool(w, id, nil, "history_search", args{"query": "码头 灯塔 油漆"})
		if first := results(got)[0]; !strings.HasPrefix(first, best) {
			t.Errorf("the first result is %s, want %s:\n%s", first, best, got)
		}
		contains(t, "the result", got, "Best match first", "what the user said last holds")
		got, _ = whaleTool(w, id, nil, "history_search", args{"query": "码头 灯塔 油漆", "sort": "newest"})
		lacks(t, "the newest first", got, best, "Best match first")
		first, _, _ := strings.Cut(strings.TrimPrefix(got, strings.SplitN(got, "\n\n", 2)[0]+"\n\n"), "\n\n")
		contains(t, "the first passage of the newest", first, fmt.Sprintf("\n#%d ", ids[len(ids)-2]))
	})
}

// results gives the lines of what was found, without those around them.
func results(text string) (out []string) {
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

func TestWhatTheUserRewroteIsNotFound(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "先说一句")
		old := w.Say(id, "灯塔刷成红的")
		_, err := w.Rewrite(ctx, old.ID, engine.Outgoing{Key: "again", Text: "灯塔刷成白的"})
		w.Must(err)
		got, _ := whaleTool(w, id, nil, "history_search", args{"query": "灯塔"})
		contains(t, "the result", got, "灯塔刷成白的")
		lacks(t, "the result", got, "红的")
	})
}

// What the user has just said is in front of the whale, and says nothing about
// what was said before.
func TestASearchLeavesOutWhatTheWhaleWasJustAsked(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		search := func(t *enginetest.Turn) string {
			got, _ := t.Ours("history_search", args{"query": "灯塔 颜色"})
			return got
		}
		var first, second, third string
		w.Dsh.Play(id, func(t *enginetest.Turn) { first = search(t) })
		w.Say(id, "灯塔是什么颜色？")
		if !strings.HasPrefix(first, "No message matches.") {
			t.Errorf("nobody said anything of it before, and it finds\n%s", first)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Pause(10 * time.Second) // the user goes on here
			t.Steered()
			second = search(t)
		})
		w.Say(id, "灯塔的颜色定了吗？")
		w.Sleep(time.Second)
		w.Say(id, "我说的是灯塔外墙的颜色")
		w.Sleep(time.Minute)
		contains(t, "the second search", second, "灯塔是什么颜色？")
		lacks(t, "the second search", second, "定了吗", "外墙")
		w.Dsh.Play(id, func(t *enginetest.Turn) { third = search(t) })
		w.Say(id, "再查查")
		contains(t, "a later turn", third, "灯塔是什么颜色？", "定了吗", "外墙")
	})
}

func TestATaskFindsWhatTheUserJustSaid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var got string
		w.StartTask(id, "灯塔刷漆", func(t *enginetest.Turn) {
			got, _ = t.Ours("history_search", args{"query": "灯塔 刷漆"})
			t.Done("好了")
		})
		contains(t, "the search of the task", got, "user: 灯塔刷漆，放后台")
	})
}

// What has only some of the words must not pass for the answer.
func TestASearchTellsWhatHasOnlySomeOfTheWords(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		chatter(w, id, "user: 灯塔刷成白色", "whale: 好", "whale: 好", "whale: 好", "whale: 好", "user: 灯塔的钥匙在抽屉里")
		for _, text := range []string{"灯塔刷成白色", "灯塔的钥匙在抽屉里"} {
			_, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: id, Kind: "fact", Content: text})
			w.Must(err)
		}
		for _, tool := range []string{"history_search", "memory_search"} {
			got, _ := whaleTool(w, id, nil, tool, args{"query": "灯塔 钥匙"})
			lacks(t, tool, got, "all of your words")
			for _, l := range strings.Split(got, "\n") {
				if strings.HasPrefix(l, "#") && strings.Contains(l, "[some words]") != strings.Contains(l, "白色") {
					t.Errorf("%s: %q", tool, l)
				}
			}
			got, _ = whaleTool(w, id, nil, tool, args{"query": "灯塔 高度"})
			contains(t, tool, got, "has all of your words, only some of them", "Do not guess.")
			if n := strings.Count(got, "[some words] "); n != 2 {
				t.Errorf("%s marks %d of 2:\n%s", tool, n, got)
			}
			got, _ = whaleTool(w, id, nil, tool, args{"query": "潜艇"})
			contains(t, tool, got, "matches. Try other words", "Do not guess.")
		}
	})
}

// A message with another form of a word has that word, and not the others.
func TestASearchByStemsTellsWhatHasOnlySomeOfTheWords(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for _, text := range []string{"we decided on lunch", "we decided to repaint the lighthouse"} {
			chatter(w, id, "user: "+text, "whale: 好", "whale: 好", "whale: 好", "whale: 好")
			_, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: id, Kind: "fact", Content: text})
			w.Must(err)
		}
		for _, tool := range []string{"history_search", "memory_search"} {
			got, _ := whaleTool(w, id, nil, tool, args{"query": "decide lighthouses"})
			lacks(t, tool, got, "all of your words")
			contains(t, tool, got, "lunch", "repaint")
			for _, l := range results(got) {
				if strings.Contains(l, "[some words]") != strings.Contains(l, "lunch") {
					t.Errorf("%s: %q", tool, l)
				}
			}
			got, _ = whaleTool(w, id, nil, tool, args{"query": "decides ladder"})
			contains(t, tool, got, "has all of your words, only some of them")
			if n := strings.Count(got, "[some words] "); n != 2 {
				t.Errorf("%s marks %d of 2:\n%s", tool, n, got)
			}
		}
	})
}

// What fits only by another form of a word can be another word, and is told from
// what has the words as they were searched and from what has only some of them.
func TestASearchTellsWhatHasAWordOnlyInAnotherForm(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		texts := []string{"the io reader is slow", "灯塔 build 给 iOS", "灯塔的 io 太慢", "灯塔刷成白色"}
		for _, text := range texts {
			chatter(w, id, "user: "+text, "whale: 好", "whale: 好", "whale: 好", "whale: 好")
			_, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: id, Kind: "fact", Content: text})
			w.Must(err)
		}
		const form, some = "[other word form]", "[some words]"
		for _, tool := range []string{"history_search", "memory_search"} {
			for query, want := range map[string][]string{ // by text, "-" is not found
				"iOS":    {form, "", form, "-"},
				"io":     {"", form, "", "-"},
				"灯塔 iOS": {some, "", form, some},
				"灯塔":     {"-", "", "", ""},
			} {
				got, _ := whaleTool(w, id, nil, tool, args{"query": query})
				lacks(t, tool, got, "all of your words")
				found := results(got)
				for i, text := range texts {
					mark := "-"
					for _, l := range found {
						if !strings.HasSuffix(l, ": "+text) {
							continue
						}
						mark = ""
						if _, after, _ := strings.Cut(l, " "); strings.HasPrefix(after, "[") {
							mark = after[:strings.Index(after, "]")+1]
						}
					}
					if mark != want[i] {
						t.Errorf("%s for %s marks %q with %q, not %q:\n%s", tool, query, text, mark, want[i], got)
					}
				}
				if first := found[0]; strings.Contains(first, "[") {
					t.Errorf("%s for %s puts this before what has the words themselves: %s", tool, query, first)
				}
			}
		}
	})
}

// The driver tells how it found a text as a whole. Every word can stand in it as
// typed, only not side by side, where another form of one does.
func TestASearchDoesNotMarkWhatHasEveryWordAsTyped(t *testing.T) {
	for _, tool := range []string{"history_search", "memory_search"} {
		t.Run(tool, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				const has, lacksOne = "book flights now, the flight is cheap", "book flights now, the train is full"
				for _, text := range []string{has, lacksOne, "Book Flights, 订 Flight 去灯塔"} {
					chatter(w, id, "user: "+text, "whale: 好", "whale: 好", "whale: 好", "whale: 好")
					_, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: id, Kind: "fact", Content: text})
					w.Must(err)
				}
				got, _ := whaleTool(w, id, nil, tool, args{"query": "book flight"})
				contains(t, tool, got, has, lacksOne, "灯塔")
				for _, l := range results(got) {
					if strings.Contains(l, "[other word form]") != strings.HasSuffix(l, lacksOne) {
						t.Errorf("%q", l)
					}
				}
			})
		})
	}
}

func TestASearchShowsWhereALongMessageHasAnotherFormOfAWord(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		chatter(w, id, "user: 开头第一句。"+strings.Repeat("前面都是别的事。\n", 200)+"we decided on the lighthouse\n"+strings.Repeat("后面也是别的事。\n", 200))
		got, _ := whaleTool(w, id, nil, "history_search", args{"query": "decide"})
		contains(t, "the result", got, "we decided on the lighthouse", " [part]")
		lacks(t, "the result", got, "[cut]", "开头第一句")
	})
}
