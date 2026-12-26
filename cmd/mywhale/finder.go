package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/liustack/mywhale/app"
)

// 访达右键菜单里的「交给鲸鱼…」是应用包里的一个扩展（cmd/finder），开没开由系统记着，
// 用户在系统设置里也能拨。这里只问系统、请系统拨，不自己另记一份开关。

// finderID 是那个扩展的标识，和 cmd/finder/Info.plist 里的一样。
const finderID = "com.liustack.mywhale.finder"

// finderMenu 问和拨那个扩展。
type finderMenu struct {
	run   func(ctx context.Context, args ...string) (string, error) // 跑一次 pluginkit
	pause func(ctx context.Context, d time.Duration)
	// missed 是上一次想拨成什么样却没拨成，拨成了就是 nil。
	missed atomic.Pointer[bool]
}

// vote 是系统记着的：用户要不要用它。
type vote string

const (
	voteNone  vote = ""          // 系统还不认识它
	voteOpen  vote = "undecided" // 没人定过，访达的扩展这时是关着的
	voteUse   vote = "+"
	voteLeave vote = "-"
	// 别的记号（调试用的、被另一份顶替的、系统自己也说不清的）照原样留着，都不算开着。
)

var (
	errFinderStays  = errors.New("the system did not change the item in Finder's menu")
	errFinderAbsent = errors.New("the system does not know of the item in Finder's menu")
)

// installedFinder 是装着的这一份应用带着的，没打包的没有，就是 nil。
func installedFinder() *finderMenu {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "..", "PlugIns", "FinderMenu.appex")); err != nil {
		return nil
	}
	return &finderMenu{run: pluginkit, pause: rest}
}

func rest(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func pluginkit(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/pluginkit", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("pluginkit %s: %w: %s", args[0], err, out)
	}
	return string(out), nil
}

// vote 问系统。一个扩展一行，开头是用户定的，接着是标识和版本。
func (f *finderMenu) vote(ctx context.Context) (vote, error) {
	out, err := f.run(ctx, "-m", "-i", finderID)
	if err != nil {
		return voteNone, err
	}
	for line := range strings.Lines(out) {
		tag, _, ok := strings.Cut(line, finderID+"(")
		if !ok {
			continue
		}
		if tag = strings.TrimSpace(tag); tag == "" {
			return voteOpen, nil
		}
		return vote(tag), nil
	}
	return voteNone, nil
}

// now 是设置里该写成什么样。问不出来就当没开。
func (f *finderMenu) now(ctx context.Context) (app.FinderMenu, error) {
	v, err := f.vote(ctx)
	on := v == voteUse
	want := f.missed.Load()
	return app.FinderMenu{On: on, Stuck: want != nil && *want != on}, err // 在系统设置里拨了，就不算没拨成
}

// set 请系统拨，再问一遍是不是真的拨了。
func (f *finderMenu) set(ctx context.Context, on bool) error {
	err := f.elect(ctx, on)
	if f.missed.Store(nil); err != nil {
		f.missed.Store(&on)
	}
	return err
}

func (f *finderMenu) elect(ctx context.Context, on bool) error {
	want, say := voteLeave, "ignore"
	if on {
		want, say = voteUse, "use"
	}
	if _, err := f.run(ctx, "-e", say, "-i", finderID); err != nil {
		return err
	}
	for range 5 { // 系统可能要一小会儿才记下
		if v, err := f.vote(ctx); err != nil || v == want {
			return err
		}
		f.pause(ctx, 100*time.Millisecond)
	}
	return errFinderStays
}

// offer 在头一次打开应用时替用户打开它，只此一次。用户自己定过的不动，不管是开是关。
// first 报告是不是头一次，并且记下来。先记下再拨：记不下就不拨，免得用户关掉以后下次又打开。
func (f *finderMenu) offer(ctx context.Context, first func(ctx context.Context, what string) (bool, error)) error {
	v, err := f.vote(ctx)
	for i := 0; i < 30 && err == nil && v == voteNone; i++ { // 刚装好的，系统要过一会儿才认识里面的扩展
		if f.pause(ctx, time.Second); ctx.Err() != nil {
			return nil // 在退出
		}
		v, err = f.vote(ctx)
	}
	if err == nil && v == voteNone {
		err = errFinderAbsent
	}
	if err != nil {
		on := true
		f.missed.Store(&on)
		return err // 没拨过，不记，下次打开再试
	}
	if yes, err := first(ctx, "finder menu"); err != nil || !yes || v != voteOpen {
		return err
	}
	return f.set(ctx, true)
}

// manageFinder 打开系统设置里管访达扩展的那一页。每一版 macOS 把它放在不同的地方，所以请系统自己找。
// 只在主线程上叫。
func manageFinder() error {
	class, err := finderController()
	if err != nil {
		return err
	}
	objc.ID(class).Send(objc.RegisterName("showExtensionManagementInterface"))
	return nil
}

func finderController() (objc.Class, error) {
	if _, err := purego.Dlopen("/System/Library/Frameworks/FinderSync.framework/FinderSync", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return 0, err
	}
	class := objc.GetClass("FIFinderSyncController")
	if class == 0 || !objc.Send[bool](objc.ID(class), objc.RegisterName("respondsToSelector:"), objc.RegisterName("showExtensionManagementInterface")) {
		return 0, errors.New("this macOS has no page for the extensions of Finder")
	}
	return class, nil
}
