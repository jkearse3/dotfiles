// Package english words counts and lists for messages.
package english

import (
	"fmt"
	"strings"
)

// Count returns the number n with noun, such as "1 program" and "2 programs".
func Count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}

	return fmt.Sprintf("%d %ss", n, noun)
}

// List returns words as a list that ends in conjunction, such as "A", "A or B", and
// "A, B, or C".
func List(words []string, conjunction string) string {
	last := len(words) - 1
	if last < 2 {
		return strings.Join(words, " "+conjunction+" ")
	}

	return strings.Join(words[:last], ", ") + ", " + conjunction + " " + words[last]
}
