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

// login 打开 DeepSeek Harness 桌面版。登录用的是它登好的那一份，别处登不了。
const login = "dsh://"

// Fix 先打开要去的网页，再让引擎重试一次。还没办好的话问题会马上回来，按钮也就还在。
//
// 重新登录要出去一趟：头一次叫只打开 DeepSeek Harness，回来以后再叫一次才重试。
func (m monitor) Fix(p health.Problem) error {
	if p == health.SignedOut && !m.l.leftToLogin.Swap(true) {
		if err := m.l.Open(login); err != nil {
			m.l.leftToLogin.Store(false)
			return errors.New("没找到 DeepSeek Harness，先装好它再登录")
		}
		return nil
	}
	m.l.leftToLogin.Store(false)
	if p == health.Uploaded { // 引擎不会再动了，只有重开
		m.l.Relaunch()
		return nil
	}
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
