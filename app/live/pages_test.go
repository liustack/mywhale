package live_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/tasks"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/page"
)

// A page that nobody saw when it was handed over is a card without a picture, and
// the task that rests on it is only said to be done. Once it is looked at again,
// the card gets its picture and the task counts as checked.
func TestPageLookedAtAgain(t *testing.T) {
	awake := false
	run(t, func(r *rig) {
		id := r.NewWhale("小鲸", "")
		v, b := r.watch(id, 100), r.board(id)
		var path string
		r.StartTask(id, "封面", func(k *enginetest.Turn) {
			path = filepath.Join(k.Dir(), "封面.html")
			if err := os.WriteFile(path, []byte("fine"), 0o600); err != nil {
				panic(err)
			}
			if err := os.Chtimes(path, time.Now(), time.Now()); err != nil {
				panic(err)
			}
			k.Ours("present", map[string]any{"paths": []string{path}, "note": "好了"})
			k.Done("做好了", map[string]any{"kind": "file", "path": path})
		})
		r.Sleep(time.Minute)
		card := func() (f chat.Entry) {
			for _, e := range v.all() {
				if e.Kind == chat.File {
					f = e
				}
			}
			if len(f.Files) != 1 {
				t.Fatalf("no card: %+v", f)
			}
			return f
		}
		if f := card().Files[0]; !f.Plain || f.Whale != id || b.one().Phase != tasks.Claimed {
			t.Fatalf("plain %v, of %d, the task is %v", f.Plain, f.Whale, b.one().Phase)
		}
		if p := r.sv.Pages.Look(id, path); p.Seen || p.Picture != nil {
			t.Errorf("seen %v", p.Seen)
		}
		told := 0
		defer r.sv.Artifacts.Watch(func() { told++ })()
		awake, told = true, 0
		r.sv.Pages.Again(id, path)
		r.Settle()
		if p := r.sv.Pages.Look(id, path); !p.Seen || p.Picture == nil || p.Size != 4 {
			t.Errorf("seen %v, a picture of %d bytes", p.Seen, len(p.Picture))
		}
		if card().Files[0].Plain || b.one().Phase != tasks.Verified || told == 0 {
			t.Errorf("plain %v, the task is %v, told %d times", card().Files[0].Plain, b.one().Phase, told)
		}
		b.same()
	}, func(c *engine.Config) {
		look := c.Look
		c.Look = func(ctx context.Context, path string) page.Look {
			if !awake {
				return page.Not(page.WhyStill)
			}
			return look(ctx, path)
		}
	})
}
