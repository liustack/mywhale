package main

import (
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

// bar obeys the lines about a list's scroll bar, as the reference does.
func (b *board) bar(words []string, id string) {
	var y float64
	if len(words) > 2 {
		var err error
		if y, err = strconv.ParseFloat(words[2], 32); err != nil {
			panic(err)
		}
	}
	for _, c := range b.scene.Cells {
		if c.ID != id {
			continue
		}
		at := func() { b.x, b.y = c.X+c.W-6, c.Y+float32(y) }
		switch words[0] {
		case "scroll":
			// A finger on the touchpad, over the middle of the list.
			from := b.offset(id)
			go func() {
				b.wheel(c, 0, 1)
				for range 10 {
					time.Sleep(16 * time.Millisecond)
					b.wheel(c, (float64(from)-y)/10, 2)
				}
				b.wheel(c, 0, 4)
			}()
		case "over":
			at()
			b.mouse(moved)
		case "grab":
			at()
			b.mouse(pressed)
		case "drag":
			at()
			b.mouse(dragged)
		}
	}
	switch words[0] {
	case "drop":
		b.mouse(released)
	case "where":
		fmt.Println(b.offset(id))
		return
	}
	fmt.Println("key")
}

func (b *board) offset(id string) float32 {
	y := make(chan float32)
	b.win.Update(func() { y <- ui.Untrack(b.parts[id].offset) })
	return <-y
}
