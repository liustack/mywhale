package live

import (
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 鲸鱼的浏览器。

type browsers struct{ l *Live }

func (b browsers) Of(whaleID int64) browse.State { return browse.State(b.l.eng.Browser(whaleID)) }

func (b browsers) Take(whaleID int64) error {
	return b.l.using(func() error { return b.l.eng.TakeBrowser(b.l.ctx, whaleID) })
}

func (b browsers) GiveBack(whaleID int64) error {
	return b.l.using(func() error { return b.l.eng.GiveBrowserBack(b.l.ctx, whaleID) })
}

func (b browsers) Watch(fn func()) (stop func()) { return b.l.browserW.watch(fn) }

// steps 是要你自己做的那几步在卡片标题里怎么说。
var steps = map[engine.BrowserStep]func(site string) string{
	engine.StepSignIn: locales.BrowserStepSignIn, engine.StepCaptcha: locales.BrowserStepCaptcha, engine.StepPasskey: locales.BrowserStepPasskey,
	engine.StepPayment: locales.BrowserStepPayment, engine.StepOther: locales.BrowserStepOther, engine.StepTaken: locales.BrowserStepTaken,
}
