package live_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
)

func TestReplyComesPieceByPiece(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			for _, p := range []string{"周五", "发", "版。"} {
				t.Say(p)
				t.Pause(time.Second)
			}
		})
		r.send(id, "几号发版？")
		v.want("你 sent: 几号发版？", "它在写: 周五")
		if _, pace := v.state(); pace != chat.Busy {
			t.Errorf("它在写，却说 %s", pace)
		}
		v.same(r, id)
		r.Sleep(5 * time.Second)
		v.want("你 sent: 几号发版？", "它: 周五发版。")
		if !reflect.DeepEqual(v.pieces(), []string{"发", "版。"}) {
			t.Errorf("长出来的是 %q", v.pieces())
		}
		if _, pace := v.state(); pace != chat.Resting {
			t.Errorf("它写完了，却说 %s", pace)
		}
		v.same(r, id)
	})
}

// 它正写着的时候打开对话：先读到的那些和之后来的那些有重叠，接起来不多不少。
func TestWatchingInTheMiddleMissesNothing(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		for round := range 30 {
			r.Dsh.Play(id, func(t *enginetest.Turn) {
				for i := range 300 {
					t.Say(fmt.Sprintf("字%d ", i))
				}
				t.Hang() // 不写完，写完那一下会把整条重发，盖掉前面的错
			})
			if err := r.sv.Conversations.Send(id, chat.Draft{Text: "写"}); err != nil {
				t.Fatal(err)
			}
			for range round * 20 {
				runtime.Gosched()
			}
			v := r.watch(id, 100)
			r.Settle()
			v.same(r, id)
			v.stop() // 没人看了，下一轮从头读起
			r.must(r.sv.Conversations.Stop(id))
		}
	})
}

func TestStoppedViewHearsNothingMore(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		v.stop()
		r.send(id, "你好")
		v.want()
	})
}

func TestUnsentMessageGoesOutOnce(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Do(func(f *enginetest.Faults) { f.Send = []error{errors.New("no")} })
		r.send(id, "你好")
		v.want("你 unsent: 你好")
		r.must(r.sv.Conversations.Retry(id, v.all()[0].ID))
		v.want("你 sent: 你好", "它: ok")
		if n := len(r.Dsh.Chat(id)); n != 1 {
			t.Errorf("dsh 收到了 %d 次", n)
		}
		r.Logged()
	})
}

func TestToolsInARowAreOneActivity(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Settle("我看看。")
			t.Use("read", `{"file_path":"/a/测试报告.md"}`, "第一行")
			t.Return(t.Call("bash", `{"command":"go test ./..."}`), "ok")
			c := t.Call("mcp__other__zap", `{"x":1}`)
			t.Pause(time.Second)
			t.Return(c, "")
			t.Say("好了。")
		})
		r.send(id, "看看")
		v.want("你 sent: 看看", "它: 我看看。", "在做: 读 /a/测试报告.md，运行 go test ./...，用 other 里的 zap")
		v.same(r, id)
		r.Sleep(2 * time.Second)
		v.want("你 sent: 看看", "它: 我看看。", "做了: 读 /a/测试报告.md，运行 go test ./...，用 other 里的 zap", "它: 好了。")
		if steps := v.all()[2].Activity.Steps; steps[0].Took != 0 || steps[2].Took != time.Second {
			t.Errorf("用时不对：%+v", steps)
		}
		v.same(r, id)
	})
}

