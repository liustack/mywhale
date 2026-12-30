package engine_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/page"
	"github.com/liustack/mywhale/whale"
)

// looksTime is longer than all the looks of one call may take.
const looksTime = 40 * time.Second

func pageFile(t *testing.T, text string, at ...string) string {
	t.Helper()
	path := fileAt(t, at...)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// checkPage has a whale look at a page and gives what it is told.
func checkPage(w *enginetest.World, id int64, path string) (answer string, refused bool) {
	w.T.Helper()
	w.Dsh.Play(id, func(turn *enginetest.Turn) { answer, refused = turn.Ours("page_check", args{"path": path}) })
	w.Say(id, "看看这个页面")
	w.Sleep(looksTime)
	return answer, refused
}

func TestAWhaleLooksAtItsPage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		dir := filepath.Join(w.Dir, "whales", "1")
		for text, want := range map[string]string{
			"fine":          "No errors, nothing missing",
			"blank":         "all of one colour",
			"broken online": "- a.html, line 3: ReferenceError: nope. Nothing caught this. Fix it there.\n- It wants https://cdn.test/a.js from the network",
			"asleep":        "not seen this time: the computer drew nothing",
			"loop":          "not seen this time: there was no time left",
		} {
			path := pageFile(t, text, dir, "a.html")
			answer, refused := checkPage(w, id, path)
			if refused || !strings.Contains(answer, want) {
				t.Errorf("%s: refused %v, %s", text, refused, answer)
			}
			if pictured := strings.Contains(answer, "[image/jpeg, "); pictured != !strings.Contains(answer, "not seen") {
				t.Errorf("%s: a picture %v: %s", text, pictured, answer)
			}
		}
	})
}

// A whale gets no look at what it may not read, by whatever path.
func TestWhichPagesAWhaleMayLookAt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		dir, away := real(t), real(t)
		id := opened(w, dir)
		full := w.NewWhale("阿白", "")
		p := engine.Permission(whale.PermissionFull)
		w.Must(w.UpdateWhale(ctx, full, engine.WhaleUpdate{Permission: &p}))
		w.Sleep(5 * time.Second)
		link := func(to, name string) string {
			at := filepath.Join(dir, name)
			w.Must(os.Symlink(to, at))
			return at
		}
		inside, outside := pageFile(t, "fine", dir, "a.html"), pageFile(t, "fine", away, "b.html")
		theirs, records := pageFile(t, "fine", w.Dir, "whales", "2", "c.html"), pageFile(t, "fine", w.Dir, "d.html")
		for _, c := range []struct {
			name, path, why string
			whale           int64
		}{
			{"in the folder", inside, "", id},
			{"by a link that stays in it", link(inside, "in.html"), "", id},
			{"outside", outside, "may not open", id},
			{"outside, by dots", dir + "/../" + filepath.Base(away) + "/b.html", "", id},
			{"outside, by a link", link(outside, "out.html"), "may not open", id},
			{"outside, by a link in the path", filepath.Join(link(away, "外面"), "b.html"), "may not open", id},
			{"outside, by one who may do everything", outside, "", full},
			{"what another whale made", theirs, "may not open", id},
			{"the application's", records, "may not open", full},
			{"nothing", filepath.Join(dir, "none.html"), "There is no file", id},
			{"no page", fileAt(t, dir, "a.txt"), "is not an .html file", id},
			{"empty", pageFile(t, "", dir, "empty.html"), "is empty", id},
		} {
			if strings.HasSuffix(c.name, "by dots") {
				if _, err := os.Stat(c.path); err != nil {
					continue // the two folders are not neighbours here
				}
				c.why = "may not open"
			}
			w.Pages.Opened()
			answer, refused := checkPage(w, c.whale, c.path)
			opened := w.Pages.Opened()
			if refused != (c.why != "") || !strings.Contains(answer, c.why) || refused == (len(opened) > 0) {
				t.Errorf("%s: refused %v, opened %v: %s", c.name, refused, opened, answer)
			}
		}
	})
}

