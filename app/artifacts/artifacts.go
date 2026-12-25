// Package artifacts 是产物：鲸鱼做出来或改过的文件。
package artifacts

import "time"

// Group 是什么时候交的，列表照它分组。
type Group string

const (
	Today    Group = "today"
	ThisWeek Group = "this_week" // 周一算起，不含今天
	Earlier  Group = "earlier"
)

// File 是一个产物。同一个文件交几次还是一个，算最近那次的。
type File struct {
	ID    int64
	Name  string
	Path  string
	Size  int64
	At    time.Time
	Entry int64 // 在对话里的哪一条交的
	Task  int64 // 是哪个后台任务交的，0 是对话里交的
	Group Group
	Gone  bool // 文件已经不在那里了
}

// Shelf 是一头鲸鱼的产物。
type Shelf interface {
	Files(whale int64) []File // 新的在前
	// Search 找名字里带 query 的，不分大小写，新的在前。
	Search(whale int64, query string) []File
	Watch(fn func()) (stop func())
	Open(id int64) error
	Reveal(id int64) error // 在访达里显示
}
