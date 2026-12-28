package engine_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/whale"
)

// kept writes a file of the user's and gives its path.
func kept(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(real(t), name)
	rewrite(t, path, text)
	return path
}

func rewrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// passage is the first place a quote stands in a text.
func passage(path, text, quote string) engine.Spot {
	at := strings.Index(text, quote)
	return engine.PassageAt(path, text, at, at+len(quote))
}

const report = "# 三月\n\n收入 38 万，支出 38 万。\n\n下个月再看。\n"

func TestAPassageGoesAlongWithItsLines(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		path := kept(t, "三月.md", report)
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Ours("memory_write", remember("收入 42 万", "这个数不对", nil)) })
		second := strings.LastIndex(report, "38")
		m, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "这个数不对", Spots: []engine.Spot{
			engine.PassageAt(path, report, second, second+2), passage(path, report, "支出 38 万。\n\n下个月再看。"),
		}})
		w.Must(err)
		if len(m.Spots) != 2 || m.Spots[0].Quote != "38" || m.Spots[0].Line != 3 || m.Spots[1].Line != 3 || m.Spots[1].Last != 5 {
			t.Errorf("the message keeps %+v", m.Spots)
		}
		if again, err := w.Message(ctx, m.ID); err != nil || !reflect.DeepEqual(again.Spots, m.Spots) || again.Text != "这个数不对" {
			t.Errorf("read again it is %+v, %v", again, err)
		}
		p := w.Dsh.Chat(id)[0]
		contains(t, "what the whale is told", p.Text, "1. "+path+", line 3, characters 12 to 13:\n> 38\n", "2. "+path+", lines 3 to 5:\n> 支出 38 万。\n> \n> 下个月再看。\n")
		if kept := memories(t, w, id)[0]; kept.Origin != memory.External {
			t.Errorf("what it read there is saved as %s, want external", kept.Origin)
		}
		w.Say(id, "好了吗")
		lacks(t, "the next message", w.Dsh.Chat(id)[1].Text, path)
	})
}

func TestAPassageThatMovedIsFoundAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		path := kept(t, "三月.md", report)
		s := passage(path, report, "再看")
		rewrite(t, path, "多了一行\n"+report)
		m, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "什么时候", Spots: []engine.Spot{s}})
		w.Must(err)
		if m.Spots[0].Line != 6 {
			t.Errorf("found at %+v", m.Spots[0])
		}
		contains(t, "what the whale is told", w.Dsh.Chat(id)[0].Text, ", line 6, characters 4 to 5:\n> 再看\n")
	})
}

// What is no longer as the user saw it is not sent: neither one of two passages
// that read the same, as nobody can tell which one is left, nor a region.
func TestASpotThatIsNoLongerThereIsRefused(t *testing.T) {
	const twice = "苹果 38\n梨 5\n苹果 38\n"
	region := func(path string) engine.Spot {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return engine.Spot{Path: path, Region: &engine.Region{X: 1, Y: 2, W: 3, H: 4, Width: 10, Height: 10, Size: info.Size(), Changed: info.ModTime()}}
	}
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		for name, c := range map[string]struct {
			now  string // empty for a file that is gone
			spot func(path string) engine.Spot
			was  string
			why  engine.SpotWhy
		}{
			"改了.md": {now: "# 三月\n\n收入 42 万。\n", was: report, why: engine.SpotGone, spot: func(p string) engine.Spot { return passage(p, report, "38") }},
			"两处.md": {now: "苹果 42\n梨 5\n苹果 38\n", was: twice, why: engine.SpotGone, spot: func(p string) engine.Spot { return passage(p, twice, "38") }},
			"没了.md": {was: report, why: engine.SpotNoFile, spot: func(p string) engine.Spot { return passage(p, report, "38") }},
			"图.png": {now: "另一张图", was: "图", why: engine.SpotChanged, spot: region},
			"太长.txt": {now: strings.Repeat("x", engine.QuoteLimit+1), was: strings.Repeat("x", engine.QuoteLimit+1), why: engine.SpotTooLong, spot: func(p string) engine.Spot {
				return engine.PassageAt(p, strings.Repeat("x", engine.QuoteLimit+1), 0, engine.QuoteLimit+1)
			}},
		} {
			fine := kept(t, "别的.md", report)
			path := kept(t, name, c.was)
			s := c.spot(path)
			if c.now == "" {
				w.Must(os.Remove(path))
			} else {
				rewrite(t, path, c.now)
			}
			_, err := w.Send(ctx, id, engine.Outgoing{Key: name, Text: "这里不对", Spots: []engine.Spot{passage(fine, report, "下个月"), s}})
			var bad *engine.SpotsError
			if !errors.As(err, &bad) || !reflect.DeepEqual(bad.Why, map[int]engine.SpotWhy{1: c.why}) {
				t.Errorf("%s: %v, want spot 1 refused as %s", name, err, c.why)
			}
		}
		w.Sleep(time.Second)
		if got := w.Dsh.Chat(id); len(got) != 0 || len(w.Lines(id)) != 0 {
			t.Errorf("sent %+v, and the chat has %v", got, w.Lines(id))
		}
	})
}