// 我们自己的命令画成和工具一样的一步。带着别的命令的照实写成终端命令，说没成的不能写成做了。
func TestOurOwnCommandsAreSteps(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		plain := []string{
			"mywhale page build a.html b.html | tail -3", "cd work && mywhale guide", "for f in a b; do mywhale page build $f.html out/$f.html; done",
			"mywhale page build a.html $OUT", "mywhale guide > guide.txt", "mywhale page build --help", "(mywhale guide)", "X=1 mywhale guide", "echo mywhale guide",
		}
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			bash := func(command string) string {
				args, _ := json.Marshal(map[string]string{"command": command})
				return t.Call("bash", string(args))
			}
			t.Return(bash("mywhale guide"), "…")
			t.Return(bash("mywhale page guide 2>&1"), "…")
			t.Return(bash("mywhale page build 'my globe.html' /w/out/地球仪.html"), "Built")
			t.ReturnUnproven(bash("mywhale page build a.html b.html"), "Not built\n[exit code: 10]")
			for _, c := range plain {
				t.Return(bash(c), "")
			}
			t.Say("好了。")
		})
		r.send(id, "做个网页")
		want := "做了: 看有什么现成的能用 ，看网页怎么做 ，把网页写进一个文件 地球仪.html，把网页写进一个文件 b.html（没成）"
		for _, c := range plain {
			want += "，运行 " + c
		}
		v.want("你 sent: 做个网页", want, "它: 好了。")
	})
}

// 停下的那句话在对话中间，做过的多了只说最后几步，全的在卡片和经过里。
func TestStopAfterManyStepsIsStillOneLine(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			for _, n := range []string{"一", "二", "三", "四"} {
				t.Use("write", `{"file_path":"/a/很深/的/文件夹/第`+n+`章.txt","content":"x"}`, "")
				t.Use("bash", `{"command":"python3 -c 'print(len(open(\"第`+n+`章.txt\").read()), \"个字，够不够八百\")'"}`, "")
			}
			t.Hang()
		})
		r.send(id, "写")
		r.must(r.sv.Conversations.Stop(id))
		r.Sleep(5 * time.Second)
		ls := v.lines()
		if got, want := ls[len(ls)-1], `提示 stopped: 已停｜停之前最后几步：运行 python3 -c 'print(len(open("第三章.txt")…、写 第四章.txt、运行 python3 -c 'print(len(open("第四章.txt")…`; got != want {
			t.Errorf("对话里说\n%s\n该是\n%s", got, want)
		}
		if got := r.sv.Whales.Whales()[0].Last; got != "已停" {
			t.Errorf("左栏里说 %q", got)
		}
	})
}

func TestStopSaysWhatWasDone(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Use("edit", `{"file_path":"/a/b.go","old_string":"x","new_string":"y"}`, "")
			t.Call("bash", `{"command":"sleep 99"}`)
			t.Hang()
		})
		r.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Second })
		r.send(id, "改")
		r.must(r.sv.Conversations.Stop(id))
		if _, pace := v.state(); pace != chat.Stopping {
			t.Errorf("还没停干净，却说 %s", pace)
		}
		r.Sleep(5 * time.Second)
		v.want("你 sent: 改", "做了: 改 /a/b.go，运行 sleep 99（没成）", "提示 stopped: 已停｜停之前：改 b.go")
		if got := v.walked(); !reflect.DeepEqual(got, []chat.Pace{chat.Busy, chat.Stopping, chat.Resting}) {
			t.Errorf("忙不忙走过 %v", got)
		}
		v.same(r, id)
	})
}

