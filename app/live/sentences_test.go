package live

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/approval"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
)

var han = regexp.MustCompile(`\p{Han}`)

// later 是这一版还不认识的代号，以后的版本或者别处写进来的。
const later = "from_a_later_version"

// 引擎的每个代号都有自己的话，两种语言都是。引擎多了一个而这里没写，这条就红。
// 真遇到不认识的，照实说没见过，带上代号，不留空白，也不崩。
func TestEveryCodeOfTheEngineHasWords(t *testing.T) {
	one := engine.Spending{Limit: engine.LimitDay, Used: 60, Cap: 50, On: []engine.SpentOn{{What: engine.SpentWhale, Name: "Blue", Tokens: 60}}}
	kinds := map[string]func(code string) string{
		"NoticeKind": func(code string) string {
			return sentence(engine.Notice{Kind: engine.NoticeKind(code), Problem: engine.Offline, Title: "Report", Detail: "Report", Over: &one, Memory: &engine.MemoryChange{Op: "add", Content: "x"},
				Matter: &engine.Matter{Name: "Tokyo Trip"}})
		},
		"Problem": func(code string) string { return trouble(engine.Problem(code)) },
		"HandoffReason": func(code string) string {
			return whySilent(engine.Handoff{Reason: engine.HandoffReason(code), Problem: engine.Offline})
		},
		"LimitKind": func(code string) string { s := one; s.Limit = engine.LimitKind(code); return over(s) },
		"SpentWhat": func(code string) string {
			return spentPlace(engine.SpentOn{What: engine.SpentWhat(code), Name: "Blue"})
		},
		"NotificationKind": func(code string) string {
			about := engine.About{Whale: "Blue", Title: "Report", Over: &one}
			title, _ := (&Live{}).Banner(engine.Notification{Kind: engine.NotificationKind(code), About: []engine.About{about, about}})
			return title
		},
	}
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		for name, words := range kinds {
			seen := map[string]string{}
			for _, code := range enginetest.Codes(t, name) {
				got := words(code)
				if strings.TrimSpace(got) == "" || got == words(later) || strings.Contains(got, "("+code+")") || strings.Contains(got, "（"+code+"）") {
					t.Errorf("%s：%s %s 说成 %q", tag, name, code, got)
				}
				if tag == "en" && han.MatchString(got) {
					t.Errorf("%s %s 的英文里有汉字：%q", name, code, got)
				}
				if was := seen[got]; was != "" && name != "SpentWhat" && !(name == "HandoffReason" && was == "problem") {
					t.Errorf("%s：%s 的 %s 和 %s 说得一样：%q", tag, name, code, was, got)
				}
				seen[got] = code
			}
			if got := words(later); !strings.Contains(got, later) || got == later {
				t.Errorf("%s：不认识的 %s 说成 %q", tag, name, got)
			}
		}
		for what, got := range map[string]string{
			"结果":    came(engine.Outcome{Phase: later, Summary: "x"}),
			"证据":    doubts(engine.Outcome{Unproven: []engine.TaskEvidence{{Path: "a.md", Reason: later}}}),
			"改记忆":   sentence(engine.Notice{Kind: engine.NoticeMemory, Memory: &engine.MemoryChange{Op: later, Content: "x"}}),
			"自动化":   ranLine(engine.Run{Status: later}),
			"缺了内容的": sentence(engine.Notice{Kind: engine.NoticeOverLimit}) + later,
		} {
			if !strings.Contains(got, later) || got == later {
				t.Errorf("%s：不认识的%s说成 %q", tag, what, got)
			}
		}
	}
}

// 鲸鱼没出声的每一种理由都说得出来，两种语言都是，也不说成一样。
func TestEveryQuietHasWords(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		seen := map[string]string{}
		codes := enginetest.CodesOf(t, "tools", "Quiet")
		if len(codes) == 0 {
			t.Fatal("no reasons found")
		}
		for _, code := range codes {
			got := hushedFor(engine.Quiet(code))
			if strings.TrimSpace(got) == "" || strings.Contains(got, code) || tag == "en" && han.MatchString(got) || seen[got] != "" {
				t.Errorf("%s：%s 说成 %q", tag, code, got)
			}
			seen[got] = code
		}
		if got := hushedFor(later); !strings.Contains(got, later) {
			t.Errorf("%s：不认识的说成 %q", tag, got)
		}
	}
}

