package main

import (
	"time"

	"github.com/egoist/mygo"
)

// gather 是连着送来的文件隔多久算一批。系统一次只给一个，拖十个到 Dock 图标上就叫十次。
const gather = 200 * time.Millisecond

// arrivals 收着从 Dock 图标、「打开方式」和访达右键菜单送来的文件，攒成一批再交出去。它们可能比窗口来得早，
// 窗口好了再交。只在主线程上用。
type arrivals struct {
	give  func(files []string, refused error)
	after func(d time.Duration, do func())
	ready bool
	files []string
	// refused 是有一条链接没收，为什么。
	refused error
	last    int // 最近一次是第几回等，等的时候又来了就从头等
}

func newArrivals(give func(files []string, refused error)) *arrivals {
	return &arrivals{give: give, after: func(d time.Duration, do func()) {
		time.AfterFunc(d, func() { mygo.App.WhenReady(do) })
	}}
}

func (a *arrivals) come(path string) {
	a.files = append(a.files, path)
	a.wait()
}

// link 收一条链接。里面有一处不对就整条不要，等窗口好了说一声。
func (a *arrivals) link(raw string) {
	files, err := linked(raw)
	if err != nil {
		a.refused = err
	}
	a.files = append(a.files, files...)
	a.wait()
}

// open 是窗口好了。
func (a *arrivals) open() {
	a.ready = true
	a.wait()
}

func (a *arrivals) wait() {
	if !a.ready || len(a.files) == 0 && a.refused == nil {
		return
	}
	a.last++
	turn := a.last
	a.after(gather, func() {
		if turn != a.last {
			return
		}
		files, refused := a.files, a.refused
		a.files, a.refused = nil, nil
		a.give(files, refused)
	})
}