// 写一个很长的文件要一两分钟，写完才动手。这段时间说得出在写哪个，后来才点开的也一样。
func TestAFileIsNamedWhileItIsWritten(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		drafts := func(t *enginetest.Turn) {
			t.Draft("bash", `{"description":"看看"}`)
			t.Pause(time.Second)
			t.Draft("write", `{"file_path":"/a/鹈鹕.html"}`)
			t.Pause(time.Minute)
			t.Use("write", `{"file_path":"/a/鹈鹕.html","content":"<svg>"}`, "")
			t.Pause(time.Minute)
		}
		check := func(when string, v *view, want string) {
			t.Helper()
			if got := v.drafts(); got != want {
				t.Errorf("%s：说在写 %q，应当是 %q", when, got, want)
			}
		}
		v := r.watch(id, 100)
		r.Dsh.Play(id, drafts)
		r.send(id, "画一只")
		check("写的是命令", v, "")
		r.Sleep(time.Second)
		check("写到一半", v, "write /a/鹈鹕.html")
		check("写到一半才点开", r.watch(id, 100), "write /a/鹈鹕.html")
		if got := r.sv.Whales.Whales()[0].Doing; got != "正在写 鹈鹕.html" {
			t.Errorf("胶囊上说 %q", got)
		}
		r.Sleep(time.Minute)
		check("写完了", v, "")
		r.Sleep(time.Minute)

		k := r.StartTask(id, "画网页", drafts)
		in := &view{t: r.T}
		in.mu.Lock()
		in.entries, in.pace, in.stop = r.sv.Conversations.Inside(k.ID, 100, in.take)
		in.mu.Unlock()
		r.Sleep(2 * time.Second)
		check("支线写到一半", in, "write /a/鹈鹕.html")
		r.Sleep(time.Minute)
		check("支线写完了", in, "")
	})
}

// 支线在跑、在等你，或者只剩一条命令在跑，它自己这会儿没在想。停还是停得下。
func TestOnlyItsOwnWorkCountsAsBusy(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		pace := func(when string, want chat.Pace) {
			t.Helper()
			if _, got := v.state(); got != want {
				t.Errorf("%s：%s，应当是 %s", when, got, want)
			}
		}
		k := r.StartTask(id, "整理照片", func(t *enginetest.Turn) {
			t.Pause(time.Hour)
			t.Do("bash", `{"command":"rm a"}`, "")
			t.Hang()
		})
		pace("支线在跑", chat.Waiting)
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Pause(time.Minute) })
		r.send(id, "在吗")
		pace("它自己在回你", chat.Busy)
		r.Sleep(time.Minute)
		pace("回完了", chat.Waiting)
		r.Sleep(time.Hour)
		pace("支线在等你", chat.Waiting)
		if _, inside, stop := r.sv.Conversations.Inside(k.ID, 10, func(chat.Event) {}); inside != chat.Waiting {
			t.Errorf("支线自己那一页：%s", inside)
		} else {
			stop()
		}
	})
}

func TestAmendedWordsTakeThePlaceOfTheOld(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		note := filepath.Join(t.TempDir(), "说明.txt")
		if err := os.WriteFile(note, []byte("abc"), 0o600); err != nil {
			t.Fatal(err)
		}
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "周四发", Attachments: []chat.Attachment{{Name: "说明.txt", Path: note, Size: 3}}}))
		first := v.all()[0].ID
		r.must(r.sv.Conversations.Amend(id, first, chat.Draft{Text: "周五发"}))
		v.want("它: ok", "你 sent: 周五发", "它: ok")
		if got := v.all()[1].Attachments; len(got) != 1 || got[0].Name != "说明.txt" {
			t.Errorf("原来带的附件没了：%+v", got)
		}
		v.same(r, id)
		if err := r.sv.Conversations.Amend(id, first, chat.Draft{Text: "周六发"}); err == nil || !strings.Contains(err.Error(), "最后一句") {
			t.Errorf("改的不是最后一句，得到 %v", err)
		}
	})
}

// 旧的一页页往前取：不缺、不重，连着的工具动作不会被切成两半。
func TestPagesJoinWithoutSeams(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		for i := range 14 { // 引擎一次给 100 条，切口正好落在工具动作中间
			r.Dsh.Play(id, func(t *enginetest.Turn) {
				for j := range 6 {
					t.Use("read", fmt.Sprintf(`{"file_path":"/%d/%d"}`, i, j), "")
				}
				t.Say(fmt.Sprintf("读完第 %d 批", i))
			})
			r.send(id, fmt.Sprintf("读第 %d 批", i))
		}
		whole := r.sv.Conversations.Entries(id, 0, 1000)
		if len(whole) != 42 {
			t.Fatalf("应当有 42 条，得到 %d：\n%s", len(whole), strings.Join(lines(whole), "\n"))
		}
		for _, size := range []int{1, 2, 5, 11} {
			v := r.watch(id, size)
			got := append([]chat.Entry{}, v.all()...)
			for {
				page := r.sv.Conversations.Entries(id, got[0].ID, size)
				got = append(append([]chat.Entry{}, page...), got...)
				if len(page) < size {
					break
				}
			}
			if !reflect.DeepEqual(got, whole) {
				t.Errorf("每页 %d 条拼起来是\n%s", size, strings.Join(lines(got), "\n"))
			}
			v.stop()
		}
	})
}

