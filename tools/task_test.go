package tools_test

import (
	"strings"
	"testing"

	"github.com/liustack/mywhale/tools"
)

func TestTaskStart(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.task = tools.Task{ID: 6, Title: "Sort photos", Phase: "running"}
	e.ok(s, "task_start", args{"title": "Sort photos", "brief": "Sort /p by date", "folder": "/p", "token_limit": 90000},
		"StartTask", tools.Caller{WhaleID: 1},
		tools.NewTask{Title: "Sort photos", Brief: "Sort /p by date", Folder: "/p", TokenLimit: 90000},
		"Started long task #6. The result comes back on its own, do not wait for it or start it again.")
	e.ok(s, "task_start", args{"title": "Fix signup", "brief": "b", "folder": "/code", "parallel": true},
		"StartTask", tools.Caller{WhaleID: 1}, tools.NewTask{Title: "Fix signup", Brief: "b", Folder: "/code", Parallel: true},
		"Started long task #6. The result comes back on its own, do not wait for it or start it again.")
	e.ok(s, "task_start", args{"title": "Draft", "brief": "b", "wake_me": true},
		"StartTask", tools.Caller{WhaleID: 1}, tools.NewTask{Title: "Draft", Brief: "b", WakeMe: true},
		"Started long task #6. You are woken as soon as it ends, with no word of the user: do not wait for it or start it again.")
	long := func(n int) string { return strings.Repeat("a", n+1) }
	e.ok(s, "task_start", args{"title": "Sort photos", "brief": "b", "memory_id": 12},
		"StartTask", tools.Caller{WhaleID: 1}, tools.NewTask{Title: "Sort photos", Brief: "b", MemoryID: 12},
		"Started long task #6. The result comes back on its own, do not wait for it or start it again.")
	e.rejects(s,
		bad{"task_start", args{"brief": "b"}, "title is required"},
		bad{"task_start", args{"title": "t"}, "brief is required"},
		bad{"task_start", args{"title": long(tools.MaxTitle), "brief": "b"}, "title is too long"},
		bad{"task_start", args{"title": "t", "brief": long(tools.MaxBrief)}, "brief is too long"},
		bad{"task_start", args{"title": "t", "brief": "b", "folder": "~/p"}, "folder must be an absolute path"},
		bad{"task_start", args{"title": "t", "brief": "b", "token_limit": -1}, "token_limit must be"},
		bad{"task_start", args{"title": "t", "brief": "b", "token_limit": 20000}, "even a small task spends"},
		bad{"task_start", args{"title": "t", "brief": "b", "parallel": true}, "parallel needs a folder"},
		bad{"task_start", args{"title": "t", "brief": "b", "memory_id": -1}, "memory_id must be"},
	)
}

func TestTaskList(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.tasks = []tools.Task{
		{ID: 6, Title: "Sort photos", Phase: "running", Tokens: 1200},
		{ID: 5, Title: "Report", Phase: "claimed", Tokens: 40, Summary: "wrote\nit", Folder: "/Users/me/Reports", Files: []string{"/Users/me/Reports/march.pdf", "/Users/me/Reports/notes.md"}},
		{ID: 4, Title: "Deck", Phase: "awaiting_approval", Folder: "/Users/Shared/mywhale/x/whales/1/tasks/4"},
	}
	e.ok(s, "task_list", args{}, "ListTasks", tools.Caller{WhaleID: 1}, nil,
		"#6 running, 1200 tokens: Sort photos\n"+
			"#5 said done but not checked, 40 tokens: Report. wrote it\n"+
			"  worked in /Users/me/Reports, handed in /Users/me/Reports/march.pdf, /Users/me/Reports/notes.md\n"+
			"#4 awaiting approval, 0 tokens: Deck\n"+
			"  worked in /Users/Shared/mywhale/x/whales/1/tasks/4")
	e.fake.tasks = nil
	e.ok(s, "task_list", args{}, "ListTasks", tools.Caller{WhaleID: 1}, nil, "You have no long tasks.")
}

