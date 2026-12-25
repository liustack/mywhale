// Package apptest 给界面的测试定语言。测试里引入它就说中文，不看这台电脑设成了什么，
// 要看英文的用 In。
package apptest

import (
	"os"
	"testing"
)

const language = "MYGO_LOCALE"

func init() { os.Setenv(language, "zh-Hans") }

// Languages 是应用有的两种语言，按语言各跑一遍的测试用。
var Languages = []string{"en", "zh-Hans"}

// In 让这个测试余下的部分说 tag 这种语言。ui.Tester 自己定过语言的以它为准，也要给它 SetLocale。
func In(t testing.TB, tag string) {
	t.Helper()
	was := os.Getenv(language)
	os.Setenv(language, tag)
	t.Cleanup(func() { os.Setenv(language, was) })
}
