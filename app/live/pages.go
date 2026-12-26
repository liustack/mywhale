package live

import (
	"github.com/liustack/mywhale/app/files"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/locales"
)

// The web pages whales made, and what the engine saw of them.

type looks struct{ l *Live }

func (s looks) Look(whale int64, path string) files.Page { return s.l.page(whale, path) }

// Again takes seconds. What comes of it arrives as a change of the artifacts.
func (s looks) Again(whale int64, path string) {
	_, err := s.l.eng.LookAgain(s.l.ctx, whale, path)
	s.l.unread(err)
}

func (s looks) Missed() { s.l.unread(s.l.eng.LookAtMissed(s.l.ctx)) }

// unread tells an error, unless it is that of an application that quits.
func (l *Live) unread(err error) {
	if err != nil && l.ctx.Err() == nil {
		l.faults.tell(plain(reading(locales.ReadFiles, err)))
	}
}

func (l *Live) page(whale int64, path string) files.Page {
	p, ok, err := l.eng.PageLook(l.ctx, whale, path)
	if err != nil || !ok {
		l.unread(err)
		return files.Page{}
	}
	return files.Page{Seen: p.State != engine.PageUnseen, Picture: p.Thumb, Size: p.Size, Modified: p.Modified}
}
