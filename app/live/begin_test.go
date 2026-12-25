package live_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/chat"
)

func TestBeginningAWhaleWithASentence(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		was := filepath.Join(t.TempDir(), "预算.txt")
		if err := os.WriteFile(was, []byte("一万"), 0o600); err != nil {
			t.Fatal(err)
		}
		d := chat.Draft{Text: "排一下行程", Attachments: []chat.Attachment{{Name: "预算.txt", Path: was}}}
		id, err := r.live.Begin(d)
		if err != nil {
			t.Fatal(err)
		}
		// 一返回就都看得见，界面不用等。
		all := r.sv.Whales.Whales()
		if len(all) != 2 || all[1].ID != id || all[1].Name != "排一下行程" || all[1].Look.Seed == "" {
			t.Fatalf("列表里是 %+v", all)
		}
		v := r.watch(id, 50)
		if len(v.entries) != 1 || v.entries[0].Text != "排一下行程" || len(v.entries[0].Attachments) != 1 {
			t.Fatalf("对话里是 %+v", v.entries)
		}
		if at := v.entries[0].Attachments[0].Path; !strings.HasSuffix(at, filepath.Join("whales", "2", "inbox", "预算.txt")) {
			t.Errorf("文件放在 %s", at)
		}
		r.Sleep(5 * time.Second)
		if n := len(v.entries); n != 2 || v.entries[1].Text != "ok" {
			t.Errorf("它答了以后，对话里是 %+v", v.entries)
		}
		// 同样的话再说一遍是另一头。
		again, err := r.live.Begin(d)
		if err != nil || again == id {
			t.Errorf("再说一遍得到第 %d 头，%v", again, err)
		}
	})
}

func TestASentenceThatCannotBeginAWhale(t *testing.T) {
	run(t, func(r *rig) {
		r.NewWhale("小鲸", "")
		gone := chat.Draft{Text: "看看", Attachments: []chat.Attachment{{Name: "没了.txt", Path: filepath.Join(t.TempDir(), "没了.txt")}}}
		if _, err := r.live.Begin(gone); err == nil || !strings.Contains(err.Error(), "没了.txt") {
			t.Errorf("文件没了，说的是 %v", err)
		}
		if _, err := r.live.Begin(chat.Draft{Text: " "}); err == nil {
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