// 回头看那一次没出声的每一种理由都说得出来，和支线那一页的说法分开。
func TestEveryQuietOfAFollowUpHasWords(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		seen := map[string]string{}
		for _, code := range enginetest.CodesOf(t, "tools", "Quiet") {
			got := lookedQuietly(engine.Quiet(code))
			if strings.TrimSpace(got) == "" || strings.Contains(got, code) || tag == "en" && han.MatchString(got) || seen[got] != "" || got == hushedFor(engine.Quiet(code)) {
				t.Errorf("%s：%s 说成 %q", tag, code, got)
			}
			seen[got] = code
		}
		if got := lookedQuietly(later); !strings.Contains(got, later) {
			t.Errorf("%s：不认识的说成 %q", tag, got)
		}
	}
}

// 有结果等它接着做时在等什么，看不出来的每一种都说得出来，也不说成一样。在忙、在等你批准回答的看状态就知道，不另说。
func TestEveryDoorHasWords(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		seen := map[string]string{}
		codes := enginetest.Codes(t, "Door")
		if len(codes) == 0 {
			t.Fatal("no doors found")
		}
		for _, code := range codes {
			got := door(engine.Door(code))
			if d := engine.Door(code); d == engine.DoorBusy || d == engine.DoorCard {
				if got != "" {
					t.Errorf("%s：%s 说成 %q", tag, code, got)
				}
				continue
			}
			if strings.TrimSpace(got) == "" || tag == "en" && han.MatchString(got) || seen[got] != "" {
				t.Errorf("%s：%s 说成 %q", tag, code, got)
			}
			seen[got] = code
		}
	}
}

// 没放回去的每一种原因都说得出来，两种语言都是，也不说成一样。
func TestWhyAFileWasLeftHasWords(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		seen := map[string]string{}
		for _, code := range enginetest.CodesOf(t, "putback", "Why") {
			got := leftWhy(engine.WhyLeft(code), "Operation not permitted")
			if strings.TrimSpace(got) == "" || strings.Contains(got, "("+code+")") || strings.Contains(got, "（"+code+"）") || tag == "en" && han.MatchString(got) || seen[got] != "" {
				t.Errorf("%s：%s 说成 %q", tag, code, got)
			}
			seen[got] = code
		}
		if got := leftWhy(later, ""); !strings.Contains(got, later) || got == later {
			t.Errorf("%s：不认识的说成 %q", tag, got)
		}
	}
}

// 不能放回的时候说清为什么，被别的支线占着就说出是哪一条。
func TestWhyNothingWasPutBackIsSaid(t *testing.T) {
	for err, want := range map[error][2]string{
		engine.ErrTaskAtWork:                            {"这条支线还在干活，等它停了再放回。", "This thread is still working. Try again when it stops."},
		engine.ErrNothingKept:                           {"原来的已经不在了，放不回去。", "The originals are gone, so nothing can be put back."},
		engine.ErrFolderGone:                            {"文件夹不在原来的地方了，挪回去再试。", "The folder isn’t where it was. Move it back and try again."},
		engine.ErrNotLookedYet:                          {"还没看完这次改了哪些文件，过一会儿再试。", "Still looking at what this round changed. Try again in a moment."},
		error(&engine.FolderBusy{Task: 2, Title: "对账"}): {"支线「对账」正在改这个文件夹，等它做完再试。", "The thread “对账” is changing this folder. Try again when it’s done."},
	} {
		both(t, "放不回去", func() string { return plain(fmt.Errorf("x: %w", err)).Error() }, want[0], want[1])
	}
}

// both 在两种语言里各问一遍。
func both(t *testing.T, what string, ask func() string, zh, en string) {
	t.Helper()
	for tag, want := range map[string]string{"zh-Hans": zh, "en": en} {
		apptest.In(t, tag)
		if got := strings.ReplaceAll(ask(), "\u202f", " "); got != want {
			t.Errorf("%s，%s：是\n  %q\n应当是\n  %q", tag, what, got, want)
		}
	}
}

