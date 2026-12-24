// Package routines 是例行任务：到点或某件事发生时鲸鱼自己去做的事。
package routines

import "time"

// Routine 是一件例行任务。
type Routine struct {
	ID     int64
	Title  string
	When   string // 每个工作日 9:00
	Next   time.Time
	Last   string // 上一次的结果，一句话
	LastOK bool
	Paused bool
}

// Book 是一头鲸鱼的例行任务。
type Book interface {
	Routines(whale int64) []Routine
	Watch(fn func()) (stop func())
	SetPaused(id int64, on bool) error
	RunNow(id int64) error
}
