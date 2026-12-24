package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// history is what sync copied: for each worktree, the path of each skill in it and
// whether the copy enables it. It is kept as JSON.
type history map[string]map[string]bool

// history returns the path of the history of the repository with the primary
// checkout primary. Each config has its own.
func (f files) history(primary string) (string, error) {
	config, err := filepath.EvalSymlinks(f.config)
	if err != nil {
		return "", err
	}

	return filepath.Join(f.state, fmt.Sprintf("%x.json", sha256.Sum256([]byte(config+"\x00"+primary)))), nil
}

// readHistory returns the history at path, which is empty when there is none.
func readHistory(path string) (history, error) {
	content, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return history{}, nil
	}
	if err != nil {
		return nil, err
	}

	var h history
	if err := json.Unmarshal(content, &h); err != nil {
		return nil, fmt.Errorf("invalid history: %s: %w", path, err)
	}
	if h == nil {
		return nil, fmt.Errorf("invalid history: %s", path)
	}

	for root, copies := range h {
		if !filepath.IsAbs(root) || copies == nil {
			return nil, fmt.Errorf("invalid worktree in %s: %s", path, root)
		}

		for skill := range copies {
			isInside := !filepath.IsAbs(skill) && !slices.Contains(strings.Split(skill, "/"), "..")
			if !isInside || filepath.Base(skill) != "SKILL.md" {
				return nil, fmt.Errorf("invalid skill in %s: %s", path, skill)
			}
		}
	}

	return h, nil
}

// encode returns the content of the file that readHistory reads.
func (h history) encode() []byte {
	content, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		panic(err) // Strings and booleans always have a JSON form.
	}

	return append(content, '\n')
}
