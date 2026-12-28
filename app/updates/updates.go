// Package updates 是更新的界面。你点了检查，从在查到重启都在同一张小窗口上说，收起来就缩成工具栏右边的
// 一颗胶囊。后台自己查到的只有那颗胶囊，下载好了才出来。还有打开时要说一次的更新结果。
// 查、下载、核对和换包都归 update。
package updates

import (
	"context"
	"errors"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/liustack/mywhale/locales"
	"github.com/liustack/mywhale/update"
)

// Updater 是更新器。真的那个是 *update.Updater。
type Updater interface {
	Status() update.Status
	// Subscribe 马上叫一次 fn，以后每次变了再叫，来自任何协程。fn 不能回头叫更新器。
	Subscribe(fn func(update.Status)) (cancel func())
	Check(ctx context.Context) error
	Restart(ctx context.Context) error
	CancelRestart()
	Postpone(until time.Time) error
	Skip() error
	// SetAutomatic 让它自己在后台查和下载，或者只在你点了检查时才查。
	SetAutomatic(on bool) error
}

// News 是现在用的这一版，和这次打开要说一次的。
type News struct {
	Version string            // 现在用的是哪一版
	Notes   map[string]string // 它改了什么，和 update.Manifest 里的一样

	Updated bool           // 刚更新上来的
	Undone  *update.Undone // 新版打不开，已经换回来了
	Problem string         // 更新出了问题，也没能换回来
	Backups string         // 数据库的备份在哪个文件夹
}

// None 是没有更新这回事的地方：演示数据和开发时。
func None() Updater { return none{} }

type none struct{}

func (none) Status() update.Status {
	return update.Status{Phase: update.Off, Err: update.ErrDevBuild}
}
func (n none) Subscribe(fn func(update.Status)) func() {
	fn(n.Status())
	return func() {}
}
func (none) Check(context.Context) error   { return update.ErrDevBuild }
func (none) Restart(context.Context) error { return update.ErrDevBuild }
func (none) CancelRestart()                {}
func (none) Postpone(time.Time) error      { return update.ErrDevBuild }
func (none) Skip() error                   { return update.ErrDevBuild }
func (none) SetAutomatic(bool) error       { return update.ErrDevBuild }

// inLanguage 是界面这种语言的那份说明，没有就用英文的，英文也没有是空的。
func inLanguage(notes map[string]string) string {
	if text := notes[i18n.Match([]string{i18n.Locale()}, locales.Catalog.Languages())]; text != "" {
		return text
	}
	return notes[locales.Catalog.Source()]
}

// said 是给用户的说法。原来的错留在里面，记日志时看得到。
type said struct {
	words string
	err   error
}

func (e said) Error() string { return e.words }
func (e said) Unwrap() error { return e.err }

func plain(err error) error {
	if err == nil {
		return nil
	}
	for _, k := range []struct {
		is    error
		words func() string
	}{
		{update.ErrNetwork, locales.UpdateErrorNetwork},
		{update.ErrManifest, locales.UpdateErrorCheck},
		{update.ErrArchive, locales.UpdateErrorCheck},
		{update.ErrSigner, locales.UpdateErrorCheck},
		{update.ErrDidNotQuit, locales.UpdateErrorQuit},
		{update.ErrPlace, locales.UpdateErrorPlace},
	} {
		if errors.Is(err, k.is) {
			return said{k.words(), err}
		}
	}
	return err
}
