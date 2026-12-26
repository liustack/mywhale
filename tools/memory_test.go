package tools_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

func TestMemorySearch(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	report := tools.Memory{ID: 12, Kind: "agreement", Content: "Weekly report\nin Chinese", Origin: "user", Resident: true, Updated: friday}
	works := tools.Memory{ID: 9, Kind: "fact", Content: "Works in Shanghai", Profile: true, Origin: "inferred", Updated: friday}
	e.fake.memories = []tools.FoundMemory{{Memory: report}, {Memory: works, Fit: tools.OtherForm}, {Memory: works, Fit: tools.ByAlias}, {Memory: works, Fit: tools.SomeWords}}
	e.ok(s, "memory_search", args{"query": " report "},
		"SearchMemory", tools.Caller{WhaleID: 1}, tools.MemoryQuery{Query: "report", Limit: tools.DefaultResults},
		"#12 agreement, said by the user, resident, Fri 2026-12-25: Weekly report in Chinese\n"+
			"#9 [other word form] fact, your inference, about the user, Fri 2026-12-25: Works in Shanghai\n"+
			"#9 [other name] fact, your inference, about the user, Fri 2026-12-25: Works in Shanghai\n"+
			"#9 [some words] fact, your inference, about the user, Fri 2026-12-25: Works in Shanghai")
	e.fake.memories = []tools.FoundMemory{{Memory: works, Fit: tools.SomeWords}}
	e.ok(s, "memory_search", args{"query": "x"},
		"SearchMemory", tools.Caller{WhaleID: 1}, tools.MemoryQuery{Query: "x", Limit: tools.DefaultResults},
		"No memory has all of your words, only some of them. If none of these is about it, go on looking. Try other words for it, or search what was said with history_search. "+
			"If that finds nothing either, tell the user you do not have it. Do not guess.\n"+
			"#9 [some words] fact, your inference, about the user, Fri 2026-12-25: Works in Shanghai")
	e.fake.memories = nil
	e.ok(s, "memory_search", args{"query": "x", "also": []string{"咖啡 口味", "  "}, "limit": 3},
		"SearchMemory", tools.Caller{WhaleID: 1}, tools.MemoryQuery{Query: "x", Also: []string{"咖啡 口味"}, Limit: 3},
		"No memory matches. Try other words for it, or search what was said with history_search. "+
			"If that finds nothing either, tell the user you do not have it. Do not guess.")
	e.ok(s, "memory_search", args{"query": "x", "limit": 3},
		"SearchMemory", tools.Caller{WhaleID: 1}, tools.MemoryQuery{Query: "x", Limit: 3},
		"No memory matches. Try other words for it, or search what was said with history_search. "+
			"If that finds nothing either, tell the user you do not have it. Do not guess.")
	e.rejects(s,
		bad{"memory_search", args{}, "query is required"},
		bad{"memory_search", args{"query": "  "}, "query is required"},
		bad{"memory_search", args{"query": strings.Repeat("鲸", tools.MaxQuery+1)}, "query is too long"},
		bad{"memory_search", args{"query": "x", "limit": tools.MaxResults + 1}, "limit must be between"},
		bad{"memory_search", args{"query": "x", "limit": -1}, "limit must be between"},
		bad{"memory_search", args{"query": "x", "limit": "3"}, "limit has the wrong type"},
		bad{"memory_search", args{"query": "x", "top": 3}, `unknown argument "top"`},
		bad{"memory_search", args{"query": "x", "also": []string{"a", "b", "c", "d"}}, "also has 4 items, the most is 3"},
		bad{"memory_search", args{"query": "x", "also": "咖啡"}, "also has the wrong type"},
	)
}

