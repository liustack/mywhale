package live_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/folders"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/notices"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/spending"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// board 是界面手里的支线列表：叫一声就重读一遍，和真的界面一样。
type board struct {
	r     *rig
	whale int64
	seen  []tasks.Phase // 头一件走过的阶段
}

func (r *rig) board(whale int64) *board {
	b := &board{r: r, whale: whale}
	r.sv.Tasks.Watch(func() { go b.look() }) // 订阅的函数不能回头调，所以转交出去
	r.Settle()
	return b
}

func (b *board) look() {
	b.r.mu.Lock()
	defer b.r.mu.Unlock()
	ts := b.r.sv.Tasks.Tasks(b.whale)
	if len(ts) == 0 {
		return
	}
	if p := ts[len(ts)-1].Phase; len(b.seen) == 0 || b.seen[len(b.seen)-1] != p {
		b.seen = append(b.seen, p)
	}
}

func (b *board) one() tasks.Task {
	b.r.T.Helper()
	ts := b.r.sv.Tasks.Tasks(b.whale)
	if len(ts) != 1 {
		b.r.T.Fatalf("有 %d 条支线", len(ts))
	}
	return ts[0]
}

// same 核对：跟着事件改出来的列表，和重开以后从头读的一模一样。
func (b *board) same() {
	b.r.T.Helper()
	b.r.Settle()
	was := b.r.sv.Tasks.Tasks(b.whale)
	b.r.live.Close()
	b.r.attach()
	if now := b.r.sv.Tasks.Tasks(b.whale); !reflect.DeepEqual(was, now) {
		b.r.T.Errorf("跟着事件改出来的是\n%+v\n重新读的是\n%+v", was, now)
	}
}

// 一条支线从头到尾：在做，等你批准，做完并核对过。每一步界面都看得到。
func TestTaskFromStartToEnd(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v, b := r.watch(id, 100), r.board(id)
		k := r.StartTask(id, "整理发票", func(t *enginetest.Turn) {
			t.Ours("task_progress", map[string]any{"task_id": t.Task(), "note": "在看第 3 张"})
			t.Spend(9_000, 1_000, 10_000, 100_000)
			t.Pause(time.Minute)
			if err := os.WriteFile(filepath.Join(t.Dir(), "汇总.md"), []byte("共 3 张"), 0o600); err != nil {
				panic(err)
			}
			if t.Do("bash", `{"command":"make","workdir":"."}`, "编译") {
				t.Pause(time.Minute) // 界面只看最新的样子，一闪而过的阶段它可以跳过
				t.Done("整理好了", map[string]any{"kind": "file", "path": filepath.Join(t.Dir(), "汇总.md")}, map[string]any{"kind": "link", "url": "https://example.com"})
			}
		})
		got := b.one()
		if got.Phase != tasks.Running || got.Doing != "在看第 3 张" || got.Spent != 10_000 || got.Limit != 5_000_000 || got.Title != "整理发票" || got.Whale != id || got.Progress >= 0 || got.Steps != 0 {
			t.Errorf("在做时是 %+v", got)
		}
		b.same()
		v = r.watch(id, 100)
		b = r.board(id)
		if es := v.all(); es[len(es)-2].Kind != chat.Task && es[len(es)-1].Kind != chat.Task || got.Card == 0 {
			t.Errorf("对话里没有它的卡片：%q", v.lines())
		}
		r.Sleep(time.Minute)

		got = b.one()
		if got.Phase != tasks.AwaitingApproval || len(got.Requests) != 1 || got.Requests[0].Commands[0] != "make" {
			t.Fatalf("等你批准时是 %+v", got)
		}
		if got := got.Requests[0].Dir; got != "它自己的文件夹" {
			t.Errorf("支线也在鲸鱼的文件夹里跑，卡片却说 %q", got)
		}
		items := r.sv.Pending.Items()
		if len(items) != 1 || items[0].In != k.ID || items[0].Entry != got.Card || !reflect.DeepEqual(*items[0].Request, got.Requests[0]) {
			t.Errorf("「需要你的」里是 %+v", items)
		}
		r.must(r.sv.Desk.Approve(got.Requests[0].ID))
		if got := b.one(); got.Phase != tasks.Running || len(got.Requests) != 0 {
			t.Errorf("批完接着做时是 %+v", got)
		}
		r.Sleep(time.Minute)

		got = b.one()
		if got.Phase != tasks.Verified && got.Phase != tasks.Claimed || got.Summary != "整理好了" || len(got.Requests) != 0 || got.Ended.IsZero() {
			t.Errorf("做完了是 %+v", got)
		}
		if e := got.Evidence; len(e) != 2 || e[0].Title != "汇总.md" || !e[0].Verified || e[1].Verified || e[1].Detail != "链接没去核对" {
			t.Errorf("证据是 %+v", e)
		}
		if n := len(r.sv.Pending.Items()); n != 0 {
			t.Errorf("批完了还等着 %d 件", n)
		}
		if want := []tasks.Phase{tasks.Running, tasks.AwaitingApproval, tasks.Running, got.Phase}; !slices.Equal(b.seen, want) {
			t.Errorf("看到的阶段是 %q", b.seen)
		}
		last := v.all()[len(v.all())-1]
		if last.Kind != chat.Notice || last.Task != k.ID || !strings.Contains(last.Text, "整理好了") {
			t.Errorf("收尾那句是 %+v", last)
		}
		v.same(r, id)
		b.same()
	})
}

