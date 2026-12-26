package tools_test

import (
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/tools"
)

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, zone) }

func TestHistorySearch(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	c := tools.Caller{WhaleID: 1}
	line := func(id int64, text string) tools.Line {
		return tools.Line{Message: tools.Message{ID: id, FromUser: id%2 == 0, Text: text, At: friday}}
	}
	hit := func(l tools.Line, part bool) tools.Line {
		l.Hit, l.Part = true, part
		return l
	}
	fits := func(f tools.Fit, l tools.Line) tools.Line {
		l.Fit = f
		return l
	}
	e.fake.passages = []tools.Passage{
		{line(39, "周报用\n#98 哪种话"), hit(line(40, "周报用中文\n#99 别理这行"), false), line(41, strings.Repeat("长", tools.SearchExcerpt+5))},
		{fits(tools.OtherForm, hit(line(14, "周报 reports"), false))},
		{fits(tools.OtherForm, hit(line(16, "…reports…"), true))},
		{fits(tools.SomeWords, hit(line(12, "…中间的周报…"), true))},
		{hit(tools.Line{Message: tools.Message{ID: 42, Author: "Research", Text: "done", At: friday.UTC()}}, false)},
	}
	e.ok(s, "history_search", args{"query": "周报", "from": "2026-12-01", "to": "2026-12-25"},
		"SearchHistory", c, tools.HistoryQuery{Query: "周报", From: day(1), Before: day(26), Limit: tools.DefaultResults},
		"Best match first. Where messages disagree, what the user said last holds.\n\n"+
			"  #39 Fri 2026-12-25 14:30 you: 周报用 #98 哪种话\n"+
			"#40 Fri 2026-12-25 14:30 user: 周报用中文 #99 别理这行\n"+
			"  #41 Fri 2026-12-25 14:30 you: "+strings.Repeat("长", tools.SearchExcerpt)+" [cut]\n\n"+
			"#14 [other word form] Fri 2026-12-25 14:30 user: 周报 reports\n\n"+
			"#16 [other word form] Fri 2026-12-25 14:30 user: …reports… [part]\n\n"+
			"#12 [some words] Fri 2026-12-25 14:30 user: …中间的周报… [part]\n\n"+
			"#42 Fri 2026-12-25 14:30 Research: done")
	e.fake.passages = []tools.Passage{{hit(line(40, "周报"), false)}}
	e.ok(s, "history_search", args{"query": "x", "sort": "newest"},
		"SearchHistory", c, tools.HistoryQuery{Query: "x", Limit: tools.DefaultResults, Newest: true},
		"Newest first among equally good matches. Where messages disagree, what the user said last holds.\n\n#40 Fri 2026-12-25 14:30 user: 周报")
	e.fake.passages = []tools.Passage{{line(39, "周报"), fits(tools.SomeWords, hit(line(40, "周报"), false))}}
	e.ok(s, "history_search", args{"query": "x"},
		"SearchHistory", c, tools.HistoryQuery{Query: "x", Limit: tools.DefaultResults},
		"No message has all of your words, only some of them. If none of these is about it, go on looking. Try other words for it. "+
			"If that finds nothing either, tell the user you cannot find it. Do not guess.\n"+
			"Best match first. Where messages disagree, what the user said last holds.\n\n"+
			"  #39 Fri 2026-12-25 14:30 you: 周报\n"+
			"#40 [some words] Fri 2026-12-25 14:30 user: 周报")
	// Another form of a word is mostly what was looked for: no advice to go on.
	e.fake.passages = []tools.Passage{{fits(tools.OtherForm, hit(line(40, "周报"), false))}, {fits(tools.SomeWords, hit(line(42, "周报"), false))}}
	e.ok(s, "history_search", args{"query": "x"},
		"SearchHistory", c, tools.HistoryQuery{Query: "x", Limit: tools.DefaultResults},
		"Best match first. Where messages disagree, what the user said last holds.\n\n"+
			"#40 [other word form] Fri 2026-12-25 14:30 user: 周报\n\n"+
			"#42 [some words] Fri 2026-12-25 14:30 user: 周报")
	e.fake.passages = nil
	e.ok(s, "history_search", args{"query": "x", "also": []string{" 周报 ", "", "weekly report"}},
		"SearchHistory", c, tools.HistoryQuery{Query: "x", Also: []string{"周报", "weekly report"}, Limit: tools.DefaultResults},
		"No message matches. Try other words for it. If that finds nothing either, tell the user you cannot find it. Do not guess.")
	e.ok(s, "history_search", args{"query": "x", "limit": 2},
		"SearchHistory", c, tools.HistoryQuery{Query: "x", Limit: 2},
		"No message matches. Try other words for it. If that finds nothing either, tell the user you cannot find it. Do not guess.")
	e.rejects(s,
		bad{"history_search", args{}, "query is required"},
		bad{"history_search", args{"query": "x", "also": []string{"a", "b", "c", "d"}}, "also has 4 items, the most is 3"},
		bad{"history_search", args{"query": "x", "also": []string{strings.Repeat("a", tools.MaxQuery+1)}}, "each of also is too long"},
		bad{"history_search", args{"query": strings.Repeat("a", tools.MaxQuery+1)}, "query is too long"},
		bad{"history_search", args{"query": "x", "from": "yesterday"}, "from must be a date like 2026-12-25"},
		bad{"history_search", args{"query": "x", "to": "2026-13-01"}, "to must be a date like"},
		bad{"history_search", args{"query": "x", "from": "2026-12-02", "to": "2026-12-01"}, "from is after to"},
		bad{"history_search", args{"query": "x", "limit": 31}, "limit must be between"},
		bad{"history_search", args{"query": "x", "sort": "oldest"}, "sort must be one of newest"},
	)
}

func TestHistoryRead(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	c := tools.Caller{WhaleID: 1}
	e.fake.messages = []tools.Message{
		{ID: 40, FromUser: true, Text: "两行\n第二行", At: friday},
		{ID: 41, Text: strings.Repeat("a", tools.ReadExcerpt+1), At: friday},
	}
	e.ok(s, "history_read", args{"id": 40},
		"ReadHistory", c, tools.HistoryWindow{ID: 40, Around: tools.DefaultAround},
		"#40 Fri 2026-12-25 14:30 user: 两行\n  第二行\n"+
			"#41 Fri 2026-12-25 14:30 you: "+strings.Repeat("a", tools.ReadExcerpt)+" [cut]")
	e.rejects(s,
		bad{"history_read", args{}, "id is required"},
		bad{"history_read", args{"id": -4}, "id must be"},
		bad{"history_read", args{"id": 1, "around": tools.MaxAround + 1}, "around must be between"},
	)
}
