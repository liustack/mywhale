package tools_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

func TestWhaleList(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.whales = []tools.Whale{{ID: 1, Name: "Main", Duty: "anything"}, {ID: 2, Name: "Research", Duty: "reads\npapers"}}
	e.ok(s, "whale_list", args{}, "ListWhales", tools.Caller{WhaleID: 1}, nil,
		"#1 Main (you): anything\n#2 Research: reads papers")
}

func TestWhaleAsk(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.ok(s, "whale_ask", args{"whale_id": 2, "message": "Find the paper"},
		"AskWhale", tools.Caller{WhaleID: 1}, tools.Ask{WhaleID: 2, Message: "Find the paper"},
		"Sent to whale #2. Its reply will come to you later, do not wait or send it again.")
	e.ok(s, "whale_ask", args{"whale_id": 2, "message": "Find the paper", "memory_id": 12},
		"AskWhale", tools.Caller{WhaleID: 1}, tools.Ask{WhaleID: 2, Message: "Find the paper", MemoryID: 12},
		"Sent to whale #2. Its reply will come to you later, do not wait or send it again.")
	e.ok(s, "whale_ask", args{"whale_id": 2, "message": "the rent is paid", "forward": true},
		"AskWhale", tools.Caller{WhaleID: 1}, tools.Ask{WhaleID: 2, Message: "the rent is paid", Forward: true},
		"Forwarded to whale #2. It answers the user in its own chat, and nothing comes back to you. "+
			"Now tell the user in one plain sentence that this belongs to that whale's goal, naming the goal, and that you forwarded it there. Say nothing more about it.")
	e.rejects(s,
		bad{"whale_ask", args{"message": "m"}, "whale_id is required"},
		bad{"whale_ask", args{"whale_id": 1, "message": "m"}, "that is you"},
		bad{"whale_ask", args{"whale_id": 2}, "message is required"},
		bad{"whale_ask", args{"whale_id": 2, "message": strings.Repeat("a", tools.MaxAsk+1)}, "message is too long"},
	)
}

func TestWhalePropose(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	e.ok(s, "whale_propose", args{"codename": "Books", "duty": "Keeps the accounts", "message": "Go over March"},
		"ProposeWhale", tools.Caller{WhaleID: 1}, tools.Proposal{Name: "Books", Duty: "Keeps the accounts", Message: "Go over March"},
		"The user sees a card. The whale is created only if they agree.")
	e.rejects(s,
		bad{"whale_propose", args{"duty": "d"}, "codename is required"},
		bad{"whale_propose", args{"codename": "n"}, "duty is required"},
		bad{"whale_propose", args{"codename": "n", "duty": "d"}, "message is required"},
		bad{"whale_propose", args{"codename": strings.Repeat("a", tools.MaxName+1), "duty": "d"}, "codename is too long"},
		bad{"whale_propose", args{"codename": strings.Repeat("东", tools.MaxName/2+1), "duty": "d", "message": "m"}, "codename is too long: 22 columns, the limit is 20"},
		bad{"whale_propose", args{"codename": "n", "duty": strings.Repeat("a", tools.MaxDuty+1)}, "duty is too long"},
	)
}

func TestPresent(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.ok(s, "present", args{"paths": []string{"/out/a.pdf", "/out/b.png"}, "note": "Done", "task_id": 3},
		"Present", tools.Caller{WhaleID: 1, TaskID: 3},
		tools.Delivery{Paths: []string{"/out/a.pdf", "/out/b.png"}, Note: "Done"},
		"Shown to the user as file cards.")
	many := make([]string, tools.MaxFiles+1)
	e.rejects(s,
		bad{"present", args{"note": "n"}, "paths is required"},
		bad{"present", args{"paths": []string{}, "note": "n"}, "paths is required"},
		bad{"present", args{"paths": many, "note": "n"}, "at most"},
		bad{"present", args{"paths": []string{"a.pdf"}, "note": "n"}, "must be an absolute path"},
		bad{"present", args{"paths": []string{""}, "note": "n"}, "paths 1 is required"},
		bad{"present", args{"paths": []string{"/a"}}, "note is required"},
		bad{"present", args{"paths": []string{"/a"}, "note": strings.Repeat("a", tools.MaxNote+1)}, "note is too long"},
	)
}

