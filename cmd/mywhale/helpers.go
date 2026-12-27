package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/liustack/mywhale/calendar"
	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/whale/workdir"
)

// helperName 是给鲸鱼用的命令叫什么，源码在 cmd/whalekit。
const helperName = "mywhale"

// helpers 是放着那个命令的文件夹：应用包里的 Contents/Helpers，没有打包的就找 make helpers
// 编在仓库里的那份。都没有就是空的。不在主程序旁边找，主程序自己也叫这个名字，鲸鱼一跑
// 就又开一个应用。
func helpers() string { return helpersFor(whereabouts()) }

func whereabouts() (exe, source string) {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	_, source, _, _ = runtime.Caller(0)
	return exe, source
}

func helpersFor(exe, source string) string {
	for _, dir := range helperDirs(exe, source) {
		if at, err := os.Stat(filepath.Join(dir, helperName)); err == nil && at.Mode().IsRegular() && at.Mode()&0o111 != 0 {
			return dir
		}
	}
	return ""
}

// operator 是操作电脑的那个小程序，和上面的命令放在一起，没打包的由 make computer 编。没有就是空的。
func operator() string {
	exe, source := whereabouts()
	return brought(computer.Bundle, exe, source)
}

// diary 是读写日历和提醒事项的那个小程序，也在那里，没打包的由 make calendar 编。
func diary() string {
	exe, source := whereabouts()
	return brought(calendar.Bundle, exe, source)
}

func brought(bundle, exe, source string) string {
	for _, dir := range helperDirs(exe, source) {
		app := filepath.Join(dir, bundle)
		if at, err := os.Stat(app); err == nil && at.IsDir() {
			return app
		}
	}
	return ""
}

// helperDirs 是可能放着它们的文件夹，先看应用包里。source 是这个文件编译时在哪。发布的版本里
// 不是一条完整的路径，就不看。
func helperDirs(exe, source string) (dirs []string) {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(real), "..", "Helpers"))
	}
	if filepath.IsAbs(source) {
		dirs = append(dirs, filepath.Join(filepath.Dir(source), "..", "..", "build", "helpers"))
	}
	return dirs
}

// first 把一个文件夹放到 PATH 最前面。
func first(dir, path string) string {
	if dir == "" {
		return path
	}
	return dir + string(filepath.ListSeparator) + path
}

// tellWork 多告诉那些命令一件事：鲸鱼们的工作目录都在哪下面。dsh 照着我们的环境起，再传给它们。
// 所有鲸鱼共用一个 dsh，说不出是哪一头，那由命令看自己在哪个文件夹里跑。
func tellWork(work folder) {
	if err := os.Setenv(workdir.Env, filepath.Join(string(work), "whales")); err != nil {
		log.Println("the commands for whales will write nowhere but where they run:", err)
	}
}
