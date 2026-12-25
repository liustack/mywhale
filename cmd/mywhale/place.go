package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/liustack/mywhale/engine"
)

// sharedPlace 下面放鲸鱼干活的文件夹。它们的路径每一轮都会发给模型，而用户的数据
// 文件夹在家目录里，路径里带着用户名，所以要另找一个地方。
const sharedPlace = "/Users/Shared/mywhale"

// misplaced 是鲸鱼的文件夹还在数据文件夹里。
type misplaced struct {
	old    []string
	shared string
}

func (m *misplaced) Error() string {
	return fmt.Sprintf("这一版把鲸鱼的文件夹放到了 %s，路径里不带你的用户名。旧的还在原处，不会自动搬：\n%s\n把里面要留的文件拿出来，再把这几个文件夹移走或删掉，重新打开就好。对话和记忆都还在", m.shared, strings.Join(m.old, "\n"))
}

// place 找好鲸鱼干活的文件夹：它们的工作目录、技能、连接器的资料和 dsh 自己的数据都在里面。shared 是空的
// 就用数据文件夹。
func place(ctx context.Context, d *sql.DB, data folder, shared string) (folder, error) {
	if shared == "" {
		return data, nil
	}
	moved := &misplaced{shared: shared}
	for _, name := range []string{"whales", "dsh", "skills", "connectors"} {
		old := filepath.Join(string(data), name)
		if _, err := os.Lstat(old); err == nil {
			moved.old = append(moved.old, old)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if len(moved.old) > 0 {
		return "", moved
	}
	name, err := engine.WorkName(ctx, d)
	if err != nil {
		return "", err
	}
	// 这台电脑上每个用户在这里建自己的，谁也动不了别人的。
	if err := os.Mkdir(shared, 0o700); err == nil {
		err = os.Chmod(shared, 0o777|os.ModeSticky)
		if err != nil {
			return "", err
		}
	} else if !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	work := filepath.Join(shared, name)
	if err := os.Mkdir(work, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	// 外面那层谁都能写，所以要认清这个确实是自己的。
	info, err := os.Lstat(work)
	if err != nil {
		return "", err
	}
	if at, ok := info.Sys().(*syscall.Stat_t); !info.IsDir() || !ok || int(at.Uid) != os.Getuid() {
		return "", fmt.Errorf("%s 不是 mywhale 自己的文件夹，不敢用。请移走它再打开", work)
	}
	return folder(work), os.Chmod(work, 0o700)
}
