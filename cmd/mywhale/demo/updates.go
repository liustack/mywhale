package demo

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/liustack/mywhale/release/notes"
	"github.com/liustack/mywhale/update"
	"github.com/liustack/mywhale/update/updatetest"
)

// Installed 和 Next 是演更新时装着的那一版和等着的那一版。说明是真的，借的是发过的两版的。
const (
	Installed = "0.1.2"
	Next      = "0.1.3"
)

// Updates 是演更新用的：真的更新器，对着本机上自己起的更新服务，装的是 dir 里一个空壳应用。
// play 是 next 有新版，latest 没有新版，off 服务不答应。下载故意放慢，看得清进度。
//
// 换包的小帮手是同一个程序，会去找用户真的那个更新文件夹，所以这里把家也换到 dir 里，它在那里什么都找不到，
// 应用退出以后就完了。
func Updates(dir, play string) (*update.Options, error) {
	if err := os.Setenv("HOME", dir); err != nil {
		return nil, err
	}
	t := complain{dir: dir}
	srv := updatetest.NewServer(t)
	offered := Installed
	if play != "latest" {
		offered = Next
	}
	next := updatetest.App(t, filepath.Join(dir, "next", "MyWhale.app"), updatetest.AppID, offered, "/bin/bash")
	srv.Publish(t, offered, updatetest.Zip(t, next), func(m *update.Manifest) { m.Notes = notes.Of("0.1.0") })
	if play == "off" {
		srv.SetStatus(http.StatusInternalServerError)
	}
	return &update.Options{
		Config: update.Config{
			Dir: filepath.Join(dir, "updates"), App: updatetest.App(t, filepath.Join(dir, "MyWhale.app"), updatetest.AppID, Installed, "/usr/bin/true"),
			Build: update.Build{Version: Installed, Feed: srv.URL + "/feed.json", Keys: srv.Keys()}, SameSigner: updatetest.Untouched,
			Open: func(string) error { return nil },
		},
		Client: &http.Client{Transport: slow{}}, Now: time.Now,
	}, nil
}

// slow 是一条慢的网：答得慢一拍，应用要下载几秒。
type slow struct{}

func (slow) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-time.After(2 * time.Second):
	case <-r.Context().Done():
		return nil, context.Cause(r.Context())
	}
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil && strings.HasSuffix(r.URL.Path, ".zip") {
		resp.Body = drip{resp.Body}
	}
	return resp, err
}

type drip struct{ io.ReadCloser }

func (d drip) Read(b []byte) (int, error) {
	time.Sleep(100 * time.Millisecond)
	return d.ReadCloser.Read(b[:min(len(b), 12<<10)])
}
