package live

import (
	"bytes"
	"image"
	_ "image/jpeg"
	_ "image/png"

	"github.com/liustack/mywhale/app/computer"
	"github.com/liustack/mywhale/engine"
)

// 谁在用电脑。

type screen struct{ l *Live }

func (s screen) Watch(fn func()) (stop func()) { return s.l.screenW.watch(fn) }

func (s screen) At() computer.At {
	at, ok := s.l.eng.AtComputer()
	if !ok {
		return computer.At{}
	}
	return computer.At{Whale: at.WhaleID, App: at.App, Doing: computer.Deed(at.Doing), Pointer: at.Pointer, Picture: at.Picture}
}

func (s screen) Picture(n int64) (image.Image, error) {
	data, err := s.l.eng.ComputerPicture(s.l.ctx, n)
	if err != nil || data == nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// hands 是一条对话里还在用电脑的那一步怎么说：在哪个应用里，或者在等谁用完。taskID 是 0 就是主对话。
// 拿着 turn 叫。
func (l *Live) hands(whaleID, taskID int64) string {
	at, ok := l.eng.AtComputer()
	if ok && at.WhaleID == whaleID && at.TaskID == taskID {
		return screen{l}.At().Line()
	}
	wait := l.status[whaleID].Wait
	if taskID != 0 {
		k, err := l.eng.Task(l.ctx, taskID)
		l.check("task", err)
		wait = k.Wait
	}
	if wait.For != engine.WaitComputer {
		return ""
	}
	return waiting(whaleID, wait, l.names())
}
