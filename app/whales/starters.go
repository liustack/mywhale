package whales

import (
	"strings"

	"github.com/liustack/mywhale/locales"
)

// Starters 是跟一头还没接事的鲸鱼能先说的三句，是例子，也能直接发。duty 是它的目标，接了事就没有。
func Starters(duty string) []string {
	if strings.TrimSpace(duty) != "" {
		return nil
	}
	return []string{locales.StarterTrip(), locales.StarterAccounts(), locales.StarterPractice()}
}
