package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/liustack/mywhale/locales"
)

// 访达右键菜单的「交给鲸鱼…」用一条链接把选中的东西送来：
//
//	mywhale://add?path=%2FUsers%2Fme%2Fa.pdf&path=%2FUsers%2Fme%2Fb
//
// 谁都打得开这样一条链接，网页也行，所以它只能把东西放进输入区，不能让鲸鱼做任何事。
// linked 只交出路径，后面走的是 Dock 拖放那条路。

// linkMost 是一条链接最多带几样。
const linkMost = 100

var (
	errNotLink  = errors.New("not a link this app knows")
	errLinkMany = fmt.Errorf("more than %d things in one link", linkMost)
	errLinkGone = errors.New("what the link names is not there")
)

// linked 是一条链接带来的路径。有一处不对就整条不要，不会只给一半。
func linked(raw string) ([]string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errNotLink // 不带上 err，里面有整条链接
	}
	if u.Scheme != "mywhale" || u.Host != "add" || u.User != nil || u.Path != "" || u.Fragment != "" || u.RawQuery == "" {
		return nil, errNotLink
	}
	pairs := strings.Split(u.RawQuery, "&")
	paths := make([]string, len(pairs))
	for i, pair := range pairs {
		name, value, _ := strings.Cut(pair, "=")
		if name != "path" {
			return nil, errNotLink
		}
		// 不用 url.ParseQuery：它把 + 当空格，文件名里的 + 就没了。
		path, err := url.PathUnescape(value)
		if err != nil || !filepath.IsAbs(path) || filepath.Clean(path) != path {
			return nil, errNotLink
		}
		paths[i] = path
	}
	if len(paths) > linkMost {
		return nil, errLinkMany
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			return nil, errLinkGone
		}
	}
	return paths, nil
}

// refusal 是一条链接没收，怎么说。
func refusal(err error) (title, detail string) {
	switch err {
	case errLinkMany:
		return locales.LinkRefused(), locales.LinkRefusedMany(linkMost)
	case errLinkGone:
		return locales.LinkRefused(), locales.LinkRefusedGone()
	}
	return locales.LinkRefused(), locales.LinkRefusedStrange()
}
