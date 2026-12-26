package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/liustack/mywhale/whale/workdir"
)

// helperName 是给鲸鱼用的命令叫什么，源码在 cmd/whalekit。
const helperName = "mywhale"

// helpers 是放着那个命令的文件夹：应用包里的 Contents/Helpers，没有打包的就找 make helpers
// 编在仓库里的那份。都没有就是空的。不在主程序旁边找，主程序自己也叫这个名字，鲸鱼一跑
// 就又开一个应用。
func helpers() string {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	_, source, _, _ := runtime.Caller(0)
	return helpersFor(exe, source)
}

// helpersFor 里的 source 是这个文件编译时在哪。发布的版本里不是一条完整的路径，就不看。
func helpersFor(exe, source string) string {
	var dirs []string
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		dirs = append(dirs, filepath.Join(filepath.Dir(real), "..", "Helpers"))
	}
	if filepath.IsAbs(source) {
		dirs = append(dirs, filepath.Join(filepath.Dir(source), "..", "..", "build", "helpers"))
	}
	for _, dir := range dirs {
		if at, err := os.Stat(filepath.Join(dir, helperName)); err == nil && at.Mode().IsRegular() && at.Mode()&0o111 != 0 {
			return dir
		}
	}
	return ""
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
