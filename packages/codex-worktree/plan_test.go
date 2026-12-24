package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

// checkouts returns the paths of a primary checkout with the skill x, and of a linked
// worktree beside it.
func checkouts(t *testing.T) (primary, linked string) {
	t.Helper()

	dir := t.TempDir()
	clitest.WriteFile(t, filepath.Join(dir, "main/x/SKILL.md"), "")

	return filepath.Join(dir, "main"), filepath.Join(dir, "linked")
}

func TestSync(t *testing.T) {
	t.Parallel()

	primary, linked := checkouts(t)
	source, destination := primary+"/x/SKILL.md", linked+"/x/SKILL.md"
	ignore := "Codex config: ignore skill " + destination
	enable := "Codex config: enable skill " + destination

	for name, tt := range map[string]struct {
		rules    map[string][]rule
		removed  []int
		added    map[int][]skill
		copied   map[string]bool
		messages []string
	}{
		"no rules":       {},
		"a new rule":     {map[string][]rule{source: {{0, false, 0}}}, nil, map[int][]skill{0: {{destination, false}}}, map[string]bool{"x/SKILL.md": false}, []string{ignore}},
		"the same rule":  {map[string][]rule{source: {{0, false, 0}}, destination: {{1, false, 0}}}, nil, nil, nil, nil},
		"another value":  {map[string][]rule{source: {{1, true, 0}}, destination: {{0, false, 0}}}, []int{0}, map[int][]skill{1: {{destination, true}}}, map[string]bool{"x/SKILL.md": true}, []string{enable}},
		"across a name":  {map[string][]rule{source: {{0, false, 0}}, destination: {{2, false, 1}}}, []int{2}, map[int][]skill{0: {{destination, false}}}, map[string]bool{"x/SKILL.md": false}, []string{ignore}},
		"twice":          {map[string][]rule{source: {{0, false, 0}}, destination: {{1, false, 0}, {2, false, 0}}}, []int{1, 2}, map[int][]skill{0: {{destination, false}}}, map[string]bool{"x/SKILL.md": false}, []string{ignore}},
		"the last wins":  {map[string][]rule{source: {{0, false, 0}, {1, true, 0}}}, nil, map[int][]skill{1: {{destination, true}}}, map[string]bool{"x/SKILL.md": true}, []string{enable}},
		"none to copy":   {map[string][]rule{destination: {{0, true, 0}, {1, false, 0}}}, []int{0, 1}, nil, nil, []string{"Codex config: remove skill override " + destination}},
		"missing source": {map[string][]rule{primary + "/y/SKILL.md": {{0, false, 0}}, linked + "/y/SKILL.md": {{1, true, 0}}}, nil, nil, nil, []string{"Codex config: skip missing source skill " + primary + "/y/SKILL.md"}},
		"elsewhere":      {map[string][]rule{linked + "2/x/SKILL.md": {{0, false, 0}}, "/x/SKILL.md": {{1, false, 0}}}, nil, nil, nil, nil},
	} {
		p, copied := newPlan(), history{}
		p.sync([]string{primary, linked}, []string{linked}, tt.rules, copied)

		checkPlan(t, name, p, tt.removed, tt.added, tt.messages)
		if !reflect.DeepEqual(copied[linked], tt.copied) {
			t.Errorf("%s: noted %v; want %v", name, copied, tt.copied)
		}
	}
}

func checkPlan(t *testing.T, name string, got plan, removed []int, added map[int][]skill, messages []string) {
	t.Helper()

	want := newPlan()
	want.messages = messages
	for _, index := range removed {
		want.removed[index] = true
	}
	if added != nil {
		want.added = added
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %+v; want %+v", name, got, want)
	}
}

// Rules in a worktree inside another belong to the inner one, also once it is removed
// and only the history knows it.
func TestSyncLeavesNestedWorktreesAlone(t *testing.T) {
	t.Parallel()

	primary, linked := checkouts(t)
	clitest.WriteFile(t, primary+"/nested/x/SKILL.md", "")
	rules := map[string][]rule{
		primary + "/nested/x/SKILL.md": {{0, false, 0}},
		linked + "/nested/x/SKILL.md":  {{1, true, 0}},
	}

	for name, tt := range map[string]struct {
		worktrees []string
		copied    history
	}{
		"both exist":        {[]string{primary, linked, primary + "/nested", linked + "/nested"}, history{}},
		"both were removed": {[]string{primary, linked}, history{primary + "/nested": {}, linked + "/nested": {}}},
	} {
		p := newPlan()
		p.sync(tt.worktrees, []string{linked}, rules, tt.copied)
		checkPlan(t, name, p, nil, nil, nil)
	}

	p := newPlan()
	p.sync([]string{primary, linked, linked + "/nested"}, []string{linked}, rules, history{})
	checkPlan(t, "a skill where the other has a worktree", p, nil, nil, nil)
}

