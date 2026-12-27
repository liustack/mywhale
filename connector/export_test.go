package connector

// ChromeOf gives the browser of this computer, started with more arguments.
func ChromeOf(s *Store, args ...string) Browser { return chrome{s, args} }
