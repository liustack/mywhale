package gallery

import (
	"log"
	"os"
	"time"
)

// tracing writes when each step of a sitting happens, to find where the time
// goes. Only with MYWHALE_GALLERY_TRACE=1: it is for trying by hand.
var tracing = os.Getenv("MYWHALE_GALLERY_TRACE") == "1"

// trace notes a step of the sitting, as the time since it opened.
func (sit *sitting) trace(format string, args ...any) {
	if !tracing {
		return
	}
	log.Printf("gallery +%4dms "+format, append([]any{time.Since(sit.opened).Milliseconds()}, args...)...)
}
