package surface_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// listed is a driver that has only surfaces, by the label of their worktree.
type listed struct {
	surface.Driver
	surfaces map[string][]surface.Surface
	err      error
}

func (l listed) Surfaces([]worktree.Worktree) (map[string][]surface.Surface, error) {
	return l.surfaces, l.err
}

func TestOpenInSeveralApps(t *testing.T) {
	t.Parallel()

	first, second, third := surface.Surface{ID: "1"}, surface.Surface{ID: "2"}, surface.Surface{ID: "3"}
	rex := &surface.App{ID: "rex", Name: "Rex", Noun: "session", Driver: listed{surfaces: map[string][]surface.Surface{"r/a": {first, second}, "r/b": {third}}}}
	tabs := &surface.App{ID: "tabs", Name: "Tabs", Noun: "tab", Driver: listed{surfaces: map[string][]surface.Surface{"r/a": {first}}}}
	down := &surface.App{ID: "down", Name: "Down", Noun: "window", Driver: listed{err: surface.Errorf("no server")}}
	a := worktree.Worktree{Repository: "r", Name: "a"}

	open, err := surface.OpenIn(a, []*surface.App{tabs, rex})
	want := []surface.Open{{App: tabs, Surface: first}, {App: rex, Surface: first}, {App: rex, Surface: second}}
	if !reflect.DeepEqual(open, want) || err != nil {
		t.Errorf("got %+v, %v; want %+v", open, err, want)
	}
	if got := surface.Count(open); got != "1 Tabs tab and 2 Rex sessions" {
		t.Errorf("got %s", got)
	}
	if open, err := surface.OpenIn(a, []*surface.App{rex, down}); open != nil || err == nil {
		t.Errorf("an app that fails: got %+v, %v", open, err)
	}

	byLabel, failures := surface.OpenByLabel(nil, []*surface.App{down, tabs, rex})
	wantByLabel := map[string][]surface.Open{"r/a": want, "r/b": {{App: rex, Surface: third}}}
	if !reflect.DeepEqual(byLabel, wantByLabel) {
		t.Errorf("got %+v; want %+v", byLabel, wantByLabel)
	}
	if len(failures) != 1 || failures[0].App != down || failures[0].Error() != "Down windows unknown: no server" {
		t.Errorf("got %+v", failures)
	}
}

func TestCheckLabel(t *testing.T) {
	t.Parallel()

	apps := []*surface.App{
		{Name: "Any", Noun: "tab"},
		{Name: "Long", Noun: "tab", MaxLabelBytes: 12},
		{Name: "Short", Noun: "tab", MaxLabelBytes: 10},
	}
	for label, want := range map[string]string{
		strings.Repeat("a", 10): "",
		"r/" + "éééé":           "",
		"r/" + "éééé" + "a":     "r/éééé" + "a is 11 bytes; Short tab labels hold at most 10",
		strings.Repeat("a", 20): strings.Repeat("a", 20) + " is 20 bytes; Short tab labels hold at most 10",
	} {
		failure := surface.CheckLabel(label, apps)
		if (failure == nil) != (want == "") || failure != nil && failure.Error() != want {
			t.Errorf("%s: got %v; want %s", label, failure, want)
		}
		if failure != nil && failure.Room("é/") != 7 {
			t.Errorf("%s: got room for %d bytes", label, failure.Room("é/"))
		}
	}
}