// 事件排着队，轮到时说的可能是早先的样子。做完了的不能又退回在做。
func TestATaskNeverGoesBackToHowItWas(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		b := r.board(id)
		k := r.StartTask(id, "整理照片", func(t *enginetest.Turn) {
			t.Pause(time.Minute)
			t.Done("好了")
		})
		_, _, stop := r.sv.Conversations.Inside(k.ID, 10, func(ev chat.Event) {
			if ev.What == chat.Paced && ev.Pace != chat.Resting {
				t.Errorf("做完了的那段对话又动起来了：%+v", ev)
			}
		})
		defer stop()
		was, err := r.Engine.Task(context.Background(), k.ID)
		r.must(err)
		r.Sleep(2 * time.Minute)
		done := b.one()
		r.live.Hear(engine.Event{Kind: engine.TaskChanged, WhaleID: id, TaskID: k.ID, Task: &was})
		if got := b.one(); !reflect.DeepEqual(got, done) || !got.Phase.Over() {
			t.Errorf("听完旧的那件事，它成了 %+v，刚才是 %+v", got, done)
		}
	})
}

// 收了尾还要说一句才算完，那一句也要钱，卡片上的数得跟着走。
func TestWhatATaskSpendsAfterItsEndIsOnTheCard(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		b := r.board(id)
		r.StartTask(id, "整理照片", func(t *enginetest.Turn) {
			t.Spend(100, 0, 100, 1_000_000)
			t.Done("好了")
			t.Say("都好了")
			t.Spend(30, 0, 100, 1_000_000)
		})
		r.Sleep(5 * time.Second)
		if got := b.one(); got.Spent != 130 {
			t.Errorf("卡片上花了 %d", got.Spent)
		}
		b.same()
	})
}

