package live_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/threads"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

// aside 看着一条消息下面的串。
func (r *rig) aside(whale, root int64) *view {
	v := &view{t: r.T}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.entries, v.pace, v.stop = r.sv.Threads.Open(whale, root, 100, v.take)
	return v
}

// lastOf 是主对话最后那一条。
func (r *rig) lastOf(whale int64) chat.Entry {
	r.T.Helper()
	es := r.sv.Conversations.Entries(whale, 0, 1)
	if len(es) == 0 {
		r.T.Fatal("对话是空的")
	}
	return es[0]
}

func says(text string) func(*enginetest.Turn) {
	return func(t *enginetest.Turn) { t.Say(text) }
}

// 串里说的，主对话里只看得到下面有一串、几条、最后说了什么。
func TestAThreadShowsUnderItsMessage(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, says("甲、乙两种"))
		r.send(id, "有哪些办法")
		root := r.lastOf(id)
		if !threads.Can(root) || root.Side != nil {
			t.Fatalf("还没开串：%+v", root)
		}
		s := r.aside(id, root.ID)
		if len(s.all()) != 0 {
			t.Errorf("还没人说话：%q", s.lines())
		}
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("乙")
			t.Pause(time.Second)
			t.Say("更快。")
			t.Pause(time.Second)
		})
		r.must(r.sv.Threads.Send(id, root.ID, chat.Draft{Text: "哪个快"}))
		s.want("你 sent: 哪个快", "它在写: 乙")
		if _, p := s.state(); p != chat.Busy {
			t.Errorf("串在忙，却说 %s", p)
		}
		if _, p := v.state(); p != chat.Resting {
			t.Errorf("主对话闲着，却说 %s", p)
		}
		r.Sleep(5 * time.Second)
		s.want("你 sent: 哪个快", "它: 乙更快。")
		if _, p := s.state(); p != chat.Resting {
			t.Errorf("串写完了，却说 %s", p)
		}
		v.want("你 sent: 有哪些办法", "它: 甲、乙两种")
		v.same(r, id)
		if fresh := r.sv.Threads.Entries(id, root.ID, 0, 100); !reflect.DeepEqual(s.all(), fresh) {
			t.Errorf("串照事件是 %q，重读是 %q", s.lines(), lines(fresh))
		}

		got := v.all()[1].Side
		want := chat.Side{Root: root.ID, Whale: id, Replies: 2, Unread: 1, Last: "乙更快。", Pace: chat.Resting}
		if got == nil {
			t.Fatal("主对话那一条下面看不到有一串")
		}
		at := got.At
		if got.At = (time.Time{}); *got != want || at.IsZero() {
			t.Errorf("主对话里露出来的是 %+v", *got)
		}
		if all := r.sv.Threads.Threads(id); len(all) != 1 || all[0].Root != root.ID || all[0].Unread != 1 {
			t.Errorf("串的列表是 %+v", all)
		}
		if k := r.sv.Whales.Whales()[0]; k.Aside.Unread != 1 || k.Unread != 1 {
			t.Errorf("鲸鱼那一行是 %+v", k)
		}
		r.sv.Threads.Seen(id, root.ID)
		r.Settle()
		if all := r.sv.Threads.Threads(id); all[0].Unread != 0 || v.all()[1].Side.Unread != 0 || r.sv.Whales.Whales()[0].Aside.Unread != 0 {
			t.Errorf("看过了还算未读：%+v", all)
		}
		if e, ok := r.sv.Threads.Root(id, root.ID); !ok || !reflect.DeepEqual(e, v.all()[1]) {
			t.Errorf("串头是 %+v", e)
		}
		if _, ok := r.sv.Threads.Root(id, s.all()[0].ID); ok {
			t.Error("串里的话也算串头")
		}
		// 重开以后一样。
		r.again(r.Restart)
		if e := r.lastOf(id); e.Side == nil || e.Side.Replies != 2 {
			t.Errorf("重开以后是 %+v", e.Side)
		}
	})
}

