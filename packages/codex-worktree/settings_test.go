package main

import (
	"reflect"
	"strings"
	"testing"
)

const (
	first  = "[[skills.config]]\npath = \"/a/x/SKILL.md\"\nenabled = false\n"
	second = "[[skills.config]]\npath = \"/b/x/SKILL.md\"\nenabled = true\n"
	added  = "\n[[skills.config]]\npath = \"/new/x/SKILL.md\"\nenabled = false\n"
)

func parse(t *testing.T, text string) settings {
	t.Helper()

	s, err := parseSettings(text)
	if err != nil {
		t.Fatalf("%v in:\n%s", err, text)
	}

	return s
}

func TestEdit(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		text   string
		remove []int
		add    map[int][]skill
		want   string
	}{
		"add below the first":   {first + "\n" + second, nil, addNew(0), first + added + "\n" + second},
		"add below the last":    {first + "\n" + second, nil, addNew(1), first + "\n" + second + added},
		"add in between":        {first + second, nil, addNew(0), first + added + second},
		"replace":               {first + "\n" + second, []int{1}, addNew(0), first + added},
		"remove the first":      {first + "\n" + second, []int{0}, nil, "\n" + second},
		"remove the last":       {first + "\n" + second, []int{1}, nil, first},
		"remove all":            {first + "\n" + second, []int{0, 1}, nil, ""},
		"no final newline":      {strings.TrimSuffix(first, "\n"), nil, addNew(0), first + added},
		"no newline, no change": {second + "\n" + strings.TrimSuffix(first, "\n"), []int{0}, nil, "\n" + strings.TrimSuffix(first, "\n")},
		"Windows newlines":      {"a = 1\r\n" + strings.ReplaceAll(first, "\n", "\r\n") + "\r\n[b]\r\n", nil, addNew(0), "a = 1\r\n" + strings.ReplaceAll(first, "\n", "\r\n") + added + "\r\n[b]\r\n"},
		"comments": {
			"# all\n\n# one\n[[ skills . config ]] # header\n# above\npath = '/a/x/SKILL.md' # path\nenabled=false # off\n\n# two\n" + second + "# end\n",
			nil,
			addNew(0),
			"# all\n\n# one\n[[ skills . config ]] # header\n# above\npath = '/a/x/SKILL.md' # path\nenabled=false # off\n" + added + "\n# two\n" + second + "# end\n",
		},
		"other tables": {
			"model = \"m\"\n[projects.\"/a\"]\ntrust_level = \"trusted\"\n" + first + "[other]\npath = \"/a/x/SKILL.md\"\n",
			[]int{0},
			nil,
			"model = \"m\"\n[projects.\"/a\"]\ntrust_level = \"trusted\"\n[other]\npath = \"/a/x/SKILL.md\"\n",
		},
		"other tables in between": {
			first + "\n[other]\na = 1\n\n" + second + "\n[more]\nb = 2\n",
			[]int{1},
			addNew(0),
			first + added + "\n[other]\na = 1\n\n[more]\nb = 2\n",
		},
		"a string that looks like an entry": {
			"note = \"\"\"\n" + strings.ReplaceAll(first, `"`, `'`) + "\"\"\"\n" + first,
			[]int{0},
			nil,
			"note = \"\"\"\n" + strings.ReplaceAll(first, `"`, `'`) + "\"\"\"\n",
		},
		"a value of several lines": {
			"[[skills.config]]\nname = \"n\"\ntags = [\n  \"a\", # ]\n]\n" + first,
			nil,
			addNew(1),
			"[[skills.config]]\nname = \"n\"\ntags = [\n  \"a\", # ]\n]\n" + first + added,
		},
		"a quoted key": {strings.Replace(first, "config", `"config"`, 1), nil, addNew(0), strings.Replace(first, "config", `"config"`, 1) + added},
		"special characters": {
			first,
			nil,
			map[int][]skill{0: {{"/é \"q\" \\b\t\x01/SKILL.md", true}}},
			first + "\n[[skills.config]]\npath = \"/é \\\"q\\\" \\\\b\\t\\u0001/SKILL.md\"\nenabled = true\n",
		},
	} {
		p := newPlan()
		for _, index := range tt.remove {
			p.removed[index] = true
		}
		p.added = tt.add

		got, err := parse(t, tt.text).edit(p)
		if got != tt.want || err != nil {
			t.Errorf("%s: got %v and\n%s\nwant\n%s", name, err, got, tt.want)
		}
	}
}

