package theme

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Pictures of what is in a file, in the conversation. Nothing is ever
// stretched: a picture keeps its shape inside the room these give it.
const (
	Look      float32 = 320 // the longest side of a picture alone, half the column
	LookRow   float32 = 120 // how high pictures sent together are: three of 4:3 fill the user's side
	LookLeast float32 = 48  // the least room on either side, to be seen and hit
	TileWidth float32 = 208 // files handed over together, three across the column
	TileHigh  float32 = 156 // the picture on each, 4:3

	// The shapes a picture keeps whole. A phone's screen is 9:19.5, so a
	// screenshot of one shows all of it. Past these the start shows.
	LookTall float32 = 20.0 / 9 // height to width
	LookWide float32 = 4        // width to height

	PlayMark  float32 = 36 // on a video
	PlaySmall float32 = 20 // on one in the message field
)

// The triangle in the mark. It is on a picture, not in a line of text, so it
// does not grow with the text.
var (
	IconPlay      = Icon{Size: 15, Fixed: true}
	IconPlaySmall = Icon{Size: 9, Fixed: true}
)

// The mark on a video lies on any picture, so it is the same in the light and
// in the dark.
var (
	PlayGround = s.RGBA(0, 0, 0, 0.5)
	PlayInk    = s.RGB(255, 255, 255)
)

// Reveal is a picture coming into the room kept for it. Unlike Fade it is no
// answer to the user, so under Reduce Motion the picture is just there.
var Reveal = ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut}
