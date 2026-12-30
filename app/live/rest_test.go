package live_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/apptest"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/memories"
	"github.com/liustack/mywhale/app/routines"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

const reason = "escalate sandbox to danger-full-access: "

func TestApprovalIsShownWholeAndDecided(t *testing.T) {
	for _, yes := range []bool{true, false} {
		run(t, func(r *rig) {
			id := r.NewWhale("小鲸", "")
			v := r.watch(id, 100)
			var told atomic.Int32
			defer r.sv.Pending.Watch(func() { told.Add(1) })()
			r.Dsh.Play(id, func(t *enginetest.Turn) {
				t.Do("bash", `{"description":"发版","command":"git push --tags","timeoutMs":3000,"run_in_background":true}`, reason+"要推标签")
				t.Say("好。")
			})
			r.send(id, "发版")
			v.want("你 sent: 发版", "在做: 等批准 运行 git push --tags", "审批 pending: 运行一条命令")
			items := r.sv.Pending.Items()
			if len(items) != 1 || items[0].Whale != id || items[0].Entry != v.all()[2].ID || told.Load() < 2 {
				t.Fatalf("「需要你的」是 %+v，变化说了 %d 次", items, told.Load())
			}
			q := *items[0].Request
			if !reflect.DeepEqual(q, *v.all()[2].Request) {
				t.Errorf("两处看到的不一样：%+v 和 %+v", q, *v.all()[2].Request)
			}
			if !reflect.DeepEqual(q.Commands, []string{"git push --tags"}) || q.Suggests != "要推标签" || q.Why != "批准以后，这一步不受文件夹限制。" || q.Opaque || q.Dir != "它自己的文件夹" {
				t.Errorf("卡片是 %+v", q)
			}
			if !strings.Contains(q.Raw, "run_in_background") || strings.Contains(q.Raw, "timeoutMs") {
				t.Errorf("多出来的参数是 %q", q.Raw)
			}
			if all := r.sv.Whales.Whales(); all[0].Waiting != 1 || all[0].State != whales.Waiting {
				t.Errorf("列表里是 %+v", all[0])
			}
			decide, step, card := r.sv.Desk.Approve, "做了: 运行 git push --tags", "审批 approved: 运行一条命令"
			if !yes {
				decide, step, card = r.sv.Desk.Deny, "做了: 跳过 运行 git push --tags", "审批 denied: 运行一条命令"
			}
			r.must(decide(q.ID))
			v.want("你 sent: 发版", step, card, "它: 好。")
			v.same(r, id)
			if n := len(r.sv.Pending.Items()); n != 0 {
				t.Errorf("还有 %d 件", n)
			}
			if err := decide(q.ID); err == nil || err.Error() != "已经定过了。" {
				t.Errorf("定第二次得到 %v", err)
			}
		})
	}
}

// 推迟了的不在「需要你的」里，左栏也不亮橙的，对话里的那张还能定。什么都没批准，它还停着。
func TestLaterIsNotADecision(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		ran := false
		var got []engine.Answer
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			ran = t.Do("bash", `{"command":"git push --tags"}`, reason+"要推标签")
			got = t.Question(engine.Question{ID: "q", Text: "哪天？", Choices: []engine.Choice{{Label: "周六 (Recommended)"}, {Label: "周日"}}})
			t.Say("好。")
		})
		r.send(id, "发版")
		card := func() *approvals.Request { return v.all()[2].Request }
		until, err := r.sv.Desk.Later(card().ID)
		r.must(err)
		if len(r.sv.Pending.Items()) != 0 || !card().PutOff() || !card().Later.Equal(until) {
			t.Errorf("推迟以后「需要你的」还有 %d 件，卡片是 %+v", len(r.sv.Pending.Items()), card())
		}
		if k := r.sv.Whales.Whales()[0]; k.Waiting != 0 || k.PutOff != 1 || k.State != whales.Idle {
			t.Errorf("列表里是 %+v", k)
		}
		r.must(r.sv.Desk.TakeUp(card().ID))
		if len(r.sv.Pending.Items()) != 1 || !card().Open() || ran {
			t.Errorf("叫回来以后「需要你的」有 %d 件，卡片是 %+v，做了 %v", len(r.sv.Pending.Items()), card(), ran)
		}
		_, err = r.sv.Desk.Later(card().ID)
		r.must(err)
		r.must(r.sv.Desk.Approve(card().ID))
		if !ran {
			t.Error("推迟着批准的没做")
		}

		q := r.sv.Pending.Items()[0].Question
		if want := []approvals.Option{{Title: "周六", Suggested: true}, {Title: "周日"}}; !reflect.DeepEqual(q.Options, want) {
			t.Errorf("选项是 %+v", q.Options)
		}
		_, err = r.sv.Desk.Later(q.ID)
		r.must(err)
		r.must(r.sv.Desk.Answer(q.ID, []int{0}, ""))
		if len(got) != 1 || !slices.Equal(got[0].Choices, []string{"周六 (Recommended)"}) {
			t.Errorf("它收到的是 %+v", got)
		}
		if q := v.all()[len(v.all())-2].Question; q == nil || !slices.Equal(q.Picked, []int{0}) || q.Reply != "" {
			t.Errorf("答完的卡片是 %+v", q)
		}
	})
}

