package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// settings is the text of a config.toml, taken apart where its [[skills.config]]
// tables are.
type settings struct {
	text string
	// entries are those tables, each at the place in text with the same index.
	entries []map[string]any
	places  []place
	// rules are the entries for single skills, by the path of the skill and in the order
	// of the file.
	rules map[string][]rule
	// others is everything else.
	others map[string]any
}

// place is the part of a text from start to before end.
type place struct {
	start, end int
}

// rule is an entry that turns one skill on or off by the path of its SKILL.md.
type rule struct {
	// index is that of the entry.
	index   int
	enabled bool
	// namesBefore counts the entries above it that select skills by name. Of two
	// entries for a skill the last one wins, so it matters which of them a rule follows.
	namesBefore int
}

func readSettings(path string) (settings, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return settings{}, err
	}

	s, err := parseSettings(string(text))
	if err != nil {
		return settings{}, fmt.Errorf("%s: %w", path, err)
	}

	return s, nil
}

// parseSettings fails for text that is not TOML, and for an entry it does not
// understand, next to which a change could mean something else. It also fails for an
// inline list of skills, which Codex does not write, and replaces when it finds one.
func parseSettings(text string) (settings, error) {
	others := map[string]any{}
	if err := toml.Unmarshal([]byte(text), &others); err != nil {
		return settings{}, err
	}

	places, err := findEntries(text)
	if err != nil {
		return settings{}, err
	}

	skills, isTable := others["skills"].(map[string]any)
	list, isList := skills["config"].([]any)
	if others["skills"] != nil && !isTable || skills["config"] != nil && !isList || len(list) != len(places) {
		return settings{}, errors.New("expected skills.config to be written as [[skills.config]] tables")
	}

	var entries []map[string]any
	for _, entry := range list {
		entries = append(entries, entry.(map[string]any))
	}

	rules, err := findRules(entries)
	if err != nil {
		return settings{}, err
	}

	delete(skills, "config")
	if len(skills) == 0 {
		delete(others, "skills")
	}

	return settings{
		text:    text,
		entries: entries,
		places:  places,
		rules:   rules,
		others:  others,
	}, nil
}

// findEntries returns where the [[skills.config]] tables of text are: each from its
// header to the end of the line with its last value, and with one empty line above.
// It is all that depends on go-toml's unstable package.
func findEntries(text string) ([]place, error) {
	endOfLine := func(offset int) int {
		if length := strings.IndexByte(text[offset:], '\n'); length >= 0 {
			return offset + length + 1
		}

		return len(text)
	}

	var places []place
	inEntry := false
	parser := unstable.Parser{}
	parser.Reset([]byte(text))
	for parser.NextExpression() {
		expression := parser.Expression()
		switch expression.Kind {
		case unstable.KeyValue:
			if inEntry {
				value := expression.Raw
				places[len(places)-1].end = endOfLine(int(value.Offset + value.Length))
			}
		case unstable.Table, unstable.ArrayTable:
			var name []string
			var offset int
			for key := expression.Key(); key.Next(); {
				name = append(name, string(key.Node().Data))
				offset = int(key.Node().Raw.Offset)
			}

			inEntry = expression.Kind == unstable.ArrayTable && slices.Equal(name, []string{"skills", "config"})
			if inEntry {
				start := strings.LastIndexByte(text[:offset], '\n') + 1
				if strings.HasSuffix(text[:start], "\n\n") {
					start--
				}

				places = append(places, place{
					start: start,
					end:   endOfLine(offset),
				})
			}
		}
	}

	return places, parser.Error()
}

// findRules returns the rules among entries, as settings describes them.
func findRules(entries []map[string]any) (map[string][]rule, error) {
	rules := map[string][]rule{}
	names := 0
	for i, entry := range entries {
		if entry["name"] != nil {
			names++
			continue
		}

		path, hasPath := entry["path"].(string)
		enabled, hasEnabled := entry["enabled"].(bool)
		if !hasPath || !hasEnabled || len(entry) != 2 {
			return nil, errors.New("expected a skill path and boolean enabled in skills.config")
		}

		isSkill := filepath.IsAbs(path) && filepath.Base(path) == "SKILL.md"
		if !isSkill || slices.Contains(strings.Split(path, "/"), "..") {
			continue
		}

		path = filepath.Clean(path)
		rules[path] = append(rules[path], rule{
			index:       i,
			enabled:     enabled,
			namesBefore: names,
		})
	}

	return rules, nil
}

// edit returns the text of s with the changes of p. It leaves every other byte as it
// is, and fails when the result would not say just what p asks for.
func (s settings) edit(p plan) (string, error) {
	var text strings.Builder
	var entries []map[string]any
	written := 0
	for i, at := range s.places {
		text.WriteString(s.text[written:at.start])
		if !p.removed[i] {
			text.WriteString(s.text[at.start:at.end])
			entries = append(entries, s.entries[i])
		}
		written = at.end

		if len(p.added[i]) > 0 && !strings.HasSuffix(text.String(), "\n") {
			text.WriteString("\n")
		}
		for _, skill := range p.added[i] {
			// JSON writes a string as TOML does, but for a delete character, which the check
			// below refuses.
			path, err := json.Marshal(skill.path)
			if err != nil {
				return "", err
			}

			fmt.Fprintf(&text, "\n[[skills.config]]\npath = %s\nenabled = %t\n", path, skill.enabled)
			entries = append(entries, map[string]any{
				"path":    skill.path,
				"enabled": skill.enabled,
			})
		}
	}
	text.WriteString(s.text[written:])

	result, err := parseSettings(text.String())
	if err != nil {
		return "", fmt.Errorf("cannot write the changes: %w", err)
	}
	if !reflect.DeepEqual(result.entries, entries) || !reflect.DeepEqual(result.others, s.others) {
		return "", errors.New("cannot write the changes without changing other settings")
	}

	return result.text, nil
}
