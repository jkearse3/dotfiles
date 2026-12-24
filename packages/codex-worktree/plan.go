package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// plan is how to change the entries of skills.config, by their index.
type plan struct {
	removed map[int]bool
	// added are the skills to write an entry for below the one with that index.
	added map[int][]skill
	// messages tell the user of each change, and of each that was decided against.
	messages []string
}

// skill is the absolute path of a SKILL.md and whether Codex uses it.
type skill struct {
	path    string
	enabled bool
}

func newPlan() plan {
	return plan{
		removed: map[int]bool{},
		added:   map[int][]skill{},
	}
}

func (p *plan) say(format string, args ...any) {
	p.messages = append(p.messages, fmt.Sprintf(format, args...))
}

// sync plans to give each of targets, which are linked worktrees, the rules of the
// primary checkout and no others, and notes in copied what it copies. The primary
// checkout is the first of worktrees, which are all of the repository's.
func (p *plan) sync(worktrees, targets []string, rules map[string][]rule, copied history) {
	// A worktree can be inside another. One that was removed still owns its rules until
	// prune ran.
	owners := map[string]bool{}
	for _, root := range slices.Concat(worktrees, slices.Collect(maps.Keys(copied))) {
		owners[root] = true
	}

	primary := worktrees[0]
	owned := rulesByOwner(rules, owners)
	for _, root := range targets {
		paths := slices.Concat(slices.Collect(maps.Keys(owned[primary])), slices.Collect(maps.Keys(owned[root])))
		slices.Sort(paths)

		for _, path := range slices.Compact(paths) {
			source, destination := filepath.Join(primary, path), filepath.Join(root, path)
			if closest(destination, owners) != root {
				continue
			}

			wanted, existing := owned[primary][path], owned[root][path]
			if len(wanted) == 0 {
				p.remove(existing)
				p.say("Codex config: remove skill override %s", destination)
				delete(copied[root], path)
				continue
			}

			// The worktree need not have the skill yet, as a new one can start empty.
			if !isFile(source) {
				p.say("Codex config: skip missing source skill %s", source)
				continue
			}

			winner := wanted[len(wanted)-1]
			if len(existing) == 1 && existing[0].enabled == winner.enabled && existing[0].namesBefore == winner.namesBefore {
				continue
			}

			p.remove(existing)
			p.added[winner.index] = append(p.added[winner.index], skill{
				path:    destination,
				enabled: winner.enabled,
			})
			if copied[root] == nil {
				copied[root] = map[string]bool{}
			}
			copied[root][path] = winner.enabled

			action := "ignore"
			if winner.enabled {
				action = "enable"
			}
			p.say("Codex config: %s skill %s", action, destination)
		}
	}
}

func (p *plan) remove(rules []rule) {
	for _, r := range rules {
		p.removed[r.index] = true
	}
}

// rulesByOwner returns the rules for skills in each of owners, by the path in it.
func rulesByOwner(rules map[string][]rule, owners map[string]bool) map[string]map[string][]rule {
	owned := map[string]map[string][]rule{}
	for path, matches := range rules {
		root := closest(path, owners)
		if owned[root] == nil {
			owned[root] = map[string][]rule{}
		}
		owned[root][strings.TrimPrefix(path, root+"/")] = matches
	}

	return owned
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// closest returns the innermost directory above path that is one of dirs, or "".
func closest(path string, dirs map[string]bool) string {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if dirs[dir] {
			return dir
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// prune plans to remove the rules in copied of worktrees that neither Git nor the
// disk has any more, and forgets them. It keeps a rule that was changed since.
func (p *plan) prune(worktrees []string, rules map[string][]rule, copied history) error {
	for _, root := range slices.Sorted(maps.Keys(copied)) {
		if slices.Contains(worktrees, root) {
			continue
		}

		_, err := os.Lstat(root)
		if err == nil {
			p.say("keep existing directory %s", root)
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}

		for _, path := range slices.Sorted(maps.Keys(copied[root])) {
			destination := filepath.Join(root, path)
			matches := rules[destination]
			if len(matches) > 1 || len(matches) == 1 && matches[0].enabled != copied[root][path] {
				p.say("keep edited override %s", destination)
				continue
			}

			if len(matches) == 1 {
				p.remove(matches)
				p.say("prune %s", destination)
			}
			delete(copied[root], path)
		}

		if len(copied[root]) == 0 {
			delete(copied, root)
		}
	}

	return nil
}