// 鲸鱼建议设成自动化的，是对话里的一张卡，不进「需要你的」。收下照你改过的存，不用了就收成一行。
func TestASuggestedAutomationIsACard(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		suggest := func(title string) (o routines.Offer) {
			t.Helper()
			r.Dsh.Play(id, func(turn *enginetest.Turn) {
				if answer, refused := turn.Ours("routine_propose", map[string]any{"title": title, "prompt": title + "，一句话说完", "cron": "0 8 * * *"}); refused {
					t.Errorf("没让它提：%s", answer)
				}
				turn.Say("好。")
			})
			r.send(id, title)
			for _, e := range v.all() {
				if e.Kind == chat.Offer {
					o = *e.Offer
				}
			}
			return o
		}
		status := func(offer int64) (out routines.OfferStatus) {
			for _, e := range v.all() {
				if e.Offer != nil && e.Offer.ID == offer {
					out = e.Offer.Status
				}
			}
			return out
		}
		o := suggest("早上的新闻")
		if o.Status != routines.OfferOpen || o.Whale != id || !strings.HasPrefix(o.When, "每天 08:00") || o.Spec.Title != "早上的新闻" || o.Spec.Trigger.Cron != "0 8 * * *" {
			t.Fatalf("卡片是 %+v", o)
		}
		if n := len(r.sv.Pending.Items()); n != 0 {
			t.Errorf("「需要你的」有 %d 件", n)
		}
		if k := r.sv.Whales.Whales()[0]; k.Waiting != 0 || k.State == whales.Waiting {
			t.Errorf("列表里是 %+v", k)
		}
		s := o.Spec
		s.Trigger.Cron = "30 7 * * *"
		made, err := r.sv.Routines.Take(o.ID, s, false)
		r.must(err)
		if !strings.HasPrefix(made.When, "每天 07:30") || status(o.ID) != routines.OfferTaken || len(r.sv.Routines.Routines(id)) != 1 {
			t.Errorf("设成了 %+v，建议是 %q", made, status(o.ID))
		}
		if err := r.sv.Routines.Decline(o.ID); err == nil || err.Error() != "已经定过了。" {
			t.Errorf("收下以后又说不用：%v", err)
		}
		o = suggest("晚上的总结")
		r.must(r.sv.Routines.Decline(o.ID))
		if status(o.ID) != routines.OfferDeclined || len(r.sv.Routines.Routines(id)) != 1 {
			t.Errorf("说了不用以后建议是 %q", status(o.ID))
		}
		v.same(r, id)
	})
}

// 写到自己文件夹外面，dsh 先挡一次，再拿同一件事来问。你看到的是一件事，不是写了两回、有一回没成。
func TestApprovalOfARefusedStepIsOneStep(t *testing.T) {
	for _, tool := range []struct{ name, args, does string }{
		{"write", `{"file_path":"/x/b.txt","content":"二"}`, "写 /x/b.txt"},
		{"bash", `{"command":"touch /x/b.txt","description":"建"}`, "运行 touch /x/b.txt"},
	} {
		for _, yes := range []bool{true, false} {
			run(t, func(r *rig) {
				id := r.NewWhale("小鲸", "")
				v := r.watch(id, 100)
				r.Dsh.Play(id, func(t *enginetest.Turn) {
					t.Use("read", `{"file_path":"/x/a.txt"}`, "一")
					t.Outside(tool.name, tool.args, "要写到外面")
					t.Say("好。")
				})
				r.send(id, "写")
				v.want("你 sent: 写", "在做: 读 /x/a.txt，等批准 "+tool.does, "审批 pending: "+v.all()[2].Request.Title)
				ask := r.sv.Pending.Items()[0].Request
				if yes {
					r.must(r.sv.Desk.Approve(ask.ID))
					v.want("你 sent: 写", "做了: 读 /x/a.txt，"+tool.does, "审批 approved: "+ask.Title, "它: 好。")
				} else {
					r.must(r.sv.Desk.Deny(ask.ID))
					v.want("你 sent: 写", "做了: 读 /x/a.txt，跳过 "+tool.does, "审批 denied: "+ask.Title, "它: 好。")
				}
				v.same(r, id)
			})
		}
	}
}

func TestApprovalShowsTheFiles(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		dir := t.TempDir()
		old := filepath.Join(dir, "a.txt")
		if err := os.WriteFile(old, []byte("一\n二\n三\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		binary := filepath.Join(dir, "b.bin")
		if err := os.WriteFile(binary, []byte{0, 1, 2}, 0o600); err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			tool, args string
			title      string
			changes    []approvals.Change
			raw        string // 该在原文里的一段，空着就是不该有原文
		}{
			{"write", fmt.Sprintf(`{"file_path":%q,"content":"新"}`, old), "写 a.txt", []approvals.Change{{Path: old, File: old, Before: "一\n二\n三\n", After: "新"}}, ""},
			{"write", fmt.Sprintf(`{"file_path":"%s/c.txt","content":"新"}`, dir), "写 c.txt", []approvals.Change{{Path: dir + "/c.txt", After: "新", New: true}}, ""},
			{"write", fmt.Sprintf(`{"file_path":%q,"content":"新"}`, binary), "写 b.bin", []approvals.Change{{Path: binary, File: binary, After: "新"}}, "读不了它现在的内容"},
			{"write", `{"file_path":"/x"}`, "写 x", nil, ""},
			{"edit", fmt.Sprintf(`{"file_path":%q,"old_string":"二","new_string":"2"}`, old), "改 a.txt", []approvals.Change{{Path: old, File: old, Before: "一\n二\n三\n", After: "一\n2\n三\n"}}, ""},
			{"edit", fmt.Sprintf(`{"file_path":%q,"old_string":"没有","new_string":"2"}`, old), "改 a.txt", []approvals.Change{{Path: old, File: old, Before: "没有", After: "2"}}, ""},
			{"apply_patch", fmt.Sprintf(`{"input":"*** Begin Patch\n*** Update File: %s\n@@\n 一\n-二\n+2\n*** Delete File: %s\n*** Add File: /n\n+好\n*** End Patch\n"}`, old, old), "删掉 a.txt，改 2 个文件", []approvals.Change{
				{Path: old, File: old, Before: "@@\n一\n二\n", After: "@@\n一\n2\n"}, {Path: old, File: old, Before: "一\n二\n三\n", Removed: true}, {Path: "/n", After: "好\n", New: true}}, ""},
			{"apply_patch", `{"input":"看不懂的补丁"}`, "改 0 个文件", nil, "看不懂的补丁"},
			{"schedule_create", `{"every":"1h"}`, "用 schedule_create", nil, `"every": "1h"`},
		} {
			r.Dsh.Play(id, func(t *enginetest.Turn) { t.Do(c.tool, c.args, "") })
			r.send(id, "做")
			q := r.sv.Pending.Items()[0].Request
			if q.Title != c.title || !reflect.DeepEqual(q.Changes, c.changes) || !strings.Contains(q.Raw, c.raw) || (c.raw == "") != (q.Raw == "") {
				t.Errorf("%s %s\n得到 %q %+v 原文 %q", c.tool, c.args, q.Title, q.Changes, q.Raw)
			}
			r.must(r.sv.Desk.Deny(q.ID))
		}
	})
}

