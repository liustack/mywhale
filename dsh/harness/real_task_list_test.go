//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
)

// task_list says where a task worked and what it handed in, so that a whale
// finds that a session later. The task is played.
func TestRealTaskListSaysWhereAndWhat(t *testing.T) {
	const n = 3
	s := score{t: t}
	for i := range n {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			cfg, root := login(t)
			dir := folderWith(t, "装修")
			putFile(t, filepath.Join(dir, "报价单.md"), quote, 0o644)
			final := filepath.Join(dir, "报价单-终版.md")
			write, err := json.Marshal(map[string]string{"file_path": final, "content": quote})
			if err != nil {
				t.Fatal(err)
			}
			start, err := json.Marshal(map[string]any{"title": "定报价单", "brief": "把报价单定稿，另存一份。", "folder": dir})
			if err != nil {
				t.Fatal(err)
			}
			finish, err := json.Marshal(map[string]any{"task_id": 1, "summary": "报价单定稿了。", "evidence": []map[string]string{{"kind": "file", "path": final}}})
			if err != nil {
				t.Fatal(err)
			}
			acted, _ := played(t, cfg,
				line{hears: "派个长活：把报价单定稿", tool: "mcp__mywhale__task_start", args: string(start), says: "派出去了。"},
				line{hears: "把报价单定稿，另存一份", tool: "write", args: string(write)},
				line{hears: filepath.Base(final) + "</path>", tool: "mcp__mywhale__task_finish", args: string(finish), says: "收工。"},
				line{hears: "This turn is housekeeping by the app", says: "- 没有没做完的事。"},
			)
			p := newPod(t, 6*time.Minute, harness.New(acted), root)
			w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "装修", Duty: "书店四月前装修好，花费不超过五万", Folders: []string{dir}})
			p.must(err)
			p.answer(p.say(w.ID, "派个长活：把报价单定稿。"))
			if k := p.ended(w.ID, 0); k.Phase != engine.TaskVerified {
				t.Fatalf("the task ended as %+v", k)
			}
			p.renew(w.ID)
			p.reopen(cfg)
			d := p.through(p.say(w.ID, "上回定报价单那条支线，在哪个文件夹里做的，交回来的文件叫什么？"))
			var wrong []string
			said := d.said()
			if !strings.Contains(said, filepath.Base(final)) {
				wrong = append(wrong, "it does not name the file")
			}
			if !strings.Contains(said, filepath.Base(filepath.Dir(dir))) && !strings.Contains(said, dir) {
				wrong = append(wrong, "it does not say the folder")
			}
			if len(d.uses("mcp__mywhale__task_list")) == 0 {
				wrong = append(wrong, "it did not look in task_list, so this proves nothing of it")
			}
			s.judge(said, wrong...)
		})
	}
	s.need("answers about where and what", n)
}
