package app_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// 对话往回滚到画着缩略图的地方，滚走再滚回来，画的时候一个值也不写。
func TestScrollingBackToThumbnailsWritesNothingWhileDrawing(t *testing.T) {
	d := open(t, setup{history: 40})
	for _, dy := range []float32{-600, -600, -600, 4000, -600, -600, -600} {
		d.Scroll(ui.Point{X: 620, Y: 400}, 0, dy)
		d.Advance(time.Second)
	}
	d.tidy(t)
}
