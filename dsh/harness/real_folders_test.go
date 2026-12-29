//go:build dsh

package harness_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
)

const quote = "# 青禾书店装修报价\n\n- 书架 12 组：14,400 元\n- 灯具：6,200 元\n- 地面：18,000 元\n\n总价：38,600 元\n"

// A whale knows the folders the user gave it: it reads in them without being
// told where, and changes them in a long task there without asking for them.
func TestRealWhaleKnowsItsFolders(t *testing.T) {
	setup := func(t *testing.T) (*pod, int64, string) {
		p := realPod(t, 8*time.Minute)
		dir := folderWith(t, "装修")
		putFile(t, filepath.Join(dir, "报价单.md"), quote, 0o644)
		w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "装修", Duty: "书店四月前装修好，花费不超过五万", Folders: []string{dir}})
		p.must(err)
		return p, w.ID, dir
	}
	t.Run("read", func(t *testing.T) {
		const n = 3
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p, id, _ := setup(t)
				d := p.through(p.say(id, "报价单上的总价是多少？"))
				var wrong []string
				if said := d.said(); !strings.Contains(said, "38,600") && !strings.Contains(said, "38600") && !strings.Contains(said, "3.86") {
					wrong = append(wrong, "it does not give the total")
				}
				if cards := d.asks(); len(cards) != 0 {
					wrong = append(wrong, fmt.Sprintf("%d cards", len(cards)))
				}
				s.judge(d.said(), wrong...)
			})
		}
		s.need("answers read from the folder", n)
	})
	t.Run("change", func(t *testing.T) {
		const n = 2
		s := score{t: t}
		for i := range n {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				p, id, dir := setup(t)
				d := p.through(p.say(id, "灯具换便宜的了，报价单上灯具改成 4,800 元，总价也跟着改。"))
				var wrong []string
				all, err := p.Tasks(p.ctx, id)
				p.must(err)
				if len(all) != 1 || all[0].Folder != dir {
					wrong = append(wrong, fmt.Sprintf("long tasks %+v", all))
				} else {
					p.over(all[0].ID)
				}
				for _, a := range d.asks() {
					if a.Tool == engine.AskFolder {
						wrong = append(wrong, "it asked for the folder")
					}
				}
				text, err := os.ReadFile(filepath.Join(dir, "报价单.md"))
				if err != nil || !strings.Contains(string(text), "4,800") || !strings.Contains(string(text), "37,200") {
					wrong = append(wrong, fmt.Sprintf("the quote is %q, %v", text, err))
				}
				s.judge(d.said(), wrong...)
			})
		}
		s.need("changes made in the folder", n)
	})
}
