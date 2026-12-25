package editing

import "fmt"

const mixed = "你帮我把发布说明写好，再跑一次检查。release 1.4 can't wait"

// All returns every case.
func All() []Case {
	var all []Case
	add := func(id, what, text string, steps ...string) {
		all = append(all, Case{ID: id, What: what, Text: text, Steps: steps})
	}

	// Which word a double click takes, on each half of a character.
	for _, w := range []struct {
		id, text string
		at       []int
	}{
		{"zh", mixed, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}},
		{"zh2", "小鲸鱼正在帮资料员整理好的会议纪要，什么时候能上线……", []int{0, 1, 2, 3, 5, 6, 7, 8, 9, 11, 12, 13, 15, 17, 18, 20, 21, 22, 23, 25, 26}},
		{"en", mixed, []int{18, 22, 24, 25, 26, 27, 28, 29, 30, 32, 33, 34, 35, 36, 39}},
		{"code", "open ~/src/app_main.go --dry-run foo.bar(x) a@b.com https://a.co/x?y=1", []int{0, 4, 5, 7, 10, 11, 14, 15, 18, 19, 21, 23, 25, 28, 30, 34, 36, 40, 41, 44, 45, 46, 50, 52, 57, 61, 65, 67}},
		{"ja", "東京タワーに行きました。", []int{0, 1, 2, 4, 5, 6, 8, 11}},
		{"punct", "好的（没问题）“引号”  两个空格……完", []int{2, 3, 6, 7, 8, 10, 11, 12, 13, 17, 18}},
		{"emoji", "好👍🏽棒 ok👍", []int{0, 1, 3, 5, 7}},
	} {
		for _, half := range []string{"left", "right"} {
			var steps []string
			for _, i := range w.at {
				steps = append(steps, fmt.Sprintf("double %d %s", i, half))
			}
			add("double-"+w.id+"-"+half, "双击选词", w.text, steps...)
		}
	}
	add("double-end", "在一行最后面双击", "发布说明\n第二行", "double 3 right", "double 4 left", "double 7 right")
	add("triple", "三击选段", "第一段。还是第一段\n第二段", "triple 2 left", "triple 7 left", "triple 11 left")
	add("shift-click", "Shift 加点击扩选", mixed, "caret 3", "shift 9", "shift 12", "shift 6", "shift 1")
	add("shift-click-back", "Shift 加点击，从选区两头改", mixed, "select 4 8", "shift 6", "select 4 8", "shift 2", "select 4 8", "shift 12")
	add("shift-click-in", "Shift 加点击，点在选区里", mixed, "select 4 9", "shift 5", "select 4 9", "shift 6", "select 4 9", "shift 7", "select 4 9", "shift 8", "select 0 14", "shift 5", "select 0 14", "shift 9")
	add("shift-word", "双击以后 Shift 加点击", mixed, "double 5 left", "shift 13", "shift 2")
	add("drag", "拖选", mixed, "drag 2 9", "drag 9 2")
	add("drag-words", "双击不放，拖着选", mixed, "dragwords 4 13", "dragwords 13 4", "dragwords 19 28", "dragwords 4 13 right", "dragwords 4 15 right", "dragwords 4 15 left", "dragwords 13 5 right", "dragwords 13 5 left")

	// The keys, each from the same place.
	const two = "发布说明 release 1.4，还没写完\n第二段 two words 在这里"
	k := func(id, what string, from string, keys ...string) {
		steps := []string{from}
		for _, key := range keys {
			steps = append(steps, "key "+key)
		}
		add("key-"+id, what, two, steps...)
	}
	k("word-right", "Option 加右", "caret 0", "alt+right", "alt+right", "alt+right", "alt+right", "alt+right", "alt+right", "alt+right", "alt+right", "alt+right")
	k("word-left", "Option 加左", "caret 40", "alt+left", "alt+left", "alt+left", "alt+left", "alt+left", "alt+left", "alt+left", "alt+left", "alt+left")
	for _, key := range []string{"alt+right", "alt+left"} {
		steps := []string{"caret 0"}
		if key == "alt+left" {
			steps = []string{"caret 27"}
		}
		for range 15 {
			steps = append(steps, "key "+key)
		}
		add("key-zh-"+key, "Option 加方向，全中文", "小鲸鱼正在帮资料员整理好的会议纪要，什么时候能上线……", steps...)
	}
	k("both-ends", "选到一头再选到另一头", "caret 7", "cmd+shift+down", "cmd+shift+up")
	k("both-ends-line", "选到行尾再选到行头", "caret 7", "cmd+shift+right", "cmd+shift+left", "cmd+shift+right")
	k("both-ends-paragraph", "选到段尾再选到段头", "caret 7", "alt+shift+down", "alt+shift+up", "ctrl+shift+a", "ctrl+shift+e")
	k("select-lines", "Shift 加上下", "caret 25", "shift+down", "shift+up", "shift+up")
	k("word-back", "按词选过了头", "caret 9", "alt+shift+left", "alt+shift+right", "alt+shift+right")
	k("select-then-word", "有选区时 Option 加方向", "select 6 9", "alt+right")
	k("word-select", "Shift Option 加方向", "caret 9", "alt+shift+right", "alt+shift+right", "alt+shift+left", "alt+shift+left", "alt+shift+left")
	k("word-emacs", "Ctrl Option 加 F B", "caret 5", "ctrl+alt+f", "ctrl+alt+f", "ctrl+alt+b", "ctrl+alt+shift+f")
	k("line", "Cmd 加方向", "caret 7", "cmd+right", "cmd+left", "cmd+shift+right", "cmd+down", "cmd+up", "cmd+shift+down")
	k("line-ctrl", "Ctrl 加左右", "caret 7", "ctrl+right", "ctrl+left", "ctrl+shift+right")
	k("paragraph", "Option 加上下", "caret 7", "alt+down", "alt+down", "alt+up", "alt+up", "alt+shift+down")
	k("emacs-move", "Ctrl 加 A E F B N P", "caret 7", "ctrl+a", "ctrl+e", "ctrl+b", "ctrl+f", "ctrl+n", "ctrl+p", "ctrl+shift+a", "ctrl+shift+e")
	k("emacs-delete", "Ctrl 加 K H D", "caret 7", "ctrl+h", "ctrl+d", "ctrl+k", "ctrl+k", "ctrl+k")
	k("yank", "Ctrl K 剪下，Ctrl Y 放回", "caret 7", "ctrl+k", "ctrl+a", "ctrl+y")
	k("yank-several", "连着 Ctrl K，一次放回", "caret 7", "ctrl+k", "ctrl+k", "ctrl+k", "ctrl+y")
	k("yank-word", "Option 删掉的词，Ctrl Y 放回", "caret 13", "ctrl+k", "alt+backspace", "ctrl+y")
	k("yank-line", "Cmd 删掉的行，Ctrl Y 放回", "caret 13", "cmd+backspace", "ctrl+y")
	k("yank-moved", "Ctrl K，动过光标，再 Ctrl K", "caret 13", "ctrl+k", "left", "ctrl+k", "ctrl+y", "ctrl+y")
	k("yank-selected", "有选区时 Ctrl K", "select 3 8", "ctrl+k", "ctrl+y")
	k("transpose-ends", "头尾的 Ctrl T", "caret 0", "ctrl+t", "ctrl+e", "ctrl+t")
	k("home-end", "Home End", "caret 13", "end", "home", "shift+end", "shift+home")
	k("transpose", "Ctrl T 换前后两个字", "caret 7", "ctrl+t", "ctrl+t")
	k("open-line", "Ctrl O 后面另起一行", "caret 7", "ctrl+o")
	k("enter", "带修饰键的回车", "caret 7", "alt+enter", "shift+enter", "ctrl+enter")
	k("delete-word", "Option 加删除", "caret 13", "alt+backspace", "alt+backspace", "alt+delete", "alt+delete")
	k("delete-word-emacs", "Ctrl Option 加删除", "caret 13", "ctrl+alt+backspace")
	k("delete-line", "Cmd 加删除", "caret 13", "cmd+backspace", "cmd+backspace")
	k("select-all", "Cmd 加 A 再按方向", "caret 3", "cmd+a", "left", "cmd+a", "right", "cmd+a", "down")
	k("arrows-selected", "有选区时按方向", "select 3 7", "left", "shift+right", "shift+right", "right")
	k("shift-turn", "选着往回走", "caret 9", "shift+right", "shift+right", "shift+left", "shift+left", "shift+left")
	k("up-down-ends", "第一行按上，最后一行按下", "caret 7", "up", "down", "down", "shift+up")

	// How much one undo takes back.
	add("undo-run", "一口气打的字", "", "type hello world again", "undo", "redo")
	add("undo-pause-1", "停 0.9 秒", "", "type one", "wait 900", "type  two", "undo", "undo")
	add("undo-pause-2", "停 3 秒", "", "type one", "wait 3000", "type  two", "undo", "undo", "redo", "redo")
	add("undo-pause-3", "停 12 秒", "", "type one", "wait 12000", "type  two", "undo", "undo")
	add("undo-line", "中间按了回车", "", "type one", "key enter", "type two", "undo", "undo", "undo")
	add("undo-delete", "打了又删", "", "type hello", "key backspace", "key backspace", "type p", "undo", "undo", "undo")
	add("undo-delete-run", "连着删", "hello world", "caret 11", "key backspace", "key backspace", "key backspace", "undo", "undo")
	add("undo-delete-type", "先删后打", "hello world", "caret 11", "key backspace", "key backspace", "type xy", "undo", "undo")
	add("undo-delete-forward", "往后删，再打", "hello world", "caret 0", "key delete", "key delete", "type xy", "key delete", "undo", "undo")
	add("undo-delete-selected", "删掉选中的再打字", "hello world", "select 0 5", "key backspace", "type bye", "undo", "undo")
	add("undo-type-word-delete", "打字以后 Option 删除", "", "type hello world", "key alt+backspace", "type you", "undo", "undo", "undo")
	add("undo-redo-type", "撤销以后接着打", "", "type hello", "key left", "type x", "undo", "type y", "undo", "undo", "redo")
	add("undo-kill", "打字以后 Ctrl K", "abc def", "caret 0", "type xy", "key ctrl+k", "type z", "undo", "undo")
	add("undo-return", "光标走开又回来", "", "type hello", "key left", "key right", "type x", "undo", "undo")
	add("undo-enter-over", "回车盖掉选中的", "hello world", "select 0 5", "key enter", "type a", "undo", "undo")
	add("undo-paste", "粘贴前后都打字", "", "type ab", "paste XY", "type cd", "undo", "undo", "undo")
	add("undo-cut", "剪掉选中的以后打字", "hello world", "select 0 5", "cut", "type bye", "undo", "undo")
	add("undo-transpose", "Ctrl T 以后撤销", "", "type hello", "key ctrl+t", "undo", "undo")
	add("undo-zh-type", "上屏以后打英文", "", "commit 发布", "type ok", "key backspace", "commit 说明", "undo", "undo")
	add("undo-zh-over", "上屏盖掉选中的", "hello world", "select 0 5", "commit 发布", "commit 说明", "undo", "undo")
	add("undo-move", "中间动过光标", "", "type hello", "key left", "type x", "undo", "undo")
	add("undo-over", "盖掉选中的", "hello world", "select 0 5", "type bye", "undo", "redo", "undo")
	add("undo-word-delete", "删词以后打字", "hello world", "caret 11", "key alt+backspace", "type you", "undo", "undo")
	add("undo-sentence", "很长一段", "", "type The first sentence is here. The second one follows it, and it is longer than the first. Then a third.", "undo", "undo")
	add("undo-zh", "一次上屏一个词", "", "commit 发布", "commit 说明", "commit ，", "commit 写好了", "undo", "undo")
	add("undo-zh-pause", "上屏中间停 3 秒", "", "commit 发布", "wait 3000", "commit 说明", "undo", "undo")
	return all
}