// 串里的审批在串里，不到主对话去。叫停只停这一串。
func TestAnApprovalInAThreadStaysThere(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, says("好了"))
		r.send(id, "写计划")
		root := r.lastOf(id)
		s := r.aside(id, root.ID)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Do("bash", `{"command":"make"}`, "试一下")
			t.Say("做到一半")
			t.Hang()
		})
		r.must(r.sv.Threads.Send(id, root.ID, chat.Draft{Text: "试试"}))
		items := r.sv.Pending.Items()
		if len(items) != 1 || items[0].Thread != root.ID || !slices.ContainsFunc(s.all(), func(e chat.Entry) bool { return e.ID == items[0].Entry }) {
			t.Fatalf("等你处理的是 %+v，串是 %q", items, s.lines())
		}
		if got := v.all()[1].Side; !got.Waiting {
			t.Errorf("主对话看不出串里在等你：%+v", got)
		}
		if k := r.sv.Whales.Whales()[0]; k.State == whales.Waiting || k.Aside.State != whales.Waiting || k.Waiting != 1 {
			t.Errorf("鲸鱼那一行是 %+v", k)
		}
		r.must(r.sv.Desk.Approve(items[0].Request.ID))
		s.want("你 sent: 试试", "做了: 运行 make", "审批 approved: 运行一条命令", "它在写: 做到一半")
		r.must(r.sv.Threads.Stop(id, root.ID))
		if _, p := s.state(); p != chat.Resting {
			t.Errorf("叫停了还说 %s", p)
		}
		if got := s.lines(); !strings.HasPrefix(got[len(got)-1], "提示 stopped") {
			t.Errorf("串是 %q", got)
		}
		v.want("你 sent: 写计划", "它: 好了")
	})
}

// 串里交的文件，卡片在串里，登记好了知道自己是几号。
func TestAFileHandedOverInAThread(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "写计划")
		root := r.lastOf(id)
		s := r.aside(id, root.ID)
		path := filepath.Join(t.TempDir(), "计划.md")
		r.must(os.WriteFile(path, []byte("一"), 0o600))
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("present", map[string]any{"paths": []string{path}, "note": "都在这"})
		})
		r.must(r.sv.Threads.Send(id, root.ID, chat.Draft{Text: "交给我"}))
		i := slices.IndexFunc(s.all(), func(e chat.Entry) bool { return e.Kind == chat.File })
		if i < 0 {
			t.Fatalf("串是 %q", s.lines())
		}
		if f := s.all()[i].Files[0]; f.ID == 0 || f.Name != "计划.md" {
			t.Errorf("文件是 %+v", f)
		}
	})
}

// 没发出去的一句话，在另一处再说一遍是另一句。
func TestTheSameWordsInTwoPlacesAreTwoMessages(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "一")
		root := r.lastOf(id)
		r.must(r.Engine.Close())
		same := chat.Draft{Text: "同一句"}
		if err := r.sv.Conversations.Send(id, same); err == nil {
			t.Fatal("引擎关了还收话")
		}
		r.again(r.Reopen)
		r.send(id, "同一句")
		r.must(r.sv.Threads.Send(id, root.ID, same))
		r.must(r.sv.Threads.Send(id, root.ID, same))
		n := 0
		for _, e := range r.sv.Threads.Entries(id, root.ID, 0, 100) {
			if e.Kind == chat.User {
				n++
			}
		}
		if n != 2 {
			t.Errorf("串里有 %d 句", n)
		}
		// 改串里的一句，还在串里。
		es := r.sv.Threads.Entries(id, root.ID, 0, 100)
		var last int64
		for _, e := range es {
			if e.Kind == chat.User {
				last = e.ID
			}
		}
		r.must(r.sv.Conversations.Amend(id, last, chat.Draft{Text: "改过的"}))
		got := strings.Join(lines(r.sv.Threads.Entries(id, root.ID, 0, 100)), "\n")
		if !strings.Contains(got, "改过的") || strings.Contains(strings.Join(lines(r.sv.Conversations.Entries(id, 0, 100)), "\n"), "改过的") {
			t.Errorf("串是\n%s", got)
		}
		hits := r.sv.Conversations.Search("改过的", 10)
		if len(hits) != 1 || hits[0].Thread != root.ID {
			t.Errorf("搜到 %+v", hits)
		}
		if hits := r.sv.Conversations.Search("同一句", 10); len(hits) != 2 {
			t.Errorf("改掉的那句也搜到了：%+v", hits)
		}
	})
}

// 不能开串的地方说清楚。
func TestWhereNoThreadCanBe(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("在写"); t.Hang() })
		r.send(id, "写")
		root := r.lastOf(id)
		if threads.Can(root) {
			t.Error("还在写的也说能开")
		}
		err := r.sv.Threads.Send(id, root.ID, chat.Draft{Text: "等等"})
		if !errors.Is(err, engine.ErrRootUnfinished) || err.Error() != "等它写完再在下面说" {
			t.Errorf("得到 %v", err)
		}
		r.must(r.sv.Conversations.Stop(id))
		stopped := r.lastOf(id)
		if threads.Can(stopped) {
			t.Error("提示下面也说能开")
		}
		if err := r.sv.Threads.Send(id, stopped.ID, chat.Draft{Text: "等等"}); !errors.Is(err, engine.ErrNoThread) {
			t.Errorf("得到 %v", err)
		}
	})
}
