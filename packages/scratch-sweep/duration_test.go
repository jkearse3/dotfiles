package main

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]time.Duration{
		"0":       0,
		"0h":      0,
		"45s":     45 * time.Second,
		"90m":     90 * time.Minute,
		"2h":      2 * time.Hour,
		"3d":      72 * time.Hour,
		"106751d": 106751 * 24 * time.Hour,
	} {
		if got, err := parseDuration(text); got != want || err != nil {
			t.Errorf("%s: got %v, %v; want %v", text, got, err, want)
		}
	}
}

// One that is too long to represent must not turn into a short one.
func TestParseDurationRefuses(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		"", "2", "h", "2H", "-1h", "+1h", "1.5h", "2hours", "1h30m", " 2h", "2 h", "106752d", "99999999999999999999s",
	} {
		if got, err := parseDuration(text); err == nil {
			t.Errorf("%q: got %v", text, got)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	t.Parallel()

	for want, d := range map[string]time.Duration{
		"0s":     999 * time.Millisecond,
		"59s":    59*time.Second + 999*time.Millisecond,
		"1m":     time.Minute,
		"1m 1s":  time.Minute + time.Second,
		"3h":     3*time.Hour + 5*time.Second,
		"3h 5m":  3*time.Hour + 5*time.Minute + 5*time.Second,
		"1d 23h": 48*time.Hour - time.Second,
		"400d":   400 * 24 * time.Hour,
	} {
		if got := formatDuration(d); got != want {
			t.Errorf("%v: got %q; want %q", d, got, want)
		}
	}

	if got := formatDuration(-time.Hour); got != "0s" {
		t.Errorf("a time to come: got %q; want 0s", got)
	}
}
