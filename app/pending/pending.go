// Package pending 是「需要你的」：所有鲸鱼要你批准、回答的事，和停在半路等你定的支线，收在一处。
package pending

import (
	"time"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/tasks"
)

// Item 是「需要你的」里的一件事。Request、Question、Task 三个里只有一个不是 nil。
// Task 是一条停在半路的支线，等你说接不接着做、要不要再停一次，这时 ID 是 0。
type Item struct {
	ID       int64
	Whale    int64
	Entry    int64 // 在对话里的哪一条，支线里的事指它那张卡片
	In       int64 // 是哪条支线里的事，0 是对话里的
	At       time.Time
	Request  *approvals.Request
	Question *approvals.Question
	Task     *tasks.Task
}

// Key 认得出是哪一件：要你批准、回答的是它的号，支线的是那条支线。两种不会撞。
type Key struct{ Ask, Task int64 }

// Key 是这一件是哪一件。
func (it Item) Key() Key {
	if it.Task != nil {
		return Key{Task: it.Task.ID}
	}
	return Key{Ask: it.ID}
}

// Tray 是「需要你的」全部事情，等得最久的在前。
type Tray interface {
	Items() []Item
	Watch(fn func()) (stop func())
}
