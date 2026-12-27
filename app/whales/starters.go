package whales

import "github.com/liustack/mywhale/locales"

// Starters 是能先说的三句，是例子，也能直接发。
func Starters() []string {
	return []string{locales.StarterTrip(), locales.StarterAccounts(), locales.StarterPractice()}
}