// 批准了会没掉什么，每一种都说得出，两种语言都是。一句里的名字多了只说头几个。
func TestWhatIsLostHasWords(t *testing.T) {
	one := func(kind approval.LostKind, targets ...string) engine.Loss {
		return engine.Loss{Things: []approval.Lost{{Kind: kind, Targets: targets}}}
	}
	unseen := func(kinds ...approval.LostKind) (l engine.Loss) {
		for _, k := range kinds {
			l.Things = append(l.Things, approval.Lost{Kind: k, Unseen: true})
		}
		return l
	}
	covered := map[approval.LostKind]bool{}
	for _, c := range []struct {
		loss   engine.Loss
		zh, en string
	}{
		{one(approval.LostFiles, "build"), "删掉 build", "Delete build"},
		{one(approval.LostFiles, "a", "b", "c", "d", "e"), "删掉 a、b、c 和另外 2 个", "Delete a, b, c and 2 more"},
		{one(approval.LostFiles), "删掉前一步找出来的文件", "Delete the files found by an earlier step"},
		{one(approval.LostFound, "a", "b"), "删掉 a、b 里找到的文件", "Delete files found in a, b"},
		{one(approval.LostFound, "."), "删掉这个文件夹里找到的文件", "Delete files found in this folder"},
		{one(approval.LostContent, "a.log"), "盖掉 a.log 里原来的内容", "Overwrite a.log"},
		{one(approval.LostContent), "盖掉前一步找出来的文件", "Overwrite the files found by an earlier step"},
		{one(approval.LostUntracked), "删掉 Git 没在管的文件", "Delete files that Git doesn’t track"},
		{one(approval.LostUntracked, "build/"), "删掉 Git 没在管的文件：build/", "Delete files that Git doesn’t track: build/"},
		{one(approval.LostChanges), "丢掉还没提交的改动", "Discard uncommitted changes"},
		{one(approval.LostChanges, "."), "丢掉还没提交的改动", "Discard uncommitted changes"},
		{one(approval.LostChanges, "a.md"), "丢掉还没提交的改动：a.md", "Discard uncommitted changes: a.md"},
		{one(approval.LostStash), "丢掉用 git stash 收起来的改动", "Discard changes put aside with git stash"},
		{one(approval.LostBranch, "old"), "删掉分支 old", "Delete the branch old"},
		{one(approval.LostBranch, "a", "b"), "删掉分支 a、b", "Delete the branches a, b"},
		{one(approval.LostBranch), "删掉前一步找出来的分支", "Delete the branches found by an earlier step"},
		{one(approval.LostRemote), "盖掉远端的提交", "Replace commits on the remote"},
		{one(approval.LostRemote, "main"), "盖掉远端的提交：main", "Replace commits on the remote: main"},
		{one(approval.LostRemoteBranch, "old"), "删掉远端的 old", "Delete old on the remote"},
		{one(approval.LostRemoteBranch), "删掉远端的分支", "Delete branches on the remote"},
		{one(later, "x"), "做一件收不回来的事", "Do something that can’t be undone"},
		{engine.Loss{Things: []approval.Lost{{Kind: approval.LostChanges}, {Kind: approval.LostUntracked}}},
			"丢掉还没提交的改动，删掉 Git 没在管的文件", "Discard uncommitted changes · Delete files that Git doesn’t track"},
		{engine.Loss{Things: []approval.Lost{{Kind: approval.LostFiles, Targets: []string{"build"}}}, More: true}, "删掉 build，可能还有别的", "Delete build, and maybe more"},
		{unseen(approval.LostFiles), "删掉一些文件，具体是哪些要看命令", "Delete some files, check the command for which ones"},
		{unseen(approval.LostContent), "盖掉一些文件里原来的内容，具体是哪些要看命令", "Overwrite some files, check the command for which ones"},
		{unseen(approval.LostUntracked), "删掉 Git 没在管的文件，具体是哪些要看命令", "Delete files that Git doesn’t track, check the command for which ones"},
		{unseen(approval.LostChanges), "丢掉还没提交的改动，具体是哪些要看命令", "Discard uncommitted changes, check the command for which ones"},
		{unseen(approval.LostBranch), "删掉一些分支，具体是哪些要看命令", "Delete some branches, check the command for which ones"},
		{unseen(approval.LostRemote), "盖掉远端的提交，具体是哪些要看命令", "Replace commits on the remote, check the command for which ones"},
		{engine.Loss{Things: []approval.Lost{{Kind: approval.LostEvent, Targets: []string{"牙医"}}}}, "从日历里删掉「牙医」", "Delete “牙医” from your calendar"},
		{engine.Loss{Things: []approval.Lost{{Kind: approval.LostSeries, Targets: []string{"周会"}}}}, "从日历里删掉「周会」和以后的每一次", "Delete “周会” and all later ones from your calendar"},
		{engine.Loss{Things: []approval.Lost{{Kind: approval.LostReminder, Targets: []string{"买牛奶"}}}}, "删掉提醒事项「买牛奶」", "Delete the reminder “买牛奶”"},
		{unseen(approval.LostRemoteBranch), "删掉远端的分支，具体是哪些要看命令", "Delete branches on the remote, check the command for which ones"},
		{unseen(approval.LostFiles, approval.LostChanges), "删掉一些文件，丢掉还没提交的改动，具体是哪些要看命令", "Delete some files · Discard uncommitted changes, check the command for which ones"},
		{engine.Loss{Things: []approval.Lost{{Kind: approval.LostFiles, Targets: []string{"build"}}, {Kind: approval.LostBranch, Unseen: true}}, More: true},
			"删掉 build，删掉一些分支，具体是哪些要看命令", "Delete build · Delete some branches, check the command for which ones"},
	} {
		covered[c.loss.Things[0].Kind] = true
		both(t, string(c.loss.Things[0].Kind), func() string { return losing(c.loss, func(s string) string { return s }) }, c.zh, c.en)
	}
	for _, kind := range approval.LostKinds {
		if !covered[kind] {
			t.Errorf("%s 没有自己的话", kind)
		}
	}
}

