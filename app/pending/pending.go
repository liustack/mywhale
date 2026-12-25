// Package pending 是等你处理：所有鲸鱼要你批准、回答、验收的事，收在一处。
package pending

import (
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/tasks"
)

// Item 是等你处理的一件事。Request、Question、Task 三个里只有一个不是 nil。
type Item struct {
	ID       int64
	Whale    int64
	Entry    int64 // 在对话里的哪一条，长活里的事指它那张卡片
	In       int64 // 是哪件长活里的事，0 是对话里的
	Thread   int64 // 那一条在哪条消息下面的串里，0 是主对话
	At       time.Time
	Request  *approvals.Request
	Question *approvals.Question
	Task     *tasks.Task
}

// Tray 是等你处理的全部事情，等得最久的在前。
type Tray interface {
	Items() []Item
	Watch(fn func()) (stop func())
}