func TestTalkIsThereAfterARestart(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.send(id, "你好")
		r.Dsh.Do(func(f *enginetest.Faults) { f.SendHangs = true })
		r.send(id, "没送到的")
		r.again(r.Kill)
		v := r.watch(id, 100)
		v.want("你 sent: 你好", "它: ok", "你 unsent: 没送到的")
	})
}

func TestDshGoingAwayIsTold(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("写到一"); t.Hang() })
		r.send(id, "写")
		r.Dsh.Crash()
		r.Sleep(5 * time.Second)
		v.want("你 sent: 写", "它: 写到一", "提示 error: 刚才断了，没做完。说一声就接着来。")
		v.same(r, id)
	})
}

func TestFailureNamesTheProblem(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Fail(engine.Offline, "dial tcp") })
		r.send(id, "写")
		v.want("你 sent: 写", "提示 offline: 没做完：网络断了")
	})
}

func TestAnswerCutOffAtTheLimitCanGoOn(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		r.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("第一章"); t.Settle("第一章"); t.Fail(engine.TooLong, "") })
		r.send(id, "写长点")
		v.want("你 sent: 写长点", "它: 第一章", "提示 info: 写到长度上限，停在这里了")
		if es := v.all(); !es[len(es)-1].Cut {
			t.Error("应当能接着写")
		}
		if got := r.sv.Health.Problem(); got != health.None {
			t.Errorf("这不算出毛病，显示成 %q", got)
		}
		v.same(r, id)
	})
}

// dsh 没照你说的做，照实说出来是哪一件。
func TestDshGoingAgainstADecisionIsTold(t *testing.T) {
	for yes, want := range map[bool]string{
		true:  "提示 alarm: 你批准了，DeepSeek Harness 却没让它做。｜运行 rm -r build",
		false: "提示 alarm: 没经你同意就动手了，已经叫停。｜运行 rm -r build",
	} {
		run(t, func(r *rig) {
			id := r.NewWhale("小鲸", "")
			v := r.watch(id, 100)
			r.Dsh.Play(id, func(t *enginetest.Turn) {
				t.Defy(t.Call("bash", `{"command":"rm -r build"}`), "bash", "清")
				t.Pause(time.Second)
				t.Say("好")
			})
			r.send(id, "清理")
			decide := r.sv.Desk.Approve
			if !yes {
				decide = r.sv.Desk.Deny
			}
			r.must(decide(r.sv.Pending.Items()[0].ID))
			r.Sleep(time.Minute)
			if got := v.lines(); !slices.Contains(got, want) {
				t.Errorf("同意=%v，对话是 %q", yes, got)
			}
			v.same(r, id)
		})
	}
}

func TestDraftsSurvive(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		c := r.sv.Conversations
		note := filepath.Join(t.TempDir(), "说明.txt")
		r.must(os.WriteFile(note, []byte("周四"), 0o600))
		dir := t.TempDir()
		files := []chat.Attachment{{Name: "说明.txt", Path: note, Size: 6}, {Name: "发票", Path: dir, Folder: true}, {Name: "灯笼.html", Path: note, Size: 6, InPlace: true}}
		c.SaveDraft(id, chat.Draft{Text: "写了"})
		c.SaveDraft(id, chat.Draft{Text: "写了一半", Attachments: files})
		if got := c.Draft(id); got.Text != "写了一半" || !slices.Equal(got.Attachments, files) {
			t.Errorf("草稿是 %+v", got)
		}
		r.again(r.Restart) // 关掉时把还没写下的写下
		if got := r.sv.Conversations.Draft(id); got.Text != "写了一半" || !slices.Equal(got.Attachments, files) {
			t.Errorf("重开以后草稿是 %+v", got)
		}
		r.sv.Conversations.SaveDraft(id, chat.Draft{Text: "又改了"})
		r.Sleep(5 * time.Second)
		r.again(r.Kill) // 断电也在
		if got := r.sv.Conversations.Draft(id); got.Text != "又改了" || len(got.Attachments) != 0 {
			t.Errorf("断电以后草稿是 %+v", got)
		}
	})
}