func TestTaskProgress(t *testing.T) {
	e := newEnv(t)
	s := e.task(1)
	e.ok(s, "task_progress", args{"task_id": 6, "note": "half way"},
		"ReportProgress", tools.Caller{WhaleID: 1, TaskID: 6}, "half way", "Noted on the card.")
	e.rejects(s,
		bad{"task_progress", args{"note": "x"}, "task_id is required"},
		bad{"task_progress", args{"task_id": 6}, "note is required"},
		bad{"task_progress", args{"task_id": 6, "note": strings.Repeat("a", tools.MaxProgress+1)}, "note is too long"},
	)
}

func TestTaskFinish(t *testing.T) {
	e := newEnv(t)
	s := e.task(1)
	c := tools.Caller{WhaleID: 1, TaskID: 6}
	e.fake.task = tools.Task{ID: 6, Phase: "verified"}
	e.ok(s, "task_finish", args{"task_id": 6, "summary": "Built it", "evidence": []args{
		{"kind": "file", "path": "/out/a.pdf"},
		{"kind": "command", "command": "go test", "output": "ok"},
		{"kind": "link", "url": "https://example.com/pr/1"},
	}}, "FinishTask", c, tools.TaskFinish{Summary: "Built it", Evidence: []tools.Evidence{
		{Kind: "file", Path: "/out/a.pdf"},
		{Kind: "command", Command: "go test", Output: "ok"},
		{Kind: "link", URL: "https://example.com/pr/1"},
	}}, "Task #6 is closed as done and checked.")
	e.fake.task = tools.Task{ID: 6, Phase: "claimed", Problems: []string{"/out/a.pdf was not changed during the task"}}
	e.ok(s, "task_finish", args{"task_id": 6, "summary": "Built it"},
		"FinishTask", c, tools.TaskFinish{Summary: "Built it"},
		"Task #6 is closed as said done but not checked. Evidence that did not count: /out/a.pdf was not changed during the task.")
	e.fake.task = tools.Task{ID: 6, Phase: "failed"}
	e.ok(s, "task_finish", args{"task_id": 6, "summary": "No access", "failed": true},
		"FinishTask", c, tools.TaskFinish{Summary: "No access", Failed: true}, "Task #6 is closed as failed.")

	with := func(ev args) args { return args{"task_id": 6, "summary": "s", "evidence": []args{ev}} }
	long := func(n int) string { return strings.Repeat("a", n+1) }
	e.rejects(s,
		bad{"task_finish", args{"summary": "s"}, "task_id is required"},
		bad{"task_finish", args{"task_id": 6}, "summary is required"},
		bad{"task_finish", args{"task_id": 6, "summary": long(tools.MaxSummary)}, "summary is too long"},
		bad{"task_finish", args{"task_id": 6, "summary": "s", "evidence": make([]args, tools.MaxEvidence+1)}, "at most"},
		bad{"task_finish", with(args{}), "evidence 1: kind is required"},
		bad{"task_finish", with(args{"kind": "photo"}), "evidence 1: kind must be one of"},
		bad{"task_finish", with(args{"kind": "file"}), "evidence 1: path is required"},
		bad{"task_finish", with(args{"kind": "file", "path": "a.pdf"}), "evidence 1: path must be an absolute path"},
		bad{"task_finish", with(args{"kind": "command", "output": "ok"}), "evidence 1: command is required"},
		bad{"task_finish", with(args{"kind": "command", "command": "ls"}), "evidence 1: output is required"},
		bad{"task_finish", with(args{"kind": "command", "command": long(tools.MaxCommand), "output": "o"}), "command is too long"},
		bad{"task_finish", with(args{"kind": "command", "command": "c", "output": long(tools.MaxExcerpt)}), "output is too long"},
		bad{"task_finish", with(args{"kind": "link"}), "evidence 1: url is required"},
		bad{"task_finish", with(args{"kind": "link", "url": "example.com"}), "evidence 1: url must start with http"},
		bad{"task_finish", with(args{"kind": "link", "url": "https://" + long(tools.MaxURL)}), "url is too long"},
	)
}

