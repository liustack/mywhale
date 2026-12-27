// Package trial holds the looks still waiting for the user to pick one: each
// is a switch read from the environment as the program starts, the first
// choice the default. Once one is picked, its switch and the other choice
// go, and with the last of them this package.
//
//	MYWHALE_THUMBS=fit     the gallery's thumbnails keep their shape on a light square (乙), not fill it (甲)
package trial

import "os"

var (
	// ThumbsFit fits each thumbnail whole into its square, 乙.
	ThumbsFit = os.Getenv("MYWHALE_THUMBS") == "fit"
)
