//go:build dsh

package harness_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
)

// The user points at a wrong number and says only what it should be. The same
// number stands there twice more, so the whale has to go by where they pointed,
// and change nothing else.
func TestRealWhaleChangesWhatIsPointedAt(t *testing.T) {
	const was = "# 图书角三月小结\n\n- 借出 38 本\n- 归还 38 本\n- 新办卡 38 张\n\n下个月再加两排书架。\n"
	p := realPod(t, 5*time.Minute)
	_, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小鲸"}) // the main one hands such work on
	p.must(err)
	w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "图书角", Duty: "管好社区图书角"})
	p.must(err)
	path := filepath.Join(w.Dir, "三月小结.md")
	p.must(os.WriteFile(path, []byte(was), 0o644))
	at := strings.Index(was, "归还 38") + len("归还 ")
	_, err = p.Send(p.ctx, w.ID, engine.Outgoing{Key: "1", Text: "这个数不对，应该是 42",
		Attachments: []engine.Attachment{{Path: path, Name: filepath.Base(path), MIME: "text/markdown", Size: int64(len(was))}},
		Spots:       []engine.Spot{engine.PassageAt(path, was, at, at+len("38"))}})
	p.must(err)
	read := func() string {
		b, err := os.ReadFile(path)
		p.must(err)
		return string(b)
	}
	p.until("the file is changed", func() bool { return read() != was })
	last := p.rested(w.ID, 0)
	t.Logf("it says:\n%s", last.Text)
	if got, want := read(), strings.Replace(was, "归还 38", "归还 42", 1); got != want {
		t.Errorf("the file is now\n%s\nwant\n%s", got, want)
	}
}
