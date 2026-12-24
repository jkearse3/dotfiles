package main

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// units are the units of a duration on the command line, from the largest.
var units = []struct {
	name string
	size time.Duration
}{
	{"d", 24 * time.Hour},
	{"h", time.Hour},
	{"m", time.Minute},
	{"s", time.Second},
}

// parseDuration reads 0, or a whole number followed by its unit.
func parseDuration(text string) (time.Duration, error) {
	if text == "0" {
		return 0, nil
	}

	for _, unit := range units {
		digits, ok := strings.CutSuffix(text, unit.name)
		if !ok {
			continue
		}

		n, err := strconv.ParseUint(digits, 10, 64)
		if err == nil && n <= uint64(math.MaxInt64/unit.size) {
			return time.Duration(n) * unit.size, nil
		}
	}

	return 0, errors.New("must be 0 or a whole number followed by s, m, h, or d, such as 2h")
}

// formatDuration returns d in its largest unit and the one below, such as 3h 5m, or
// only in the first when that says it all.
func formatDuration(d time.Duration) string {
	for i, unit := range units {
		if d < unit.size {
			continue
		}

		text := fmt.Sprintf("%d%s", d/unit.size, unit.name)
		if i+1 < len(units) {
			next := units[i+1]
			if n := d % unit.size / next.size; n > 0 {
				text += fmt.Sprintf(" %d%s", n, next.name)
			}
		}

		return text
	}

	return "0s"
}
