package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// model 是鲸鱼用的模型，DeepSeek 账号就有。
const model = "deepseek-flash"

// newDsh 是真的 dsh。它的东西放在鲸鱼干活的文件夹里：用户发来的文件由它存，存在哪它会
// 告诉模型。只有登录用 DeepSeek Harness 的那一份，这里只交出路径，不打开。
func newDsh(home string) (func(work folder) engine.Harness, error) {
	login := filepath.Join(home, ".dsh", ".credentials.yaml")
	// dsh 换掉登录文件时是改名顶替，指着链接的话会把链接换成另一份，所以要给真的那个。
	if real, err := filepath.EvalSymlinks(login); err == nil {
		login = real
	} else if !os.IsNotExist(err) { // 没有就是没登录，由 dsh 说
		return nil, errors.New(locales.StartNoLogin(err.Error()))
	}
	return func(work folder) engine.Harness {
		tellWork(work)
		return harness.New(harness.Config{
			Dir: work.dsh(), CredentialsFile: login, Model: model,
			Launcher: finding{dsh.Exec{}, func() []string { return findDsh(appFolders(home)) }},
		})
	}, nil
}

func appFolders(home string) []string {
	return []string{"/Applications", filepath.Join(home, "Applications")}
}

// finding 每次起之前都重新找一遍 dsh：用户照着提示刚装好，点一下再试就该找得到。
type finding struct {
	dsh.Launcher
	find func() []string
}

func (f finding) Version(ctx context.Context, c dsh.Config) (string, error) {
	c.Command = f.find()
	return f.Launcher.Version(ctx, c)
}

func (f finding) Launch(ctx context.Context, c dsh.Config, patch string) (dsh.Process, error) {
	c.Command = f.find()
	return f.Launcher.Launch(ctx, c, patch)
}

// findDsh 找命令行里的 dsh，没有就用 DeepSeek Harness 桌面版里带着的那个。
// 都没有时返回空，由 dsh 包去说没装。
func findDsh(apps []string) []string {
	if at, err := exec.LookPath("dsh"); err == nil {
		return []string{at}
	}
	for _, dir := range apps {
		at := filepath.Join(dir, "DeepSeek Harness.app", "Contents", "Resources", "runtime", "cli", "bin", "dsh")
		if _, err := exec.LookPath(at); err == nil {
			return []string{at}
		}
	}
	return nil
}

// widerPath 补上常见的装命令的文件夹。从访达打开的应用只有系统自带的那几个，
// 找不到 dsh，鲸鱼也用不了 Homebrew 装的命令。
func widerPath(path string) string {
	dirs := filepath.SplitList(path)
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	return strings.Join(dirs, string(filepath.ListSeparator))
}
