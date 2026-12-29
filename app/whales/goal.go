package whales

import (
	"time"

	"github.com/liustack/mywhale/app/kit"
	"github.com/liustack/mywhale/locales"
)

// Kind 是目标是哪一种。空的是没人说过。
type Kind string

const (
	Proven  Kind = "evidence"  // 有证据才算
	YouSay  Kind = "user_says" // 你说成了才算
	Kept    Kind = "keep"      // 一直守着，没有终点
	Unknown Kind = ""
)

// Kinds 是编辑时能挑的，「没定」在最后。
var Kinds = []Kind{Proven, YouSay, Kept, Unknown}

// Name 是这一种叫什么。
func (k Kind) Name() string {
	switch k {
	case Proven:
		return locales.GoalKindEvidence()
	case YouSay:
		return locales.GoalKindUserSays()
	case Kept:
		return locales.GoalKindKeep()
	}
	return locales.GoalKindNone()
}

// Detail 是这一种在菜单里的第二行：有没有终点，怎么才算做成。没定的没有。
func (k Kind) Detail() string {
	switch k {
	case Proven:
		return locales.GoalKindEvidenceDetail()
	case YouSay:
		return locales.GoalKindUserSaysDetail()
	case Kept:
		return locales.GoalKindKeepDetail()
	}
	return ""
}

// looks 是这一种底下那一格空着时写的、读屏念的：要填的是什么样。没定的没有那一格。
func (k Kind) looks() string {
	switch k {
	case Proven:
		return locales.GoalDoneProof()
	case YouSay:
		return locales.GoalDoneLooks()
	case Kept:
		return locales.GoalKeptLooks()
	}
	return ""
}

// doneWhen 是「怎么算成」那一句，一直守着的叫「怎么算守住」。
func doneWhen(k Kind, text string) string {
	if k == Kept {
		return locales.OneThingKeptWhen(text)
	}
	return locales.OneThingDoneWhen(text)
}

// Doable 报告它能「做成并归档」：不是主鲸鱼，没归档，接了一件有终点的事，还没做成。
func (k Whale) Doable() bool {
	return !k.Main && !k.Archived && k.Duty != "" && k.Kind != Kept && k.Reached.IsZero()
}

// Counts 是右栏「怎么才算」里的几行：哪一种，怎么算成，哪天做成的。都没有就没有。
func (k Whale) Counts(now time.Time) (out []string) {
	if k.Kind != Unknown {
		out = append(out, k.Kind.Name())
	}
	if k.DoneWhen != "" {
		out = append(out, doneWhen(k.Kind, k.DoneWhen))
	}
	if !k.Reached.IsZero() {
		out = append(out, locales.GoalReachedOn(kit.DayCase(k.Reached, now), kit.Day(k.Reached, now)))
	}
	return out
}