// 做没做成看的是阶段，不看话里有没有「没做成」。鲸鱼的话里就有这几个字的，也不会认错。
func TestHowATaskEndedIsReadFromItsPhase(t *testing.T) {
	bad := []engine.TaskEvidence{{Path: "a.md", Reason: task.ReasonMissing}}
	for _, c := range []struct {
		o      engine.Outcome
		kind   chat.NoticeKind
		zh, en string
	}{
		{engine.Outcome{Phase: task.Verified, Summary: "ok\nmore"}, chat.NoticeInfo, "「T」做完了，已核对：ok｜more", "“T” is done and checked: ok｜more"},
		{engine.Outcome{Phase: task.Claimed, Summary: "没做成 b"}, chat.NoticeInfo, "「T」它说做完了：没做成 b｜", "Says “T” is done: 没做成 b｜"},
		{engine.Outcome{Phase: task.Claimed, Summary: "ok", Unproven: bad}, chat.NoticeInfo, "「T」它说做完了：ok｜没核对上的：a.md（没找到这个文件）", "Says “T” is done: ok｜Not confirmed: a.md (The file isn’t there)"},
		{engine.Outcome{Phase: task.Claimed, Summary: "ok", Unproven: []engine.TaskEvidence{{Path: "a.pdf", Reason: task.ReasonEmpty}, {Path: "b.png", Reason: task.ReasonMismatch}}}, chat.NoticeInfo,
			"「T」它说做完了：ok｜没核对上的：a.pdf（文件是空的）、b.png（内容和后缀对不上）", "Says “T” is done: ok｜Not confirmed: a.pdf (The file is empty), b.png (Its contents don’t match its file type)"},
		{engine.Outcome{Phase: task.Failed, Summary: "no"}, chat.NoticeError, "「T」没做成：no｜", "“T” didn’t work out: no｜"},
		{engine.Outcome{Phase: task.Failed}, chat.NoticeError, "「T」没做成：没有说结果｜", "“T” didn’t work out: It didn’t say how it went｜"},
		{engine.Outcome{Phase: task.Stopped, Why: &engine.Notice{Kind: engine.NoticeStopped}}, chat.NoticeStopped, "「T」已停｜停之前还没动手", "“T” stopped｜It was stopped before it started"},
		{engine.Outcome{Phase: task.Interrupted, Why: &engine.Notice{Kind: engine.NoticeFailed, Problem: engine.Offline, Did: []string{"bash: ls"}}}, chat.NoticeError,
			"「T」没做完：网络断了｜在这之前：运行 ls", "“T”: Not finished: no internet connection｜Before that: Run ls"},
	} {
		c.o.Title = "T"
		both(t, string(c.o.Phase), func() string {
			var e chat.Entry
			if outcome(&e, c.o); e.Notice != c.kind {
				t.Errorf("%+v 画成了 %s", c.o, e.Notice)
			}
			return e.Text + "｜" + e.Detail
		}, c.zh, c.en)
	}
}

