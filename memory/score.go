package memory

import (
	"math"
	"time"
)

// Signals are what the order of search results is made of, within one match
// tier of the driver.
type Signals struct {
	// Relevance is in [0, 1]. The driver gives no score yet, so Search
	// leaves it 0. Its weight is kept so that filling it in is all there is
	// to do later.
	Relevance  float64
	Importance int // MinImportance to MaxImportance
	Age        time.Duration
}

// Score gives the higher number to the memory that should come first.
func Score(s Signals, halfLife time.Duration) float64 {
	importance := float64(s.Importance-MinImportance) / float64(MaxImportance-MinImportance)
	// The wall clock can be set back, which would make a memory newer than new.
	recency := math.Pow(0.5, float64(max(s.Age, 0))/float64(halfLife))
	return 0.6*s.Relevance + 0.25*importance + 0.15*recency
}
