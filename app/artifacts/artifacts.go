// Package artifacts 是产物：鲸鱼做出来或改过的文件。
package artifacts

import "time"

// File 是一个产物。
type File struct {
	ID    int64
	Name  string
	Path  string
	Size  int64
	At    time.Time
	Entry int64 // 在对话里的哪一条交的
}

// Shelf 是一头鲸鱼的产物。
type Shelf interface {
	Files(whale int64) []File // 新的在前
	Watch(fn func()) (stop func())
	Open(id int64) error
	Reveal(id int64) error // 在访达里显示
}