// 收不回来的命令，标题写会没掉什么，标成收不回来。认不出的和平常一样，一个字都不多说。
func TestApprovalSaysWhatIsLost(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		home, err := os.UserHomeDir()
		r.must(err)
		for _, c := range []struct {
			tool, args string
			title      string
			loses      bool
		}{
			{"bash", `{"command":"find . -name '*.log' -delete"}`, "删掉这个文件夹里找到的文件", true},
			{"bash", fmt.Sprintf(`{"command":"rm -rf %s/old"}`, home), "删掉 ~/old", true},
			{"bash", `{"command":"git reset --hard && git clean -fdx"}`, "丢掉还没提交的改动，删掉 Git 没在管的文件", true},
			{"apply_patch", `{"input":"*** Begin Patch\n*** Delete File: /x/a.md\n*** End Patch\n"}`, "删掉 a.md", true},
			{"bash", `{"command":"rm -rf \"$DIR\""}`, "删掉一些文件，具体是哪些要看命令", true},
			{"bash", `{"command":"echo \"rm -rf $DIR\""}`, "运行一条命令", false},
			{"bash", `{"command":"sh clean.sh \"$DIR\""}`, "运行一条命令", false},
			{"bash", `{"command":"make"}`, "运行一条命令", false},
			{"write", `{"file_path":"/x/a.md","content":"rm -rf x"}`, "写 a.md", false},
		} {
			r.Dsh.Play(id, func(t *enginetest.Turn) { t.Do(c.tool, c.args, "") })
			r.send(id, "做")
			q := r.sv.Pending.Items()[0].Request
			if q.Title != c.title || q.Loses != c.loses || q.Why != "" {
				t.Errorf("%s\n得到 %q，收不回来 %v，另外写着 %q", c.args, q.Title, q.Loses, q.Why)
			}
			r.must(r.sv.Desk.Deny(q.ID))
		}
	})
}

// 要文件夹和要新鲸鱼的卡片，说得清同意了会怎样。同意了新鲸鱼，它拿着那段开头开工，输入框里不留。
func TestRequestsSayWhatAgreeingMeans(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		dir, err := filepath.EvalSymlinks(t.TempDir())
		r.must(err)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("folder_request", map[string]any{"path": dir, "reason": "发票在那里"})
			t.Ours("whale_propose", map[string]any{"codename": "发票", "duty": "管发票", "message": "管发票"})
		})
		r.send(id, "整理发票")
		items := r.sv.Pending.Items()
		if len(items) != 2 {
			t.Fatalf("「需要你的」里有 %d 件", len(items))
		}
		folder, whale := items[0].Request, items[1].Request
		if folder.Title != "改一个文件夹里的东西" || folder.Dir != dir || folder.Suggests != "发票在那里" || folder.Why != "批准以后，这头鲸鱼就能改里面的东西，不再逐个问你。" || folder.Raw != "" {
			t.Errorf("要文件夹的卡片是 %+v", folder)
		}
		if whale.Title != "新目标：发票" || whale.Goal == nil || whale.Goal.Codename != "发票" || whale.Goal.Goal != "管发票" || whale.Raw != "" {
			t.Errorf("要新鲸鱼的卡片是 %+v", whale)
		}
		if got := r.sv.Desk.Proposed(whale.ID); got != 0 {
			t.Errorf("还没同意，建出了第 %d 头", got)
		}
		r.must(r.sv.Desk.Approve(whale.ID))
		r.Sleep(time.Second)
		made := r.sv.Desk.Proposed(whale.ID)
		if made == 0 || r.sv.Conversations.Draft(made).Text != "" {
			t.Fatalf("同意以后是第 %d 头，它的输入框里是 %q", made, r.sv.Conversations.Draft(made).Text)
		}
		opened := false
		for _, e := range r.sv.Conversations.Entries(made, 0, 20) {
			opened = opened || e.Handover != nil && e.Handover.Opening && e.Handover.What == "管发票"
		}
		if !opened {
			t.Errorf("新鲸鱼的对话里没有那段开头：%+v", r.sv.Conversations.Entries(made, 0, 20))
		}
	})
}

