package live_test

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app"
	"github.com/liustack/mywhale/app/chat"
	"github.com/liustack/mywhale/app/gallery"
	"github.com/liustack/mywhale/app/pages"
	"github.com/liustack/mywhale/engine/enginetest"
)

// 画廊接在真引擎上：文件不管从哪里点开，画廊都知道是谁交的，底下说的话就到那头鲸鱼那里。

// ran 是画廊里跑着的一页网页，不真的跑。
type ran struct{}

func (ran) Mute(bool) {}
func (ran) Close()    {}

func (ran) Picture() ([]byte, error) { return nil, errors.New("不真的跑，没有画面") }

// browse 让看文件走画廊，像真应用那样。每个文件都是一张白图，不碰系统的视图。
func browse(w *app.Window) {
	w.Pages.Run = func(string, pages.Hear) pages.Running { return ran{} }
	w.UseGallery(gallery.Options{Kinds: func(string) gallery.Kind {
		return gallery.Kind{Name: "blank", Measure: func(string) (gallery.Measure, error) {
			return gallery.Measure{W: 300, H: 200, Pixels: 300}, nil
		}, Still: func(string, int) (image.Image, error) { return image.NewRGBA(image.Rect(0, 0, 300, 200)), nil }}
	}})
}

func (d *desk) looking() string {
	if !ui.Untrack(d.win.Gallery.Showing) {
		return ""
	}
	return ui.Untrack(d.win.Gallery.Path)
}

// scene 把 names 放进鲸鱼的文件夹，返回完整路径。
func scene(t *enginetest.Turn, names ...string) (paths []string) {
	for _, name := range names {
		p := filepath.Join(t.Dir(), name)
		if err := os.WriteFile(p, []byte("fine"), 0o600); err != nil {
			panic(err)
		}
		paths = append(paths, p)
	}
	return paths
}

func TestWindowGalleryKnowsWhoseFileItIs(t *testing.T) {
	for name, c := range map[string]struct {
		file string
		mine bool                    // 你带来的，不是它做的
		do   func(d *desk, id int64) // 做到那个文件能点
		open func(d *desk)
	}{
		"它交的": {file: "发票.html", do: func(d *desk, id int64) {
			d.Dsh.Play(id, func(t *enginetest.Turn) {
				if answer, refused := t.Ours("present", map[string]any{"paths": scene(t, "发票.html", "汇总.md"), "note": "都在这"}); refused {
					panic(answer)
				}
			})
			d.say("交")
		}, open: func(d *desk) { d.press("快速查看 发票.html") }},
		"⌘K 搜到的": {file: "发票.html", do: func(d *desk, id int64) {
			d.Dsh.Play(id, func(t *enginetest.Turn) {
				t.Ours("present", map[string]any{"paths": scene(t, "发票.html"), "note": "在这"})
			})
			d.say("交")
			d.pass(10 * time.Second)
			d.begin("别的事") // 眼前是另一头
		}, open: func(d *desk) {
			d.ui.Key(ui.Cmd, ui.KeyK)
			d.ui.Type("发票.html")
			d.pass(time.Second)
			d.enter()
		}},
		"读写过的": {file: "发票.html", do: func(d *desk, id int64) {
			d.Dsh.Play(id, func(t *enginetest.Turn) {
				scene(t, "发票.html")
				t.Use("read", `{"file_path":"发票.html"}`, "fine")
				t.Use("bash", `{"command":"ls"}`, "")
				t.Say("看过了")
			})
			d.say("读")
		}, open: func(d *desk) {
			at := slices.IndexFunc(d.ui.AccessAll(), func(a ui.AccessInfo) bool {
				return a.Role == ui.RoleButton && strings.Contains(a.Name, "1 个文件")
			})
			if at < 0 {
				d.T.Fatalf("没有那几步，窗口里是 %q", d.ui.Texts())
			}
			d.press(d.ui.AccessAll()[at].Name)
			d.pass(time.Second)
			d.press("快速查看 发票.html")
		}},
		"话里点到的": {file: "发票.html", do: func(d *desk, id int64) {
			d.Dsh.Play(id, func(t *enginetest.Turn) {
				scene(t, "发票.html")
				t.Settle("写在 `发票.html` 里了")
			})
			d.say("写")
		}, open: func(d *desk) {
			a, ok := d.ui.AccessByRole(ui.RoleLink, "发票.html")
			if !ok {
				d.T.Fatalf("话里的文件点不动：%q", d.ui.Texts())
			}
			d.ui.ClickAt(ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2})
		}},
		"证据": {file: "发票.html", do: func(d *desk, id int64) {
			d.hands(id, "开发票", func(t *enginetest.Turn) {
				t.Done("好了", map[string]any{"kind": "file", "path": scene(t, "发票.html")[0]})
			})
		}, open: func(d *desk) {
			d.press("开发票，做完了，已核对")
			d.pass(time.Second)
			d.press("快速查看 发票.html")
		}},
		"审批里要改的": {file: "计划.md", do: func(d *desk, id int64) {
			d.Dsh.Play(id, func(t *enginetest.Turn) {
				scene(t, "计划.md")
				t.Do("write", `{"file_path":"计划.md","content":"新的"}`, "改计划")
			})
			d.say("改")
			d.inbox() // 这里眼前没有哪头鲸鱼，要靠文件自己知道
		}, open: func(d *desk) {
			d.must(d.ui.RightClick("计划.md"))
			d.must(d.ui.ChooseMenuItem("快速查看"))
		}},
		"你带来的": {file: "清单.png", mine: true, do: func(d *desk, id int64) {
			at := filepath.Join(d.T.TempDir(), "清单.png")
			if err := os.WriteFile(at, []byte("fine"), 0o600); err != nil {
				d.T.Fatal(err)
			}
			d.must(d.sv.Conversations.Send(id, chat.Draft{Text: "看看", Attachments: []chat.Attachment{{Name: "清单.png", Path: at, Size: 4}}}))
		}, open: func(d *desk) { d.press("快速查看 清单.png") }},
	} {
		t.Run(name, func(t *testing.T) {
			windowWith(t, browse, func(d *desk) {
				id := d.main()
				c.do(d, id)
				d.pass(10 * time.Second)
				c.open(d)
				d.pass(time.Second)
				path := d.looking()
				if filepath.Base(path) != c.file {
					t.Fatalf("点了 %s，画廊里是 %q。窗口里是 %q", c.file, path, d.ui.Texts())
				}
				if got := d.win.Peek.Shown(path).Whale; !c.mine && got != id {
					t.Errorf("画廊以为它是 %d 号鲸鱼的，其实是 %d 号", got, id)
				}
				d.must(d.ui.Click("跟小鲸说说这个文件"))
				d.ui.Type("再改一版")
				d.enter()
				d.pass(time.Second)
				said := d.Dsh.Chat(id)
				last := said[len(said)-1]
				carried := strings.Contains(last.Text, "- file: "+path+"\n") || len(last.Attachments) == 1 && last.Attachments[0].Path == path
				if !strings.HasSuffix(last.Text, "再改一版") || !carried {
					t.Errorf("鲸鱼听到的是 %q，带着 %v，应当带着 %s", last.Text, last.Attachments, path)
				}
				if d.looking() != path {
					t.Error("说完话，画廊关了")
				}
			})
		})
	}
}