func TestPastedPictureIsKept(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v := r.watch(id, 100)
		png := []byte("\x89PNG\r\n\x1a\nxxxx")
		pic := chat.Attachment{Name: "粘贴的图片 1.png", Path: filepath.Join(t.TempDir(), "粘贴的图片 1.png"), Size: int64(len(png)), Shape: files.Shape{W: 640, H: 400}}
		r.must(os.WriteFile(pic.Path, png, 0o600))
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "看", Attachments: []chat.Attachment{pic}}))
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "再看", Attachments: []chat.Attachment{pic}}))
		var paths []string
		for _, e := range v.all() {
			for _, a := range e.Attachments {
				got, err := os.ReadFile(a.Path)
				if err != nil || string(got) != string(png) || a.Shape != pic.Shape {
					t.Errorf("附件 %+v 不是原来那张：%v", a.Path, err)
				}
				paths = append(paths, a.Path)
			}
		}
		if len(paths) != 2 || paths[0] == paths[1] {
			t.Fatalf("两张同名的图存在 %q", paths)
		}
		if at := r.Dsh.Chat(id)[0].Attachments; len(at) != 1 || at[0].Path != paths[0] || at[0].MIME != "image/png" {
			t.Errorf("交给 dsh 的是 %+v", at)
		}
	})
}

// 文件夹不抄，说的是原来那一个，重开以后还是文件夹。
func TestAFolderStaysWhereItIs(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		dir := filepath.Join(t.TempDir(), "发票")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "归一下", Attachments: []chat.Attachment{{Name: "发票", Path: dir, Folder: true}}}))
		p := r.Dsh.Chat(id)[0]
		if len(p.Attachments) != 0 || !strings.Contains(p.Text, dir) {
			t.Errorf("交给 dsh 的是 %+v", p)
		}
		if es, _ := os.ReadDir(filepath.Join(r.Dir, "whales", fmt.Sprint(id), "inbox")); len(es) != 0 {
			t.Errorf("抄了 %d 份", len(es))
		}
		if all := r.sv.Folders.Folders(); len(all) != 0 {
			t.Errorf("交出去的文件夹多了 %+v", all)
		}
		r.again(r.Restart)
		if got := r.watch(id, 100).all()[0].Attachments; len(got) != 1 || !got[0].Folder || got[0].Path != dir {
			t.Errorf("重开以后是 %+v", got)
		}
	})
}

// 对着看的那个文件不抄，说的是它自己在哪，鲸鱼改的才是你正看着的那一份。
func TestTheFileYouLookAtIsNotCopied(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		path := filepath.Join(t.TempDir(), "灯笼.html")
		r.must(os.WriteFile(path, []byte("<h1>灯笼</h1>"), 0o600))
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "标题大一点", Attachments: []chat.Attachment{{Name: "灯笼.html", Path: path, Size: 15, InPlace: true}}}))
		p := r.Dsh.Chat(id)[0]
		if len(p.Attachments) != 0 || !strings.Contains(p.Text, "\n- file: "+path+"\n") || !strings.HasSuffix(p.Text, "标题大一点") {
			t.Errorf("交给 dsh 的是 %+v", p)
		}
		if es, _ := os.ReadDir(filepath.Join(r.Dir, "whales", fmt.Sprint(id), "inbox")); len(es) != 0 {
			t.Errorf("抄了 %d 份", len(es))
		}
		if got := r.watch(id, 100).all()[0].Attachments; len(got) != 1 || got[0].Path != path || got[0].Name != "灯笼.html" {
			t.Errorf("对话里带的是 %+v", got)
		}
	})
}

