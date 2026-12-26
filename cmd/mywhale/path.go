package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

// loginWait 是问登录 shell 最多等多久。
const loginWait = 5 * time.Second

// widenPath 定下这次用的 PATH。从访达打开的应用只有系统自带的那几个文件夹，找不到 dsh
// 和它要的 node，鲸鱼也用不了用户装的命令。马上能补的先补上，登录 shell 的在一边问，
// 问到了再合进去。窗口不用等它，起 dsh 之前要叫一下返回的函数，等它问完。
func widenPath(kit, shell string, wait time.Duration) (func(), error) {
	own := os.Getenv("PATH")
	if err := os.Setenv("PATH", first(kit, widerPath(own, ""))); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		login, err := loginPath(shell, wait)
		if err == nil {
			err = os.Setenv("PATH", first(kit, widerPath(own, login)))
		}
		if err != nil {
			log.Println("going on without the PATH of the login shell:", err)
		}
	}()
	return func() { <-done }, nil
}

// loginPath 问用户的登录 shell 它的 PATH 是什么，只要这一样。
func loginPath(shell string, wait time.Duration) (string, error) {
	if shell == "" {
		shell = "/bin/zsh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	// 配置文件里常打印别的东西，所以前后做记号。用 printenv，fish 这类也是冒号隔开的写法。
	const mark = "__mywhale_path__"
	cmd := exec.CommandContext(ctx, shell, "-i", "-l", "-c", "echo "+mark+"; /usr/bin/printenv PATH; echo "+mark)
	// 脱开终端，交互式 shell 才不会去抢它。超时了连它起的程序一起停。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 500 * time.Millisecond // 配置文件在后台起的程序可能一直占着输出
	out, err := cmd.Output()
	// 两个记号都在，PATH 就是完整的，shell 后来怎么退的不要紧。
	if parts := strings.Split(string(out), mark+"\n"); len(parts) > 2 {
		if path := strings.TrimSuffix(parts[1], "\n"); path != "" {
			return path, nil
		}
	}
	return "", errors.Join(errors.New(shell+" did not say what PATH is"), err, ctx.Err())
}

// widerPath 在原有的后面接上登录 shell 的，再补上常见的装命令的文件夹。
func widerPath(path, login string) string {
	dirs := filepath.SplitList(path)
	for _, d := range append(filepath.SplitList(login), "/opt/homebrew/bin", "/usr/local/bin") {
		if d != "" && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}