func TestThePictureForAWhaleIsSmall(t *testing.T) {
	im, r := image.NewRGBA(image.Rect(0, 0, 1400, 900)), rand.New(rand.NewPCG(1, 2))
	for i := range im.Pix {
		im.Pix[i] = uint8(r.Uint32()) | 0xff*uint8(i%4/3)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	enginetest.Run(t, func(w *enginetest.World) {
		w.Pages.Picture = b.Bytes()
		id := w.NewWhale("小蓝", "")
		answer, _ := checkPage(w, id, pageFile(t, "fine", w.Dir, "whales", "1", "a.html"))
		var size int
		_, rest, _ := strings.Cut(answer, "[image/jpeg, ")
		fmt.Sscanf(rest, "%d bytes]", &size)
		if size == 0 || size*4/3 > 1<<20 {
			t.Errorf("a picture of %d bytes came as %d: %s", b.Len(), size, answer)
		}
	})
}

// The application looks by itself at what is handed over, whatever the whale did.
// The card is there in any case.
func TestPagesAreLookedAtWhenHandedOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var answer string
		var refused bool
		var good, bad string
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			good, bad = write(turn, "好.html", "fine"), write(turn, "坏.htm", "broken")
			paths := []string{good, write(turn, "表.csv", "a,b"), bad, write(turn, "转.html", "loop")}
			answer, refused = turn.Ours("present", args{"paths": paths, "note": "x"})
		})
		w.Say(id, "做个页面")
		w.Sleep(looksTime)
		if refused || !strings.Contains(answer, "Shown to the user") || !strings.Contains(answer, "好.html: no errors.") ||
			!strings.Contains(answer, "坏.htm, and it has problems. Fix them and hand it over again:\n- 坏.htm, line 3") ||
			!strings.Contains(answer, "did not get to see") || strings.Contains(answer, "表.csv") {
			t.Errorf("refused %v: %s", refused, answer)
		}
		if strings.Contains(answer, "image/") {
			t.Error("the card's answer has a picture in it")
		}
		all, err := w.Artifacts(ctx, id)
		w.Must(err)
		if len(all.Today) != 4 {
			t.Errorf("%d artifacts, want 4", len(all.Today))
		}
		l, ok, err := w.PageLook(ctx, id, good)
		w.Must(err)
		if !ok || l.State != engine.PageGood || !strings.Contains(string(l.Thumb), "small") {
			t.Errorf("kept %+v %v", l, ok)
		}
		if l, ok, _ := w.PageLook(ctx, id, bad); !ok || l.State != engine.PageFaulty || len(l.Errors) != 1 {
			t.Errorf("kept %+v %v", l, ok)
		}
		// What was seen is of the file as it was.
		w.Must(os.WriteFile(good, []byte("fine too"), 0o644))
		if l, ok, _ := w.PageLook(ctx, id, good); ok {
			t.Errorf("of a file that was changed there is %+v", l)
		}
	})
}

// Pages that never answer do not hold up the card for longer than dsh waits.
func TestManyPagesDoNotHoldUpTheCard(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var took time.Duration
		var answer string
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			var paths []string
			for i := range 20 {
				text := "fine"
				if i == 9 {
					text = "loop"
				}
				paths = append(paths, write(turn, fmt.Sprintf("%02d.html", i), text))
			}
			began := time.Now()
			answer, _ = turn.Ours("present", args{"paths": paths, "note": "x"})
			took = time.Since(began)
		})
		w.Say(id, "都给我")
		w.Sleep(looksTime)
		if good, late := strings.Count(answer, ": no errors."), strings.Count(answer, "there was no time left"); took > 31*time.Second || good != 9 || late != 11 {
			t.Errorf("%v, %d good, %d not seen: %s", took, good, late, answer)
		}
		if all, _ := w.Artifacts(ctx, id); len(all.Today) != 20 {
			t.Errorf("%d of 20 are on the card", len(all.Today))
		}
	})
}

// finish closes a task with a page that holds text and gives how that went.
func finish(w *enginetest.World, id int64, text string, first func(turn *enginetest.Turn, path string)) (k engine.Task, path, answer string) {
	w.T.Helper()
	k = w.StartTask(id, "页面", func(turn *enginetest.Turn) {
		path = write(turn, "页.html", text)
		if err := os.Chtimes(path, time.Now(), time.Now()); err != nil { // the clock here is not that of the disk
			panic(err)
		}
		if first != nil {
			first(turn, path)
		}
		answer, _ = turn.Done("做好了", evidence{"kind": "file", "path": path})
	})
	w.Sleep(2 * looksTime)
	return w.TaskNow(k.ID), path, answer
}