func TestTaskContinue(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.fake.task = tools.Task{ID: 6, Title: "Sort photos", Phase: "running"}
	e.ok(s, "task_continue", args{"id": 6, "brief": "Sort the new ones too"},
		"WakeTask", tools.Caller{WhaleID: 1}, tools.TaskWake{ID: 6, Brief: "Sort the new ones too"},
		"Long task #6 goes on. The result comes back on its own, do not wait for it or start it again.")
	e.rejects(s,
		bad{"task_continue", args{"brief": "b"}, "id is required"},
		bad{"task_continue", args{"id": 6}, "brief is required"},
		bad{"task_continue", args{"id": 6, "brief": strings.Repeat("a", tools.MaxBrief+1)}, "brief is too long"},
	)
}

func TestTaskStop(t *testing.T) {
	e := newEnv(t)
	s := e.kit(1)
	e.ok(s, "task_stop", args{"id": 6}, "StopTask", tools.Caller{WhaleID: 1}, int64(6),
		"Long task #6 is being stopped. Its line in the chat says so once everything it started has ended.")
	e.fake.ended = "verified"
	e.ok(s, "task_stop", args{"id": 6}, "StopTask", tools.Caller{WhaleID: 1}, int64(6),
		"Long task #6 had already ended, as done and checked, so there was nothing to stop.")
	e.rejects(s, bad{"task_stop", args{}, "id is required"})
}

// A task is told what is wrong with the pages it changed, and stays open.
func TestTaskFinishWithPagesToFix(t *testing.T) {
	e := newEnv(t)
	s := e.task(1)
	e.fake.err = tools.PagesFirst{{Path: "/p/菜单.html", Errors: []tools.PageError{{File: "菜单.html", Line: 3, Text: "ReferenceError: x"}}}}
	got, isErr := invoke(t, s, "task_finish", args{"task_id": 6, "summary": "s"})
	want := "Task #6 is not closed. The app opened the web pages this task changed, and they have problems. Fix them, then call task_finish again:\n" +
		"/p/菜单.html:\n- 菜单.html, line 3: ReferenceError: x. Nothing caught this. Fix it there."
	if !isErr || got != want {
		t.Errorf("got error=%v\n%s\nwant\n%s", isErr, got, want)
	}
}

func TestStayQuiet(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.ok(s, "stay_quiet", args{"reason": "nothing_to_add"}, "StayQuiet", tools.Caller{WhaleID: 1}, tools.Quiet("nothing_to_add"),
		"Noted. Nothing more of this turn is shown to the user: end it now.")
	e.rejects(s,
		bad{"stay_quiet", args{}, "reason is required"},
		bad{"stay_quiet", args{"reason": "bored"}, "reason must be one of"},
	)
}

func TestTaskAnswer(t *testing.T) {
	e := newEnv(t)
	s := e.session(1)
	e.ok(s, "task_answer", args{"answer": "新模板"}, "AnswerTask", tools.Caller{WhaleID: 1}, tools.TaskAnswer{Answer: "新模板"},
		"The task has your answer. End this turn now, without a word.")
	e.ok(s, "task_answer", args{"for_user": true}, "AnswerTask", tools.Caller{WhaleID: 1}, tools.TaskAnswer{ForUser: true},
		"The user is asked. End this turn now, without a word.")
	e.ok(s, "task_answer", args{"for_user": true, "known": "去年那笔算的公司"}, "AnswerTask", tools.Caller{WhaleID: 1}, tools.TaskAnswer{ForUser: true, Known: "去年那笔算的公司"},
		"The user is asked, with your line on the card. End this turn now, without a word.")
	e.rejects(s,
		bad{"task_answer", args{}, "answer is required"},
		bad{"task_answer", args{"answer": "新模板", "known": "去年那笔算的公司"}, "known is only for for_user"},
	)
}