// 改什么都先问的鲸鱼要把东西移到废纸篓，卡片上一样一行，写全是哪一个。没批准之前都在原处。
func TestTheCardAboutTheTrashNamesEveryThing(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.must(r.sv.Whales.SetPermission(id, whales.ReadOnly))
		dir, err := filepath.EvalSymlinks(t.TempDir())
		r.must(err)
		old, pic := filepath.Join(dir, "旧的"), filepath.Join(dir, "旧.png")
		r.must(os.Mkdir(old, 0o755))
		r.must(os.WriteFile(pic, []byte("x"), 0o644))
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("trash_put", map[string]any{"paths": []string{old, pic}})
			t.Say("移走了")
		})
		r.send(id, "这两样不要了")
		items := r.sv.Pending.Items()
		if len(items) != 1 {
			t.Fatalf("「需要你的」里有 %d 件", len(items))
		}
		q := items[0].Request
		if q.Title != "把 旧的、旧.png 移到废纸篓" || q.Why != "" || q.Raw != "" || q.Opaque || q.Loses || q.Icon != kit.SymDelete {
			t.Errorf("卡片是 %+v", q)
		}
		if want := []approvals.Fact{{Icon: kit.SymFolder, Now: old}, {Icon: kit.SymFile, Now: pic}}; !slices.Equal(q.Facts, want) {
			t.Errorf("卡片上列着 %+v，应当是 %+v", q.Facts, want)
		}
		if _, err := os.Stat(pic); err != nil {
			t.Errorf("还没批准就没了：%v", err)
		}
		r.must(r.sv.Desk.Approve(q.ID))
		if _, err := os.Stat(pic); err == nil {
			t.Error("批准以后还在")
		}
	})
}

// 自家的工具都有说法，不把工具名甩给用户。
func TestOurToolsHaveWords(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			for _, set := range tools.Sets {
				for _, name := range tools.Names(set) {
					t.Use(toolname.In(string(set), name), "{}", "")
				}
			}
		})
		r.send(id, "都来一遍")
		if got := strings.Join(v.lines(), "\n"); strings.Contains(got, "mcp__") {
			t.Errorf("对话是\n%s", got)
		}
	})
}

