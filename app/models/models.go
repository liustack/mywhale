// Package models 是鲸鱼用哪个模型、想多深：设置里给所有鲸鱼选一个，单独一头也能另选。
//
// 有哪些模型、叫什么名字、能想几档，全照 DeepSeek 给的来，这里只多一句话说差在哪。
package models

import (
	"cmp"
	"slices"

	"github.com/liustack/mywhale/locales"
)

// Choice 是选了哪个模型，想多深。Effort 空着是那个模型平常的那一档。
// 整个是零值就是没另外选：一头鲸鱼跟着设置，设置里是默认的那个。
type Choice struct{ Model, Effort string }

// Model 是能选的一个。Efforts 从想得最少到最多，没得选就是空的。Effort 是平常的那一档。
type Model struct {
	ID, Name string
	Efforts  []Effort
	Effort   string
}

// Effort 是想多深的一档。
type Effort struct{ ID, Name string }

// List 是有哪些能选，和设置里给所有鲸鱼选的。DeepSeek Harness 一次都没起来过时 Models 是空的。
type List struct {
	Models  []Model
	Default string // 没人选时用的那个
	Choice  Choice
}

// Some 报告有没有能选的。
func (l List) Some() bool { return len(l.Models) > 0 }

// Range 是模型的来处。
type Range interface {
	List() List
	// Choose 给所有没有另选的鲸鱼换一个，手上那一轮照旧的做完。
	Choose(Choice) error
	// Refresh 去问这会儿有哪些，有变化再叫 Watch 登记的那些。
	Refresh()
	Watch(fn func()) (stop func())
}

// says 是认得的模型差在哪，菜单里跟在名字底下。DeepSeek 出了新的，先只有名字，往这里加一行才有话说。
var says = map[string]func() string{"deepseek-flash": locales.ModelFlashDetail, "deepseek-v4-pro": locales.ModelProDetail}

// thinks 是认得的几档各是什么意思。
var thinks = map[string]func() string{
	"off": locales.EffortOffDetail, "low": locales.EffortLowDetail, "high": locales.EffortHighDetail, "max": locales.EffortMaxDetail,
}

func told(words map[string]func() string, id string) string {
	if say := words[id]; say != nil {
		return say()
	}
	return ""
}

// used 是真正会用的那个：没选的换成默认的。
func (l List) used(c Choice) string { return cmp.Or(c.Model, l.Default) }

// find 找一个模型，账号已经用不了的就没有。
func (l List) find(id string) (Model, bool) {
	i := slices.IndexFunc(l.Models, func(m Model) bool { return m.ID == id })
	if i < 0 {
		return Model{}, false
	}
	return l.Models[i], true
}

// name 是一个模型叫什么。用不了的只剩代号。
func (l List) name(id string) string {
	m, _ := l.find(id)
	return cmp.Or(m.Name, id)
}

// detail 是一个模型差在哪，用不了的就说用不了。
func (l List) detail(id string) string {
	if _, ok := l.find(id); !ok {
		return locales.ModelGoneDetail()
	}
	return told(says, id)
}

// swap 换一个模型，想多深跟着过去，新的没有那一档就用它平常的。
func (l List) swap(c Choice, to string) Choice {
	m, _ := l.find(to)
	if c.Effort == m.Effort || !slices.ContainsFunc(m.Efforts, func(e Effort) bool { return e.ID == c.Effort }) {
		c.Effort = ""
	}
	return Choice{to, c.Effort}
}

// think 换想多深，换回平常那一档就等于没选。
func (l List) think(c Choice, effort string) Choice {
	m, _ := l.find(l.used(c))
	if effort == m.Effort {
		effort = ""
	}
	return Choice{m.ID, effort}
}
