package engine_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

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