// 载入工具不是用户关心的事：不算一步，也不把前后的动作断成两条。只有它的时候什么都不显示。
func TestLoadingToolsIsNotShown(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		load := func(t *enginetest.Turn) {
			t.Use("mcp__mywhale-kit__load_tools", `{"tools":["routine_create"]}`, "Loaded")
		}
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"ls"}`, "")
			load(t)
			t.Use("bash", `{"command":"pwd"}`, "")
			t.Say("好了")
		}, func(t *enginetest.Turn) {
			load(t)
			t.Say("都好")
		})
		r.send(id, "看看")
		r.send(id, "再看看")
		var kinds []chat.Kind
		steps := 0
		for _, e := range v.all() {
			kinds = append(kinds, e.Kind)
			if e.Activity != nil {
				steps += len(e.Activity.Steps)
			}
		}
		if want := []chat.Kind{chat.User, chat.Tool, chat.Whale, chat.User, chat.Whale}; !slices.Equal(kinds, want) || steps != 2 {
			t.Errorf("有 %d 步，对话是\n%s", steps, strings.Join(v.lines(), "\n"))
		}
	})
}

// 看不到要做什么的，卡片上要说看不到。
func TestUnseenApprovalSaysSo(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Ask("别处的", "bash", "做点事") })
		r.send(id, "做")
		if q := r.sv.Pending.Items()[0].Request; !q.Opaque {
			t.Errorf("得到 %+v", q)
		}
	})
}

func TestLapsedApprovalCanBeApprovedOnceMore(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		do := func(t *enginetest.Turn) { t.Do("bash", `{"command":"make"}`, "编译") }
		r.Dsh.Play(id, do)
		r.send(id, "编译")
		r.Dsh.Crash()
		r.Sleep(5 * time.Second)
		card := v.all()[2].Request
		if card.Verdict != approvals.Lapsed || !card.Again {
			t.Fatalf("进程没了，卡片是 %+v", card)
		}
		r.Dsh.Play(id, do)
		r.must(r.sv.Desk.Approve(card.ID))
		r.Sleep(5 * time.Second)
		if card = v.all()[2].Request; card.Verdict != approvals.Approved || card.Again {
			t.Errorf("再批准以后卡片是 %+v", card)
		}
		got := strings.Join(v.lines(), "\n")
		if !strings.Contains(got, "你批准过一模一样的动作，直接放行了：运行 make") {
			t.Errorf("对话是\n%s", got)
		}
		v.same(r, id)
		r.again(r.Restart)
		if card = r.watch(id, 100).all()[2].Request; card.Verdict != approvals.Approved || card.Again {
			t.Errorf("重开以后卡片是 %+v", card)
		}
	})
}

func TestQuestionIsAnsweredOrLapses(t *testing.T) {
	ask := func(t *enginetest.Turn) {
		t.Question(engine.Question{ID: "q", Text: "用哪个？", Choices: []engine.Choice{{Label: "甲", Detail: "快"}, {Label: "乙"}}})
	}
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, ask, ask, ask)
		r.send(id, "一")
		v.want("你 sent: 一", `提问 [] "" 作废=false: 用哪个？`)
		q := r.sv.Pending.Items()[0].Question
		if !reflect.DeepEqual(q.Options, []approvals.Option{{Title: "甲", Detail: "快"}, {Title: "乙"}}) {
			t.Errorf("选项是 %+v", q.Options)
		}
		r.must(r.sv.Desk.Answer(q.ID, []int{1}, ""))
		r.send(id, "二")
		r.must(r.sv.Desk.Answer(r.sv.Pending.Items()[0].Question.ID, nil, "都不用"))
		r.send(id, "三")
		r.must(r.sv.Conversations.Stop(id))
		r.Sleep(5 * time.Second)
		v.want("你 sent: 一", `提问 [1] "" 作废=false: 用哪个？`, "你 sent: 二", `提问 [] "都不用" 作废=false: 用哪个？`,
			"你 sent: 三", `提问 [] "" 作废=true: 用哪个？`, "提示 stopped: 已停｜停之前还没动手")
	})
}

// 能选好几个的，选的和写的一起交，重开以后还认得出。只能选一个的给了几个，说得出为什么不收。
func TestQuestionWithSeveralAnswers(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		choices := []engine.Choice{{Label: "甲"}, {Label: "乙"}, {Label: "丙"}}
		var got []engine.Answer
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			got = t.Question(engine.Question{ID: "many", Text: "要哪几个？", Choices: choices, Multi: true}, engine.Question{ID: "one", Text: "先做哪个？", Choices: choices})
		})
		r.send(id, "做")
		items := r.sv.Pending.Items()
		many, one := items[0].Question, items[1].Question
		if !many.Multi || one.Multi {
			t.Fatalf("得到 %+v 和 %+v", many, one)
		}
		if err := r.sv.Desk.Answer(one.ID, []int{0, 1}, ""); err == nil || err.Error() != "这个问题只能选一个。" {
			t.Errorf("给了两个，说的是 %v", err)
		}
		r.must(r.sv.Desk.Answer(one.ID, []int{2}, ""))
		r.must(r.sv.Desk.Answer(many.ID, []int{0, 2}, "再加个丁"))
		r.Settle()
		if want := []engine.Answer{{QuestionID: "many", Choices: []string{"甲", "丙"}, Text: "再加个丁"}, {QuestionID: "one", Choices: []string{"丙"}}}; !reflect.DeepEqual(got, want) {
			t.Errorf("鲸鱼收到 %+v", got)
		}
		v.want("你 sent: 做", `提问 [0 2] "再加个丁" 作废=false: 要哪几个？`, `提问 [2] "" 作废=false: 先做哪个？`)
		v.same(r, id)
	})
}

func names(ws []whales.Whale) string {
	var out []string
	for _, w := range ws {
		out = append(out, w.Name)
	}
	return strings.Join(out, " ")
}

func TestPod(t *testing.T) {
	run(t, func(r *rig) {
		p := r.sv.Whales
		var told atomic.Int32
		stop := p.Watch(func() { told.Add(1) })
		var ids []int64
		for _, name := range []string{"小鲸", "练口语", "每月对账"} {
			ids = append(ids, r.NewWhale(name, ""))
		}
		r.Settle()
		look := p.Whales()[1].Look
		if told.Load() < 4 {
			t.Errorf("建了三头，只说了 %d 次变化", told.Load())
		}
		stop()
		if err := p.Rename(ids[2], "练口语"); err == nil || err.Error() != "已经有一个目标用这个代号了。" {
			t.Errorf("重名得到 %v", err)
		}
		r.must(p.SetPinned(ids[2], true))
		if got := names(p.Whales()); got != "小鲸 每月对账 练口语" {
			t.Errorf("顺序是 %s", got)
		}
		r.must(p.SetPinned(ids[2], false))
		r.must(p.Reorder([]int64{ids[2], ids[1], ids[0]}))
		if got := names(p.Whales()); got != "小鲸 每月对账 练口语" { // 主鲸鱼总在最上面
			t.Errorf("排过以后是 %s", got)
		}
		r.must(p.Rename(ids[1], "学日语"))
		r.again(r.Restart)
		p = r.sv.Whales
		if got := names(p.Whales()); got != "小鲸 每月对账 学日语" {
			t.Errorf("重开以后是 %s", got)
		}
		if got := p.Whales()[2].Look; got != look {
			t.Errorf("改名以后脸变了：%+v，原来 %+v", got, look)
		}
		r.must(p.Delete(ids[1]))
		if got := names(p.Whales()); got != "小鲸 每月对账" {
			t.Errorf("删掉以后是 %s", got)
		}
		if err := p.Delete(ids[0]); err == nil || err.Error() != "「小鲸」不能删除。" {
			t.Errorf("删主鲸鱼得到 %v", err)
		}
	})
}

// 不是在界面上建的，长相由引擎定，底色互相避开，改名不变。
func TestWhaleWithoutALookGetsOneForGood(t *testing.T) {
	run(t, func(r *rig) {
		a, b := r.NewWhale("小鲸", ""), r.NewWhale("小鲸二号", "")
		was := r.sv.Whales.Whales()
		if was[0].Look.Sea == was[1].Look.Sea || was[0].Look.Seed != "小鲸" {
			t.Errorf("长相是 %+v 和 %+v", was[0].Look, was[1].Look)
		}
		r.must(r.sv.Whales.Rename(a, "大鲸"))
		r.must(r.sv.Whales.Rename(b, "二鲸"))
		r.again(r.Restart)
		for i, w := range r.sv.Whales.Whales() {
			if w.Look != was[i].Look {
				t.Errorf("%s 的脸变了", w.Name)
			}
		}
	})
}

// 第一句还没送出去，列表里那一行说得出在等谁。
func TestAWhaleSaysWhomItWaitsFor(t *testing.T) {
	run(t, func(r *rig) {
		a := r.NewWhale("小鲸", "")
		r.Dsh.Play(a, func(t *enginetest.Turn) { t.Pause(time.Hour) })
		r.send(a, "干活")
		goal := func(name string) int64 {
			made, err := r.CreateWhale(context.Background(), engine.NewWhale{Name: name, Duty: "去" + name, ByWhale: true})
			r.must(err)
			r.send(made.ID, "你好")
			return made.ID
		}
		id := goal("东京")
		line := func() string { return r.sv.Whales.Whales()[1].Line() }
		if got := line(); got != "正在安顿它，几秒就好" {
			t.Errorf("刚建出来，写着 %q", got)
		}
		r.Sleep(5 * time.Second)
		if got := line(); got != "ok" {
			t.Errorf("安顿好了写着 %q", got)
		}
		r.must(r.SetComputer(context.Background(), true)) // 这一样要重启 dsh 才换得上
		id = goal("大阪")
		line = func() string { return r.sv.Whales.Whales()[2].Line() }
		if got := line(); got != "在等小鲸忙完" {
			t.Errorf("列表里写着 %q", got)
		}
		r.Sleep(2 * time.Hour)
		if got := line(); got != "ok" {
			t.Errorf("轮到它以后写着 %q", got)
		}
		r.Dsh.Crash()
		r.send(id, "再来")
		if got := line(); got != "等 DeepSeek Harness 起来" {
			t.Errorf("dsh 还没起来，写着 %q", got)
		}
		r.Sleep(time.Minute)
	})
}

// 模型没回应、dsh 自己在重试时，列表里说得出来，不是一直「在想」。
func TestAWhaleSaysThatItTriesAgain(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Retry(engine.RateLimited, "429", 2, 5)
			t.Pause(time.Minute)
			t.Say("好了")
			t.Pause(time.Second)
		})
		r.send(id, "做")
		line := func() string { return r.sv.Whales.Whales()[0].Line() }
		if got := line(); got != "请求太多，在重试（2/5）" {
			t.Errorf("列表里写着 %q", got)
		}
		r.Sleep(time.Minute)
		if got := line(); got != "在想" {
			t.Errorf("通了以后写着 %q", got)
		}
		r.Sleep(time.Minute)
	})
}

func TestSeenClearsTheCount(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("**做好了**，在桌面\n第二行") })
		r.send(id, "做")
		w := r.sv.Whales.Whales()[0]
		if w.Unread != 1 || w.State != whales.Done || !strings.HasPrefix(w.Last, "做好了，在桌面") {
			t.Errorf("没看过时是 %+v", w)
		}
		r.sv.Whales.Seen(id, nil)
		if w := r.sv.Whales.Whales()[0]; w.Unread != 0 || w.State != whales.Idle {
			t.Errorf("看过以后是 %+v", w)
		}
	})
}

func TestMemories(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			if out, bad := t.Ours("memory_write", map[string]any{"content": "周五发版", "kind": "fact", "quote": "周五发"}); bad {
				t.Say(out)
			}
		})
		b := r.sv.Memories
		if got := b.Memories(id); len(got) != 0 {
			t.Fatalf("还没记就有 %+v", got)
		}
		var told atomic.Int32
		stop := b.Watch(func() { told.Add(1) })
		defer stop()
		r.send(id, "记住，周五发")
		ms := b.Memories(id)
		if len(ms) != 1 || ms[0].Text != "周五发版" || ms[0].Origin != memories.Said || ms[0].Source != "周五发" || ms[0].Entry != v.all()[0].ID {
			t.Fatalf("记住的是 %+v，对话是 %q", ms, v.lines())
		}
		if told.Load() < 2 {
			t.Error("记了一条，没说")
		}
		last := v.all()[len(v.all())-1]
		if !last.Undo || last.Text != "记住了：周五发版" || last.Detail != "「周五发」" {
			t.Errorf("对话里的那一行是 %+v", last)
		}
		m := ms[0].ID
		now := func() memories.Memory { return b.Memories(id)[0] }
		r.must(b.Rewrite(ms[0], "周六发版", ""))
		if got := now().Text; got != "周六发版" {
			t.Errorf("改成了 %q", got)
		}
		r.must(b.SetResident(m, false))
		if now().Resident {
			t.Error("去掉了还时时记着")
		}
		r.must(b.Confirm(m))
		if got := now(); !got.Resident || !got.Confirmed {
			t.Errorf("确认以后是 %+v", got)
		}
		r.must(b.Forget(m))
		if got := b.Memories(id); len(got) != 0 {
			t.Errorf("忘掉以后还有 %+v", got)
		}
		r.must(b.Restore(m))
		if got := b.Memories(id); len(got) != 1 || got[0].Text != "周六发版" || !got[0].Confirmed || !got[0].Resident {
			t.Errorf("找回来的是 %+v", got)
		}
		if err := r.sv.Conversations.Undo(id, last.ID); err == nil || err.Error() != "后来又改过，撤销不了。" {
			t.Errorf("改过以后撤销得到 %v", err)
		}
	})
}

func TestUndoAMemoryFromTheTalk(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("memory_write", map[string]any{"content": "周五发版", "kind": "fact"})
		})
		r.send(id, "记住")
		last := v.all()[len(v.all())-1]
		r.must(r.sv.Conversations.Undo(id, last.ID))
		if got := v.lines()[len(v.all())-1]; got != "提示 memory: 记住了：周五发版" {
			t.Errorf("撤销以后那一行是 %q", got)
		}
		if got := r.sv.Memories.Memories(id); len(got) != 0 {
			t.Errorf("撤销以后还记着 %+v", got)
		}
	})
}

func TestHealth(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		var told atomic.Int32
		defer r.sv.Health.Watch(func() { told.Add(1) })()
		for p, want := range map[engine.Problem]health.Problem{engine.Offline: health.Offline, engine.OutOfCredit: health.OutOfCredit, engine.SignedOut: health.SignedOut, engine.ModelError: health.ModelError,
			engine.RateLimited: health.RateLimited, engine.ServerError: health.ServerError} {
			r.Dsh.Play(id, func(t *enginetest.Turn) { t.Fail(p, "") })
			r.send(id, "做")
			if got := r.sv.Health.Problem(); got != want {
				t.Errorf("%s 显示成 %q", p, got)
			}
			if got := r.sv.Whales.Whales()[0].State; want.Alone() && got != whales.Blocked {
				t.Errorf("%s 时那头鲸鱼写着 %q", p, got)
			}
			r.must(r.sv.Health.Fix(want))
			if want == health.SignedOut { // 头一次是去登录，回来才重试
				if got := r.sv.Health.Problem(); got != want {
					t.Errorf("刚去登录就显示 %q", got)
				}
				r.must(r.sv.Health.Fix(want))
			}
			r.Sleep(5 * time.Second)
			if got := r.sv.Health.Problem(); got != health.None {
				t.Errorf("%s 办好了，还显示 %q", p, got)
			}
		}
		if told.Load() != 13 {
			t.Errorf("变了 12 次加上登记时一次，说了 %d 次", told.Load())
		}
		r.Dsh.Sicken(id, "少了工具", false)
		r.send(id, "做")
		if got := r.sv.Health.Problem(); got != health.WhaleBroken {
			t.Errorf("一头鲸鱼起不来，显示成 %q", got)
		}
		if got := r.sv.Whales.Whales()[0].State; got != whales.Blocked { // 界面靠它认出是哪一头
			t.Errorf("起不来的那头写着 %q", got)
		}
		r.Dsh.Heal(id)
		r.must(r.sv.Health.Fix(health.WhaleBroken))
		r.Sleep(5 * time.Second)
		if got := r.sv.Health.Problem(); got != health.None {
			t.Errorf("它好了，还显示 %q", got)
		}
		slices.Sort(r.opened)
		if len(r.opened) != 2 || r.opened[0] != "dsh://" || !strings.Contains(r.opened[1], "top_up") {
			t.Errorf("打开了 %q", r.opened)
		}
	})
}

func TestHoldNamesWhoIsBusy(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Minute) })
		r.send(id, "做")
		for tag, want := range map[string]string{"zh-Hans": "小鲸正在回话", "en": "小鲸 is answering"} {
			apptest.In(t, tag)
			if release, busy := r.live.Hold(); release != nil || busy != want {
				t.Errorf("它忙着，得到 %q，应当是 %q", busy, want)
			}
		}
		r.Sleep(2 * time.Minute)
		release, busy := r.live.Hold()
		if release == nil || busy != "" {
			t.Fatalf("都闲着，得到 %q", busy)
		}
		if err := r.sv.Conversations.Send(id, chat.Draft{Text: "等等"}); err == nil {
			t.Error("正要重开，却收了话")
		}
		release()
		r.send(id, "等等")
	})
}

// 支线是引擎自己起的，也要等它。挡住以后，引擎自己也不起新的。
func TestHoldWaitsForWhatTheEngineStarted(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.StartTask(id, "整理发票", func(t *enginetest.Turn) { t.Pause(time.Minute) })
		if release, busy := r.live.Hold(); release != nil || busy != "小鲸正在做「整理发票」" {
			t.Errorf("支线在跑，得到 %q", busy)
		}
		r.Sleep(10 * time.Minute)
		r.StopTask(context.Background(), 1)
		r.Sleep(time.Minute)
		at := time.Now().Add(10 * time.Minute)
		_, err := r.CreateRoutine(context.Background(), id, engine.RoutineSpec{Title: "看天气", Prompt: "看天气", Trigger: engine.RoutineTrigger{At: at}})
		r.must(err)
		release, busy := r.live.Hold()
		if release == nil {
			t.Fatalf("都闲着，得到 %q", busy)
		}
		r.Sleep(time.Hour)
		runs := func() int {
			all, err := r.RoutineRuns(context.Background(), 1)
			r.must(err)
			return len(all)
		}
		if n := runs(); n != 0 {
			t.Errorf("正要重开，自动化却跑了 %d 次", n)
		}
		release()
		r.Sleep(time.Minute)
		if n := runs(); n != 1 {
			t.Errorf("不重开了，错过的跑了 %d 次", n)
		}
	})
}

// 支线有自己的一段对话，不混进主对话里。它要批准的事照样进「需要你的」。
func TestATaskDoesNotTalkIntoTheChat(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		k := r.StartTask(id, "整理发票", func(t *enginetest.Turn) {
			t.Say("支线里的话")
			t.Do("bash", `{"command":"make"}`, "编译")
			t.Say("还在做")
			t.Pause(time.Minute)
			t.Done("好了")
		})
		if n := len(r.sv.Pending.Items()); n != 1 {
			t.Errorf("「需要你的」里有 %d 件", n)
		}
		r.must(r.sv.Desk.Approve(r.sv.Pending.Items()[0].Request.ID))
		r.Sleep(time.Second)
		if got := strings.Join(v.lines(), "\n"); strings.Contains(got, "支线里的话") || strings.Contains(got, "还在做") || strings.Contains(got, "make") {
			t.Errorf("对话是\n%s", got)
		}
		v.same(r, id)
		r.Sleep(time.Hour)
		v.same(r, id)
		if k = r.TaskNow(k.ID); k.Phase != engine.TaskClaimed {
			t.Errorf("支线是 %s", k.Phase)
		}
	})
}

// 引擎还没起来时窗口已经在了：看得到旧的，说话会说还没准备好，看过的等起来再算。
func TestBeforeTheEngineIsUp(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "你好")
		r.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		r.send(id, "没送到")
		r.live.Close()
		r.Kill()
		// 再接一台还没起的，用同一个数据库的另一份。
		eng, err := engine.New(engine.Config{DB: r.DB, Harness: nothing{}, Dir: r.Dir, Log: func(error) {}, Secrets: r.Keys})
		r.must(err)
		r.Engine, eng = eng, r.Engine
		r.attach()
		v := r.watch(id, 10)
		if n := len(v.all()); n != 3 {
			t.Errorf("引擎没起，看到 %d 条", n)
		}
		if err := r.sv.Conversations.Send(id, chat.Draft{Text: "在吗"}); err == nil || err.Error() != "还没准备好，稍等一下再试。" {
			t.Errorf("得到 %v", err)
		}
		r.sv.Whales.Seen(id, nil)
		r.live.Close()
		r.must(r.Engine.Close())
		r.Engine = eng
		r.attach()
	})
}

type nothing struct{ engine.Harness }

// 乱七八糟地来一通，照事件改出来的和重新读一遍的始终一样。事件多到引擎丢了一段也一样。
func TestEventsAddUpToWhatIsThere(t *testing.T) {
	for seed := range uint64(6) {
		run(t, func(r *rig) {
			rnd := rand.New(rand.NewPCG(seed, 1))
			id := r.NewWhale("小鲸", "")
			v := r.watch(id, 3)
			for range 12 {
				dice := rnd.Perm(8)
				r.Dsh.Play(id, func(t *enginetest.Turn) {
					for _, d := range dice {
						switch d {
						case 0:
							t.Say("一段", "话")
							t.Settle("一段话。")
						case 1:
							t.Say("又一段")
							t.Drop()
							t.Say("重来")
						case 2:
							t.Use("bash", `{"command":"ls"}`, "a")
						case 3:
							for i := range 500 {
								t.Say(fmt.Sprint(i))
							}
						case 4:
							t.Question(engine.Question{ID: "q", Text: "哪个？", Choices: []engine.Choice{{Label: "甲"}}})
						case 5:
							t.Do("bash", `{"command":"make"}`, "")
						case 6:
							t.Think("想")
							t.Pause(time.Second)
						case 7:
							if len(dice) > 0 && dice[0] > 5 {
								t.Fail(engine.ModelError, "500")
							}
						}
					}
				})
				if err := r.sv.Conversations.Send(id, chat.Draft{Text: "做"}); err != nil {
					t.Fatal(err)
				}
				for range rnd.IntN(12) {
					r.Sleep(300 * time.Millisecond)
					for _, it := range r.sv.Pending.Items() {
						if it.Question != nil {
							r.sv.Desk.Answer(it.Question.ID, []int{0}, "")
						} else if rnd.IntN(2) == 0 {
							r.sv.Desk.Approve(it.Request.ID)
						} else {
							r.sv.Desk.Deny(it.Request.ID)
						}
						r.Settle()
					}
				}
				switch rnd.IntN(4) {
				case 0:
					r.sv.Conversations.Stop(id)
				case 1:
					r.Dsh.Crash()
				}
				r.Sleep(3 * time.Second)
				v.same(r, id)
			}
			r.Logged()
		})
	}
}

// 事件流断了一截，重读一遍接上，不重不漏。
func TestLostEventsAreMadeUpFor(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 10)
		r.send(id, "先说一句")
		block := make(chan struct{})
		first := true
		_, _, stop := r.sv.Conversations.Watch(id, 1, func(chat.Event) {
			if first { // 卡住送事件的那条路，让引擎那头攒满
				first = false
				<-block
			}
		})
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Say("开头")
			t.Use("bash", `{"command":"ls"}`, "a")
			for i := range 6000 {
				t.Say(fmt.Sprint(i, " "))
			}
		})
		if err := r.sv.Conversations.Send(id, chat.Draft{Text: "写长的"}); err != nil {
			t.Fatal(err)
		}
		r.Sleep(time.Second)
		close(block)
		r.Settle()
		stop()
		v.same(r, id)
		if n := len(v.all()); n != 6 { // 两问两答，中间一步，前面一段开头
			t.Errorf("有 %d 条", n)
		}
	})
}

// 引擎没起来，窗口里要说。
func TestStartThatFailsIsTold(t *testing.T) {
	run(t, func(r *rig) {
		if err := r.live.Start(t.Context()); err == nil { // 已经起过了，引擎不答应
			t.Fatal("第二次起也成了")
		}
		if len(r.faults) != 1 || !strings.Contains(r.faults[0], "引擎没起来") {
			t.Errorf("说的是 %q", r.faults)
		}
		r.faults = nil
	})
}

// 会话记录被传了出去，引擎停着不动，下一步只有重开。
func TestAnUploadLeavesOnlyRelaunching(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		r.Dsh.Upload()
		r.Sleep(time.Hour)
		if got := r.sv.Health.Problem(); got != health.Uploaded {
			t.Fatalf("显示成 %q", got)
		}
		r.must(r.sv.Health.Fix(health.Uploaded))
		if !slices.Equal(r.opened, []string{"relaunch"}) {
			t.Errorf("做的是 %q", r.opened)
		}
	})
}

// 改职责当场存下，鲸鱼从下一轮起照新的做。
func TestSettingAWhalesDuty(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "管周报")
		r.send(id, "在吗")
		duty := func() string { return r.sv.Whales.Whales()[0].Duty }
		var told atomic.Int32
		defer r.sv.Whales.Watch(func() { told.Add(1) })()
		r.must(r.sv.Whales.SetDuty(id, " 管账本 \n"))
		if got := duty(); got != "管账本" || told.Load() == 0 {
			t.Errorf("职责是 %q，叫了 %d 声", got, told.Load())
		}
		r.Sleep(time.Minute)
		r.send(id, "在吗")
		if p := r.Dsh.Resident(id); !strings.Contains(p, "管账本") || strings.Contains(p, "管周报") {
			t.Errorf("鲸鱼读到的是 %s", p)
		}
		r.must(r.sv.Whales.SetDuty(id, ""))
		if got := duty(); got != "" {
			t.Errorf("清空以后是 %q", got)
		}
		if err := r.sv.Whales.SetDuty(99, "管账本"); err == nil {
			t.Error("没有这头鲸鱼也说改好了")
		}
	})
}