func TestStoppedTaskSaysWhatItDid(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v, b := r.watch(id, 100), r.board(id)
		k := r.StartTask(id, "整理照片", func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"mv a b"}`, "")
			t.Hang()
		})
		r.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Second })
		r.must(r.sv.Tasks.Stop(k.ID))
		if got := b.one(); !got.Stopping || got.Phase != tasks.Running || got.Doing != "正在停" {
			t.Errorf("还没停干净，却是 %+v", got)
		}
		r.Sleep(5 * time.Second)
		if got := b.one(); got.Stopping || got.Phase != tasks.Stopped || !slices.Equal(got.Did, []string{"运行 mv a b"}) || got.Summary == "" || got.Guessed == 0 || got.Guessed != got.Spent { // 停掉的那次没有账单，要说是估的
			t.Errorf("停下以后是 %+v", got)
		}
		ls := v.lines()
		if got := ls[len(ls)-1]; got != "提示 stopped: 「整理照片」已停｜停之前：运行 mv a b" {
			t.Errorf("对话里说 %q", got)
		}
		v.same(r, id)
		b.same()
	})
}

// 停不掉的要说停不掉，不装作停了。
func TestTaskThatCannotBeStopped(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		b := r.board(id)
		k := r.StartTask(id, "跑服务", func(t *enginetest.Turn) { t.Job("make serve"); t.Hang() })
		r.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"make serve"} })
		r.must(r.sv.Tasks.Stop(k.ID))
		r.Sleep(time.Minute)
		if got := b.one(); len(got.Left) == 0 || got.Phase == tasks.Stopped {
			t.Errorf("停不掉的是 %+v", got)
		}
		r.Logged()
	})
}

// 花到上限停下说明白，放宽以后接着做。
func TestTaskOverItsLimitGoesOn(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v, b := r.watch(id, 100), r.board(id)
		r.must(r.Engine.SetLimits(context.Background(), engine.Limits{Day: 1_000_000, Task: 1_000, Run: 1_000}))
		k := r.StartTask(id, "翻译", func(t *enginetest.Turn) {
			t.Pause(time.Second) // 等主对话说完「放后台了」，不然它可能排在到上限那句后面
			t.Call("bash", `{"command":"sleep 99"}`)
			t.Spend(2_000, 0, 2_000, 100_000)
			t.Hang()
		}, func(t *enginetest.Turn) { t.Done("译好了") })
		r.Sleep(5 * time.Second)
		got := b.one()
		if got.Phase != tasks.Interrupted || !strings.Contains(got.Summary, "到上限了") || got.Spent < 2_000 {
			t.Fatalf("到上限以后是 %+v", got)
		}
		ls := v.lines()
		if last := ls[len(ls)-1]; !strings.Contains(last, "到上限了") {
			t.Errorf("对话里说 %q", ls)
		}
		if today, err := r.sv.Spending.Today(); err != nil || today.Spent != got.Spent || today.Guessed != got.Guessed || today.Limit != 1_000_000 || len(today.Parts) != 1 || today.Parts[0].What != "翻译" || today.Parts[0].Task != k.ID {
			t.Errorf("今天花了 %+v，%v", today, err)
		}
		if err := r.sv.Tasks.Continue(k.ID, 0); err == nil || err.Error() != "花到上限了，放宽一点再接着做。" {
			t.Errorf("没放宽就接着做，得到 %v", err)
		}
		r.must(r.sv.Tasks.Continue(k.ID, 500_000))
		r.Sleep(5 * time.Second)
		if got := b.one(); got.Phase != tasks.Claimed || got.Limit != 500_000 {
			t.Errorf("接着做完是 %+v", got)
		}
		b.same()
	})
}

// 点开一条支线，看它在里面说的做的，正在进行的也一个字一个字来。主对话里没有这些。
func TestInsideATask(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		k := r.StartTask(id, "整理发票", func(t *enginetest.Turn) {
			t.Settle("先看看。")
			t.Use("bash", `{"command":"ls"}`, "a")
			t.Ours("task_progress", map[string]any{"task_id": t.Task(), "note": "在看第 3 张"})
			t.Use("bash", `{"command":"pwd"}`, "a")
			for _, p := range []string{"第", "三", "张"} {
				t.Say(p)
				t.Pause(time.Second)
			}
			t.Do("bash", `{"command":"make"}`, "编译")
			t.Done("好了")
		})
		v := &view{t: t}
		v.mu.Lock()
		v.entries, v.pace, v.stop = r.sv.Conversations.Inside(k.ID, 100, v.take)
		v.mu.Unlock()
		same := func() {
			t.Helper()
			if got, want := v.lines(), lines(r.sv.Conversations.InsideEntries(k.ID, 0, 100)); !slices.Equal(got, want) {
				t.Errorf("跟着事件改出来的是 %q，重新读的是 %q", got, want)
			}
		}
		if _, pace := v.state(); pace != chat.Busy {
			t.Errorf("在做，却说 %s", pace)
		}
		same()
		r.Sleep(4 * time.Second)
		v.want("它: 先看看。", "做了: 运行 ls", "进度: 在看第 3 张", "做了: 运行 pwd", "它: 第三张", "在做: 等批准 运行 make", "审批 pending: 运行一条命令")
		if got := v.pieces(); !slices.Equal(got, []string{"三", "张"}) {
			t.Errorf("长出来的是 %q", got)
		}
		same()
		r.must(r.sv.Desk.Approve(r.sv.Pending.Items()[0].Request.ID))
		r.Sleep(time.Minute)
		same()
		if _, pace := v.state(); pace != chat.Resting {
			t.Errorf("做完了，却说 %s", pace)
		}
		if got := r.sv.Conversations.InsideEntries(k.ID, 0, 2); len(got) != 2 {
			t.Errorf("要两条得到 %d 条", len(got))
		}
		v.stop()
		n := len(v.lines())
		r.live.Close()
		r.attach()
		if got := r.sv.Conversations.InsideEntries(k.ID, 0, 100); len(got) != n {
			t.Errorf("重开以后有 %d 条，原来 %d 条", len(got), n)
		}
	})
}

// 应用关了再开，没做完的说得清楚，点接着做就接着做。
func TestTaskCutOffByQuitting(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		k := r.StartTask(id, "整理发票", func(t *enginetest.Turn) { t.Use("bash", `{"command":"ls"}`, "a"); t.Hang() }, func(t *enginetest.Turn) { t.Done("好了") })
		r.again(r.Restart)
		b := r.board(id)
		if got := b.one(); got.Phase != tasks.Interrupted || !strings.Contains(got.Summary, "应用关了") || !got.Resumes {
			t.Errorf("重开以后是 %+v", got)
		}
		r.must(r.sv.Tasks.Continue(k.ID, 0))
		r.Sleep(5 * time.Second)
		if got := b.one(); got.Phase != tasks.Claimed {
			t.Errorf("接着做完是 %+v", got)
		}
		if _, ok := r.sv.Tasks.Task(k.ID + 99); ok {
			t.Error("没有的支线也找到了")
		}
	})
}

func TestRoutines(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		b := r.sv.Routines
		var told int
		b.Watch(func() { told++ })
		if n := len(b.Routines(id)); n != 0 {
			t.Fatalf("一开始就有 %d 件", n)
		}
		if _, err := b.Create(id, routines.Spec{Title: "看天气", Prompt: "看天气", Trigger: routines.Trigger{Cron: "* * * * *"}}); err == nil || err.Error() != "太勤了，至少隔 5 分钟。" {
			t.Errorf("一分钟一次得到 %v", err)
		}
		made, err := b.Create(id, routines.Spec{Title: "看天气", Prompt: "看天气", Trigger: routines.Trigger{Cron: "0 9 * * 1-5"}})
		r.must(err)
		all := b.Routines(id)
		if len(all) != 1 || all[0].ID != made.ID || !strings.HasPrefix(all[0].When, "每个工作日 09:00") || all[0].Next.IsZero() || all[0].Last != "还没做过" || told < 2 {
			t.Fatalf("建好的是 %+v，说了 %d 次", all, told)
		}
		r.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("晴") })
		r.must(b.RunNow(made.ID))
		r.Sleep(time.Minute)
		if got := b.Routines(id)[0]; !got.LastOK || got.Last != "它说做完了：晴" || got.Ran.IsZero() || !all[0].Ran.IsZero() {
			t.Errorf("跑完是 %+v", got)
		}
		runs, err := b.Runs(made.ID)
		r.must(err)
		if len(runs) != 1 || runs[0].Cause != routines.Manual || runs[0].Status != routines.Done || runs[0].Task == 0 {
			t.Errorf("记录是 %+v", runs)
		}
		es := v.all()
		if card := es[0]; card.Kind != chat.Task || card.Task != runs[0].Task || card.Run == nil || card.Run.Cause != routines.Manual {
			t.Errorf("对话里的卡片是 %+v", es)
		}
		v.same(r, id)

		// 睡了五天，中间周一到周三各错过一次。错过几次只补最后一次，对话里和记录里都说清楚。
		r.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("晴") })
		r.Pretend(5 * 24 * time.Hour)
		r.Woke()
		r.Sleep(time.Minute)
		runs, err = b.Runs(made.ID)
		r.must(err)
		if len(runs) != 2 || runs[0].Missed != 2 || !strings.HasPrefix(runs[0].Line, "错过了 3 次，只补最后一次。") {
			t.Errorf("补跑的记录是 %+v", runs)
		}
		found := false
		for _, e := range v.all() {
			found = found || e.Kind == chat.Task && strings.HasPrefix(e.Text, "自动化，错过了 3 次，只补")
		}
		if !found {
			t.Errorf("对话里没说错过了几次：%q", v.lines())
		}
		v.same(r, id)

		r.must(b.SetPaused(made.ID, true))
		if got := b.Routines(id)[0]; !got.Paused || !got.Next.IsZero() {
			t.Errorf("停着的是 %+v", got)
		}
		r.must(b.Update(made.ID, routines.Spec{Title: "看气温", Prompt: "看气温", Trigger: routines.Trigger{Folder: r.T.TempDir(), Pattern: "*.pdf"}}))
		if got := b.Routines(id)[0]; got.Title != "看气温" || !strings.HasSuffix(got.When, "里有 *.pdf 变了就做") {
			t.Errorf("改完是 %+v", got)
		}
		r.must(b.Delete(made.ID))
		if n := len(b.Routines(id)); n != 0 {
			t.Errorf("删了还有 %d 件", n)
		}
		v.same(r, id)
	})
}

// 试一次从界面到引擎再回来：什么都没改，本来会做的说得清，对话里有一行，不算做过。
func TestTryingARoutineReachesTheScreen(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		other := r.NewWhale("阿白", "")
		v := r.watch(id, 100)
		b := r.sv.Routines
		made, err := b.Draft(id, routines.Spec{Title: "早报", Prompt: "写早报", Trigger: routines.Trigger{Cron: "0 9 * * *"}})
		r.must(err)
		if x, err := b.Tried(made.ID); err != nil || x != nil || !made.Paused {
			t.Errorf("还没试过就有 %+v，%v，停着 %v", x, err, made.Paused)
		}
		r.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			t.Pause(5 * time.Second)
			t.Use("web_search", `{"query":"早间新闻"}`, "三条")
			t.Ours("would_do", map[string]any{"kind": "file", "what": "/tmp/早报.md", "detail": "三条新闻"})
			t.Ours("would_do", map[string]any{"kind": "command", "what": "git push", "detail": "发出去"})
			t.Ours("whale_ask", map[string]any{"whale_id": other, "message": "看一眼早报"})
			t.Say("会有一页早报")
		})
		r.must(b.Try(made.ID))
		if es := v.all(); len(es) != 1 || es[0].Kind != chat.Trial || !es[0].Trial.Now || es[0].Trial.Routine != made.ID || es[0].Text != "正在试「早报」，什么都不会改。" {
			t.Errorf("在试的时候对话里是 %+v", es)
		}
		if err := b.Try(made.ID); err == nil || err.Error() != "它正在试一条自动化，等那次完了再试。" {
			t.Errorf("再试一次得到 %v", err)
		}
		r.Sleep(time.Minute)
		if es := v.all(); len(es) != 1 || es[0].Trial.Now || es[0].Text != "试过「早报」，什么都没改，本来会做 3 件事。" {
			t.Errorf("试完对话里是 %+v", es)
		}
		x, err := b.Tried(made.ID)
		r.must(err)
		if x.Status != routines.Done || x.Said != "会有一页早报" || x.Slipped {
			t.Errorf("试的是 %+v", x)
		}
		// 哪些要先问，看这头鲸鱼写不写得到那个文件夹。
		if want := []routines.Deed{{Do: "写", What: "/tmp/早报.md", More: "三条新闻"}}; !slices.Equal(x.Asks, want) {
			t.Errorf("要先问的是 %+v", x.Asks)
		}
		if want := []routines.Deed{{Do: "运行", What: "git push", More: "发出去", Command: true}, {Do: "问别的鲸鱼", More: "看一眼早报"}}; !slices.Equal(x.Would, want) {
			t.Errorf("本来会做的是 %+v", x.Would)
		}
		if want := []routines.Deed{{Do: "上网搜", What: "早间新闻"}}; !slices.Equal(x.Looked, want) {
			t.Errorf("看过的是 %+v", x.Looked)
		}
		if got := b.Routines(id)[0]; got.Last != "还没做过" || !got.Ran.IsZero() || !got.Paused {
			t.Errorf("它成了 %+v", got)
		}
		v.same(r, id)
	})
}

// 到点的提醒从引擎一路到对话、通知和自动化页，一条支线也不起。响过一次的停用。
func TestAReminderReachesTheChat(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		b := r.sv.Routines
		at := time.Now().Add(time.Hour).Truncate(time.Minute)
		made, err := b.Create(id, routines.Spec{Title: "吃药", Remind: "把药吃了", Trigger: routines.Trigger{At: at}})
		r.must(err)
		if made.Spec.Remind != "把药吃了" || !strings.HasPrefix(made.When, "提醒 · ") {
			t.Errorf("建好的是 %+v", made)
		}
		r.Sleep(time.Hour + time.Minute)
		es := v.all()
		if len(es) != 1 || es[0].Notice != chat.NoticeReminder || es[0].Text != "把药吃了" || !strings.HasPrefix(es[0].Detail, "提醒 · 今天 ") {
			t.Errorf("对话里是 %+v", es)
		}
		ns := r.Notifications()
		if len(ns) != 1 {
			t.Fatalf("弹了 %d 条", len(ns))
		}
		if title, text := r.live.Banner(ns[0]); title != "小鲸" || !strings.HasSuffix(text, "：把药吃了") {
			t.Errorf("通知是 %q，%q", title, text)
		}
		if got := b.Routines(id)[0]; !got.Paused || !got.LastOK || got.Last != "提醒过了" {
			t.Errorf("响过以后是 %+v", got)
		}
		runs, err := b.Runs(made.ID)
		r.must(err)
		if len(runs) != 1 || runs[0].Task != 0 || runs[0].Spent != 0 {
			t.Errorf("记录是 %+v", runs)
		}
		v.same(r, id)
	})
}

func TestFilesHandedOver(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		s := r.sv.Artifacts
		var told int
		s.Watch(func() { told++ })
		if n := len(s.Files(id)); n != 0 {
			t.Fatalf("一开始就有 %d 个", n)
		}
		var dir string
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			dir = t.Dir()
			var paths []string
			for _, n := range []string{"发票.md", "RUN.command"} {
				p := filepath.Join(dir, n)
				if err := os.WriteFile(p, []byte("一二三"), 0o600); err != nil {
					panic(err)
				}
				paths = append(paths, p)
			}
			t.Ours("present", map[string]any{"paths": paths, "note": "都在这"})
		})
		r.send(id, "交")
		fs := s.Files(id)
		if len(fs) != 2 || fs[0].Group != artifacts.Today || fs[0].Gone || fs[0].Entry == 0 || told < 2 {
			t.Fatalf("文件是 %+v，说了 %d 次", fs, told)
		}
		var card chat.Entry
		for _, e := range v.all() {
			if e.Kind == chat.File {
				card = e
			}
		}
		if len(card.Files) != 2 || card.Text != "都在这" || card.Files[0].ID == 0 || card.Files[1].ID == 0 {
			t.Fatalf("对话里的是 %+v", card)
		}
		v.same(r, id)
		if got := s.Search(id, "run"); len(got) != 1 || got[0].Name != "RUN.command" {
			t.Errorf("搜到 %+v", got)
		}
		doc := card.Files[0]
		info, err := os.Stat(doc.Path)
		if err != nil || !info.ModTime().Equal(doc.Modified) { // 差一点点以后都会说成改过
			t.Errorf("交的时候记下 %v，盘上是 %v %v", doc.Modified, info.ModTime(), err)
		}
		if err := os.Remove(doc.Path); err != nil {
			t.Fatal(err)
		}
		r.Sleep(48 * time.Hour) // 过了两天，分组跟着变
		if got := s.Files(id); got[0].Group == artifacts.Today || !slices.ContainsFunc(got, func(f artifacts.File) bool { return f.Gone }) {
			t.Errorf("两天以后是 %+v", got)
		}
	})
}

// 文件夹：它要，你点头，列在设置里，能收回。
func TestFolders(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		dir, err := filepath.EvalSymlinks(r.T.TempDir())
		r.must(err)
		var told int
		r.sv.Folders.Watch(func() { told++ })
		if n := len(r.sv.Folders.Folders()); n != 0 {
			t.Fatalf("一开始就有 %d 个", n)
		}
		r.must(r.sv.Folders.Add(id, dir))
		if got := r.sv.Folders.Folders(); !reflect.DeepEqual(got, []folders.Folder{{Path: dir, Whales: []int64{id}}}) || told < 2 {
			t.Errorf("交出去的是 %+v，说了 %d 次", got, told)
		}
		if err := r.sv.Folders.Add(id, "/没有这个"); err == nil || err.Error() != "找不到这个文件夹。" {
			t.Errorf("没有的文件夹得到 %v", err)
		}
		r.must(r.sv.Folders.Remove(dir))
		if got := r.sv.Folders.Folders(); len(got) != 0 {
			t.Errorf("收回以后是 %+v", got)
		}
	})
}

func TestLimitsAndNotices(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		l, err := r.sv.Spending.Limits()
		r.must(err)
		if l != (spending.Limits{Day: 20_000_000, Task: 5_000_000, Run: 2_000_000}) {
			t.Errorf("默认上限是 %+v", l)
		}
		if err := r.sv.Spending.SetDay(0); err == nil || err.Error() != "上限要大于 0。" {
			t.Errorf("0 也行：%v", err)
		}
		r.must(r.sv.Spending.SetDay(50_000_000))
		if l, err := r.sv.Spending.Limits(); err != nil || l != (spending.Limits{Day: 50_000_000, Task: 5_000_000, Run: 2_000_000}) {
			t.Errorf("一天的改了，别的两道成了 %+v，%v", l, err)
		}
		// 你正看着它，不弹。看别处就弹。静音了也不弹。
		ask := func() int {
			r.Notifications()
			r.StartTask(id, "整理发票", func(t *enginetest.Turn) { t.Done("好了") })
			r.Sleep(5 * time.Minute)
			return len(r.Notifications())
		}
		r.sv.Whales.Facing(id)
		if n := ask(); n != 0 {
			t.Errorf("正看着它，弹了 %d 个", n)
		}
		r.sv.Whales.Facing(0)
		if n := ask(); n != 1 {
			t.Errorf("没在看，弹了 %d 个", n)
		}
		r.must(r.sv.Notices.Mute(notices.TaskDone, true))
		if !r.sv.Notices.Muted(notices.TaskDone) || r.sv.Notices.Muted(notices.NeedsYou) {
			t.Error("静音的不对")
		}
		if n := ask(); n != 0 {
			t.Errorf("静音了，弹了 %d 个", n)
		}
		r.must(r.sv.Notices.Mute(notices.TaskDone, false))
		if r.sv.Notices.Muted(notices.TaskDone) {
			t.Error("放开了还静音")
		}
		if len(notices.Kinds) != len(engine.NotificationSwitches) {
			t.Fatalf("界面有 %d 个开关，引擎有 %d 个", len(notices.Kinds), len(engine.NotificationSwitches))
		}
		for i, k := range notices.Kinds { // 两边各写一份，要对得上
			if engine.NotificationSwitches[i] != engine.NotificationKind(k) || notices.Words[k] == nil {
				t.Errorf("第 %d 类是 %q，引擎说 %q", i, k, engine.NotificationSwitches[i])
			}
		}
	})
}

// 系统不让弹通知：说一次，给去打开的地方。点过就收起，别的问题在就先说别的。
func TestNoticesTheSystemBlocks(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.live.NoticesBlocked(true)
		if r.sv.Health.Problem() != health.NoNotices || !r.sv.Notices.Blocked() {
			t.Fatalf("不让弹，显示成 %q", r.sv.Health.Problem())
		}
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Fail(engine.Offline, "no route") })
		r.send(id, "做")
		if got := r.sv.Health.All(); len(got) != 2 || got[0].Problem != health.Offline || got[0].Detail != "no route" || got[1].Problem != health.NoNotices {
			t.Errorf("全部问题是 %+v", got)
		}
		r.must(r.sv.Health.Fix(health.Offline))
		r.Sleep(time.Minute)
		r.must(r.sv.Health.Fix(health.NoNotices))
		if r.sv.Health.Problem() != health.None || !r.sv.Notices.Blocked() || len(r.opened) != 1 || !strings.Contains(r.opened[0], "Notifications") {
			t.Errorf("点过以后是 %q，打开了 %q", r.sv.Health.Problem(), r.opened)
		}
		r.live.NoticesBlocked(true) // 还是不让弹，不再说第二遍
		if r.sv.Health.Problem() != health.None {
			t.Error("说过了又说")
		}
		r.live.NoticesBlocked(false)
		if r.sv.Notices.Blocked() {
			t.Error("让弹了还说不让")
		}
	})
}

// 没有联网搜索是一直在的，窗口说过一次就收起来。它不能把「系统没让弹通知」挡在后面。
func TestNoSearchDoesNotHideNoNotices(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Do(func(f *enginetest.Faults) { f.NoWebSearch = true })
		r.send(id, "做")
		if got := r.sv.Health.Problem(); got != health.NoSearch {
			t.Fatalf("没有联网搜索，显示成 %q", got)
		}
		r.live.NoticesBlocked(true)
		if got := r.sv.Health.Problem(); got != health.NoNotices {
			t.Errorf("又不让弹通知，显示成 %q", got)
		}
	})
}

// 交接在两边都看得见，回话回到问的那边。
func TestHandoverShowsOnBothSides(t *testing.T) {
	run(t, func(r *rig) {
		one, two := r.NewWhale("小鲸", ""), r.NewWhale("每月对账", "")
		a, b := r.watch(one, 100), r.watch(two, 100)
		r.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Ours("whale_ask", map[string]any{"whale_id": two, "message": "对一下 12 月的账"})
			t.Say("问了每月对账")
		})
		r.Dsh.Play(two, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("对上了") })
		r.send(one, "对账")
		if got := a.lines(); !slices.Contains(got, "交接 小鲸→每月对账 open: 对一下 12 月的账") {
			t.Errorf("问的那边是 %q", got)
		}
		r.Sleep(5 * time.Minute)
		if got := a.lines(); !slices.Contains(got, "交接 小鲸→每月对账 done: 对一下 12 月的账") || !slices.Contains(got, "回话 每月对账→小鲸 done: 对上了") {
			t.Errorf("回了以后，问的那边是 %q", got)
		}
		if got := b.lines(); !slices.Contains(got, "交接 小鲸→每月对账 done: 对一下 12 月的账") || !slices.Contains(got, "它: 对上了") {
			t.Errorf("干活的那边是 %q", got)
		}
		a.same(r, one)
		b.same(r, two)
	})
}

// 说错了地方的话转发：这头先是鲸鱼说为什么，底下一行转发到哪，没有动作那一行。
// 那头一行从哪转发来，回答只在那头。
func TestForwardShowsOnBothSides(t *testing.T) {
	run(t, func(r *rig) {
		one, two := r.NewWhale("小鲸", ""), r.NewWhale("每月对账", "")
		a, b := r.watch(one, 100), r.watch(two, 100)
		r.Dsh.Play(one, func(t *enginetest.Turn) {
			t.Ours("whale_ask", map[string]any{"whale_id": two, "message": "房租交了 3200", "forward": true})
			t.Say("这是「每月对账」那边的事，我把这句转发过去了")
		})
		r.Dsh.Play(two, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("记进三月的账了") })
		r.send(one, "房租交了 3200")
		r.Sleep(5 * time.Minute)
		if got, want := a.lines(), []string{"你 sent: 房租交了 3200", "它: 这是「每月对账」那边的事，我把这句转发过去了", "转发 小鲸→每月对账 done: 房租交了 3200"}; !slices.Equal(got, want) {
			t.Errorf("说的那边是 %q，应当是 %q", got, want)
		}
		if got, want := b.lines(), []string{"转发 小鲸→每月对账 done: 房租交了 3200", "它: 记进三月的账了"}; !slices.Equal(got, want) {
			t.Errorf("转去的那边是 %q，应当是 %q", got, want)
		}
		a.same(r, one)
		b.same(r, two)
	})
}

// 要文件夹和提议新鲸鱼都要你点头，点了才有。
func TestNothingNewWithoutYou(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		dir, err := filepath.EvalSymlinks(r.T.TempDir())
		r.must(err)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("folder_request", map[string]any{"path": dir, "reason": "发票都在那"})
			t.Ours("whale_propose", map[string]any{"codename": "每月对账", "duty": "每个月底对一遍账", "message": "每个月底对一遍账"})
		})
		r.send(id, "整理")
		items := r.sv.Pending.Items()
		if len(items) != 2 || len(r.sv.Folders.Folders()) != 0 || len(r.sv.Whales.Whales()) != 1 {
			t.Fatalf("你还没点头，「需要你的」里是 %+v", items)
		}
		for _, it := range items {
			r.must(r.sv.Desk.Approve(it.Request.ID))
		}
		r.Sleep(time.Minute)
		if len(r.sv.Folders.Folders()) != 1 || len(r.sv.Whales.Whales()) != 2 {
			t.Errorf("点头以后文件夹是 %+v，鲸鱼有 %d 头", r.sv.Folders.Folders(), len(r.sv.Whales.Whales()))
		}
	})
}

// 支线说了几百条，往前翻不漏不重。事件断了一截，重读一遍接上。
func TestLongTaskIsReadInPages(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		k := r.StartTask(id, "写长的", func(t *enginetest.Turn) {
			for i := range 130 {
				t.Settle(fmt.Sprint("第", i, "句"))
				t.Use("bash", `{"command":"ls"}`, "a")
			}
			t.Pause(time.Minute)
			t.Say("开头")
			for i := range 6000 {
				t.Say(fmt.Sprint(i, " "))
			}
		})
		c := r.sv.Conversations
		all := c.InsideEntries(k.ID, 0, 1000)
		if len(all) != 260 {
			t.Fatalf("有 %d 条", len(all))
		}
		var paged []chat.Entry
		for before := int64(0); ; before = paged[0].ID {
			page := c.InsideEntries(k.ID, before, 37)
			if paged = append(page, paged...); len(page) < 37 {
				break
			}
		}
		if !slices.Equal(lines(paged), lines(all)) {
			t.Errorf("一页页翻出来 %d 条，一次读出来 %d 条", len(paged), len(all))
		}
		v := &view{t: t}
		v.mu.Lock()
		v.entries, v.pace, v.stop = c.Inside(k.ID, 150, v.take)
		v.mu.Unlock()
		block, first := make(chan struct{}), true
		_, _, stop := c.Inside(k.ID, 1, func(chat.Event) {
			if first { // 卡住送事件的那条路，让引擎那头攒满
				first = false
				<-block
			}
		})
		r.Sleep(time.Minute + time.Second)
		close(block)
		r.Settle()
		stop()
		if got, want := v.lines(), lines(c.InsideEntries(k.ID, 0, len(v.all()))); !slices.Equal(got, want) || len(got) != 152 { // 加上刚写的那段和收尾那一步
			t.Errorf("断过以后有 %d 条，最后是 %.40q，重新读的最后是 %.40q", len(got), got[len(got)-1], want[len(want)-1])
		}
	})
}

// 左栏里在干活的支线说它的标题。标题是人话，长得像工具调用也照原样。
func TestWhaleAtWorkOnATaskSaysItsTitle(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		k := r.StartTask(id, "read: 那本书", func(t *enginetest.Turn) { t.Hang() })
		if got := r.sv.Whales.Whales()[0].Doing; got != "read: 那本书" {
			t.Errorf("左栏里说 %q", got)
		}
		r.must(r.sv.Tasks.Stop(k.ID))
		r.Sleep(5 * time.Second)
	})
}

// 支线从哪句话来、走到哪了，界面拿到的和引擎里的是同一处。
func TestWhereATaskCameFromAndWhatItDid(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		b := r.board(id)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("task_start", map[string]any{"title": "订酒店", "brief": "找两家安静的"})
			t.Say("开始了")
		})
		r.Dsh.PlayTask(id, func(t *enginetest.Turn) {
			t.Ours("task_progress", map[string]any{"task_id": t.Task(), "note": "找酒店"})
			t.Pause(time.Hour)
			t.Ours("task_progress", map[string]any{"task_id": t.Task(), "note": "比价"})
			t.Hang()
		})
		said := r.Say(id, "帮我订酒店")
		r.Sleep(2 * time.Hour)
		k := b.one()
		if k.From.Kind != tasks.FromSaid || k.From.Whale != id || k.From.Entry != said.ID || k.From.Text != "帮我订酒店" || k.From.At.IsZero() {
			t.Errorf("从 %+v 来", k.From)
		}
		if len(k.Trail) != 2 || k.Trail[0].Text != "找酒店" || k.Trail[1].Text != "比价" || k.Trail[1].At.Sub(k.Trail[0].At) != time.Hour {
			t.Fatalf("走到 %+v", k.Trail)
		}
		inside := r.sv.Conversations.InsideEntries(k.ID, 0, 100)
		var found bool
		for _, e := range inside {
			found = found || e.ID == k.Trail[1].Entry && e.Text == "比价"
		}
		if !found {
			t.Errorf("经过里没有第 %d 条：%+v", k.Trail[1].Entry, inside)
		}
		b.same()
	})
}

// 今天的上限到了，停下的支线算在「今天」里，说到了的那一行能就地放宽。放宽了它自己接着做。
func TestTheDayOverItsLimitGoesOn(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v, b := r.watch(id, 100), r.board(id)
		r.must(r.Engine.SetLimits(context.Background(), engine.Limits{Day: 1_000, Task: 1_000_000, Run: 1_000}))
		r.StartTask(id, "翻译", func(t *enginetest.Turn) {
			t.Pause(time.Second)
			t.Spend(2_000, 0, 2_000, 100_000)
			t.Hang()
		}, func(t *enginetest.Turn) { t.Done("译好了") })
		r.Sleep(5 * time.Second)
		if got := b.one(); got.Phase != tasks.Interrupted {
			t.Fatalf("到上限以后是 %+v", got)
		}
		widen := false
		v.mu.Lock()
		for _, e := range v.entries {
			widen = widen || e.Widen
		}
		v.mu.Unlock()
		if !widen {
			t.Errorf("说到了上限的那一行放宽不了：%q", v.lines())
		}
		today, err := r.sv.Spending.Today()
		if err != nil || !today.Over() || today.Held != 1 {
			t.Fatalf("今天是 %+v，%v", today, err)
		}
		gone, err := r.sv.Spending.Widen(100_000)
		r.must(err)
		r.Sleep(5 * time.Second)
		if got := b.one(); gone != 1 || got.Phase != tasks.Claimed {
			t.Errorf("放宽了接着做了 %d 件，它是 %+v", gone, got)
		}
		if l, _ := r.sv.Spending.Limits(); l.Day != 100_000 {
			t.Errorf("一天的上限是 %d", l.Day)
		}
	})
}
