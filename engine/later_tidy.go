package engine

// Until tidying up is built, a session is only left when it is lost.

type round struct{ request, text string }

const (
	renewLost   = "could not be resumed"
	renewErrors = "errors in a row"
)

func (c *conversation) checkSession()       {}
func (c *conversation) watchAge()           {}
func (c *conversation) roundDue() string    { return "" }
func (c *conversation) filled(_, _ int64)   {}
func (c *conversation) startRound(_ string) {}
func (c *conversation) endRound(_ bool)     {}
func (c *conversation) renewed()            {}

func (c *conversation) endSession(reason, handoff string) {
	c.check(c.e.whales.EndSegment(c.e.ctx, c.session.ID, reason, handoff))
	c.e.sessions.close(c.session.SessionID)
	c.session, c.attached = nil, 0
}
