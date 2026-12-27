package live_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 打开日历，系统问你，你怎么答，页上就是什么样。你在系统设置里改了也看得出来。
func TestTheCalendarSwitch(t *testing.T) {
	run(t, func(r *rig) {
		one, other := r.NewWhale("小鲸", ""), r.NewWhale("阿白", "")
		sw, rack := r.sv.Diaries, r.sv.Connectors
		r.Diary.Allow(calendar.Unasked)
		r.Diary.Choose(calendar.Events, calendar.AddOnly)
		if u := sw.Diary(connectors.Calendar); u.On || !u.Supported || !u.Usable || u.Leave != connectors.LeaveLooking || u.Connector != 0 {
			t.Errorf("一开始 %+v", u)
		}
		r.must(sw.Set(connectors.Calendar, true))
		r.Sleep(3 * time.Second)
		u := sw.Diary(connectors.Calendar)
		if !u.On || u.Asking || u.Leave != connectors.LeaveAddOnly || sw.Diary(connectors.Reminders).On {
			t.Errorf("打开以后 %+v", u)
		}
		if c := rack.Connectors()[0]; c.Diary != connectors.Calendar || !c.Built() || c.Title != "日历" || c.Trial != connectors.Works || len(c.Tools) != 6 {
			t.Errorf("连接器是 %+v", c)
		}
		r.must(rack.SetForWhale(u.Connector, one, false))
		r.Sleep(3 * time.Second)
		if a, b := r.plug(one), r.plug(other); a.State != connectors.Off || b.State == connectors.Off {
			t.Errorf("关掉一头以后 %+v %+v", a, b)
		}
		stop := sw.Look(func() {})
		defer stop()
		r.Diary.Allow(calendar.All)
		r.Sleep(time.Minute)
		if u := sw.Diary(connectors.Calendar); u.Leave != connectors.LeaveAll {
			t.Errorf("在系统设置里改了，还是 %+v", u)
		}
	}, on("15.1"))
	run(t, func(r *rig) {
		if u := r.sv.Diaries.Diary(connectors.Calendar); u.Usable {
			t.Errorf("小程序不在还说能用 %+v", u)
		}
		if err := r.sv.Diaries.Set(connectors.Calendar, true); err == nil || err.Error() != "这会儿用不了日历和提醒事项" {
			t.Errorf("得到 %v", err)
		}
	}, on("27.3"), func(c *engine.Config) { c.Calendar = nil })
}

// diary 打开日历和提醒事项，让一头鲸鱼用其中一个工具，给回等着你定的那张卡片。
func (r *rig) diary(id int64, server, tool, args string) *approvals.Request {
	r.T.Helper()
	for _, d := range connectors.Kept {
		r.must(r.sv.Diaries.Set(d, true))
	}
	r.Sleep(3 * time.Second)
	r.Dsh.Play(id, func(t *enginetest.Turn) { t.Theirs(server, tool, args) })
	r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "去吧"}))
	r.Sleep(3 * time.Second)
	all := r.sv.Pending.Items()
	if len(all) != 1 || all[0].Request == nil {
		r.T.Fatalf("等着的是 %+v", all)
	}
	return all[0].Request
}

// facts 是卡片上的几行，照看到的写。
func facts(r *approvals.Request) (out []string) {
	for _, f := range r.Facts {
		line := f.Now
		if f.Changes {
			line = f.Was + " → " + f.Now
		}
		out = append(out, line)
	}
	return out
}

// 试运行里本来会怎么改日历，和卡片说的一样，编号和参数的原文也不露。
func TestATrialSaysPlainlyWhatItWouldDoToTheCalendar(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Diaries.Set(connectors.Calendar, true))
		r.Sleep(3 * time.Second)
		e := r.Diary.Add(calendar.Events, calendar.Entry{Title: "周会", Start: "2000-01-02T10:00", End: "2000-01-02T11:00"})
		b := r.sv.Routines
		made, err := b.Draft(id, routines.Spec{Title: "排日程", Prompt: "排日程", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
		r.must(err)
		r.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			t.Theirs("mac-calendar", "update_event", `{"id":"`+e.ID+`","start":"2000-01-03T15:00"}`)
			t.Theirs("mac-calendar", "delete_event", `{"id":"`+e.ID+`"}`)
			t.Say("排好了")
		})
		r.must(b.Try(made.ID))
		r.Sleep(time.Minute)
		x, err := b.Tried(made.ID)
		r.must(err)
		want := []routines.Deed{
			{What: "改日历里的「周会」", More: "时间：从 明天 10:00 到 11:00 改成 周一 15:00 到 16:00\n日历：Home"},
			{What: "从日历里删掉「周会」", More: "时间：明天 10:00 到 11:00\n日历：Home"},
		}
		if !slices.Equal(x.Asks, want) || len(x.Would) != 0 {
			t.Errorf("本来会做的是 %+v 和 %+v", x.Asks, x.Would)
		}
		if n := len(r.Diary.Entries(calendar.Events)); n != 1 {
			t.Errorf("日历里剩 %d 条", n)
		}
	})
}

