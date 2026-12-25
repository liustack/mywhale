package live

import (
	"cmp"
	"errors"
	"slices"

	"github.com/liustack/mywhale/app/health"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

type monitor struct{ l *Live }

func (m monitor) Problem() health.Problem {
	m.l.mu.Lock()
	defer m.l.mu.Unlock()
	if len(m.l.problems) == 0 {
		return health.None
	}
	return m.l.problems[0].Problem
}

func (m monitor) All() []health.Item {
	m.l.mu.Lock()
	defer m.l.mu.Unlock()
	return slices.Clone(m.l.problems)
}

func (m monitor) Watch(fn func()) (stop func()) { return m.l.healthW.watch(fn) }

// pages 是要去网上办的那几种。
var pages = map[health.Problem]string{
	health.Missing:     "https://www.deepseek.com/harness/",
	health.OutOfCredit: "https://platform.deepseek.com/top_up",
}

// login 打开 DeepSeek Harness 桌面版。登录用的是它登好的那一份，别处登不了。
const login = "dsh://"

// Fix 先打开要去的网页，再让引擎重试一次。还没办好的话问题会马上回来，按钮也就还在。
//
// 登录和下载要出去一趟：头一次叫只打开要去的地方，回来以后再叫一次才重试。
func (m monitor) Fix(p health.Problem) error {
	if trip := p == health.SignedOut || p == health.Missing; trip && !m.l.leftToFix.Swap(true) {
		err := m.l.Open(cmp.Or(pages[p], login))
		if err != nil {
			m.l.leftToFix.Store(false)
			if p == health.SignedOut {
				return &saying{locales.ErrorHarnessFirst}
			}
		}
		return err
	}
	m.l.leftToFix.Store(false)
	switch p {
	case health.Uploaded: // 引擎不会再动了，只有重开
		m.l.Relaunch()
		return nil
	case health.NoNotices:
		return bell(m).OpenSystem()
	}
	var opened error
	if url := pages[p]; url != "" && p != health.Missing {
		opened = m.l.Open(url)
	}
	var cause engine.Problem
	for engineSays, as := range problems {
		if as == p {
			cause = engineSays
		}
	}
	return errors.Join(opened, m.l.using(func() error { return m.l.eng.TryAgain(m.l.ctx, cause) }))
}