func TestFolderRequest(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.ok(s, "folder_request", args{"path": "/Users/u/Photos", "reason": "to sort them"},
		"RequestFolder", tools.Caller{WhaleID: 1}, tools.FolderRequest{Path: "/Users/u/Photos", Reason: "to sort them"},
		"The user sees a card. You will be told what they decide, do not try the folder before that.")
	e.rejects(s,
		bad{"folder_request", args{"reason": "r"}, "path is required"},
		bad{"folder_request", args{"path": "Photos", "reason": "r"}, "path must be an absolute path"},
		bad{"folder_request", args{"path": "/" + strings.Repeat("a", tools.MaxPath), "reason": "r"}, "path is too long"},
		bad{"folder_request", args{"path": "/a"}, "reason is required"},
		bad{"folder_request", args{"path": "/a", "reason": strings.Repeat("a", tools.MaxReason+1)}, "reason is too long"},
	)
}

func TestWhaleTakeOn(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	c := tools.Caller{WhaleID: 1}
	e.fake.self = tools.Self{Name: "Tokyo Trip"}
	const seen = " The user sees that in the chat, so go on without mentioning it."
	e.ok(s, "whale_take_on", args{"codename": "Tokyo Trip", "duty": "Five days in March"},
		"TakeOn", c, tools.Matter{Name: "Tokyo Trip", Duty: "Five days in March"},
		"The codename is Tokyo Trip now, and the goal is written down."+seen)
	e.ok(s, "whale_take_on", args{"codename": "Tokyo Trip", "quote": "call it Tokyo Trip"},
		"TakeOn", c, tools.Matter{Name: "Tokyo Trip", Quote: "call it Tokyo Trip"}, "The codename is Tokyo Trip now."+seen)
	e.ok(s, "whale_take_on", args{"duty": "Osaka", "quote": "make it Osaka", "task_id": 3},
		"TakeOn", tools.Caller{WhaleID: 1, TaskID: 3}, tools.Matter{Duty: "Osaka", Quote: "make it Osaka"}, "The goal is written down."+seen)
	e.fake.self = tools.Self{Name: "Blue", NameKept: true}
	e.ok(s, "whale_take_on", args{"codename": "Tokyo Trip", "duty": "Five days in March"},
		"TakeOn", c, tools.Matter{Name: "Tokyo Trip", Duty: "Five days in March"},
		"The goal is written down. The codename stays Blue, as the user chose it themselves."+seen)
	e.fake.self = tools.Self{Name: "Tokyo Trip"}
	e.ok(s, "whale_take_on", args{"codename": "Tokyo Trip", "duty": "Five days in March", "kind": "user_says"},
		"TakeOn", c, tools.Matter{Name: "Tokyo Trip", Duty: "Five days in March", Kind: "user_says"},
		"The codename is Tokyo Trip now, and the goal is written down."+seen)
	e.ok(s, "whale_take_on", args{"kind": "evidence", "done_when": "  v1.4.0 is on the Releases page "},
		"TakeOn", c, tools.Matter{Kind: "evidence", DoneWhen: "v1.4.0 is on the Releases page"}, "How it counts is written down."+seen)
	e.rejects(s,
		bad{"whale_take_on", args{"quote": "q"}, "give what is to change"},
		bad{"whale_take_on", args{}, "give what is to change"},
		bad{"whale_take_on", args{"codename": strings.Repeat("a", tools.MaxName+1), "duty": "d"}, "codename is too long"},
		bad{"whale_take_on", args{"codename": strings.Repeat("东", tools.MaxName/2+1), "duty": "d"}, "codename is too long: 22 columns"},
		bad{"whale_take_on", args{"kind": "kpi"}, "kind must be one of evidence, user_says, keep"},
		bad{"whale_take_on", args{"done_when": strings.Repeat("a", tools.MaxDoneWhen+1)}, "done_when is too long"},
	)
}