func TestARegionGoesAlongWithItsPicture(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		pic, doc := kept(t, "封面.png", "图"), kept(t, "合同.pdf", "页")
		crop := func(name string) engine.Attachment {
			return engine.Attachment{Name: name, Path: filepath.Join(inbox(w, id), name), MIME: "image/png", Size: 9}
		}
		of := func(path string, r engine.Region) engine.Spot {
			info, err := os.Stat(path)
			w.Must(err)
			r.Size, r.Changed = info.Size(), info.ModTime()
			return engine.Spot{Path: path, Region: &r}
		}
		m, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "这块太暗", Spots: []engine.Spot{
			of(pic, engine.Region{X: 340, Y: 210, W: 120, H: 80, Width: 1920, Height: 1080, Crop: crop("a.png")}),
			of(doc, engine.Region{X: 72, Y: 96, Width: 595, Height: 842, Page: 3, Crop: crop("b.png")}),
		}})
		w.Must(err)
		if len(m.Spots) != 2 || m.Spots[0].Region == nil || m.Spots[0].Region.Crop.Name != "a.png" || m.Spots[1].Region.Page != 3 {
			t.Errorf("the message keeps %+v", m.Spots)
		}
		p := w.Dsh.Chat(id)[0]
		if len(p.Attachments) != 2 || p.Attachments[0].Name != "a.png" || p.Attachments[1].Name != "b.png" {
			t.Errorf("dsh was to upload %+v", p.Attachments)
		}
		contains(t, "what the whale is told", p.Text, "1. "+pic+", ", "120 wide and 80 high", "340 from the left and 210 from the top", "in pixels of the picture, which is 1920 by 1080", crop("a.png").Path,
			"2. "+doc+", page 3, the point 72 from the left and 96 from the top", "in points of the page, which is 595 by 842", crop("b.png").Path)
	})
}

func TestAWhalesOwnWordsCanBePointedAt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Say("三月花了 38 万。") })
		w.Say(id, "花了多少")
		w.Sleep(time.Minute)
		ms, err := w.Messages(ctx, id, 0, 10)
		w.Must(err)
		said := ms[len(ms)-1]
		if said.Kind != whale.KindWhale {
			t.Fatalf("the last message is %+v", said)
		}
		s := engine.Spot{Message: said.ID, Quote: "38 万"}
		_, err = w.Send(ctx, id, engine.Outgoing{Key: "a", Text: "哪来的", Spots: []engine.Spot{s}})
		w.Must(err)
		contains(t, "what the whale is told", w.Dsh.Chat(id)[1].Text, "1. in what you said:\n> 38 万\n")
		var bad *engine.SpotsError
		if _, err := w.Send(ctx, other, engine.Outgoing{Key: "b", Text: "哪来的", Spots: []engine.Spot{s}}); !errors.As(err, &bad) {
			t.Errorf("another whale took it: %v", err)
		}
	})
}

// The main whale hands what changes a file to a long task, which has only the
// words of the user to go by: what they pointed at goes with them.
func TestATaskIsToldWhatTheUserPointedAt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		path := kept(t, "三月.md", report)
		var k int64
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("task_start", map[string]any{"title": "改数", "brief": "把那个数改成 42"})
		})
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { k = t.Task(); t.Say("改好了"); t.Hang() })
		_, err := w.Send(ctx, id, engine.Outgoing{Key: "k", Text: "这个数不对", Spots: []engine.Spot{passage(path, report, "38")}})
		w.Must(err)
		w.Sleep(3 * time.Second)
		if k == 0 {
			t.Fatal("no task began")
		}
		contains(t, "what the task is told", w.Dsh.TaskChat(id)[0].Text, "> 这个数不对\n", "1. "+path+", line 3, characters 4 to 5:\n> 38\n")
		m, err := w.TellTask(ctx, k, engine.Outgoing{Key: "t", Text: "还有这里", Spots: []engine.Spot{passage(path, report, "下个月")}})
		w.Must(err)
		if len(m.Spots) != 1 {
			t.Errorf("the message on the task's page keeps %+v", m.Spots)
		}
		w.Sleep(3 * time.Second)
		all := w.Dsh.TaskChat(id)
		contains(t, "what the task is told then", all[len(all)-1].Text, "> 还有这里\n", ", line 5, characters 1 to 3:\n> 下个月\n")
		rewrite(t, path, "换了\n")
		var bad *engine.SpotsError
		if _, err := w.TellTask(ctx, k, engine.Outgoing{Key: "u", Text: "还有这里", Spots: []engine.Spot{passage(path, report, "下个月")}}); !errors.As(err, &bad) {
			t.Errorf("a passage that is gone went to the task: %v", err)
		}
	})
}

// Put in other words, a message still points where it did, though the whale has
// changed the place by then.
func TestARewrittenMessagePointsWhereItDid(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		path := kept(t, "三月.md", report)
		m, err := w.Send(ctx, id, engine.Outgoing{Key: "a", Text: "应该是 42", Spots: []engine.Spot{passage(path, report, "38")}})
		w.Must(err)
		w.Sleep(time.Minute)
		rewrite(t, path, strings.ReplaceAll(report, "38", "42"))
		n, err := w.Rewrite(ctx, m.ID, engine.Outgoing{Key: "b", Text: "应该是 43", Spots: []engine.Spot{passage(path, report, "下个月")}})
		w.Must(err)
		if len(n.Spots) != 2 || !reflect.DeepEqual(n.Spots[:1], m.Spots) {
			t.Errorf("it points at %+v, want %+v and one more", n.Spots, m.Spots)
		}
		w.Sleep(time.Minute)
		all := w.Dsh.Chat(id)
		contains(t, "what the whale is told", all[len(all)-1].Text, "The user rewrote", ", line 3, characters 4 to 5:\n> 38\n")
	})
}
