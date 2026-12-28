package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// model 是鲸鱼用的模型，DeepSeek 账号就有。
const model = "deepseek-flash"

// newDsh 是真的 dsh。它的东西放在鲸鱼干活的文件夹里：用户发来的文件由它存，存在哪它会
// 告诉模型。只有登录用 DeepSeek Harness 的那一份，这里只交出路径，不打开。
func newDsh(home string, path *userPath) (func(work folder, hand *computer.Helper) engine.Harness, error) {
	login := filepath.Join(home, ".dsh", ".credentials.yaml")
	// dsh 换掉登录文件时是改名顶替，指着链接的话会把链接换成另一份，所以要给真的那个。
	if real, err := filepath.EvalSymlinks(login); err == nil {
		login = real
	} else if !os.IsNotExist(err) { // 没有就是没登录，由 dsh 说
		return nil, errors.New(locales.StartNoLogin(err.Error()))
	}
	return func(work folder, hand *computer.Helper) engine.Harness {
		tellWork(work)
		var own *dsh.Helper
		if hand != nil {
			own = &dsh.Helper{Path: hand.Path(), Harness: hand.Harness()}
		}
		return harness.New(harness.Config{
			Helper: own,
			Dir:    work.dsh(), CredentialsFile: login, Model: model,
			Launcher: finding{dsh.Exec{}, func() []string { return findDsh(appFolders(home)) }, path.wait},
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
	// ready 等 PATH 齐了再返回，等不及也返回，说的是齐没齐。
	ready func(ctx context.Context) bool
}

// Version 是起之前头一个问的，所以由它等 PATH。dsh 或者它要的 node 没找到，而 PATH 还不齐，
// 那就不知道是不是没装，不能说没装。
func (f finding) Version(ctx context.Context, c dsh.Config) (string, error) {
	whole := f.ready(ctx)
	c.Command = f.find()
	v, err := f.Launcher.Version(ctx, c)
	if !whole && errors.Is(err, dsh.ErrNotInstalled) {
		return "", &engine.StartError{Problem: engine.NotFound, Detail: "the login shell has not said what PATH is: " + err.Error()}
	}
	return v, err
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
