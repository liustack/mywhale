package live

import (
	"errors"

	"github.com/liustack/mywhale/app/health"
)

type monitor struct{ l *Live }

func (m monitor) Problem() health.Problem {
	m.l.mu.Lock()
	defer m.l.mu.Unlock()
	return m.l.problem
}

func (m monitor) Watch(fn func()) (stop func()) { return m.l.healthW.watch(fn) }

// pages 是要去网上办的那几种。
var pages = map[health.Problem]string{
	health.Missing:     "https://www.deepseek.com/harness/",
	health.OutOfCredit: "https://platform.deepseek.com/top_up",
}

// Fix 先打开要去的网页，再让引擎重试一次。还没办好的话问题会马上回来，按钮也就还在。
func (m monitor) Fix(p health.Problem) error {
	var opened error
	if url := pages[p]; url != "" {
		opened = m.l.Open(url)
	}
	m.l.mu.Lock()
	shown, cause := m.l.problem, m.l.cause
	m.l.mu.Unlock()
	if p != shown { // 点的时候刚好换了问题，照样重试一次
		for engineSays, as := range problems {
			if as == p {
				cause = engineSays
			}
		}
	}
	return errors.Join(opened, m.l.using(func() error { return m.l.eng.TryAgain(m.l.ctx, cause) }))
}
