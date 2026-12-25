package server

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/width"

	"github.com/jkearse3/dotfiles/packages/margin/internal/document"
)

// listDetails lists the title, path, and address below origin of each document.
func listDetails(documents []document.Document, origin string) string {
	var entries []string
	for _, d := range documents {
		entries = append(entries, fmt.Sprintf("%s  %s\n  %s\n  %s",
			d.ID, escapeControls(d.Title()), escapeControls(d.Path), d.URL(origin)))
	}

	return strings.Join(entries, "\n\n")
}

const (
	idHeader       = "ID"
	titleHeader    = "TITLE"
	locationHeader = "LOCATION"
)

// listTable lists the documents in a table for a terminal of the given width, or
// returns "" when there are none. It shortens titles and locations to fit, but
// rather exceeds the width than shows two locations the same.
func listTable(documents []document.Document, columns int) string {
	if len(documents) == 0 {
		return ""
	}

	var titles []string
	idWidth, titleWidth := len(idHeader), len(titleHeader)
	for _, d := range documents {
		title := escapeControls(d.Title())
		titles = append(titles, title)
		idWidth = max(idWidth, len(d.ID))
		titleWidth = max(titleWidth, displayWidth(title))
	}

	locations := shortLocations(documents)
	locationWidth := len(locationHeader)
	for _, location := range locations {
		locationWidth = max(locationWidth, displayWidth(location))
	}

	// Titles get half of the space, or more where the locations leave it.
	space := max(columns-idWidth-len("    "), 13)
	titleWidth = min(titleWidth, max(space/2, space-locationWidth), space-len(locationHeader))
	locations = fitLocations(locations, space-titleWidth)

	var table strings.Builder
	writeRow := func(id, title, location string) {
		title = clip(title, titleWidth)
		padding := strings.Repeat(" ", titleWidth-displayWidth(title))
		fmt.Fprintf(&table, "%-*s  %s%s  %s\n", idWidth, id, title, padding, location)
	}
	writeRow(idHeader, titleHeader, locationHeader)
	for i, d := range documents {
		writeRow(d.ID, titles[i], locations[i])
	}

	return strings.TrimSuffix(table.String(), "\n")
}

// shortLocations returns the folder and name of each document, with more of the
// folders above it where another document ends the same.
func shortLocations(documents []document.Document) []string {
	sharing := map[string]int{} // how many paths end with these last parts
	for _, d := range documents {
		for end := range pathEnds(d.Path) {
			sharing[end]++
		}
	}

	var locations []string
	for _, d := range documents {
		location := d.Path
		for end := range pathEnds(d.Path) {
			if sharing[end] == 1 && "/"+end != d.Path {
				location = "…/" + end
				break
			}
		}

		locations = append(locations, escapeControls(location))
	}

	return locations
}

// pathEnds yields the last two parts of path, then the last three, and so on.
func pathEnds(path string) func(yield func(string) bool) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")

	return func(yield func(string) bool) {
		for start := max(len(parts)-2, 0); start >= 0; start-- {
			if !yield(strings.Join(parts[start:], "/")) {
				return
			}
		}
	}
}

// fitLocations shortens locations to width. What makes one differ from another may
// be past that, so those that would look the same lose part of what they share,
// until all differ. When that cannot be done, it returns them whole.
func fitLocations(locations []string, width int) []string {
	paths := slices.Clone(locations)
	for {
		sameLabel := map[string][]int{}
		var labels []string
		for i, path := range paths {
			label := clip(path, width)
			labels = append(labels, label)
			sameLabel[label] = append(sameLabel[label], i)
		}
		if len(sameLabel) == len(paths) {
			return labels
		}

		// What only one group shares tells it from the other groups, so half of the
		// width keeps showing the start of that.
		sharedByAll := commonPrefix(paths)
		shortened := false
		for _, group := range sameLabel {
			if len(group) == 1 {
				continue
			}

			var members []string
			for _, i := range group {
				members = append(members, paths[i])
			}
			prefix := commonPrefix(members)
			replacement := "…" + clip(strings.TrimPrefix(prefix, sharedByAll), width/2)
			if utf8.RuneCountInString(replacement) >= utf8.RuneCountInString(prefix) {
				continue
			}

			for _, i := range group {
				paths[i] = replacement + strings.TrimPrefix(paths[i], prefix)
			}
			shortened = true
		}
		if !shortened {
			return locations
		}
	}
}

// commonPrefix returns the characters that all of texts start with.
func commonPrefix(texts []string) string {
	prefix := texts[0]
	for _, text := range texts[1:] {
		for !strings.HasPrefix(text, prefix) {
			_, size := utf8.DecodeLastRuneInString(prefix)
			prefix = prefix[:len(prefix)-size]
		}
	}

	return prefix
}

// clip shortens text to width columns, with "…" at the end when it is longer.
func clip(text string, width int) string {
	if displayWidth(text) <= width {
		return text
	}

	used := 0
	for i, char := range text {
		used += runeWidth(char)
		if used >= width {
			return text[:i] + "…"
		}
	}

	return text
}

// displayWidth returns how many columns of a terminal text takes.
func displayWidth(text string) int {
	total := 0
	for _, char := range text {
		total += runeWidth(char)
	}

	return total
}

func runeWidth(char rune) int {
	if unicode.In(char, unicode.Mn, unicode.Me, unicode.Cf) {
		return 0
	}

	switch width.LookupRune(char).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	default:
		return 1
	}
}

// escapeControls shows what could control the terminal or break the line, such as
// "\x1b" in a title.
func escapeControls(text string) string {
	var escaped strings.Builder
	for _, char := range text {
		if unicode.In(char, unicode.Cc, unicode.Zl, unicode.Zp) {
			escaped.WriteString(strings.Trim(strconv.QuoteRuneToASCII(char), "'"))
		} else {
			escaped.WriteRune(char)
		}
	}

	return escaped.String()
}
