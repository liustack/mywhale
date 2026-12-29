package tools

import "testing"

// A new fingerprint gives every whale a new session, so only what is in front of
// the model all the time may change it. The chat and a task have one each.
func TestOnlyStandingToolsCountInTheFingerprint(t *testing.T) {
	for _, k := range Everyone {
		was := New(Config{Backend: struct{ Backend }{}}).Fingerprint(k)
		change := func(set Set) string {
			s := New(Config{Backend: struct{ Backend }{}})
			s.services[route{k, set}].defs[0].Description += " More."
			return s.Fingerprint(k)
		}
		if change(OnDemand) != was {
			t.Errorf("%d: another wording of a tool that is loaded on demand gives every whale a new session", k)
		}
		if change(Standing) == was {
			t.Errorf("%d: another wording of a standing tool leaves the whales with the old one", k)
		}
	}
	if s := New(Config{Backend: struct{ Backend }{}}); s.Fingerprint(ForChat) == s.Fingerprint(ForTask) {
		t.Error("the chat and a task are told the same")
	}
}
