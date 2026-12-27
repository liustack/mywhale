package folders

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/app/whales"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/theme"
)

// most 是一次最多露出几个，再多那一组自己滚。
const most = 8

// Page 是设置里的文件夹：鲸鱼能改的有哪几个，移除一个，或者再添加。文件夹拖进来也算添加。
// pick 打开系统的选文件夹窗口，取消就是空的，不是在真窗口里就是 nil。
func Page(cab Cabinet, pod func() []whales.Whale, pick func() []string) {
	c, over := ui.Current(), ui.NewSignal(false)
	have := kit.Follow(cab.Watch, cab.Folders)
	add := func(paths []string) {
		// 都经主鲸鱼：它删不掉，文件夹就不会跟着谁收回去。改得了这些文件夹的只有主鲸鱼开出去的任务。
		all := ui.Untrack(pod)
		i := slices.IndexFunc(all, func(k whales.Whale) bool { return k.Main })
		if i < 0 || len(paths) == 0 {
			return
		}
		for _, p := range paths {
			kit.Tell(locales.FoldersNotAdded(filepath.Base(p)), cab.Add(all[i].ID, p))
		}
	}
	choose := func() {
		go func() {
			paths := pick()
			c.Post(func() { add(paths) })
		}()
	}
	take := func(f Folder) {
		if err := cab.Remove(f.Path); err != nil {
			kit.Tell(locales.FoldersNotRemoved(), err)
			return
		}
		c.ToastAction(locales.FoldersRemoved(filepath.Base(f.Path)), locales.CommonUndo(), func() {
			for _, id := range f.Whales {
				kit.Tell(locales.FoldersNotReturned(), cab.Add(id, f.Path))
			}
		})
	}
	find := func(path string) Folder {
		all := have.Get()
		if i := slices.IndexFunc(all, func(f Folder) bool { return f.Path == path }); i >= 0 {
			return all[i]
		}
		return Folder{}
	}
	paths := func() []string {
		var out []string
		for _, f := range have.Get() {
			out = append(out, f.Path)
		}
		return out
	}
	some := func() bool { return len(have.Get()) > 0 }
	rows := func() {
		kit.Rows(paths, theme.Lead, func(path string) {
			kit.Entry(theme.RowTall, func() { kit.Icon("folder", theme.IconBar, theme.Label) }, func() {
				kit.Two(func() { ui.Text(filepath.Base(path)).Style(theme.Body, theme.OneLine).TruncateMiddle().Tooltip(path) }, func() {
					ui.Text(short(path)).Style(theme.Note, theme.OneLine).TruncateStart()
					ui.Show(func() bool { return through(find(path), pod()) != "" }, func() {
						ui.Text(func() string { return through(find(path), pod()) }).Style(theme.Note, theme.OneLine)
					})
				})
				kit.IconButton("minus.circle", locales.FoldersRemoveNamed(filepath.Base(path)), func() { take(ui.Untrack(func() Folder { return find(path) })) })
			})
		})
	}
	box := ui.Column().Style(s.Width(s.Fill), s.Position(s.Relative), s.Gap(theme.SM))
	box.OnFileDrop(add).OnFileDragOver(over.Set)
	box.Children(func() {
		kit.Group(locales.FoldersList(), "", func() {
			ui.DynamicOn(func() bool { return len(have.Get()) > most }, func(many bool) {
				if !many {
					rows()
					return
				}
				// 底边淡出去，看得出底下还有。
				seen := ui.NewScrollState()
				ui.Box().Style(s.Width(s.Fill), s.Position(s.Relative), s.Direction(s.Vertical)).Children(func() {
					ui.ScrollView().TrackScroll(seen).Label(locales.FoldersList()).Style(s.Width(s.Fill), s.MaxHeight(func() float32 { return most * theme.RowTall * theme.Ratio() })).Children(rows)
					kit.EdgeOn(func() float32 { return 0 }, true, func() s.Color { return theme.Group }, theme.ScrollerLane).
						Style(ui.LiveOpacity(func() float32 { return min(max((seen.MaxY()-seen.Y())/theme.EdgeFade, 0), 1) }))
				})
			})
			if pick != nil {
				ui.DynamicOn(some, func(some bool) {
					if some {
						kit.Rule(theme.Lead)
						kit.AddLine(locales.FoldersAdd(), theme.RowTall, theme.Lead, choose)
						return
					}
					kit.AddLine(locales.FoldersAdd(), theme.Row, theme.Lead, choose)
				})
			}
		})
		kit.Caption(func() string {
			if some() {
				return locales.FoldersDetail()
			}
			return locales.FoldersNoneDetail()
		})
		ui.Show(over, func() {
			ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(-theme.LG), s.Bottom(-theme.LG), s.Left(-theme.LG), s.Right(-theme.LG), s.Background(theme.Dropping), s.Align(s.Center), s.Justify(s.Center), kit.Arrive).Children(func() {
				kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Pt(theme.Toast)), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
					kit.Icon("folder", theme.IconBar, theme.Accent)
					ui.Text(locales.FoldersDrop()).Style(theme.Headline)
				})
			})
		})
	})
}

// through 说一个文件夹会不会跟着谁收回去。经主鲸鱼交出去的不会，不用说。
func through(f Folder, pod []whales.Whale) string {
	var names []string
	for _, k := range pod {
		if !slices.Contains(f.Whales, k.ID) {
			continue
		}
		if k.Main {
			return ""
		}
		names = append(names, k.Name)
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return kit.Named(locales.FoldersThroughOne, names[0])
	}
	return kit.Named(locales.FoldersThroughSome, kit.List(names...))
}

// short 把用户的文件夹写成 ~。
func short(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}