// 一次自动化错没错过、补没补、做没做起来，看的是记录，不从写好的句子里拆。
func TestARunIsReadFromItsRecord(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC)
	l := &Live{Config: Config{Now: func() time.Time { return now }}}
	due := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	over := &engine.Outcome{Phase: task.Interrupted, Why: &engine.Notice{Kind: engine.NoticeOverLimit, Over: &engine.Spending{Limit: engine.LimitDay, Used: 60, Cap: 50}}}
	for _, c := range []struct {
		r      engine.Run
		zh, en string
	}{
		{engine.Run{Status: routine.StatusRunning, Cause: routine.TriggerScheduled, TaskID: 1}, "task 自动化，到点了", "task Automation, on time"},
		{engine.Run{Status: routine.StatusRunning, Cause: routine.TriggerCatchUp, TaskID: 1, Missed: 3}, "task 自动化，错过了 4 次，只补 昨天 09:00 这一次", "task Automation, missed 4 times and run once · Yesterday 9:00 AM"},
		{engine.Run{Status: routine.StatusRunning, Cause: routine.TriggerCatchUp, TaskID: 1}, "task 自动化，晚了，补 昨天 09:00 这一次", "task Automation, running late · Yesterday 9:00 AM"},
		{engine.Run{Status: routine.StatusWaiting, Cause: routine.TriggerScheduled}, "info 早报：晚报", "info 早报：晚报"},
		{engine.Run{Status: routine.StatusSkippedOverlap}, "info 早报：晚报：上一次还没做完，昨天 09:00 这一次跳过了", "info 早报：晚报: Skipped because the previous run wasn’t done · Yesterday 9:00 AM"},
		{engine.Run{Status: routine.StatusSkippedExpired, Missed: 3}, "info 早报：晚报：错过了 4 次，过了期限，没有补", "info 早报：晚报: Missed 4 times and skipped because it was too late to run"},
		{engine.Run{Status: routine.StatusFailed, Outcome: &engine.Outcome{Phase: task.Failed, Summary: "no"}}, "error 早报：晚报：没做成：no", "error 早报：晚报: Didn’t work out: no"},
		{engine.Run{Status: routine.StatusOverCap, Outcome: over}, "error 早报：晚报：今天没人看着时的花费到上限了，先停下。用了 60 token，上限 50 token。花在：",
			"error 早报：晚报: Today’s limit for whales working on their own is reached, so work is on hold. Used 60 tokens (limit 50 tokens): "},
	} {
		c.r.Title, c.r.DueAt = "早报：晚报", due // 名字里带着冒号，也不会拆错
		both(t, string(c.r.Status), func() string {
			var e chat.Entry
			if l.ranBy(&e, c.r); e.Kind == chat.Task {
				return "task " + e.Text
			}
			return string(e.Notice) + " " + e.Text
		}, c.zh, c.en)
	}
	const rent, inbox = "交房租：3000", "/Users/me/合同"
	done, late := routine.StatusDone, routine.TriggerCatchUp
	for _, c := range []struct {
		r              engine.Run
		line, enLine   string // 对话里的那一条
		news, enNews   string // 通知
		small, enSmall string // 每次的记录
	}{
		{engine.Run{Status: done, Remind: rent}, "交房租：3000｜提醒 · 昨天 09:00", "交房租：3000｜Reminder · Yesterday 9:00 AM",
			"提醒 · 昨天 09:00：交房租：3000", "Reminder · Yesterday 9:00 AM: 交房租：3000", "提醒过了", "Reminded you"},
		{engine.Run{Status: done, Remind: rent, Cause: late}, "交房租：3000｜晚到的提醒 · 昨天 09:00", "交房租：3000｜Late reminder · Yesterday 9:00 AM",
			"晚到的提醒 · 昨天 09:00：交房租：3000", "Late reminder · Yesterday 9:00 AM: 交房租：3000", "晚了，补的这次。提醒过了", "Ran late. Reminded you"},
		{engine.Run{Status: done, Remind: rent, Cause: late, Missed: 2}, "交房租：3000｜提醒，错过了 3 次，只补最后这次 · 昨天 09:00", "交房租：3000｜Reminder, missed 3 times and shown once · Yesterday 9:00 AM",
			"提醒，错过了 3 次，只补最后这次 · 昨天 09:00：交房租：3000", "Reminder, missed 3 times and shown once · Yesterday 9:00 AM: 交房租：3000", "错过了 3 次，只补最后一次。提醒过了", "Missed 3 times, then run once. Reminded you"},
		{engine.Run{Status: done, Folder: inbox}, "「合同」里没等到新文件｜「房租」等到了最晚时间 · 昨天 09:00", "Nothing new came to “合同”｜Time is up for 房租 · Yesterday 9:00 AM",
			"房租：「合同」里没等到新文件", "房租: Nothing new came to “合同”", "到最晚时间也没等到文件", "No file came in time"},
	} {
		c.r.Title, c.r.DueAt = "房租", due
		what := c.r.Folder + string(c.r.Cause)
		both(t, "对话里 "+what, func() string {
			var e chat.Entry
			if l.ranBy(&e, c.r); e.Kind != chat.Notice || e.Notice != chat.NoticeReminder {
				t.Errorf("成了 %+v", e)
			}
			return e.Text + "｜" + e.Detail
		}, c.line, c.enLine)
		both(t, "通知 "+what, func() string {
			_, text := l.Banner(engine.Notification{Kind: engine.NotifyReminder, Whale: "小蓝", About: []engine.About{{Whale: "小蓝", Title: "房租", Told: &c.r}}})
			return text
		}, c.news, c.enNews)
		both(t, "记录里 "+what, func() string { return ranLine(c.r) }, c.small, c.enSmall)
	}
	for _, c := range []struct {
		r      engine.Run
		zh, en string
	}{
		{engine.Run{Status: routine.StatusWaiting}, "等着做", "About to run"},
		{engine.Run{Status: routine.StatusInterrupted}, "没做完就断了", "Cut off before it was done"},
		{engine.Run{Status: routine.StatusDone, Missed: 1, Outcome: &engine.Outcome{Phase: task.Verified, Summary: "ok"}}, "错过了 2 次，只补最后一次。做完了，已核对：ok", "Missed 2 times, then run once. Done and checked: ok"},
		{engine.Run{Status: routine.StatusDone, Outcome: &engine.Outcome{Summary: "它说做完了：晴"}}, "它说做完了：晴", "它说做完了：晴"}, // 早先存的整句
	} {
		both(t, "记录里的 "+string(c.r.Status), func() string { return ranLine(c.r) }, c.zh, c.en)
	}
}

