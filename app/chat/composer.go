package chat

import (
	"os"
	"path/filepath"
	"slices"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// Adds 是输入区左边那颗加号能加的：文件进输入区，文件夹挂到目标上。
type Adds struct {
	// Files 打开系统的选文件窗口，Folder 打开选文件夹的。
	Files, Folder func()
	// CanFolder 报告选得了文件夹：不在真窗口里就选不了。
	CanFolder bool
}

// Composer 是输入区，hint 是空着时写的那句。回车发送，Shift 回车换行，组字时回车归输入法。
// peek 看还没发出去的附件，add 是加号那张菜单里的两样。keys 先看每个键，它要了就不再当打字。
func Composer(t *Thread, peek *files.Peek, hint func() string, add Adds, keys func(ui.TextKey) bool) ui.Element {
	ui.WatchFunc(func() Draft { return Draft{Text: t.Text.Get(), Attachments: t.Files.Get()} }, func(now, _ Draft) { t.src.SaveDraft(t.Whale, now) },
		func(a, b Draft) bool { return a.Text == b.Text && slices.Equal(a.Attachments, b.Attachments) })
	box := ui.Column().Style(s.Width(s.Fill))
	box.Style(s.Radius(theme.Composer/2), s.Background(theme.ComposerFill)) // 一整条药丸，没有边
	box.OnClick(t.Focus).Focusable().TabStop(false).FocusRing(false)
	asked := func() string {
		if t.NewGoal.Get() {
			return locales.OneThingAsk()
		}
		return hint()
	}
	box.Children(func() {
		ui.Show(t.NewGoal.Get, t.goalChip)
		t.points(peek)
		ui.Show(func() bool { return len(t.Files.Get()) > 0 }, func() { t.tray(peek) })
		t.write(writing{
			row: s.Of(s.Padding(theme.ComposerPad), s.Gap(theme.XS)), hint: asked, keys: keys,
			field: s.Of(theme.Body, theme.Passage, s.Padding(theme.XS, theme.XS, theme.XS, theme.ComposerText)),
			lead: func() {
				kit.RoundButton(locales.ChatAttach(), kit.Quiet, func() { kit.Icon(kit.SymAdd, theme.IconPush, theme.Label) }).Tooltip(locales.ChatAttach()).Menu(func(m *ui.Menu) {
					m.Item(locales.ChatAttachFiles()).Icon(kit.MenuIcon(kit.SymAttach)).Shortcut(ui.Cmd|ui.Shift, ui.KeyA).OnClick(add.Files)
					m.Item(locales.ChatAttachFolder()).Icon(kit.MenuIcon(kit.SymFolder)).Disabled(!add.CanFolder).OnClick(add.Folder)
				})
			},
		})
	})
	return box
}

// writing 是打字那一行怎么摆：row 是整行，field 是打字的地方，lead 画在它前面。
type writing struct {
	row, field s.Attr
	lead       func()
	hint       func() string
	keys       func(ui.TextKey) bool
}

// write 是打字的那一行，对话底下的和小面板里的是同一个。
func (t *Thread) write(w writing) {
	c := ui.Current()
	empty := ui.NewMemo(func() bool { return trim(t.Text.Get()) == "" && len(t.Files.Get()) == 0 })
	ui.Row().Style(s.Width(s.Fill), s.Align(s.End), w.row).Children(func() {
		w.lead()
		field := ui.TextArea(t.Text).Lines(1, 9).Placeholder(w.hint).
			OnPaste(func(string) bool { return t.paste(c) }).
			OnTextKey(func(k ui.TextKey) bool {
				switch {
				case w.keys(k):
					return true
				case k.Key == ui.KeyEnter && k.Mods == 0:
					if t.Send(k.Text()) {
						k.SetText("")
					}
					return true
				case k.Key == ui.KeyUp && k.Mods == 0 && k.Text() == "":
					return t.Amend()
				case k.Key == ui.KeyEscape && t.amending != 0:
					t.amending = 0
					k.SetText("")
					return true
				}
				return false
			})
		if !t.beside { // 在文件底下的那个，键盘先归文件，点了才打字
			field.AutoFocus()
		}
		field.Label(w.hint).FocusRing(false).Style(
			s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Background(s.Transparent), s.BorderWidth(0), s.Radius(0),
			w.field, s.PlaceholderColor(theme.Secondary))
		field.OnFocus(t.typing.Set)
		t.field = field
		ui.OnCleanup(func() {
			if t.field == field {
				t.field = nil
				t.typing.Set(false)
			}
		})
		if n := utf8.RuneCountInString(t.Text.Peek()); n > 0 {
			field.SetTextSelection(n, n) // 回来接着写，光标在你写到的地方
		}
		t.controls(empty)
	})
}

// controls 是右端的按钮。停止永远是灰底黑方块，发送永远是强调色。最右的那个闲着是发送，鲸鱼忙着、你又没写字时变成停止。
// 忙着又写了字，它回到发送，左边多出一个停止：能插话，也能停。
func (t *Thread) controls(empty *ui.Memo[bool]) {
	working := func() bool { p := t.Pace.Get(); return p.CanStop() || p == Stopping }
	// face 是按钮此刻画的是哪一样，和上面写什么字分开。
	const send, stop, halting = "send", "stop", "stopping"
	stopping := func() string {
		if t.Pace.Get() == Stopping {
			return halting
		}
		return stop
	}
	said := func() string {
		if t.Pace.Get() == Stopping {
			return locales.ChatStopping()
		}
		return locales.ChatStop()
	}
	draw := func(name string) {
		switch name {
		case halting:
			kit.Busy(theme.Spinner)
		case stop:
			kit.StopMark()
		default:
			ui.DynamicOn(empty.Get, func(none bool) {
				ink := theme.OnAccent
				if none { // 没东西可发，灰底上一个浅箭头
					ink = theme.Tertiary
				}
				kit.Icon(kit.SymUp, theme.IconPush, ink)
			})
		}
	}
	ui.Show(func() bool { return working() && !empty.Get() }, func() {
		b := kit.RoundButton(said, kit.Plain, func() { kit.Swap(stopping, []string{stop, halting}, theme.HeightLarge, draw) }).OnClick(t.Stop).Style(kit.Arrive)
		kit.Hinted(b, said, ui.Cmd, ui.KeyPeriod)
	})
	halt := func() bool { return working() && empty.Get() }
	now := func() string {
		if halt() {
			return stopping()
		}
		return send
	}
	label := func() string {
		if halt() {
			return said()
		}
		return locales.ChatSend()
	}
	kit.RoundButton(label, func() kit.Kind {
		if halt() {
			return kit.Plain
		}
		return kit.Prominent
	}, func() { kit.Swap(now, []string{send, stop, halting}, theme.HeightLarge, draw) }).Tooltip(func() string {
		if halt() {
			return said() + " " + ui.ShortcutText(ui.Cmd, ui.KeyPeriod)
		}
		return locales.ChatSend() + " " + ui.ShortcutText(0, ui.KeyEnter)
	}).OnClick(func() {
		if ui.Untrack(halt) {
			t.Stop()
			return
		}
		if t.submit != nil {
			t.submit()
			return
		}
		t.Send(t.Text.Peek())
	}).Disabled(func() bool { return !working() && empty.Get() }).DimDisabled(false)
}

// goalChip 是输入框上面的「新目标」：发出去的那句是一个新目标。角上的叉拿掉它，那句就是平常的话。
func (t *Thread) goalChip() {
	ui.Row().Style(s.Padding(theme.MD, theme.MD, theme.XS, theme.MD), kit.Arrive).Children(func() {
		ui.Box().Group().Style(s.Position(s.Relative)).Children(func() {
			ui.Row().Style(chipped()).Children(func() {
				kit.Icon(kit.SymCompose, theme.IconRow, theme.Secondary)
				ui.Text(locales.ChatNewGoal()).Style(theme.Body, theme.OneLine)
			})
			pluck(locales.CommonRemoveNamed(locales.ChatNewGoal()), func() { t.NewGoal.Set(false); t.Focus() })
		})
	})
}

// tray 是输入框上面那一排附件，点一下就地看，每个都能去掉。
func (t *Thread) tray(peek *files.Peek) {
	all := func() (out []files.File) {
		for _, a := range t.Files.Peek() {
			out = append(out, a.look())
		}
		return out
	}
	ui.Row().Style(s.Gap(theme.SM), s.Wrap(true), s.Padding(theme.MD, theme.MD, theme.XS, theme.MD)).Children(func() {
		ui.For(t.Files, func(a Attachment) string { return a.Path + a.Name }, func(a Attachment) {
			p := peek.Spot(a.look())
			ui.Box().Group().Style(s.Position(s.Relative), kit.Arrive).Children(func() {
				chip := func() { fileChip(p, a, all) }
				switch f := a.look(); {
				case a.Folder || !peek.CanLook(f):
					chip()
				case files.Pictorial(f.Path):
					pic := p.Frame(theme.TrayThumb*theme.LookWide, theme.TrayThumb)
					ui.Show(pic.Shows, func() { bare(p, pic, theme.RadiusRow, all) }, chip)
				default:
					chip()
					if a.Shape == (files.Shape{}) { // found out while you write, for the room it takes once sent
						peek.Learn(f, func(is files.Shape) { t.shaped(a, is) })
					}
				}
				pluck(locales.CommonRemoveNamed(a.Name), func() { t.Detach(a); t.Focus() })
			})
		})
	})
}

// pluck 是输入框上面一块角上去掉它的叉，鼠标停上去或者键盘走到才出现。
func pluck(label string, do func()) {
	x := ui.ButtonBase().Label(label).OnClick(do).Style(s.Position(s.Absolute), s.Top(-theme.XS), s.Right(-theme.XS),
		s.Size(theme.Pluck), s.Radius(theme.RadiusRound), s.Background(theme.Label), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
	x.Children(func() { kit.Icon(kit.SymClose, theme.IconTick, theme.Canvas) })
}

// Attach 把文件和文件夹接到草稿上，只是放着，发不发由你。读不了的、应用自己的跳过，返回跳过了几个。
func (t *Thread) Attach(paths ...string) (skipped int) {
	add := slices.Clone(t.Files.Peek())
	for _, p := range paths {
		a, ok := t.attachment(p)
		if !ok {
			skipped++
			continue
		}
		if slices.ContainsFunc(add, func(x Attachment) bool { return x.Path == p }) {
			continue // 已经在上面了
		}
		add = append(add, a)
	}
	t.Files.Set(add)
	return skipped
}

// attachment 是一个文件或文件夹当附件的样子。读不了的、应用自己的不行。
func (t *Thread) attachment(p string) (Attachment, bool) {
	info, err := os.Stat(p)
	if err != nil || t.src.Private(p) {
		return Attachment{}, false
	}
	a := Attachment{Name: filepath.Base(p), Path: p, Size: info.Size(), Folder: info.IsDir()}
	if a.Folder {
		a.Size = 0
	} else {
		a.Shape = files.Measure(p)
	}
	return a, true
}

// shaped notes how large what is in an attachment is.
func (t *Thread) shaped(a Attachment, is files.Shape) {
	fs := slices.Clone(t.Files.Peek())
	for i := range fs {
		if fs[i].Path == a.Path {
			fs[i].Shape = is
			t.Files.Set(fs)
		}
	}
}

// Detach 去掉一个附件。
func (t *Thread) Detach(a Attachment) {
	t.Files.Set(slices.DeleteFunc(slices.Clone(t.Files.Peek()), func(x Attachment) bool { return x.Path == a.Path && x.Name == a.Name }))
}

// paste 看剪贴板里是不是文件或图片，是就变成附件，返回 true 就不再当文字粘贴。
func (t *Thread) paste(c *ui.Context) bool {
	data := c.Clipboard().Data(transfer.FileList, transfer.PNG)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		if n := t.Attach(files...); n > 0 && t.skipped != nil {
			t.skipped(n)
		}
		return true
	}
	png, err := data.Read(transfer.PNG)
	if err != nil || len(png) == 0 {
		return false
	}
	t.pasted++
	a := Attachment{Name: locales.ChatPasted(t.pasted), Size: int64(len(png))}
	if a.Path, err = set(a.Name, png); err != nil {
		kit.Tell(locales.CommonFailed(), err)
		return true
	}
	a.Shape = files.Measure(a.Path)
	t.Files.Set(append(slices.Clone(t.Files.Peek()), a))
	return true
}

// set 把贴进来的图放进系统的临时文件夹，有了文件才看得了、拖得走。发出去时会另收一份，这份系统自己清。
func set(name string, data []byte) (path string, err error) {
	dir, err := os.MkdirTemp("", "mywhale-pasted-") // 只有自己读得了
	if err != nil {
		return "", err
	}
	path = filepath.Join(dir, name)
	return path, os.WriteFile(path, data, 0o600)
}

// Latest 是「回到最新」，你翻上去时才在，带着底下新到了几条。
func Latest(t *Thread) {
	ui.Show(func() bool { t.lines.Get(); return t.list != nil && !t.list.AtEnd() }, func() {
		b := ui.ButtonBase().Label(func() string {
			if n := t.News.Get(); n > 0 {
				return locales.ChatLatestUnread(n)
			}
			return locales.ChatLatest()
		}).OnClick(t.ToLatest)
		kit.Hinted(b, locales.ChatLatest, ui.Cmd, ui.KeyDown)
		kit.Glass(b, theme.RadiusRound).Style(s.Height(theme.Pt(theme.Toast)), s.MinWidth(theme.Toast), s.Padding(0, theme.MD), s.Gap(theme.XS), kit.Tactile, kit.Arrive)
		b.Children(func() {
			kit.Sheen(b, ui.NewSignal(false), func() bool { return false })
			ui.Show(func() bool { return t.News.Get() > 0 }, func() {
				ui.Text(func() string { return locales.ChatNew(t.News.Get()) }).Style(theme.Body, theme.Figures)
			})
			kit.Icon(kit.SymDown, theme.IconRow, theme.Label)
		})
	})
}
