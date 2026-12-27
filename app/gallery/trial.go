package gallery

import "os"

// Trial is what the design leaves for the user to try before it is settled
// (its section 7): each is a switch the demo reads from the environment, its
// first choice the default. Once one is picked, the switch goes.
//
//	MYWHALE_GALLERY_WHEEL=turn     a mouse's wheel turns the files, not zooms
//	MYWHALE_GALLERY_DOUBLE=close   a double click closes, not zooms
//	MYWHALE_GALLERY_BLANK=close    a click beside the file closes, not shows or hides the controls
type Trial struct {
	WheelTurns   bool
	DoubleCloses bool
	BlankCloses  bool
}

// TrialFromEnv reads the switches from the environment.
func TrialFromEnv() Trial {
	is := func(name, value string) bool { return os.Getenv(name) == value }
	return Trial{
		WheelTurns:   is("MYWHALE_GALLERY_WHEEL", "turn"),
		DoubleCloses: is("MYWHALE_GALLERY_DOUBLE", "close"),
		BlankCloses:  is("MYWHALE_GALLERY_BLANK", "close"),
	}
}