// 选了哪几个是一个个比出来的，不从连成一句的话里拆：选项里自己带着顿号、逗号也认得。
func TestAnswersAreMatchedOneByOne(t *testing.T) {
	for _, tag := range apptest.Languages {
		apptest.In(t, tag)
		q := question(engine.Ask{Status: approval.Allowed, Multi: true, Choices: []engine.Choice{{Label: "A"}, {Label: "A、B"}, {Label: "B, C"}}, Answers: []string{"A、B", "B, C", "else"}})
		if !slices.Equal(q.Picked, []int{1, 2}) || q.Reply != "else" {
			t.Errorf("%s：选的是 %v，写的是 %q", tag, q.Picked, q.Reply)
		}
	}
}

// 每天隔一会儿一次的，不用再说「每天」。这靠的是 cron，不是比那两个字。
func TestSchedulesInBothLanguages(t *testing.T) {
	for expr, want := range map[string][2]string{
		"0 9 * * *":       {"每天 09:00", "Every day at 9:00 AM"},
		"0 9 * * 1,3":     {"每周一、三 09:00", "Every Mon, Wed at 9:00 AM"},
		"*/10 * * * *":    {"每 10 分钟", "Every 10 minutes"},
		"0 * * * *":       {"每小时整点", "Every hour, on the hour"},
		"0 * * * 1-5":     {"每个工作日 每小时整点", "Every weekday: Every hour, on the hour"},
		"0 9-17 * * *":    {"每天 09:00 到 17:00 每小时", "Every day: Hourly from 9:00 AM to 5:00 PM"},
		"30 9,17 * * 1-5": {"每个工作日 09:30、17:30", "Every weekday at 9:30 AM, 5:30 PM"},
		"0 8 1,15 * *":    {"每月 1、15 号 08:00", "Monthly on the 1st, 15th at 8:00 AM"},
		"0 8 1 3 *":       {"每年 3 月 1 日 08:00", "Every year on Mar 1 at 8:00 AM"},
		"0 25 * * *":      {"按「0 25 * * *」", "On the schedule “0 25 * * *”"},
	} {
		both(t, expr, func() string {
			return when(routines.Trigger{Cron: expr}, time.Date(2026, 12, 25, 10, 24, 0, 0, time.UTC))
		}, want[0], want[1])
	}
}

