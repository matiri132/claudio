package config

import (
	"testing"
	"time"
)

func TestAutosaveEvery(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"":      DefaultAutosave,
		"off":   0,
		"OFF":   0,
		"0":     0,
		"5m":    5 * time.Minute,
		" 90s ": 90 * time.Second,
		"2s":    minAutosave,
		"soon":  DefaultAutosave,
		"-1m":   DefaultAutosave,
	} {
		if got := (BoardsConfig{Autosave: in}).AutosaveEvery(); got != want {
			t.Errorf("AutosaveEvery(%q) = %v, want %v", in, got, want)
		}
	}
}
