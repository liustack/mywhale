package engine_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// digest gives the cards under the chat of the main whale.
func digest(w *enginetest.World) []engine.DigestCard {
	w.T.Helper()
	w.Settle()
	all, err := w.Digest(ctx)
	w.Must(err)
	return all
}

// titles gives the titles of some items of a card.
func titles(items []engine.DigestItem) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

// Each goal that has something for the user gets one card, with what waits for
// them, what came to a result and what is stuck. What is decided or seen leaves it, and
// a card with nothing left goes. The main whale's own are in its chat.
func TestTheDigestPutsEachGoalOnOneCard(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		tokyo := goal(w, "东京之行", "三月底去东京五天").ID
		ship := release(w, "发 1.4")
		books := goal(w, "对账", "每月账对上").ID
		goal(w, "读书", "一个月读两本")
		cut := w.StartTask(books, "下载流水", long)
		w.Restart()
		w.Settle()

		w.StartTask(tokyo, "订酒店", done)
		w.StartTask(tokyo, "下载", failed) // told in its chat, not here
		ran := 0
		w.Dsh.Play(tokyo, asker(&ran))
		w.Say(tokyo, "清理一下")
		var answer string
		var refused bool
		w.Dsh.Play(ship, stuck("goal_stuck", args{"where": "签名", "need": "另一台电脑上的证书"}, &answer, &refused))
		w.Say(ship, "签名呢")
		if refused {
			t.Fatalf("refused: %q", answer)
		}
		w.Dsh.Play(main, asker(&ran))
		w.Say(main, "清理一下")

		all := digest(w)
		if len(all) != 3 {
			t.Fatalf("cards: %+v", all)
		}
		one, two, three := all[0], all[1], all[2]
		if one.WhaleID != tokyo || one.Name != "东京之行" || strings.Join(titles(one.Waits), "|") != "清掉旧的产物" || strings.Join(titles(one.Done), "|") != "订酒店" || len(one.Stuck) != 0 {
			t.Errorf("the first card: %+v", one)
		}
		if one.Waits[0].Ask == 0 || one.Waits[0].Message == 0 || one.Done[0].Task == 0 || one.Done[0].Message == 0 {
			t.Errorf("the items do not say where they are: %+v", one)
		}
		if two.WhaleID != ship || len(two.Waits)+len(two.Done) != 0 || strings.Join(titles(two.Stuck), "|") != "签名" {
			t.Errorf("the second card: %+v", two)
		}
		if three.WhaleID != books || len(three.Waits) != 1 || three.Waits[0].Task != cut.ID || three.Waits[0].Title != "下载流水" {
			t.Errorf("the third card: %+v", three)
		}

		w.Must(w.Approve(ctx, one.Waits[0].Ask))
		w.Must(w.StopTask(ctx, cut.ID))
		all = digest(w)
		if len(all) != 2 || len(all[0].Waits) != 0 || len(all[0].Done) != 1 {
			t.Fatalf("once decided: %+v", all)
		}
		_, err := w.Seen(ctx, tokyo)
		w.Must(err)
		if all = digest(w); len(all) != 1 || all[0].WhaleID != ship {
			t.Errorf("once seen: %+v", all)
		}
	})
}

// The main whale is told of the cards once, a line for each, and again only
// when they change. Their content stays out of it.
func TestTheMainWhaleKnowsWhichCardsThereAre(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		main := w.NewWhale("小鲸", "")
		tokyo := goal(w, "东京之行", "三月底去东京五天").ID
		w.Dsh.Play(main, func(t *enginetest.Turn) { t.Say("好") })
		w.Say(main, "早")
		if p := w.Dsh.Chat(main); strings.Contains(p[len(p)-1].Text, "cards") {
			t.Errorf("told of cards when there are none: %s", p[len(p)-1].Text)
		}
		ran := 0
		w.Dsh.Play(tokyo, asker(&ran))
		w.Say(tokyo, "清理一下")
		for range 2 {
			w.Dsh.Play(main, func(t *enginetest.Turn) { t.Say("好") })
		}
		w.Say(main, "这个改一下")
		w.Say(main, "还有呢")
		p := w.Dsh.Chat(main)
		contains(t, "the index", p[len(p)-2].Text, "#2 东京之行 (waiting): 清掉旧的产物", "whale_ask")
		if strings.Contains(p[len(p)-1].Text, "东京之行") {
			t.Errorf("told twice: %s", p[len(p)-1].Text)
		}
		if p := w.Dsh.Chat(tokyo); strings.Contains(p[len(p)-1].Text, "cards") {
			t.Errorf("another whale is told of the cards: %s", p[len(p)-1].Text)
		}
		w.Must(w.Deny(ctx, w.Waits().ID))
		w.Dsh.Play(main, func(t *enginetest.Turn) { t.Say("好") })
		w.Say(main, "好了吗")
		p = w.Dsh.Chat(main)
		contains(t, "once gone", p[len(p)-1].Text, "no cards under the chat now")
	})
}

func TestDigestText(t *testing.T) {
	pinned(t, "digest.txt", engine.DigestText([]engine.DigestCard{
		{WhaleID: 3, Name: "东京之行", Waits: []engine.DigestItem{{Ask: 7, Title: "订\n酒店前确认日期"}}, Done: []engine.DigestItem{{Task: 2, Title: "查机票"}}},
		{WhaleID: 4, Name: "发 1.4", Stuck: []engine.DigestItem{{Ask: 9, Title: "签名"}}},
	})+"\n---\n"+engine.DigestText(nil))
}
