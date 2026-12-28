// Package files 是看文件：文件在哪一处出现，点一下都是就地看，右键是同样几个动作。
package files

import (
	"context"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// File 是界面上出现的一个文件。
type File struct {
	Name string
	Path string // 完整路径，可以写成 ~ 开头
	Gone bool   // 拿到手时就知道不在了
	// Shape is that of what is in it, to keep room for its picture. Zero is
	// not known. Plain says there is nothing to see of it.
	Shape Shape
	Plain bool
	// Whale made it, 0 is not known. Of a web page there is something to see
	// only with it.
	Whale int64
	// Visit 去对话里交它的那一条，nil 就没有这个动作。
	Visit func()
}

// At 是一条路径上的文件，名字就是最后一段。
func At(path string) File { return File{Name: filepath.Base(path), Path: path} }

// By 说它是哪头鲸鱼的：看它时底下的话跟谁说，网页是谁交的那一份。
func (f File) By(whale int64) File { f.Whale = whale; return f }

// Local 是它在这台电脑上的完整路径。
func (f File) Local() string {
	rest, ok := strings.CutPrefix(f.Path, "~/")
	if !ok {
		return f.Path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return f.Path // 系统没说家在哪，后面找不到文件时会说出来
	}
	return filepath.Join(home, rest)
}

// Sight 是一个文件查过以后的样子，零值是还没查。
type Sight struct {
	Known    bool
	Here     bool
	Runs     bool // 打开了会跑起来，见 runs
	Size     int64
	Modified time.Time
	seen     uint64 // tells the picture there is of a web page as it is now, 0 for none
	err      error  // 不在或者看不了是为什么
}

// sight 去盘上查一个文件。可能要等，在后台叫。
func sight(path string) Sight {
	info, err := os.Stat(path)
	if err != nil {
		return Sight{Known: true, err: err}
	}
	out := Sight{Known: true, Here: true, Runs: launches(path, info), Size: info.Size(), Modified: info.ModTime()}
	if to, err := filepath.EvalSymlinks(path); err == nil && !out.Runs {
		out.Runs = launches(to, info)
	}
	return out
}

// Peek 管着看文件要用的几样，整个窗口共用一个。
type Peek struct {
	// Show 打开系统的快速查看，从 from 说的位置长出来，关掉时缩回去。
	// 不在真窗口里就是 nil。
	Show func(paths []string, at int, from func(i int) (ui.Rect, bool)) error
	// ShowsPages 说 Show 看得了网页：画廊里网页和别的文件一样翻得到，就在那里跑。
	// 系统的快速查看是 false，网页走 Run，翻的时候跳过。
	ShowsPages bool
	// Point 说下次显示 path 时停到 to 那一处。正显示着它就这会儿停过去，返回 true。
	// 系统的快速查看停不过去，是 nil。
	Point func(path string, to kit.Pointed) bool
	// Open 用默认应用打开，Reveal 在访达里显示。
	Open, Reveal func(path string) error
	// Aside 把一件要等的事放到旁边做，nil 就起一个协程。
	Aside func(func())

	// Draw makes a picture of what is in a file, w by h at most at scale, and
	// takes its time. It fails for a file there is nothing to see of, and
	// never gives the icon of its kind. Nil shows every file by its name.
	Draw func(ctx context.Context, path string, w, h, scale float32) (*image.RGBA, error)

	// Page is what was last seen of a web page of a whale. It asks the disk.
	Page func(whale int64, path string) Page
	// Run opens a web page here, shut off from everything. Browse opens one in
	// the browser.
	Run    func(o Opening)
	Browse func(path string) error

	album  album
	shown  map[string]File         // 打开过的那些，见 Shown
	drawn  map[string][]ui.Element // 这会儿画着的，翻到哪个就缩回哪个
	faces  map[string][]ui.Element // those of them that are pictures
	spots  map[*Spot]bool          // 画着的，和它们查到的样子
	on     func()                  // 看键盘停着的那一个，没停在文件上就是 nil
	onSpot *Spot
	// pressed is the button of the file being opened, to give the keyboard back to.
	pressed ui.Element
	again   *ui.Signal[int]
	turn    int // 点过几次，慢的那次回来时已经点了别的就不管它
}

// Beside 把一件要等的事放到旁边做，做完了用 Context.Post 送回来。
func (k *Peek) Beside(fn func()) {
	if k.Aside != nil {
		k.Aside(fn)
		return
	}
	go fn()
}

// Ready 报告这会儿能不能快速查看。
func (k *Peek) Ready() bool { return k.Show != nil }

// Latest 看键盘停着的那一个，没停在文件上就从 all 的头一个看起。
func (k *Peek) Latest(all []File) {
	if k.on != nil {
		k.on()
	} else if len(all) > 0 {
		k.Look(all[0], all, ui.Element{})
	}
}

// Look 就地看 f，左右键翻 all 里别的：不在了的、会跑起来的跳过，同一个文件出现几次只算头一次。
// f 自己会跑起来就只在访达里亮出来。from 是点的那一块，零值就找画着它的地方。
// Show 看不了网页的话，网页在自己的查看页里打开，翻的时候也跳过。
func (k *Peek) Look(f File, all []File, from ui.Element) {
	if !k.ShowsPages && k.runs(f) {
		k.look(f, from)
		return
	}
	k.check(f, func() func(Sight) {
		var paths []string
		me, at, seen := f.Local(), 0, map[string]bool{}
		for _, g := range all {
			p := g.Local()
			if seen[p] {
				continue
			}
			seen[p] = true
			if p == me {
				at, paths = len(paths), append(paths, p)
			} else if s := sight(p); s.Here && !s.Runs && (k.ShowsPages || !IsPage(p)) {
				paths = append(paths, p)
			}
		}
		if !seen[me] {
			at, paths = 0, []string{me}
		}
		shown := map[string]File{me: f}
		for _, g := range all {
			if p := g.Local(); slices.Contains(paths, p) && shown[p].Path == "" {
				shown[p] = g
			}
		}
		return func(s Sight) {
			switch {
			case s.Runs:
				k.reveal(f)
			case k.Show != nil:
				k.opened(shown)
				if err := k.Show(paths, at, func(i int) (ui.Rect, bool) { return k.place(paths[i], i == at, from) }); err != nil {
					k.missed(f, err)
				}
			}
		}
	})
}

// LookAt 就地看 f，停到 to 那一处。
func (k *Peek) LookAt(f File, to kit.Pointed) {
	if k.Point != nil && k.Point(f.Local(), to) {
		return
	}
	k.Look(f, []File{f}, ui.Element{})
}

// check 在旁边查 f 还在不在、会不会跑起来，和 more 一起做完再回来接着做。不在了就说。
func (k *Peek) check(f File, more func() (then func(Sight))) {
	c := ui.Current()
	k.turn++
	turn := k.turn
	k.Beside(func() {
		s := k.sight(f)
		var then func(Sight)
		if s.Here {
			then = more()
		}
		c.Post(func() {
			switch {
			case turn != k.turn:
			case s.Here:
				then(s)
			default:
				k.missed(f, s.err)
				k.Again() // 画着它的地方也该知道了
			}
		})
	})
}

func (k *Peek) reveal(f File) {
	if k.Reveal != nil {
		kit.Tell(locales.CommonNotOpened(), k.Reveal(f.Local()))
	}
}

// open 用默认应用打开，会跑起来的还是只亮出来。
func (k *Peek) open(f File) {
	k.check(f, func() func(Sight) {
		return func(s Sight) {
			if s.Runs {
				k.reveal(f)
				return
			}
			kit.Tell(locales.CommonNotOpened(), k.Open(f.Local()))
		}
	})
}

// missed 说这个文件用不了，多半是被挪走或删掉了。
func (k *Peek) missed(f File, err error) {
	t := ui.Toast{Title: locales.FilesCantOpen(f.Name), Description: err.Error(), Timeout: 5 * time.Second}
	if errors.Is(err, fs.ErrNotExist) {
		t.Title, t.Description = locales.FilesCantFind(f.Name), locales.FilesCantFindDetail()
	}
	ui.Current().AddToast(t)
}

// place 是一个文件画在哪。
func (k *Peek) place(path string, clicked bool, from ui.Element) (ui.Rect, bool) {
	if clicked && from != (ui.Element{}) {
		return from.Bounds(), true
	}
	if els := k.drawn[path]; len(els) > 0 {
		return els[len(els)-1].Bounds(), true
	}
	return ui.Rect{}, false
}

// Heed 在 Effect 里叫，Again 的时候那个 Effect 跟着再跑一遍。
func (k *Peek) Heed() { k.beat().Get() }

func (k *Peek) beat() *ui.Signal[int] {
	if k.again == nil {
		k.again = ui.NewSignal(0)
	}
	return k.again
}

// Again 把画着的都重查一遍。窗口回到前面时叫，你可能刚在访达里动过它们。
func (k *Peek) Again() {
	k.beat().Update(func(n int) int { return n + 1 })
	if len(k.spots) == 0 {
		return
	}
	c := ui.Current()
	all := map[*Spot]File{}
	for p := range k.spots {
		all[p] = p.File
	}
	k.Beside(func() {
		got := map[*Spot]Sight{}
		for p, f := range all {
			got[p] = k.sight(f)
		}
		c.Post(func() {
			for p, s := range got {
				if k.spots[p] {
					p.now.Set(s)
				}
			}
		})
	})
}
