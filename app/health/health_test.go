package health

import (
	"testing"

	_ "github.com/liustack/mywhale/app/apptest"
)

// 少一条说法，界面上就是一条空的。没装的那种占满整页，可以另外写。
func TestEveryProblemHasWords(t *testing.T) {
	for _, p := range []Problem{NotFound, Unfamiliar, Broken, SignedOut, Offline, OutOfCredit, ModelError, NoMemory, NoKit, RateLimited, ServerError, Uploaded, WhaleBroken, NoSearch, NoNotices, InboxStuck, WakeStuck} {
		if _, ok := words[p]; !ok {
			t.Errorf("没有 %q 的说法", p)
		}
	}
}