func TestSyncForgetsWhatItRemoves(t *testing.T) {
	t.Parallel()

	primary, linked := checkouts(t)
	copied := history{linked: {"x/SKILL.md": true, "y/SKILL.md": true}}
	p := newPlan()
	p.sync([]string{primary, linked}, []string{linked}, map[string][]rule{linked + "/x/SKILL.md": {{0, true, 0}}}, copied)

	if want := (history{linked: {"y/SKILL.md": true}}); !reflect.DeepEqual(copied, want) {
		t.Errorf("got %v; want %v", copied, want)
	}
}

func TestSyncGoesInOrder(t *testing.T) {
	t.Parallel()

	primary, linked := checkouts(t)
	rules := map[string][]rule{}
	var want []string
	for i, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		rules[linked+"/"+name+"/SKILL.md"] = []rule{{i, true, 0}}
		want = append(want, "Codex config: remove skill override "+linked+"/"+name+"/SKILL.md")
	}

	p := newPlan()
	p.sync([]string{primary, linked}, []string{linked}, rules, history{})
	if !slices.Equal(p.messages, want) {
		t.Errorf("got %q; want %q", p.messages, want)
	}
}

func TestPrune(t *testing.T) {
	t.Parallel()

	primary, gone := checkouts(t)
	path := gone + "/x/SKILL.md"
	for name, tt := range map[string]struct {
		rules    []rule
		removed  []int
		left     history
		messages []string
	}{
		"as it was copied":  {[]rule{{3, false, 1}}, []int{3}, history{}, []string{"prune " + path}},
		"removed since":     {nil, nil, history{}, nil},
		"changed since":     {[]rule{{3, true, 1}}, nil, history{gone: {"x/SKILL.md": false}}, []string{"keep edited override " + path}},
		"another was added": {[]rule{{3, false, 1}, {4, false, 1}}, nil, history{gone: {"x/SKILL.md": false}}, []string{"keep edited override " + path}},
	} {
		p, copied := newPlan(), history{gone: {"x/SKILL.md": false}}
		if err := p.prune([]string{primary}, map[string][]rule{path: tt.rules}, copied); err != nil {
			t.Fatal(err)
		}

		checkPlan(t, name, p, tt.removed, nil, tt.messages)
		if !reflect.DeepEqual(copied, tt.left) {
			t.Errorf("%s: noted %v; want %v", name, copied, tt.left)
		}
	}
}

func TestPruneKeepsWhatMayStillBeUsed(t *testing.T) {
	t.Parallel()

	primary, linked := checkouts(t)
	rules := map[string][]rule{linked + "/x/SKILL.md": {{0, false, 0}}}
	copied := history{linked: {"x/SKILL.md": false}}

	p := newPlan()
	if err := p.prune([]string{primary, linked}, rules, copied); err != nil {
		t.Fatal(err)
	}
	checkPlan(t, "Git lists it", p, nil, nil, nil)

	if err := os.Symlink("missing", linked); err != nil {
		t.Fatal(err)
	}
	if err := p.prune([]string{primary}, rules, copied); err != nil {
		t.Fatal(err)
	}
	checkPlan(t, "something is there", p, nil, nil, []string{"keep existing directory " + linked})

	under := primary + "/x/SKILL.md/linked"
	if err := p.prune([]string{primary}, rules, history{under: {}}); err == nil {
		t.Error("it did not notice that it cannot tell whether a worktree is gone")
	}
	if len(copied[linked]) != 1 {
		t.Errorf("noted %v", copied)
	}
}

func TestClosest(t *testing.T) {
	t.Parallel()

	dirs := map[string]bool{"/a": true, "/a/b": true}
	for path, want := range map[string]string{
		"/a/SKILL.md":     "/a",
		"/a/b/c/SKILL.md": "/a/b",
		"/a/b2/SKILL.md":  "/a",
		"/a/b":            "/a",
		"/ab/SKILL.md":    "",
	} {
		if got := closest(path, dirs); got != want {
			t.Errorf("%s: got %q; want %q", path, got, want)
		}
	}
}

func TestIsFile(t *testing.T) {
	t.Parallel()

	primary, linked := checkouts(t)
	got := []bool{isFile(primary + "/x/SKILL.md"), isFile(primary + "/x"), isFile(linked)}
	if want := []bool{true, false, false}; !slices.Equal(got, want) {
		t.Errorf("got %v; want %v", got, want)
	}
}
