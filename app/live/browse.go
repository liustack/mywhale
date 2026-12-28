package live

import (
	"bytes"
	"image"
	"image/jpeg"

	"github.com/liustack/mywhale/app/approvals"
	"github.com/liustack/mywhale/app/browse"
	"github.com/liustack/mywhale/app/connectors"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// 鲸鱼的浏览器。

type browsers struct{ l *Live }

// layBrowser 写一张在网站上动手的审批。take 拿走标题里已经说清的参数，剩下的照登。
func (l *Live) layBrowser(r *approvals.Request, b *engine.BrowserAsk, tool string, take func(string, any) bool, whole bool) {
	r.Site, r.Why = b.Site, ""
	words := oneLine(b.Words)
	var drop any
	switch b.Act {
	case engine.ActSite:
		r.Title, r.Why = locales.ApprovalSite(b.Site), locales.ApprovalSiteNote(b.Site)
	case engine.ActClick:
		r.Title = locales.ApprovalClickBare(b.Site)
		if words != "" {
			r.Title = locales.ApprovalClick(b.Site, words)
		}
	case engine.ActSend:
		take("text", &drop)
		take("submit", &drop)
		r.Title = locales.ApprovalSend(b.Site, words)
	case engine.ActKey:
		take("key", &drop)
		r.Title = locales.ApprovalKey(b.Site, words)
	case engine.ActDialog:
		var yes bool
		r.Title, r.Why = locales.ApprovalBoxNo(b.Site), b.Words
		if take("accept", &yes) && yes {
			r.Title = locales.ApprovalBoxYes(b.Site)
		}
	default:
		action := connectors.BrowserTool(tool)
		switch {
		case b.Site == "":
			r.Title = locales.ApprovalBrowser(action)
		case words != "":
			r.Title = locales.ApprovalOnSiteWords(b.Site, action, words)
		default:
			r.Title = locales.ApprovalOnSite(b.Site, action)
		}
		if b.Act == engine.ActUnknown {
			r.Why = locales.ApprovalOnSiteNote()
		}
	}
	// 页面上的第几个，和鲸鱼自己怎么叫它。标题里写的是网页上的字，图上也看得到。
	take("target", &drop)
	take("element", &drop)
	if !whole {
		return
	}
	if shot := l.eng.BrowserPicture(r.ID); shot != nil {
		if img, err := jpeg.Decode(bytes.NewReader(shot)); err == nil {
			r.Picture = img
		}
	}
}

func (b browsers) Of(whaleID int64) browse.State {
	is := b.l.eng.Browser(whaleID)
	return browse.State{Site: is.Site, Held: is.Held, Working: is.Working, Doing: browse.Doing(is.Doing), Words: oneLine(is.Words), Done: is.Done, Changes: is.Changes}
}

func (b browsers) View(whaleID int64) (image.Image, error) {
	data, err := b.l.eng.BrowserView(b.l.ctx, whaleID)
	if err != nil || data == nil {
		return nil, err
	}
	return jpeg.Decode(bytes.NewReader(data))
}

func (b browsers) Show(whaleID int64) error {
	return b.l.using(func() error { return b.l.eng.ShowBrowser(b.l.ctx, whaleID) })
}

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