// 要改日历之前，卡片用人话写清改的是哪一条、改成什么。编号和参数的原文一样都不露。删了收不回来的是红字。
func TestTheCardOfTheCalendarIsPlain(t *testing.T) {
	for _, c := range []struct {
		name, server, tool string
		args               func(r *rig) string
		title              string
		loses              bool
		facts              []string
	}{
		{"加", "mac-calendar", "create_event", func(*rig) string {
			return `{"title":"和小王吃饭","start":"2000-01-02T12:00","end":"2000-01-02T13:30","location":"静安寺","alerts":[30,0],"every":"week","until":"2001-02-01"}`
		}, "在日历里加「和小王吃饭」", false, []string{"明天 12:00 到 13:30", "Home", "每周一次，到 2001 年 2 月 1 日为止", "静安寺", "提前 30 分钟提醒、到点提醒"}},
		{"全天", "mac-calendar", "create_event", func(*rig) string {
			return `{"title":"出差","start":"2000-01-02","end":"2000-01-04","calendar":"Work"}`
		}, "在日历里加「出差」", false, []string{"明天到周二，全天", "Work"}},
		{"改", "mac-calendar", "update_event", func(r *rig) string {
			e := r.Diary.Add(calendar.Events, calendar.Entry{Title: "周会", Start: "2000-01-02T10:00", End: "2000-01-02T11:00", Repeats: true, People: 3, Notes: "带周报"})
			return `{"id":"` + e.ID + `","start":"2000-01-03T15:00","location":"三楼"}`
		}, "改日历里的「周会」", false, []string{"明天 10:00 到 11:00 → 周一 15:00 到 16:00", "Home", " → 三楼", "还请了 3 个人", "只动这一次，同一组别的不变"}},
		{"删", "mac-calendar", "delete_event", func(r *rig) string {
			e := r.Diary.Add(calendar.Events, calendar.Entry{Title: "周会", Start: "2000-01-02T10:00", End: "2000-01-02T11:00", Repeats: true, Notes: "带周报"})
			return `{"id":"` + e.ID + `","later":true}`
		}, "从日历里删掉「周会」和以后的每一次", true, []string{"明天 10:00 到 11:00", "Home", "带周报"}},
		{"加提醒", "mac-reminders", "create_reminder", func(*rig) string {
			return `{"title":"交房租","due":"2000-01-04T09:00","priority":"high","list":"Shopping"}`
		}, "加提醒事项「交房租」", false, []string{"周二 09:00", "Shopping", "优先级高"}},
		{"改提醒", "mac-reminders", "update_reminder", func(r *rig) string {
			e := r.Diary.Add(calendar.Reminders, calendar.Entry{Title: "交房租", Due: "2000-01-04"})
			return `{"id":"` + e.ID + `","title":"交房租和水费","due":""}`
		}, "改提醒事项「交房租」", false, []string{"交房租 → 交房租和水费", "周二 → ", "To do"}},
		{"勾掉", "mac-reminders", "complete_reminder", func(r *rig) string {
			e := r.Diary.Add(calendar.Reminders, calendar.Entry{Title: "交房租", Due: "2000-01-01", Repeats: true})
			return `{"id":"` + e.ID + `"}`
		}, "勾掉提醒事项「交房租」", false, []string{"今天", "To do", "它是重复的，下一次照常提醒"}},
		{"删提醒", "mac-reminders", "delete_reminder", func(r *rig) string {
			e := r.Diary.Add(calendar.Reminders, calendar.Entry{Title: "交房租", Repeats: true})
			return `{"id":"` + e.ID + `"}`
		}, "删掉提醒事项「交房租」", true, []string{"To do", "它是重复的，以后的也都没了"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			run(t, func(r *rig) {
				id := r.NewWhale("小鲸", "")
				q := r.diary(id, c.server, c.tool, c.args(r))
				if q.Title != c.title || q.Loses != c.loses || q.Raw != "" || q.Why != "" || !slices.Equal(facts(q), c.facts) {
					t.Errorf("标题「%s」，收不回来 %v，写着 %q，原文 %q", q.Title, q.Loses, facts(q), q.Raw)
				}
				r.must(r.sv.Desk.Approve(q.ID))
				r.Sleep(3 * time.Second)
				for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
					if e.Request != nil && (e.Request.Title != c.title || e.Request.Verdict != approvals.Approved) {
						t.Errorf("定了以后是 %+v", e.Request)
					}
					if e.Activity != nil {
						for _, s := range e.Activity.Steps {
							if strings.Contains(s.Object, "mac-") || strings.Contains(s.Object, "@") || strings.Contains(s.Object, c.tool) {
								t.Errorf("那一步写着「%s」", s.Object)
							}
						}
					}
				}
			}, on("27.3"))
		})
	}
}

// 你跟鲸鱼要日历，它关着：对话里一张卡片，什么都没替你打开。
func TestAskingForTheCalendarShowsTheWay(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("connector_offer", map[string]any{"which": "calendar"})
			t.Say("日历还关着，上面那张卡片带你去打开。")
		})
		r.send(id, "看看我明天的日程")
		var cards []connectors.Diary
		for _, e := range r.sv.Conversations.Entries(id, 0, 100) {
			if e.Connect != "" {
				cards = append(cards, e.Connect)
				if e.Text != "要用你的日历，得你在连接器里打开。" {
					t.Errorf("写着「%s」", e.Text)
				}
			}
		}
		if !slices.Equal(cards, []connectors.Diary{connectors.Calendar}) || r.sv.Diaries.Diary(connectors.Calendar).On {
			t.Errorf("卡片是 %v，开着 %v", cards, r.sv.Diaries.Diary(connectors.Calendar).On)
		}
	}, on("27.3"))
}