// 用户看得懂的错也跟着界面走，是说的时候才取字的。底下是什么错照样认得出。
func TestErrorsAreSaidInTheLanguageOfTheMoment(t *testing.T) {
	inner := errors.New("disk I/O error")
	err := plain(reading(locales.ReadChat, inner))
	both(t, "读不出来", err.Error, "读不出对话：disk I/O error", "Couldn’t read the chat: disk I/O error")
	if !errors.Is(err, inner) || !errors.Is(error(errNotText), errNotText) || errors.Is(errNotText, errNoReview) {
		t.Error("认不出底下是什么错")
	}
	both(t, "没准备好", plain(engine.ErrClosed).Error, "还没准备好，稍等一下再试。", "MyWhale isn’t ready yet. Try again in a moment.")
}

// 一步读写了哪几个文件，从工具的参数里认。相对的从鲸鱼的文件夹算起，不是对着文件做的就没有。
func TestFilesAStepTouched(t *testing.T) {
	for _, c := range []struct {
		tool, args string
		want       []string
	}{
		{"read", `{"file_path":"a.txt","offset":3}`, []string{"/w/1/a.txt"}},
		{"read_image", `{"file_path":"/x/b.png"}`, []string{"/x/b.png"}},
		{"write", `{"file_path":"../c.md","content":"c"}`, []string{"/w/c.md"}},
		{"edit", `{"file_path":"/x/d.md","old_string":"a","new_string":"b"}`, []string{"/x/d.md"}},
		{"apply_patch", `{"input":"*** Begin Patch\n*** Update File: e.md\n@@\n-a\n+b\n*** Add File: /x/f.md\n+c\n*** End Patch"}`, []string{"/w/1/e.md", "/x/f.md"}},
		{"read", `{"file_path":""}`, nil},
		{"read", `"不是一组参数"`, nil},
		{"bash", `{"command":"cat a.txt"}`, nil},
		{"mcp__notes__read", `{"file_path":"/x/g.md"}`, nil},
	} {
		if got := touched(c.tool, json.RawMessage(c.args), "/w/1"); !slices.Equal(got, c.want) {
			t.Errorf("%s %s：是 %q，期望 %q", c.tool, c.args, got, c.want)
		}
	}
}
