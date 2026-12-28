package chat

import (
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/liustack/mywhale/app/artifacts"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/theme"
)

// 鲸鱼话里点到的文件。它写的路径和名字可能是编的，所以先去盘上查实，查实了的才能点。

// mention 是话里的一处写法：行内代码里的字，或者一个链接要去的地方。
type mention struct {
	text string
	link bool
}

// mentions 是一段话里像是在说文件的那些写法，按先后。代码块里的不算。
func mentions(text string) (out []mention) {
	d := parser.Parse(text)
	for i := range d.Len() {
		for _, in := range d.Inlines(i) {
			switch m := (mention{in.Text, false}); {
			case in.Kind == parser.Code && filed(m.text):
				out = append(out, m)
			case in.Kind == parser.Link && filed(in.Dest):
				out = append(out, mention{in.Dest, true})
			}
		}
	}
	return out
}

// filed 报告一处写法说的会不会是文件，不是网址，也不是跳到这段话里别处。
func filed(text string) bool {
	return text != "" && !strings.HasPrefix(text, "#") && !strings.Contains(text, "://") && !ui.SafeToOpen(text) && !strings.ContainsAny(text, "\n\x00")
}

// name 是写着的那条路径。链接里的空格和中文可能转成了 %20 这样。
func (m mention) name() string {
	if m.link {
		if plain, err := url.PathUnescape(m.text); err == nil {
			return plain
		}
	}
	return m.text
}

// find 查一处写法说的是哪个文件。known 是这段对话里已经知道的文件，dir 是鲸鱼的文件夹，相对的从那里算起。
// 写了路径的只认那一条。光有名字的，几处加起来正好一个才算，同名的有两个就分不清是哪个，不猜。
func (m mention) find(known []string, dir string) (path string, ok bool) {
	name := m.name()
	var all []string
	switch {
	case !strings.Contains(name, "/"):
		for _, p := range known {
			if filepath.Base(p) == name {
				all = append(all, p) // 不在了的也算，它可能说的就是那一个
			}
		}
		if dir != "" && regular(filepath.Join(dir, name)) {
			all = append(all, filepath.Join(dir, name))
		}
	case filepath.IsAbs(name), strings.HasPrefix(name, "~/"):
		all = []string{files.At(name).Local()}
	case dir != "":
		all = []string{filepath.Join(dir, name)}
	}
	for i, p := range all {
		if i > 0 && !same(all[0], p) {
			return "", false
		}
	}
	if len(all) == 0 || !regular(all[0]) {
		return "", false
	}
	return filepath.Clean(all[0]), true
}

func regular(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// same 报告两条路径是不是同一个文件。
func same(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// said 是一行话里的那些写法。写完的才看，看过的记着。
func (l *line) said() []mention {
	if l.kind != Whale || !l.done.Get() {
		return nil
	}
	if text := l.text.Get(); text != l.read {
		l.read, l.names = text, mentions(text)
	}
	return l.names
}

// verify 在旁边把话里点到的文件都查实。话说完了、多了一条、窗口回到前面，就再查一遍。
func (v *Stage) verify(t *Thread) {
	c, turn := ui.Current(), 0
	ui.OnCleanup(func() { turn = -1 })
	ui.Effect(func() {
		v.Peek.Heed()
		asked := map[mention]bool{}
		var known []string
		for _, l := range t.lines.Get() {
			for _, m := range l.said() {
				asked[m] = true
			}
			l.entry.Get()
			for _, f := range v.files(l) {
				known = append(known, f.Local())
			}
			if a := l.entry.Get().Activity; a != nil {
				for _, st := range a.Steps {
					known = append(known, st.Files...)
				}
			}
		}
		turn++
		mine, dir := turn, v.Whale(t.Whale).Dir
		v.Peek.Beside(func() {
			found := map[mention]string{}
			for m := range asked {
				if path, ok := m.find(known, dir); ok {
					found[m] = path
				}
			}
			c.Post(func() {
				if mine == turn {
					t.found.Set(found)
				}
			})
		})
	})
}

// files 是一条里带着的文件：你带来的，它交的，后台任务拿来作证的。
func (v *Stage) files(l *line) (out []files.File) {
	e := l.entry.Peek()
	for _, a := range e.Attachments {
		out = append(out, a.look())
	}
	out = append(out, artifacts.Looks(e.Files)...)
	if l.kind == Task {
		k, _ := v.Board.Task(e.Task)
		out = append(out, k.Files()...)
	}
	return out
}

// around 是这段对话里看得见的文件，按出现的先后，话里点到的也算。看其中一个时左右翻的就是它们。
func (v *Stage) around(t *Thread) (out []files.File) {
	found := t.found.Peek()
	for _, l := range t.lines.Peek() {
		out = append(out, v.files(l)...)
		for _, m := range l.names {
			if path, ok := found[m]; ok {
				out = append(out, files.At(path).By(t.Whale))
			}
		}
	}
	return out
}

// newFound 是查实了的：哪一处写法，是哪个文件。
func newFound() *ui.Signal[map[mention]string] {
	return ui.NewSignalFunc(map[mention]string(nil), maps.Equal)
}

// options 是这条对话里鲸鱼的话怎么排。查实了的文件是链接，点了就地看。没查实的链接看着就是普通的字，点了没反应。
func (v *Stage) options(t *Thread) *markdown.Options {
	if t.md != nil {
		return t.md
	}
	at := func(dest string) (f files.File, ok bool) {
		found := t.found.Get()
		for _, link := range []bool{true, false} {
			if path, ok := found[mention{dest, link}]; ok {
				return files.At(path).By(t.Whale), true
			}
		}
		return files.File{}, false
	}
	t.md = &markdown.Options{PreserveLineBreaks: true, ShareSelection: true, Theme: theme.Markdown(),
		CodeLink: func(code string) (string, bool) {
			_, ok := t.found.Get()[mention{code, false}]
			return code, ok
		},
		LinkColor: func(dest string) (markdown.Color, bool) {
			if _, ok := at(dest); ok || !filed(dest) {
				return markdown.Color{}, false
			}
			return theme.Label, true
		},
		OnLink: func(dest string) bool {
			if f, ok := at(dest); ok {
				v.Peek.Look(f, v.around(t), ui.Element{})
				return true
			}
			return filed(dest)
		},
		LinkMenu: func(m *ui.Menu, dest string) {
			if f, ok := at(dest); ok {
				v.Peek.Menu(m, f, v.around(t))
			}
		},
		Preview: func(dest string) func(ui.Element) { // 只说名字，路径不露出来
			if !filed(dest) {
				return nil
			}
			name := filepath.Base(mention{dest, true}.name())
			return func(tip ui.Element) { tip.Style(theme.Tip()); ui.Text(name) }
		}}
	return t.md
}
