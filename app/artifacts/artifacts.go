// Package artifacts 是产物：鲸鱼做出来或改过的文件。
package artifacts

import (
	"time"

	"github.com/liustack/mywhale/app/files"
)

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

	// Modified 是交的那一刻文件的修改时间，以前交的没记，是零值。
	Modified time.Time
	// Shape and Plain are those of files.File, as it was handed over.
	Shape files.Shape
	Plain bool
	Whale int64 // who made it, 0 is not known
}

// Shelf 是一头鲸鱼的产物。
type Shelf interface {
	Files(whale int64) []File // 新的在前
	// Search 找名字里带 query 的，不分大小写，新的在前。
	Search(whale int64, query string) []File
	Watch(fn func()) (stop func())
}

// Look 是看这个文件要用的。visit 去对话里交它的那一条，nil 就没有。
func (f File) Look(visit func(entry int64)) files.File {
	out := files.File{Name: f.Name, Path: f.Path, Gone: f.Gone, Shape: f.Shape, Plain: f.Plain, Whale: f.Whale}
	if visit != nil && f.Entry != 0 {
		out.Visit = func() { visit(f.Entry) }
	}
	return out
}

// Looks 是一起翻的那些。
func Looks(fs []File) []files.File {
	out := make([]files.File, len(fs))
	for i, f := range fs {
		out[i] = f.Look(nil)
	}
	return out
}

// Changed 报告交了以后有没有再改过，now 是它这会儿的样子。
func (f File) Changed(now files.Sight) bool {
	switch {
	case !now.Here:
		return false
	case f.Modified.IsZero(): // 只知道是哪一刻交的（产物列表里的），放过登记慢的那一秒
		return now.Modified.After(f.At.Add(time.Second))
	}
	return !now.Modified.Equal(f.Modified)
}