// 太大的也收一份，只是不上传，话里说的是收好的那份在哪。
func TestALargeFileIsNotUploaded(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		for name, size := range map[string]int64{"刚好.mov": engine.UploadLimit, "大一点.mov": engine.UploadLimit + 1} {
			path := filepath.Join(t.TempDir(), name)
			if err := errors.Join(os.WriteFile(path, nil, 0o600), os.Truncate(path, size)); err != nil {
				t.Fatal(err)
			}
			r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "看看", Attachments: []chat.Attachment{{Name: name, Path: path, Size: size}}}))
			all := r.Dsh.Chat(id)
			p, kept := all[len(all)-1], filepath.Join(r.Dir, "whales", fmt.Sprint(id), "inbox", name)
			if up := len(p.Attachments) == 1; up != (size <= engine.UploadLimit) || strings.Contains(p.Text, "- file: "+kept+"\n") == up {
				t.Errorf("%s 上传了没有：%v，话是 %q", name, up, p.Text)
			}
			if strings.Contains(p.Text, path) {
				t.Errorf("话里带着你电脑上的路径：%q", p.Text)
			}
		}
	})
}

// 界面上的搜索新的在前，不看哪条更贴。给鲸鱼的那种按贴合程度排，不能串到这边来。
func TestSearchPutsTheNewestFirst(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		for _, text := range []string{
			"周报里写了灯塔和栈桥，" + strings.Repeat("后面全是别的，", 40), "栈桥先不管", "灯塔也先不管", "栈桥再说", "灯塔再说",
		} {
			r.send(id, text)
			r.Sleep(time.Second)
		}
		var got []string
		for _, h := range r.sv.Conversations.Search(chat.Quest{Text: "灯塔 栈桥 码头"}, 3) {
			got = append(got, h.Text)
		}
		if want := []string{"灯塔再说", "栈桥再说", "灯塔也先不管"}; !reflect.DeepEqual(got, want) {
			t.Errorf("搜到 %q，期望 %q", got, want)
		}
		all := r.sv.Conversations.Search(chat.Quest{Text: "灯塔 栈桥 码头"}, 10)
		if n := len([]rune(all[len(all)-1].Text)); len(all) != 5 || n < 60 || n > 90 {
			t.Errorf("%d 条，最早那条给了 %d 个字，期望 5 条、80 字左右", len(all), n)
		}
	})
}

func TestSearchFindsWhatIsShown(t *testing.T) {
	run(t, func(r *rig) {
		a, b := r.NewWhale("小鲸", ""), r.NewWhale("练口语", "")
		r.send(a, "周报发给谁")
		r.Sleep(time.Second)
		r.send(b, "周报翻成英文")
		r.Sleep(time.Second)
		r.send(a, "周报什么时候写")
		v := r.watch(a, 100)
		last := v.all()[len(v.all())-2]
		r.must(r.sv.Conversations.Amend(a, last.ID, chat.Draft{Text: "日报什么时候写"}))
		var got []string
		for _, h := range r.sv.Conversations.Search(chat.Quest{Text: "周报"}, 10) {
			got = append(got, h.Text)
		}
		if want := []string{"周报翻成英文", "周报发给谁"}; !reflect.DeepEqual(got, want) {
			t.Errorf("搜到 %q，期望 %q", got, want)
		}
	})
}

