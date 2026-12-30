package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

func (s *Server) addTaskTools() {
	add(s, Standing, "task_start",
		"Hand a job to a separate run that works on its own while you stay free to talk with the user. "+
			"Use it for every change to files in a folder of the user, however small: give that folder, and the task works there. "+
			"Use it too for work that takes many steps or a long time, such as research, going through many files or building something. "+
			"Do quick things that change no files of the user yourself. "+
			"The one doing it cannot see this conversation, and in a folder of the user it does not have your memories either, so the brief must stand alone. "+
			"Returns at once. The result comes back to the chat later and you will be told.",
		object(props{
			"title": str("A short name for the card the user sees, in the user's language.", MaxTitle),
			"brief": str("Everything needed to do the job without having read the chat: the goal and why, inputs with absolute paths, "+
				"constraints and preferences of the user, and what counts as done.", MaxBrief),
			"folder": str("Absolute path of the folder of the user to change, one they gave you. The task works there, and may change files there and nowhere else. "+
				"Leave it out for anything else, also to have new files made: the task then starts in your own working folder, where your commands start, and may write there and in a folder of its own. So never give your working folder here.", MaxPath),
			"token_limit": number(fmt.Sprintf("Stop the task after this many tokens. Set it only if the user gave a budget or the job could run away. "+
				"Each step of a task reads its brief and its work so far again, so even a small one spends more than %d, and a smaller limit is refused.", MinTaskTokens)),
			"parallel": boolean("Only with folder. Tasks without a folder never wait for each other, so leave it out for them. " +
				"Work on a copy of folder, a git checkout on a branch of its own, if another task is changing folder now. " +
				"Set it only if the user asked for both at once, or the two jobs clearly touch different files. " +
				"Otherwise, and in a folder without git, the task waits until the other is done."),
			"wake_me": boolean("True when you are to do something yourself once it ends: check its result, take the next step, or tell the user. " +
				"You are woken at once with its result, whether or not the user is there. " +
				"Leave it out when the user is to look at the result first, or nothing at all is left to do after it, not even a check."),
			"memory_id": memoryArg(),
			"task_id":   taskArg(),
		}, "title", "brief"),
		func(ctx context.Context, c Caller, a struct {
			Title      string `json:"title"`
			Brief      string `json:"brief"`
			Folder     string `json:"folder"`
			TokenLimit int64  `json:"token_limit"`
			Parallel   bool   `json:"parallel"`
			WakeMe     bool   `json:"wake_me"`
			MemoryID   int64  `json:"memory_id"`
			inTask
		}) (string, error) {
			var v check
			v.text("title", &a.Title, MaxTitle, true)
			v.text("brief", &a.Brief, MaxBrief, true)
			v.path("folder", &a.Folder, false)
			v.optional("token_limit", a.TokenLimit)
			if a.TokenLimit > 0 && a.TokenLimit < MinTaskTokens {
				v.fail("token_limit %d stops the task before it is done: even a small task spends more than %d tokens. "+
					"Leave it out, or if the user named a budget this small, tell them the job does not fit in it.", a.TokenLimit, MinTaskTokens)
			}
			v.optional("memory_id", a.MemoryID)
			if a.Parallel && a.Folder == "" {
				v.fail("parallel needs a folder.")
			}
			if v.err != nil {
				return "", v.err
			}
			t, err := s.cfg.Backend.StartTask(ctx, c, NewTask{Title: a.Title, Brief: a.Brief, Folder: a.Folder, TokenLimit: a.TokenLimit, MemoryID: a.MemoryID, Parallel: a.Parallel, WakeMe: a.WakeMe})
			if err != nil {
				return "", err
			}
			if a.WakeMe {
				return fmt.Sprintf("Started long task #%d. You are woken as soon as it ends, with no word of the user: do not wait for it or start it again.", t.ID), nil
			}
			return fmt.Sprintf("Started long task #%d. The result comes back on its own, do not wait for it or start it again.", t.ID), nil
		})

	add(s, Standing, "stay_quiet",
		"Only in a turn the app began by itself, with no word of the user, as for a long task you follow that ended: tell the user nothing this time, and say why. "+
			"Call it instead of writing that there is nothing to say, and write nothing before it: words before it are shown to the user, words after it are not.",
		object(props{
			"reason": choice("nothing_to_add: it came out as it should, and there is no next step to tell of. "+
				"already_told: you told the user this before, or they are looking at it themselves. "+
				"asked_to_be_quiet: the user said not to tell them of such things. "+
				"holding: you wait for something else first, another long task you follow that is still at work, or a card the user has yet to decide.", QuietReasons),
		}, "reason"),
		func(ctx context.Context, c Caller, a struct {
			Reason string `json:"reason"`
		}) (string, error) {
			var v check
			v.oneOf("reason", a.Reason, QuietReasons)
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.StayQuiet(ctx, c, Quiet(a.Reason)); err != nil {
				return "", err
			}
			return "Noted. Nothing more of this turn is shown to the user: end it now.", nil
		})

	add(s, Standing, "task_answer",
		"Only in a turn the app began because one of your long tasks asks you something: answer it, once, and end the turn. "+
			"The user does not see this turn, and the task goes on with what you give here.",
		object(props{
			"answer": str("What the task is to go on with, in a sentence or two. Leave it out with for_user.", MaxAnswer),
			"for_user": boolean("true when only the user can say: their own choice or taste, whether to go ahead with something they have not asked for or agreed to, or what you do not know. " +
				"The user is asked then, and the task goes on with their answer."),
			"known": str("Only with for_user: one line for the user's card, of something you know that would help them decide, such as what they chose last time. "+
				"Not what the task should do, and not that only the user can say: the card says that already. Leave it out when you know nothing of use.", MaxAnswer),
		}),
		func(ctx context.Context, c Caller, a struct {
			Answer  string `json:"answer"`
			ForUser bool   `json:"for_user"`
			Known   string `json:"known"`
		}) (string, error) {
			var v check
			v.text("answer", &a.Answer, MaxAnswer, !a.ForUser)
			v.text("known", &a.Known, MaxAnswer, false)
			if a.Known != "" && !a.ForUser {
				v.fail("known is only for for_user: put what the task is to go on with in answer.")
			}
			if v.err != nil {
				return "", v.err
			}
			if a.ForUser {
				a.Answer = ""
			}
			if err := s.cfg.Backend.AnswerTask(ctx, c, TaskAnswer{Answer: a.Answer, ForUser: a.ForUser, Known: a.Known}); err != nil {
				return "", err
			}
			if a.ForUser && a.Known != "" {
				return "The user is asked, with your line on the card. End this turn now, without a word.", nil
			}
			if a.ForUser {
				return "The user is asked. End this turn now, without a word.", nil
			}
			return "The task has your answer. End this turn now, without a word.", nil
		})

	add(s, Standing, "task_continue",
		"Take one of your long tasks further. "+
			"One that is done you wake for more of the same job: a follow-up, a fix, the next part. "+
			"It goes on where it worked before, with what it did and said. "+
			"Use it instead of task_start when the new work is about what that task made, and start a new task for a different job. "+
			"One that was cut off goes on, and one at work is given what the user wants of it now, but only when the user has just asked for that. "+
			"Returns at once. The result comes back to the chat later and you will be told.",
		object(props{
			"id": number("Number of the task, from task_list or its result."),
			"brief": str("What is to be done now and what counts as done. The task does not see this conversation, "+
				"so give what the user asked for and anything new it needs to know.", MaxBrief),
			"task_id": taskArg(),
		}, "id", "brief"),
		func(ctx context.Context, c Caller, a struct {
			ID    int64  `json:"id"`
			Brief string `json:"brief"`
			inTask
		}) (string, error) {
			var v check
			v.id("id", a.ID)
			v.text("brief", &a.Brief, MaxBrief, true)
			if v.err != nil {
				return "", v.err
			}
			t, err := s.cfg.Backend.WakeTask(ctx, c, TaskWake{ID: a.ID, Brief: a.Brief})
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Long task #%d goes on. The result comes back on its own, do not wait for it or start it again.", t.ID), nil
		})

	add(s, OnDemand, "task_stop",
		"Use when the user asks you to stop one of your long tasks, or to give up one that was cut off.\n"+
			"It ends the task and every command it started. What it did so far stays where it is, and a stopped task cannot be woken again. "+
			"Only the user's own word counts: if they did not just ask for it, or it is not clear which task they mean, ask them first.",
		object(props{
			"id":      number("Number of the task, from task_list or its result."),
			"task_id": taskArg(),
		}, "id"),
		func(ctx context.Context, c Caller, a struct {
			ID int64 `json:"id"`
			inTask
		}) (string, error) {
			var v check
			v.id("id", a.ID)
			if v.err != nil {
				return "", v.err
			}
			ended, err := s.cfg.Backend.StopTask(ctx, c, a.ID)
			if err != nil {
				return "", err
			}
			if ended != "" {
				return fmt.Sprintf("Long task #%d had already ended, as %s, so there was nothing to stop.", a.ID, phase(ended)), nil
			}
			return fmt.Sprintf("Long task #%d is being stopped. Its line in the chat says so once everything it started has ended.", a.ID), nil
		})

	add(s, Standing, "task_list",
		"List your long tasks with where each one stands, what it has cost, its result, the folder it worked in and the files it handed in. "+
			"Use it when the user asks how something is going or where something a task made is, or before starting a job that may already be running. "+
			"Do not call it over and over to wait for a task.",
		object(props{}),
		func(ctx context.Context, c Caller, _ struct{}) (string, error) {
			tasks, err := s.cfg.Backend.ListTasks(ctx, c)
			if err != nil {
				return "", err
			}
			if len(tasks) == 0 {
				return "You have no long tasks.", nil
			}
			lines := make([]string, len(tasks))
			for i, t := range tasks {
				lines[i] = fmt.Sprintf("#%d %s, %d tokens: %s", t.ID, phase(t.Phase), t.Tokens, oneLine(t.Title))
				if t.Summary != "" {
					lines[i] = fmt.Sprintf("#%d %s, %d tokens: %s. %s", t.ID, phase(t.Phase), t.Tokens, sentence(t.Title), oneLine(t.Summary))
				}
				if t.Folder != "" {
					lines[i] += "\n  worked in " + oneLine(t.Folder)
					if len(t.Files) > 0 {
						lines[i] += ", handed in " + oneLine(strings.Join(t.Files, ", "))
					}
				}
			}
			return strings.Join(lines, "\n"), nil
		})

	add(s, Standing, "task_progress",
		"Only inside a long task: update the line on the task's card that tells the user where you are. "+
			"Call it when you reach a new stage, not after every step.",
		object(props{
			"task_id": number("The task number you were given."),
			"note":    str("One short sentence in the user's language about what you are doing now.", MaxProgress),
		}, "task_id", "note"),
		func(ctx context.Context, c Caller, a struct {
			Note string `json:"note"`
			inTask
		}) (string, error) {
			var v check
			v.id("task_id", c.TaskID)
			v.text("note", &a.Note, MaxProgress, true)
			if v.err != nil {
				return "", v.err
			}
			if err := s.cfg.Backend.ReportProgress(ctx, c, a.Note); err != nil {
				return "", err
			}
			return "Noted on the card.", nil
		})

	add(s, Standing, "task_finish",
		"Only inside a long task: close it. Call it once, as the last thing you do. "+
			"The app checks the evidence itself against the files on disk and the record of your tool calls. "+
			"Without evidence it can check, the task only shows to the user as \"it says it is done\". "+
			"If you could not do the job, set failed to true and say why. Never report as done something you did not see work.",
		object(props{
			"task_id": number("The task number you were given."),
			"summary": str("What came out of it, in the user's language: the result first, then anything left open.", MaxSummary),
			"failed":  boolean("true if the job could not be done."),
			"evidence": list("Proof of the result.", object(props{
				"kind": choice("file: something you created or changed during this task. command: a command you ran, such as a test, with what it printed. "+
					"link: a web page, which is shown but cannot be checked.", EvidenceKinds),
				"path":    str("For file: its absolute path.", MaxPath),
				"command": str("For command: the exact command you ran.", MaxCommand),
				"output":  str("For command: a short excerpt copied exactly from what it printed. The app looks for it in the real record.", MaxExcerpt),
				"url":     str("For link: the address, starting with http.", MaxURL),
			}, "kind"), MaxEvidence),
		}, "task_id", "summary"),
		func(ctx context.Context, c Caller, a struct {
			Summary  string     `json:"summary"`
			Failed   bool       `json:"failed"`
			Evidence []Evidence `json:"evidence"`
			inTask
		}) (string, error) {
			var v check
			v.id("task_id", c.TaskID)
			v.text("summary", &a.Summary, MaxSummary, true)
			if len(a.Evidence) > MaxEvidence {
				v.fail("give at most %d pieces of evidence.", MaxEvidence)
			}
			for i := range a.Evidence {
				v.evidence(fmt.Sprintf("evidence %d: ", i+1), &a.Evidence[i])
			}
			if v.err != nil {
				return "", v.err
			}
			t, err := s.cfg.Backend.FinishTask(ctx, c, TaskFinish{Summary: a.Summary, Failed: a.Failed, Evidence: a.Evidence})
			if fix, ok := errors.AsType[PagesFirst](err); ok {
				return "", Refusal(fix.text(c.TaskID))
			}
			if err != nil {
				return "", err
			}
			out := fmt.Sprintf("Task #%d is closed as %s.", t.ID, phase(t.Phase))
			if len(t.Problems) > 0 {
				out += " Evidence that did not count: " + sentence(strings.Join(t.Problems, ", ")) + "."
			}
			return out, nil
		})
}

func (c *check) evidence(at string, e *Evidence) {
	c.oneOf(at+"kind", e.Kind, EvidenceKinds)
	switch e.Kind {
	case "file":
		c.path(at+"path", &e.Path, true)
	case "command":
		c.text(at+"command", &e.Command, MaxCommand, true)
		c.text(at+"output", &e.Output, MaxExcerpt, true)
	case "link":
		c.text(at+"url", &e.URL, MaxURL, true)
		if !strings.HasPrefix(e.URL, "http://") && !strings.HasPrefix(e.URL, "https://") {
			c.fail("%surl must start with http:// or https://.", at)
		}
	}
}

func phase(p string) string {
	switch p {
	case "verified":
		return "done and checked"
	case "claimed":
		return "said done but not checked"
	}
	return strings.ReplaceAll(p, "_", " ")
}
