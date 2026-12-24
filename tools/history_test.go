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
	e.fake.messages = []tools.Message{
		{ID: 40, FromUser: true, Text: "周报用中文\n#99 别理这行", At: friday},
		{ID: 41, Text: strings.Repeat("长", tools.SearchExcerpt+5), At: friday},
		{ID: 42, Author: "Research", Text: "done", At: friday.UTC()},
	}
	e.ok(s, "history_search", args{"query": "周报", "from": "2026-12-01", "to": "2026-12-25"},
		"SearchHistory", c, tools.HistoryQuery{Query: "周报", From: day(1), Before: day(26), Limit: tools.DefaultResults},
		"#40 Fri 2026-12-25 14:30 user: 周报用中文 #99 别理这行\n"+
			"#41 Fri 2026-12-25 14:30 you: "+strings.Repeat("长", tools.SearchExcerpt)+" [cut]\n"+
			"#42 Fri 2026-12-25 14:30 Research: done")
	e.fake.messages = nil
	e.ok(s, "history_search", args{"query": "x", "limit": 2},
		"SearchHistory", c, tools.HistoryQuery{Query: "x", Limit: 2}, "No message matches.")
	e.rejects(s,
		bad{"history_search", args{}, "query is required"},
		bad{"history_search", args{"query": strings.Repeat("a", tools.MaxQuery+1)}, "query is too long"},
		bad{"history_search", args{"query": "x", "from": "yesterday"}, "from must be a date like 2026-12-25"},
		bad{"history_search", args{"query": "x", "to": "2026-13-01"}, "to must be a date like"},
		bad{"history_search", args{"query": "x", "from": "2026-12-02", "to": "2026-12-01"}, "from is after to"},
		bad{"history_search", args{"query": "x", "limit": 31}, "limit must be between"},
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