func addNew(index int) map[int][]skill {
	return map[int][]skill{index: {{"/new/x/SKILL.md", false}}}
}

// Removing what was added gives back the original file.
func TestEditCanBeUndone(t *testing.T) {
	t.Parallel()

	for _, text := range []string{
		first,
		first + second,
		first + "\n" + second,
		first + "\n\n\n" + second,
		first + "# below\n\n# above\n" + second + "[other]\n",
	} {
		p := newPlan()
		p.added = map[int][]skill{0: {{"/new/x/SKILL.md", false}, {"/new/y/SKILL.md", true}}}
		changed, err := parse(t, text).edit(p)
		if err != nil {
			t.Fatal(err)
		}

		undo := newPlan()
		undo.removed = map[int]bool{1: true, 2: true}
		got, err := parse(t, changed).edit(undo)
		if got != text || err != nil {
			t.Errorf("got %v and\n%s\nwant\n%s", err, got, text)
		}
	}
}

// TOML has no way to say the second path, and JSON writes the first as TOML does not.
func TestEditRefusesWhatItCannotWrite(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/\x7f/SKILL.md", "/\xff/SKILL.md"} {
		p := newPlan()
		p.added = map[int][]skill{0: {{path, true}}}
		if got, err := parse(t, first).edit(p); err == nil || got != "" {
			t.Errorf("%q: got %q, %v", path, got, err)
		}
	}
}

// Should the places ever be wrong, nothing else may be lost.
func TestEditRefusesToChangeOtherSettings(t *testing.T) {
	t.Parallel()

	s := parse(t, first+"[other]\na = 1\n")
	s.places[0].end = len(s.text)
	p := newPlan()
	p.removed[0] = true
	if got, err := s.edit(p); err == nil || got != "" {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestRules(t *testing.T) {
	t.Parallel()

	const named = "[[skills.config]]\nname = \"n\"\nenabled = false\n"
	got := parse(t, first+named+second+strings.Replace(first, "/a/x", "/a//./x", 1)+
		"[[skills.config]]\npath = \"relative/SKILL.md\"\nenabled = true\n"+
		"[[skills.config]]\npath = \"/a/../x/SKILL.md\"\nenabled = true\n"+
		"[[skills.config]]\npath = \"/a/x\"\nenabled = true\n").rules
	want := map[string][]rule{
		"/a/x/SKILL.md": {{0, false, 0}, {3, false, 1}},
		"/b/x/SKILL.md": {{2, true, 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v; want %v", got, want)
	}

	for _, text := range []string{"", "[skills]\n", "[skills]\nother = 1\nconfig = []\n", named} {
		if got := parse(t, text).rules; len(got) > 0 {
			t.Errorf("%q: got %v", text, got)
		}
	}
}

func TestParseSettingsRefuses(t *testing.T) {
	t.Parallel()

	const tables = "expected skills.config to be written as [[skills.config]] tables"
	const pathAndEnabled = "expected a skill path and boolean enabled in skills.config"
	for text, want := range map[string]string{
		"skills = 1\n":                 "tables",
		"[skills]\nconfig = \"all\"\n": tables,
		"[skills.config]\npath = \"/a/SKILL.md\"\nenabled = true\n":          tables,
		"[skills]\nconfig = [{ path = \"/a/SKILL.md\", enabled = false }]\n": tables,
		"skills.config = [{ path = \"/a/SKILL.md\", enabled = false }]\n":    tables,
		"[[skills.config]]\n":                               pathAndEnabled,
		"[[skills.config]]\npath = \"/a/SKILL.md\"\n":       pathAndEnabled,
		strings.Replace(first, "false", "\"false\"", 1):     pathAndEnabled,
		strings.Replace(first, "\"/a/x/SKILL.md\"", "1", 1): pathAndEnabled,
		first + "scope = \"user\"\n":                        pathAndEnabled,
		first + "[skills.config.more]\n":                    pathAndEnabled,
		first + "enabled = true\n":                          "enabled",
		"a = \n":                                            "toml: ",
		"a = \"\xff\"\n":                                    "toml: ",
	} {
		if _, err := parseSettings(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v; want %q", text, err, want)
		}
	}
}
