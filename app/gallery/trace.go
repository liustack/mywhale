package gallery

import (
	"log"
	"os"
	"time"
)

// tracing writes when each step of opening the gallery happens, to find where
// the time goes. Only with MYWHALE_GALLERY_TRACE=1: the sketch is tried by hand.
var tracing = os.Getenv("MYWHALE_GALLERY_TRACE") == "1"

// trace notes a step of g, as the time since it opened.
func (g *Gallery) trace(format string, args ...any) {
	if !tracing {
		return
	}
	log.Printf("gallery +%4dms "+format, append([]any{time.Since(g.opened).Milliseconds()}, args...)...)
}
