package cli

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/puyokura/primeopinion-cli/internal/state"
)

// qualifyGate refuses survey starts above the hourly budget. The default is
// deliberately small because repeated qualification requests are account noise.
func qualifyGate(path string, s *state.State) error {
	max := 6
	if v := os.Getenv("PRIMEOPINION_MAX_QUALIFY_PER_HOUR"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			max = n
		}
	}
	cut := time.Now().Add(-time.Hour)
	kept := make([]string, 0, len(s.QualifyAttempts))
	for _, ts := range s.QualifyAttempts {
		t, err := time.Parse(time.RFC3339, ts)
		if err == nil && t.After(cut) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= max {
		return fmt.Errorf("survey start budget reached (%d/hour); wait or raise PRIMEOPINION_MAX_QUALIFY_PER_HOUR", max)
	}
	kept = append(kept, time.Now().UTC().Format(time.RFC3339))
	s.QualifyAttempts = kept
	return state.Save(path, s)
}
