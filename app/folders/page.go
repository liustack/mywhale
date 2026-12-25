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
	"github.com/liustack/mywhale/theme"
)

// Page 是设置里的文件夹：鲸鱼能改的有哪几个，再添加一个，或者移除。
// pick 打开系统的选文件夹窗口，取消就是空的，不是在真窗口里就是 nil。
func Page(cab Cabinet, pod func() []whales.Whale, pick func() []string) *kit.Page {
	at, over := ui.NewScrollState(), ui.NewSignal(false)
	add := func(paths []string) {
		// 交给一头就是交给全部，所以都经主鲸鱼：它删不掉，文件夹就不会跟着谁收回去。
		all := ui.Untrack(pod)
		i := slices.IndexFunc(all, func(k whales.Whale) bool { return k.Main })
		if i < 0 || len(paths) == 0 {
			return
		}
		for _, p := range paths {
			kit.Tell("没加上「"+filepath.Base(p)+"」", cab.Add(all[i].ID, p))
		}
	}
	choose := func() {
		c := ui.Current()
		go func() {
			paths := pick()
			c.Post(func() { add(paths) })
		}()
	}
	button := func(k kit.Kind) { kit.Button("添加文件夹…", k, choose) }
	page := &kit.Page{Title: func() string { return "文件夹" }}
	if pick != nil {
		some := kit.NewBeat()
		page.Follow = func() { some.Follow(cab.Watch) }
		page.Action = func() {
			ui.Show(func() bool { some.Heed(); return len(cab.Folders()) > 0 }, func() { button(kit.Plain) })
		}
	}
	page.Body = func() {
		c := ui.Current()
		have := kit.Follow(cab.Watch, cab.Folders)
		take := func(f Folder) {
			if err := cab.Remove(f.Path); err != nil {
				kit.Tell("没移除", err)
				return
			}
			c.ToastAction("移除了「"+filepath.Base(f.Path)+"」", "撤销", func() {
				for _, id := range f.Whales {
					kit.Tell("没加回来", cab.Add(id, f.Path))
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
		box := ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Direction(s.Vertical), s.Position(s.Relative))
		box.OnFileDrop(add).OnFileDragOver(over.Set)
		box.Children(func() {
			kit.Leaf(at, "文件夹", func() {
				kit.Group("", "", func() {
					kit.Fact("folder.badge.person.crop", "加进来的文件夹，每头鲸鱼都能改", "它们能在里面新建、修改和删除文件，动手之前不逐个问你。没加进来的，要动会先问。", nil)
				})
				ui.Show(func() bool { return len(have.Get()) > 0 }, func() {
					kit.Group("它们能改的", "", func() {
						kit.Rows(func() []string {
							var out []string
							for _, f := range have.Get() {
								out = append(out, f.Path)
							}
							return out
						}, theme.Lead, func(path string) {
							kit.Entry(theme.RowTall, func() { kit.Icon("folder", theme.IconBar, theme.Label) }, func() {
								kit.Two(func() { ui.Text(filepath.Base(path)).Style(theme.Body, theme.OneLine).TruncateMiddle().Tooltip(path) }, func() {
									ui.Text(short(path)).Style(theme.Note, theme.OneLine).TruncateStart()
									ui.Show(func() bool { return through(find(path), pod()) != "" }, func() {
										ui.Text(func() string { return through(find(path), pod()) }).Style(theme.Note, theme.OneLine)
									})
								})
								kit.SmallButton("移除", func() { take(ui.Untrack(func() Folder { return find(path) })) }).Label("移除 " + filepath.Base(path))
							})
						})
					})
				}, func() {
					kit.Blank("folder", "还没有添加文件夹", "鲸鱼现在只能改自己的文件夹。也可以把文件夹直接拖进来。", func() {
						if pick != nil {
							button(kit.Prominent)
						}
					})
				})
			})
			ui.Show(over, func() {
				ui.Column().PassThrough(true).Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Background(theme.Dropping), s.Align(s.Center), s.Justify(s.Center), kit.Arrive).Children(func() {
					kit.Glass(ui.Row(), theme.RadiusRound).Style(s.Height(theme.Pt(theme.Toast)), s.Padding(0, theme.MD), s.Gap(theme.SM), s.Align(s.Center)).Children(func() {
						kit.Icon("folder", theme.IconBar, theme.Accent)
						ui.Text("放开就添加，每头鲸鱼都能改").Style(theme.Headline)
					})
				})
			})
		})
	}
	return page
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
		return "是交给" + names[0] + "时加的，删掉" + names[0] + "就一起移除"
	}
	return "是交给" + strings.Join(names, "、") + "时加的，这几头都删掉就一起移除"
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
