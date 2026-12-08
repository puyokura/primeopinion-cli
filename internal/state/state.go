package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// State is the persisted authentication material. Values are secrets and must
// never be printed by the CLI.
type State struct {
	AuthToken    string `json:"auth_token"`
	PSUHash      string `json:"ps_uhash,omitempty"`
	PSUUID       string `json:"ps_uuid,omitempty"`
	PSAppID      string `json:"ps_app_id,omitempty"`
	PSShash      string `json:"ps_shash,omitempty"`
	Localization string `json:"localization,omitempty"`
	SavedAt      string `json:"saved_at"`
	Source       string `json:"source,omitempty"`
	// QualifyAttempts records recent survey-start timestamps to rate limit
	// repeated qualification requests.
	QualifyAttempts []string `json:"qualify_attempts,omitempty"`
}

// Path resolves the state file location. Precedence: explicit flag, environment,
// then the OS convention.
func Path(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if v := os.Getenv("PRIMEOPINION_STATE"); v != "" {
		return v
	}
	home, err := os.UserConfigDir()
	if err != nil {
		home = os.TempDir()
	}
	return filepath.Join(home, "primeopinion", "state.json")
}

// Load reads the state file. A missing file is reported with os.ErrNotExist.
func Load(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("state file is not valid JSON: %w", err)
	}
	return &s, nil
}

// Save writes the state atomically with owner-only permissions on Unix.
func Save(path string, s *State) error {
	s.SavedAt = time.Now().UTC().Format(time.RFC3339)
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(tmp, 0o600)
	}
	return os.Rename(tmp, path)
}

// Validate reports the first missing required credential.
func (s *State) Validate() error {
	if s.AuthToken == "" {
		return errors.New("auth token is missing; run `primeopinion auth device` or `primeopinion auth import --token`")
	}
	return nil
}
