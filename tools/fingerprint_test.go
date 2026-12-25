package tools

import "testing"

// A new fingerprint gives every whale a new session, so only what is in front of
// the model all the time may change it.
func TestOnlyStandingToolsCountInTheFingerprint(t *testing.T) {
	was := New(Config{Backend: struct{ Backend }{}}).Fingerprint()
	change := func(set Set) string {
		s := New(Config{Backend: struct{ Backend }{}})
		s.services[set].defs[0].Description += " More."
		return s.Fingerprint()
	}
	if change(OnDemand) != was {
		t.Error("another wording of a tool that is loaded on demand gives every whale a new session")
	}
	if change(Standing) == was {
		t.Error("another wording of a standing tool leaves the whales with the old one")
	}
}