// It must never happen that a page nobody saw working is shown as checked.
func TestAPageIsEvidenceOnlyWhenItWorks(t *testing.T) {
	present := func(turn *enginetest.Turn, path string) {
		turn.Ours("present", args{"paths": []string{path}, "note": "x"})
	}
	for name, c := range map[string]struct {
		text  string
		first func(turn *enginetest.Turn, path string)
		want  engine.Phase
		told  string
		looks int
	}{
		"works":                       {"fine", nil, engine.TaskVerified, "", 1},
		"blank":                       {"blank", nil, engine.TaskVerified, "", 1},
		"has errors":                  {"broken", nil, engine.TaskClaimed, "evidence 1, page has errors", 1},
		"wants the network":           {"online", nil, engine.TaskClaimed, "evidence 1, page has errors", 1},
		"not drawn":                   {"asleep", nil, engine.TaskClaimed, "evidence 1, page not seen", 1},
		"never answers":               {"loop", nil, engine.TaskClaimed, "evidence 1, page not seen", 1},
		"seen when handed over":       {"fine", present, engine.TaskVerified, "", 1},
		"seen, but has files with it": {"beside", present, engine.TaskVerified, "", 2},
		"changed since": {"fine", func(turn *enginetest.Turn, path string) {
			present(turn, path)
			write(turn, filepath.Base(path), "broken")
		}, engine.TaskClaimed, "evidence 1, page has errors", 2},
		"put right since": {"broken", func(turn *enginetest.Turn, path string) {
			present(turn, path)
			write(turn, filepath.Base(path), "fine")
		}, engine.TaskVerified, "", 2},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				k, _, answer := finish(w, id, c.text, c.first)
				if k.Phase != c.want || !strings.Contains(answer, c.told) {
					t.Errorf("%s: %s", k.Phase, answer)
				}
				if got := w.Pages.Opened(); len(got) != c.looks {
					t.Errorf("opened %v, want %d looks", got, c.looks)
				}
			})
		})
	}
}

func TestWithoutAViewerNoPageIsChecked(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if k, _, answer := finish(w, id, "fine", nil); k.Phase != engine.TaskClaimed || !strings.Contains(answer, "page not seen") {
			t.Errorf("%s: %s", k.Phase, answer)
		}
	}, func(c *engine.Config) { c.Look = nil })
}

// What could not be seen when the task ended can be looked at again, and then the
// task counts as checked.
func TestLookAgain(t *testing.T) {
	awake := false
	sleepy := func(c *engine.Config) {
		look := c.Look
		c.Look = func(ctx context.Context, path string) page.Look {
			if !awake {
				return page.Not(page.WhyStill)
			}
			return look(ctx, path)
		}
	}
	for name, c := range map[string]struct {
		text   string
		change bool
		want   engine.Phase
	}{"works": {"fine", false, engine.TaskVerified}, "has errors": {"broken", false, engine.TaskClaimed}, "changed after the end": {"fine", true, engine.TaskClaimed}} {
		t.Run(name, func(t *testing.T) {
			awake = false
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				k, path, _ := finish(w, id, c.text, nil)
				if k.Phase != engine.TaskClaimed {
					t.Fatalf("a page nobody saw makes it %s", k.Phase)
				}
				if l, err := w.LookAgain(ctx, id, path); err != nil || l.State != engine.PageUnseen || w.TaskNow(k.ID).Phase != engine.TaskClaimed {
					t.Errorf("still asleep: %+v, %v, %s", l.Verdict, err, w.TaskNow(k.ID).Phase)
				}
				w.Sleep(time.Minute)
				if c.change {
					w.Must(os.WriteFile(path, []byte("fine, and more"), 0o644))
					w.Must(os.Chtimes(path, time.Now(), time.Now()))
				}
				w.Events()
				awake = true
				l, err := w.LookAgain(ctx, id, path)
				w.Must(err)
				if l.State == engine.PageUnseen {
					t.Fatalf("%+v", l.Verdict)
				}
				if got := w.TaskNow(k.ID).Phase; got != c.want {
					t.Errorf("the task is %s, want %s", got, c.want)
				}
				w.Settle()
				var told []engine.EventKind
				for _, e := range w.Events() {
					told = append(told, e.Kind)
				}
				if !slices.Contains(told, engine.ArtifactsChanged) || slices.Contains(told, engine.TaskChanged) == c.change {
					t.Errorf("the interface heard %v", told)
				}
				if lines := chat(w, id); !strings.Contains(lines, "task outcome "+string(c.want)) {
					t.Errorf("the chat says\n%s", lines)
				}
			}, sleepy)
		})
	}
}

