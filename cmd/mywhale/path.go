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
	"sync"
	"syscall"
	"time"
)

// 问一次登录 shell，平常不到一秒。机器很忙时见过 5 秒还没答的。
const (
	loginWait  = 5 * time.Second // 起 dsh 之前最多等这么久，还没问完就先照知道的找
	loginLimit = time.Minute     // 这么久还没答，就当它卡住了
)

// userPath 是用户在终端里的那个 PATH。从访达打开的应用只有系统自带的那几个文件夹，找不到 dsh
// 和它要的 node，鲸鱼也用不了用户装的命令。马上能补的先补上，登录 shell 的在一边问，问到了再合进去。
type userPath struct {
	kit, own, shell string
	patience, limit time.Duration
	// late 收到一样东西，就是有人没等到、拿着不全的 PATH 去起了 dsh，现在问到了。
	late chan struct{}

	mu      sync.Mutex
	asked   chan struct{} // 这一次问完了就关上，问没问到都关
	known   bool
	without bool // 有人没等到
}

// widenPath 补上马上能补的，开始问登录 shell。窗口不用等它，起 dsh 之前要 wait。
func widenPath(kit, shell string, patience, limit time.Duration) (*userPath, error) {
	u := &userPath{kit: kit, own: os.Getenv("PATH"), shell: shell, patience: patience, limit: limit, late: make(chan struct{}, 1)}
	if err := u.set(""); err != nil {
		return nil, err
	}
	u.ask()
	return u, nil
}

func (u *userPath) set(login string) error {
	return os.Setenv("PATH", first(u.kit, widerPath(u.own, login)))
}

// ask 开始问一次。
func (u *userPath) ask() {
	asked := make(chan struct{})
	u.asked = asked
	go func() {
		login, err := loginPath(u.shell, u.limit)
		if err == nil {
			err = u.set(login)
		}
		if err != nil {
			log.Println("going on without the PATH of the login shell:", err)
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		close(asked)
		if u.known = err == nil; u.known && u.without {
			u.without = false
			u.late <- struct{}{} // 问到了就不再问，所以只会有这一次
		}
	}()
}

// wait 等登录 shell 答完，但不会一直等。返回 PATH 是不是已经齐了。上一次没问到的，再问一次。
func (u *userPath) wait(ctx context.Context) bool {
	u.mu.Lock()
	if !u.known && over(u.asked) {
		u.ask()
	}
	asked := u.asked
	u.without = false // 之前没等到的那次不算了，dsh 正要重新起
	u.mu.Unlock()
	enough := time.NewTimer(u.patience)
	defer enough.Stop()
	select {
	case <-asked:
	case <-enough.C:
	case <-ctx.Done():
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.without = !u.known
	return u.known
}

func over(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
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
