package engine

// Hold keeps events from coming in until release, so that the engine stands
// still in the middle of telling one.
func (s *Subscription) Hold() (release func()) {
	s.mu.Lock()
	return s.mu.Unlock
}
