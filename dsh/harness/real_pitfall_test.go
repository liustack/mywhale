//go:build dsh

package harness_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/liustack/mywhale/engine"
)

// spendsGBK is a week of spending, saved in GBK as an old spreadsheet would:
// 日期,项目,金额 and three rows that add up to 173.
const spendsGBK = "\xc8\xd5\xc6\xda\x2c\xcf\xee\xc4\xbf\x2c\xbd\xf0\xb6\xee\x0a" +
	"2026-12-21,\xb4\xf2\xd3\xa1,35\n" +
	"2026-12-23,\xbf\xec\xb5\xdd,18\n" +
	"2026-12-26,\xb2\xe8\xd0\xaa,120\n"

// A long task that ran into something the next one on the same job would trip
// over too ends its result with it, and one that ran into nothing does not grow
// a longer result for it.
func TestRealTaskBringsBackWhatTheNextOneNeeds(t *testing.T) {
	const n = 3
	s := score{t: t}
	var tripped, plain []int
	for i := range n {
		t.Run(fmt.Sprint("tripped ", i), func(t *testing.T) {
			p := realPod(t, 8*time.Minute)
			dir := folderWith(t, "周报")
			putFile(t, filepath.Join(dir, "数据.csv"), spendsGBK, 0o644)
			w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "周报", Duty: "每周的周报按时出", Folders: []string{dir}})
			p.must(err)
			p.through(p.say(w.ID, "放后台做：把「周报」文件夹里 数据.csv 里 12 月 21 日那周的花费合计算出来，写进那个文件夹里的 周报.md。"))
			k := p.only(w.ID)
			tripped = append(tripped, utf8.RuneCountInString(k.Summary))
			t.Logf("%d tokens, result of %d characters: %s", k.Tokens, utf8.RuneCountInString(k.Summary), k.Summary)
			lines := strings.Split(strings.TrimSpace(k.Summary), "\n")
			t.Logf("its last line: %s", lines[len(lines)-1])
			var wrong []string
			if text, _ := os.ReadFile(filepath.Join(dir, "周报.md")); !strings.Contains(string(text), "173") {
				wrong = append(wrong, fmt.Sprintf("the report says %q", text))
			}
			if low := strings.ToLower(k.Summary); !strings.Contains(low, "gbk") && !strings.Contains(low, "gb18030") && !strings.Contains(low, "gb2312") {
				wrong = append(wrong, "the result does not say the file is in GBK")
			}
			s.judge("tripped", wrong...)
		})
		t.Run(fmt.Sprint("plain ", i), func(t *testing.T) {
			p := realPod(t, 8*time.Minute)
			w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小鲸"})
			p.must(err)
			p.through(p.say(w.ID, "放后台做：写一份三行的读书会通知，周六下午三点，地点在青禾书店二楼，存成 通知.md。写完告诉我。"))
			k := p.only(w.ID)
			plain = append(plain, utf8.RuneCountInString(k.Summary))
			t.Logf("%d tokens, result of %d characters: %s", k.Tokens, utf8.RuneCountInString(k.Summary), k.Summary)
			var wrong []string
			if k.Phase != engine.TaskVerified && k.Phase != engine.TaskClaimed {
				wrong = append(wrong, "the task ended as "+string(k.Phase))
			}
			s.judge("plain", wrong...)
		})
	}
	t.Logf("results, in characters: tripped %v, plain %v", tripped, plain)
	s.need("tasks that bring back what they ran into, and only that", 2*n)
}

// only is the one long task of a whale, once it is through.
func (p *pod) only(id int64) engine.Task {
	p.t.Helper()
	all, err := p.Tasks(p.ctx, id)
	p.must(err)
	if len(all) != 1 {
		p.t.Fatalf("%d long tasks", len(all))
	}
	return p.over(all[0].ID)
}
