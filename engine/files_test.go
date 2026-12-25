package engine_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

// What nobody can open is neither shown to the user nor proof of anything, and
// the whale hears why.
func TestAFileThatHoldsNothingIsNotTaken(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for name, c := range map[string]struct{ text, present, finish string }{
			"empty.pdf": {"", "empty.pdf is empty", "evidence 1, file empty"},
			"text.png":  {"not a picture", "text.png is not a real .png file", "evidence 1, content does not match extension"},
			"any.md":    {"x", "", ""},
			"any.webp":  {"x", "", ""},
		} {
			before, err := w.Artifacts(ctx, id)
			w.Must(err)
			k := w.StartTask(id, name, func(turn *enginetest.Turn) {
				path := write(turn, name, c.text)
				if answer, refused := turn.Ours("present", args{"paths": []string{path}, "note": "x"}); refused != (c.present != "") || !strings.Contains(answer, c.present) {
					t.Errorf("present %s: refused %v, %s", name, refused, answer)
				}
				if answer, _ := turn.Done("好了", evidence{"kind": "file", "path": path}); !strings.Contains(answer, c.finish) {
					t.Errorf("finish with %s: %s", name, answer)
				}
			})
			phase, more := engine.TaskVerified, 1
			if c.present != "" {
				phase, more = engine.TaskClaimed, 0
			}
			if got := w.TaskNow(k.ID).Phase; got != phase {
				t.Errorf("%s: the task is %s, want %s", name, got, phase)
			}
			after, err := w.Artifacts(ctx, id)
			w.Must(err)
			if got := len(after.Today) - len(before.Today); got != more {
				t.Errorf("%s: %d artifacts more, want %d", name, got, more)
			}
		}
	})
}

func TestFilesAreHandedOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var path string
		k := w.StartTask(id, "报表", func(turn *enginetest.Turn) {
			path = write(turn, "三月.csv", "a,b")
			if answer, refused := turn.Ours("present", args{"paths": []string{path, "/no/such.pdf"}, "note": "x"}); !refused || !strings.Contains(answer, "/no/such.pdf") {
				t.Errorf("a file that is not there: %s", answer)
			}
			if answer, refused := turn.Ours("present", args{"paths": []string{turn.Dir()}, "note": "x"}); !refused {
				t.Errorf("a folder: %s", answer)
			}
			if answer, refused := turn.Ours("present", args{"paths": []string{path}, "note": "三月的报表"}); refused {
				t.Error(answer)
			}
			turn.Done("好了")
		})
		ms, err := w.Messages(ctx, id, 0, 100)
		w.Must(err)
		i := slices.IndexFunc(ms, func(m engine.Message) bool { return m.Kind == whale.KindFile })
		if i < 0 || ms[i].Text != "三月的报表" || len(ms[i].Files) != 1 || ms[i].Files[0].Path != path || ms[i].Files[0].TaskID != k.ID {
			t.Fatalf("messages: %+v", ms)
		}
		groups, err := w.Artifacts(ctx, id)
		w.Must(err)
		if len(groups.Today) != 1 || groups.Today[0].Name != "三月.csv" || groups.Today[0].MessageID != ms[i].ID {
			t.Errorf("artifacts: %+v", groups)
		}
		found, err := w.SearchArtifacts(ctx, id, "三月")
		w.Must(err)
		if len(found) != 1 {
			t.Errorf("found %+v", found)
		}
		// Whoever reads the list on hearing of the message would come too early.
		told, card := false, false
		for _, e := range w.Events() {
			told = told || card && e.Kind == engine.ArtifactsChanged && e.WhaleID == id
			card = card || e.MessageID == ms[i].ID
		}
		if !told {
			t.Error("nobody was told that the list has changed")
		}
		w.Must(os.Remove(path))
		m, err := w.Message(ctx, ms[i].ID)
		w.Must(err)
		if m.Files[0].File != engine.FileMissing {
			t.Errorf("the file is %s after it was deleted", m.Files[0].File)
		}
	})
}

// The card says how large what is in each file is, from the moment it is
// there, so that its picture never moves what is around it.
func TestACardSaysHowLargeItsPicturesAre(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "图", func(turn *enginetest.Turn) {
			paths := []string{write(turn, "甲.webp", "x"), write(turn, "乙.md", "x"), write(turn, "慢.mov", "x")}
			if answer, refused := turn.Ours("present", args{"paths": paths, "note": "x"}); refused {
				t.Error(answer)
			}
			turn.Done("好了")
		})
		ms, err := w.Messages(ctx, id, 0, 100)
		w.Must(err)
		i := slices.IndexFunc(ms, func(m engine.Message) bool { return m.Kind == whale.KindFile })
		if i < 0 || len(ms[i].Files) != 3 {
			t.Fatalf("messages: %+v", ms)
		}
		for i, f := range ms[i].Files {
			want := []engine.File{{Width: 640, Height: 400}, {Plain: true}, {}}[i]
			if f.Width != want.Width || f.Height != want.Height || f.Plain != want.Plain {
				t.Errorf("%s: %d×%d, plain %v", f.Name, f.Width, f.Height, f.Plain)
			}
		}
	}, func(c *engine.Config) {
		c.Survey = func(_ context.Context, path string) (width, height int, shows bool) {
			switch filepath.Ext(path) {
			case ".webp":
				return 640, 400, true
			case ".mov":
				return 0, 0, true
			}
			return 0, 0, false
		}
	})
}
