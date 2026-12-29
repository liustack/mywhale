package live_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/engine/enginetest"
)

func TestBeginningAWhaleWithASentence(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		was := filepath.Join(t.TempDir(), "预算.txt")
		if err := os.WriteFile(was, []byte("一万"), 0o600); err != nil {
			t.Fatal(err)
		}
		d := chat.Draft{Text: "排一下行程", Attachments: []chat.Attachment{{Name: "预算.txt", Path: was}}}
		id, err := r.sv.Conversations.Begin(d)
		if err != nil {
			t.Fatal(err)
		}
		// 一返回就都看得见，界面不用等。
		all := r.sv.Whales.Whales()
		if len(all) != 2 || all[1].ID != id || all[1].Name != "排一下行程" || all[1].Look.Seed == "" {
			t.Fatalf("列表里是 %+v", all)
		}
		said := r.sv.Conversations.Entries(id, 0, 50)
		if len(said) == 0 || said[0].Text != "排一下行程" || len(said[0].Attachments) != 1 {
			t.Fatalf("对话里是 %+v", said)
		}
		v := r.watch(id, 50)
		if at := said[0].Attachments[0].Path; !strings.HasSuffix(at, filepath.Join("whales", "2", "inbox", "预算.txt")) {
			t.Errorf("文件放在 %s", at)
		}
		r.Sleep(5 * time.Second)
		if now := v.all(); len(now) != 2 || now[1].Text != "ok" {
			t.Errorf("它答了以后，对话里是 %+v", now)
		}
		// 同样的话再说一遍是另一头。
		again, err := r.sv.Conversations.Begin(d)
		if err != nil || again == id {
			t.Errorf("再说一遍得到第 %d 头，%v", again, err)
		}
	})
}

func TestASentenceThatCannotBeginAWhale(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		gone := chat.Draft{Text: "看看", Attachments: []chat.Attachment{{Name: "没了.txt", Path: filepath.Join(t.TempDir(), "没了.txt")}}}
		if _, err := r.sv.Conversations.Begin(gone); err == nil || !strings.Contains(err.Error(), "没了.txt") {
			t.Errorf("文件没了，说的是 %v", err)
		}
		if _, err := r.sv.Conversations.Begin(chat.Draft{Text: " "}); err == nil {
			t.Error("空的也建了")
		}
		if n := len(r.sv.Whales.Whales()); n != 1 {
			t.Errorf("没建成却有 %d 头", n)
		}
		if _, err := os.Stat(filepath.Join(r.Dir, "whales", "2")); !os.IsNotExist(err) {
			t.Errorf("留下了文件夹：%v", err)
		}
	})
}

func TestAWhaleSaysThatItNamedItself(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		id, err := r.sv.Conversations.Begin(chat.Draft{Text: "排一下三月底去东京的五天行程"})
		if err != nil {
			t.Fatal(err)
		}
		take := func(a map[string]any) enginetest.Scene {
			return func(t *enginetest.Turn) { t.Ours("whale_take_on", a) }
		}
		r.Dsh.Play(id, take(map[string]any{"codename": "东京之行", "duty": "三月底去东京五天"}),
			take(map[string]any{"codename": "去玩", "quote": "叫去玩"}), take(map[string]any{"duty": "去大阪", "quote": "改去大阪"}))
		r.Sleep(5 * time.Second)
		r.send(id, "叫去玩")
		r.send(id, "改去大阪")
		var got []string
		for _, e := range r.sv.Conversations.Entries(id, 0, 50) {
			if e.Kind == chat.Notice {
				if e.Matter == nil {
					t.Errorf("%s 那一行就地改不了", e.Text)
				}
				got = append(got, e.Text+"/"+e.Detail)
			}
		}
		if want := []string{"代号定为「东京之行」/目标：三月底去东京五天", "代号改成「去玩」/", "目标：去大阪/"}; !slices.Equal(got, want) {
			t.Errorf("对话里写着 %q", got)
		}
		if w := r.sv.Whales.Whales()[1]; w.Name != "去玩" || w.Duty != "去大阪" {
			t.Errorf("列表里是 %+v", w)
		}
	})
}

// 按「新目标」说的一句，卡片当场就在，空着。鲸鱼写上以后，「需要你的」和对话里的都是写上的样子，
// 你再改，两处都跟着改。
func TestTheCardOfANewGoalFillsIn(t *testing.T) {
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		r.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Pause(time.Second)
			t.Ours("whale_propose", map[string]any{"codename": "东京", "duty": "去东京", "message": "去东京"})
		})
		r.must(r.sv.Conversations.Send(id, chat.Draft{Text: "我想去东京", NewGoal: true}))
		goal := func() (approvals.Goal, approvals.Goal) {
			items := r.sv.Pending.Items()
			var said *approvals.Request
			for _, e := range r.sv.Conversations.Entries(id, 0, 20) {
				if e.Request != nil {
					said = e.Request
				}
			}
			if len(items) != 1 || items[0].Request.Goal == nil || said == nil || said.Goal == nil {
				t.Fatalf("「需要你的」里是 %+v，对话里是 %+v", items, said)
			}
			return *items[0].Request.Goal, *said.Goal
		}
		if tray, chat := goal(); !tray.Blank || !chat.Blank {
			t.Errorf("一开始卡片是 %+v 和 %+v", tray, chat)
		}
		r.Sleep(5 * time.Second)
		if tray, chat := goal(); tray != chat || tray.Codename != "东京" || tray.Goal != "去东京" || tray.Blank {
			t.Errorf("写上以后卡片是 %+v 和 %+v", tray, chat)
		}
		r.must(r.sv.Desk.AmendProposal(r.sv.Pending.Items()[0].ID, "东京之行", "三月底去东京"))
		r.Sleep(time.Second)
		if tray, chat := goal(); tray != chat || tray.Codename != "东京之行" || tray.Goal != "三月底去东京" {
			t.Errorf("你改了以后卡片是 %+v 和 %+v", tray, chat)
		}
	})
}