// 搜索能只看一头鲸鱼、一段时间。限了以后还按条数给，不是先取够条数再挑，不然新的话会把旧的挤没。
func TestSearchKeepsToAWhaleAndATime(t *testing.T) {
	run(t, func(r *rig) {
		a, b := r.NewWhale("小鲸", ""), r.NewWhale("练口语", "")
		r.send(a, "周报发给谁")
		r.Sleep(48 * time.Hour)
		middle := r.sv.Now()
		r.send(b, "周报翻成英文")
		r.Sleep(48 * time.Hour)
		late := r.sv.Now()
		for range 3 {
			r.send(a, "周报又晚了")
			r.Sleep(time.Second)
		}
		for name, c := range map[string]struct {
			q    chat.Quest
			want []string
		}{
			"一头鲸鱼":   {chat.Quest{Whale: b}, []string{"周报翻成英文"}},
			"从某天起":   {chat.Quest{Since: middle, Until: late}, []string{"周报翻成英文"}},
			"某天以前":   {chat.Quest{Until: middle}, []string{"周报发给谁"}},
			"两样一起":   {chat.Quest{Whale: a, Until: late}, []string{"周报发给谁"}},
			"那段时间没有": {chat.Quest{Whale: a, Since: middle, Until: late}, nil},
		} {
			c.q.Text = "周报"
			var got []string
			for _, h := range r.sv.Conversations.Search(c.q, 2) {
				got = append(got, h.Text)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s：搜到 %q，期望 %q", name, got, c.want)
			}
		}
	})
}

// 指着的几处跟着话走，对话里照原样留着，重开也在。文件里已经没有的那一处不发，说得出是哪一处。
func TestWhatIsPointedAtGoesAlong(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		dir := t.TempDir()
		path, pic, crop := filepath.Join(dir, "三月.md"), filepath.Join(dir, "封面.png"), filepath.Join(dir, "圈的.png")
		text := "收入 38 万，支出 38 万。\n"
		var png = []byte("\x89PNG\r\n\x1a\n小小一张")
		r.must(errors.Join(os.WriteFile(path, []byte(text), 0o600), os.WriteFile(pic, png, 0o600), os.WriteFile(crop, png, 0o600)))
		info, err := os.Stat(pic)
		r.must(err)
		at := strings.LastIndex(text, "38")
		points := []kit.Pointed{
			{Path: path, Text: text, Raw: "38", At: at, Shown: "三十八"},
			{Path: pic, Patch: &kit.Patch{X: 1, Y: 2, W: 30, H: 40, Width: 100, Height: 80, Crop: crop, Size: info.Size(), Changed: info.ModTime()}},
		}
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "这两处不对", Points: points}))
		p := r.Dsh.Chat(id)[0]
		if len(p.Attachments) != 1 || p.Attachments[0].MIME != "image/png" || p.Attachments[0].Path == crop {
			t.Errorf("上传的是 %+v", p.Attachments)
		}
		for _, want := range []string{path + ", line 1, characters 12 to 13:\n> 38\n", pic + ", the region 30 wide and 40 high"} {
			if !strings.Contains(p.Text, want) {
				t.Errorf("话里没有 %q：\n%s", want, p.Text)
			}
		}
		r.again(r.Restart)
		got := r.watch(id, 100).all()[0].Points
		if len(got) != 2 || got[0].Reads() != "三十八" || got[0].Raw != "38" || got[0].At != at || got[0].Path != path || got[1].Patch == nil || got[1].Patch.W != 30 || got[1].Patch.Crop != p.Attachments[0].Path {
			t.Fatalf("重开以后指着的是 %+v", got)
		}
		r.must(os.WriteFile(path, []byte("都改了\n"), 0o600))
		var gone *chat.Unpointed
		if err := r.sv.Conversations.Send(id, chat.Draft{Text: "再看看", Points: []kit.Pointed{points[1], points[0]}}); !errors.As(err, &gone) || !reflect.DeepEqual(gone.Why, map[int]kit.Unpointed{1: kit.PointGone}) {
			t.Errorf("文件里没有了还是 %v", err)
		}
		if n := len(r.Dsh.Chat(id)); n != 0 {
			t.Errorf("发了 %d 句", n)
		}
	})
}
