package chat

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/theme"
)

// Composer 是输入区。回车发送，Shift 回车换行，组字时回车归输入法。
// attach 打开系统的选文件窗口。keys 先看每个键，它要了就不再当打字。
func Composer(t *Thread, name string, attach func(), keys func(ui.TextKey) bool) ui.Element {
	c := ui.Current()
	var field *ui.TextAreaElement
	empty := ui.NewMemo(func() bool { return trim(t.Text.Get()) == "" && len(t.Files.Get()) == 0 })

	box := ui.Column().Style(s.Width(s.Fill))
	kit.Glass(box, theme.Composer/2)
	box.OnClick(func() { field.Focus() }).Focusable().TabStop(false).FocusRing(false)
	box.Children(func() {
		ui.Show(func() bool { return len(t.Files.Get()) > 0 }, func() { t.tray() })
		ui.Row().Style(s.Width(s.Fill), s.Align(s.End), s.Padding(theme.SM-1), s.Gap(theme.XS)).Children(func() {
			kit.IconButton("plus", "添加文件", attach).Style(s.Size(theme.SendButton))
			field = ui.TextArea(t.Text).Lines(1, 9).Placeholder("跟" + name + "说").
				OnPaste(func(string) bool { return t.paste(c) }).
				OnTextKey(func(k ui.TextKey) bool {
					switch {
					case keys(k):
						return true
					case k.Key == ui.KeyEnter && k.Mods == 0:
						t.Send(k.Text())
						k.SetText("")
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
			field.Label("跟"+name+"说").AutoFocus().FocusRing(false).Style(
				s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Background(s.Transparent), s.BorderWidth(0), s.Radius(0),
				theme.Body, s.Padding(theme.FieldInset, theme.XS), s.PlaceholderColor(theme.Tertiary))
			t.field = field
			if n := utf8.RuneCountInString(t.Text.Peek()); n > 0 {
				field.SetTextSelection(n, n) // 回来接着写，光标在你写到的地方
			}
			t.controls(empty)
		})
	})
	return box
}

// controls 是右端的发送和停止。鲸鱼闲着只有发送，忙着是停止，
// 忙着又写了字就两个都在：能插话，也能停。
func (t *Thread) controls(empty *ui.Memo[bool]) {
	round := s.Of(s.Size(theme.SendButton), s.Radius(theme.RadiusRound), s.Shrink(0), kit.Tactile, kit.Arrive)
	ui.Show(func() bool { return t.Pace.Get() != Resting }, func() {
		b := ui.ButtonBase().Label(func() string {
			if t.Pace.Get() == Stopping {
				return "正在停"
			}
			return "停下"
		}).Tooltip("停下 "+ui.ShortcutText(ui.Cmd, ui.KeyPeriod)).OnClick(t.Stop).Style(round, s.Dynamic(func() s.Attr {
			if empty.Get() && t.Pace.Get() == Busy {
				return s.Background(theme.Text)
			}
			return s.Background(theme.Pressed)
		}))
		b.Children(func() {
			ui.DynamicOn(func() bool { return t.Pace.Get() == Stopping }, func(stopping bool) {
				if stopping {
					kit.Winding(theme.Glyph)
					return
				}
				ui.DynamicOn(empty.Get, func(alone bool) {
					ink := theme.Text
					if alone {
						ink = theme.Canvas
					}
					ui.Box().Style(s.Size(theme.StopSquare), s.Radius(theme.Hair), s.Background(ink))
				})
			})
		})
	})
	ui.Show(func() bool { return t.Pace.Get() == Resting || !empty.Get() }, func() {
		b := ui.ButtonBase().Label("发送").OnClick(func() { t.Send(t.Text.Peek()) }).Disabled(empty).DimDisabled(false).Style(round, s.Dynamic(func() s.Attr {
			if empty.Get() {
				return s.Background(theme.Pressed)
			}
			return s.Background(theme.Accent)
		}))
		b.Children(func() {
			ui.DynamicOn(empty.Get, func(none bool) {
				ink := s.Palette.AccentText
				if none {
					ink = theme.Tertiary
				}
				kit.IconMedium("arrow.up", theme.Glyph, ink)
			})
		})
	})
}

// tray 是输入框上面那一排附件，每个都能去掉。
func (t *Thread) tray() {
	ui.Row().Style(s.Gap(theme.SM), s.Wrap(true), s.Padding(theme.MD, theme.MD, theme.XS, theme.MD)).Children(func() {
		ui.For(t.Files, func(a Attachment) string { return a.Path + a.Name }, func(a Attachment) {
			ui.Box().Group().Style(s.Position(s.Relative), kit.Arrive).Children(func() {
				if pic := picture(a.Image); pic != nil {
					w, h := ui.ImageSize(pic)
					k := theme.TrayThumb / max(h, 1)
					ui.Image(pic).Label(a.Name).Style(s.Width(min(w*k, theme.Thumb)), s.Height(theme.TrayThumb), s.Radius(theme.RadiusRow), s.BorderWidth(0.5), s.BorderColor(theme.Line))
				} else {
					fileChip(a.Name, kit.Bytes(a.Size)).Style(s.Background(theme.Pressed), s.Radius(theme.RadiusRow), s.Height(theme.TrayThumb))
				}
				x := ui.ButtonBase().Label("去掉 "+a.Name).OnClick(func() { t.Detach(a); t.field.Focus() }).Style(s.Position(s.Absolute), s.Top(-theme.XS-1), s.Right(-theme.XS-1),
					s.Size(theme.FaceInline), s.Radius(theme.RadiusRound), s.Background(theme.Text), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
				x.Children(func() { kit.IconMedium("xmark", 9, theme.Canvas) })
			})
		})
	})
}

// Attach 把文件接到草稿上。读不了的跳过，返回跳过了几个。
func (t *Thread) Attach(paths ...string) (skipped int) {
	add := slices.Clone(t.Files.Peek())
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			skipped++
			continue
		}
		a := Attachment{Name: filepath.Base(p), Path: p, Size: info.Size()}
		if FileIcon(p) == "photo" && info.Size() < 20<<20 {
			a.Image, _ = os.ReadFile(p) // 读不出来就当普通文件显示
		}
		add = append(add, a)
	}
	t.Files.Set(add)
	return skipped
}

// Detach 去掉一个附件。
func (t *Thread) Detach(a Attachment) {
	t.Files.Set(slices.DeleteFunc(slices.Clone(t.Files.Peek()), func(x Attachment) bool { return x.Path == a.Path && x.Name == a.Name }))
}

// paste 看剪贴板里是不是文件或图片，是就变成附件，返回 true 就不再当文字粘贴。
func (t *Thread) paste(c *ui.Context) bool {
	data := c.Clipboard().Data(transfer.FileList, transfer.PNG)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		t.Attach(files...)
		return true
	}
	png, err := data.Read(transfer.PNG)
	if err != nil || len(png) == 0 {
		return false
	}
	t.pasted++
	t.Files.Set(append(slices.Clone(t.Files.Peek()), Attachment{Name: "粘贴的图片 " + strconv.Itoa(t.pasted) + ".png", Image: png, Size: int64(len(png))}))
	return true
}

// Latest 是「回到最新」，你翻上去时才在，带着底下新到了几条。
func Latest(t *Thread) {
	ui.Show(func() bool { t.lines.Get(); return t.list != nil && !t.list.AtEnd() }, func() {
		b := ui.ButtonBase().Label(func() string {
			if n := t.News.Get(); n > 0 {
				return "回到最新，" + strconv.Itoa(n) + " 条没看"
			}
			return "回到最新"
		}).OnClick(t.ToLatest)
		kit.Glass(b, theme.RadiusRound).Style(s.Height(theme.Latest), s.MinWidth(theme.Latest), s.Padding(0, theme.SM), s.Gap(theme.XS+1), kit.Tactile, kit.Arrive)
		b.Children(func() {
			ui.Show(func() bool { return t.News.Get() > 0 }, func() {
				ui.Text(func() string { return strconv.Itoa(t.News.Get()) + " 条新的" }).Style(theme.Small, s.FontWeight(s.Medium), s.TextColor(theme.Text), theme.Figures)
			})
			kit.IconMedium("arrow.down", theme.GlyphSmall+1, theme.Text)
		})
	})
}