// While the user has a page open the others wait. Those that waited in vain get
// their turn once he closed it, and what hung on them is settled.
func TestPagesThatMissedTheirTurn(t *testing.T) {
	open := true
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var paths []string
		k := w.StartTask(id, "页面", func(turn *enginetest.Turn) {
			for i := range 3 {
				path := write(turn, fmt.Sprintf("%d.html", i), "fine")
				if err := os.Chtimes(path, time.Now(), time.Now()); err != nil {
					panic(err)
				}
				paths = append(paths, path)
			}
			turn.Ours("present", args{"paths": paths[1:], "note": "x"})
			turn.Done("做好了", evidence{"kind": "file", "path": paths[0]})
		})
		w.Sleep(3 * looksTime)
		if got := w.TaskNow(k.ID).Phase; got != engine.TaskClaimed {
			t.Fatalf("a page nobody saw makes it %s", got)
		}
		w.Must(w.LookAtMissed(ctx)) // he closed one and has another open at once
		open = false
		w.Must(w.LookAtMissed(ctx))
		for _, path := range paths {
			if l, ok, err := w.PageLook(ctx, id, path); err != nil || !ok || l.State != engine.PageGood {
				t.Errorf("%s is %+v, %v, %v", filepath.Base(path), l.Verdict, ok, err)
			}
		}
		if got := w.TaskNow(k.ID).Phase; got != engine.TaskVerified {
			t.Errorf("the task is %s", got)
		}
	}, func(c *engine.Config) {
		look := c.Look
		c.Look = func(ctx context.Context, path string) page.Look {
			if open {
				<-ctx.Done()
				return page.Not(page.WhyLate)
			}
			return look(ctx, path)
		}
	})
}

// Quitting does not wait for a page that never answers.
func TestQuittingGivesUpOnAPage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "页面", func(turn *enginetest.Turn) {
			path := write(turn, "页.html", "loop")
			turn.Done("做好了", evidence{"kind": "file", "path": path})
		})
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			turn.Ours("page_check", args{"path": write(turn, "b.html", "loop")})
		})
		w.Say(id, "看看")
		w.Sleep(time.Second)
		began := time.Now()
		w.Must(w.Close())
		if took := time.Since(began); took > time.Second {
			t.Errorf("it took %v to quit", took)
		}
		w.Reopen()
	})
}

func TestTheLooksOfAWhaleGoWithIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		if id == 1 {
			id = w.NewWhale("阿白", "")
		}
		checkPage(w, id, pageFile(t, "fine", w.Dir, "whales", fmt.Sprint(id), "a.html"))
		w.Must(w.DeleteWhale(ctx, id))
		var n int
		w.Must(w.DB.QueryRow(`SELECT count(*) FROM page_look`).Scan(&n))
		if n != 0 {
			t.Errorf("%d looks are left", n)
		}
	})
}

// A page that was good at a check before in the same turn, and not handed over
// since, is to be handed over before anything is made better still: no page is
// looked at until then, not a copy under another name either. Handing it over
// starts over, as does the next turn.
func TestAGoodPageIsHandedOverBeforeItIsPolished(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		path := pageFile(t, "fine", w.Dir, "whales", "1", "a.html")
		copied := pageFile(t, "fine", w.Dir, "whales", "1", "check", "a.html")
		var said []string
		check := func(turn *enginetest.Turn, path string) {
			answer, _ := turn.Ours("page_check", args{"path": path})
			said = append(said, answer)
		}
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			check(turn, path)
			check(turn, path)
			check(turn, copied)
			if answer, refused := turn.Ours("present", args{"paths": []string{path}, "note": "好了"}); refused {
				t.Errorf("present: %s", answer)
			}
			check(turn, copied)
		}, func(turn *enginetest.Turn) { check(turn, path) })
		w.Say(id, "做个页面")
		w.Sleep(looksTime)
		w.Say(id, "再看看")
		w.Sleep(looksTime)
		if len(said) != 5 {
			t.Fatalf("checked %d times", len(said))
		}
		for i, back := range []bool{false, true, true, false, false} {
			if got := strings.Contains(said[i], path+" was ready at the check before"); got != back {
				t.Errorf("check %d: turned back as ready before %v: %s", i+1, got, said[i])
			}
		}
	})
}

// A task changes pages where they are and hands none over, as task_finish looks
// at them: it may check one after another.
func TestATaskChecksPageAfterPage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var said []string
		w.StartTask(id, "改两页", func(turn *enginetest.Turn) {
			for _, name := range []string{"a.html", "b.html", "a.html"} {
				answer, _ := turn.Ours("page_check", args{"path": write(turn, name, "fine")})
				said = append(said, answer)
			}
			turn.Done("改好了")
		})
		w.Sleep(looksTime)
		if len(said) != 3 {
			t.Fatalf("checked %d times", len(said))
		}
		for i, answer := range said {
			if !strings.HasPrefix(answer, "No errors") {
				t.Errorf("check %d: %s", i+1, answer)
			}
		}
	})
}