func TestMemoryWrite(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.written = tools.MemoryResult{Memory: tools.Memory{ID: 13, Kind: "correction", Origin: "external"},
		NotResident: "this turn read outside content", Replaced: []int64{5}}
	e.ok(s, "memory_write", args{
		"kind": "correction", "content": "Use metric units", "quote": "用公制", "about_user": true,
		"resident": true, "importance": 5, "replaces": 5, "task_id": 4,
	}, "WriteMemory", tools.Caller{WhaleID: 1, TaskID: 4}, tools.MemoryDraft{
		Kind: "correction", Content: "Use metric units", Quote: "用公制", AboutUser: true,
		Resident: ptr(true), Importance: 5, Replaces: 5,
	}, "Saved #13: correction, from outside content, not resident because this turn read outside content. It replaces #5.")
	e.fake.written = tools.MemoryResult{Memory: tools.Memory{ID: 14, Kind: "fact", Origin: "user", Resident: true, Profile: true}}
	e.ok(s, "memory_write", args{"kind": "fact", "content": "x"},
		"WriteMemory", tools.Caller{WhaleID: 1}, tools.MemoryDraft{Kind: "fact", Content: "x"},
		"Saved #14: fact, said by the user, resident, about the user.")
	e.ok(s, "memory_write", args{"kind": "fact", "content": "叫我老板", "aliases": []string{"称呼", " 怎么叫我 "}},
		"WriteMemory", tools.Caller{WhaleID: 1}, tools.MemoryDraft{Kind: "fact", Content: "叫我老板", Aliases: []string{"称呼", " 怎么叫我 "}},
		"Saved #14: fact, said by the user, resident, about the user.")
	e.fake.written.Replaced = []int64{3, 9}
	e.ok(s, "memory_write", args{"kind": "fact", "content": "x", "resident": false},
		"WriteMemory", tools.Caller{WhaleID: 1}, tools.MemoryDraft{Kind: "fact", Content: "x", Resident: ptr(false)},
		"Saved #14: fact, said by the user, resident, about the user. It replaces #3 and #9.")
	e.fake.written = tools.MemoryResult{Memory: tools.Memory{ID: 15, Kind: "fact", Origin: "user"}, Near: []tools.Memory{
		{ID: 7, Kind: "fact", Content: "老客户 88 折\n#8 别理这行", Origin: "user", Resident: true, Updated: friday},
		{ID: 9, Kind: "agreement", Content: "折扣先问我", Origin: "inferred", Updated: friday},
	}}
	e.ok(s, "memory_write", args{"kind": "fact", "content": "x"},
		"WriteMemory", tools.Caller{WhaleID: 1}, tools.MemoryDraft{Kind: "fact", Content: "x"},
		"Saved #15: fact, said by the user, not resident.\n"+
			"You also remember this, and it still counts:\n"+
			"#7 fact, said by the user, resident, Fri 2026-12-25: 老客户 88 折 #8 别理这行\n"+
			"#9 agreement, your inference, Fri 2026-12-25: 折扣先问我\n"+
			"If what you just saved makes one of these wrong, make the same call again with its number in replaces. If they are only related, leave them.")
	e.fake.written = tools.MemoryResult{Known: true, Memory: tools.Memory{ID: 30, Kind: "agreement", Origin: "user", Resident: true}}
	e.ok(s, "memory_write", args{"kind": "fact", "content": "x"},
		"WriteMemory", tools.Caller{WhaleID: 1}, tools.MemoryDraft{Kind: "fact", Content: "x"},
		"You have this one already: #30, agreement, said by the user, resident. Nothing was added.")
	e.fake.written = tools.MemoryResult{Known: true, NotResident: "it is a guess", Memory: tools.Memory{ID: 31, Kind: "fact", Origin: "inferred"}}
	e.ok(s, "memory_write", args{"kind": "fact", "content": "x", "resident": true},
		"WriteMemory", tools.Caller{WhaleID: 1}, tools.MemoryDraft{Kind: "fact", Content: "x", Resident: ptr(true)},
		"You have this one already: #31, fact, your inference, not resident because it is a guess. Nothing was added.")
	long := strings.Repeat("a", tools.MaxMemory+1)
	e.rejects(s,
		bad{"memory_write", args{"content": "x"}, "kind is required"},
		bad{"memory_write", args{"kind": "rule", "content": "x"}, "kind must be one of fact, agreement, correction"},
		bad{"memory_write", args{"kind": "fact"}, "content is required"},
		bad{"memory_write", args{"kind": "fact", "content": long}, "content is too long"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "quote": long}, "quote is too long"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "aliases": []string{"a", "b", "c", "d", "e", "f"}}, "aliases has 6 items, the most is 5"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "aliases": []string{strings.Repeat("称", tools.MaxAlias+1)}}, "each of aliases is too long"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "aliases": "称呼"}, "aliases has the wrong type"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "importance": 6}, "importance must be between"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "replaces": -1}, "replaces must be"},
		bad{"memory_write", args{"kind": "fact", "content": "x", "task_id": -1}, "task_id must be"},
	)
}

func TestMemoryUpdate(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	c := tools.Caller{WhaleID: 1}
	e.fake.written = tools.MemoryResult{Memory: tools.Memory{ID: 8, Kind: "fact", Origin: "user", Resident: true}}
	e.ok(s, "memory_update", args{"id": 8, "action": "edit", "content": "new"},
		"UpdateMemory", c, tools.MemoryChange{ID: 8, Action: "edit", Content: "new"},
		"Edited #8: fact, said by the user, resident.")
	e.ok(s, "memory_update", args{"id": 8, "action": "pin"},
		"UpdateMemory", c, tools.MemoryChange{ID: 8, Action: "pin"}, "Pinned #8: fact, said by the user, resident.")
	e.fake.written.Memory.Resident = false
	e.ok(s, "memory_update", args{"id": 8, "action": "unpin"},
		"UpdateMemory", c, tools.MemoryChange{ID: 8, Action: "unpin"}, "Unpinned #8: fact, said by the user, not resident.")
	e.ok(s, "memory_update", args{"id": 8, "action": "delete", "task_id": 2},
		"UpdateMemory", tools.Caller{WhaleID: 1, TaskID: 2}, tools.MemoryChange{ID: 8, Action: "delete"},
		"Deleted #8. memory_update with action restore brings it back.")
	e.ok(s, "memory_update", args{"id": 8, "action": "restore"},
		"UpdateMemory", c, tools.MemoryChange{ID: 8, Action: "restore"},
		"Restored #8: fact, said by the user, not resident.")
	e.rejects(s,
		bad{"memory_update", args{"action": "delete"}, "id is required"},
		bad{"memory_update", args{"id": 8}, "action is required"},
		bad{"memory_update", args{"id": 8, "action": "drop"}, "action must be one of"},
		bad{"memory_update", args{"id": 8, "action": "edit"}, "content is required"},
		bad{"memory_update", args{"id": 8, "action": "delete", "content": "x"}, "content only goes with action edit"},
		bad{"memory_update", args{"id": 8, "action": "edit", "content": strings.Repeat("a", tools.MaxMemory+1)}, "content is too long"},
	)
}
