// Package revset writes jj's revsets and reads what they select.
package revset

import (
	"errors"
	"strings"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

// Exact returns the string pattern that only name matches, as jj takes it for the names of
// bookmarks and remotes.
func Exact(name string) string { return "exact:" + Symbol(name) }

// Symbol returns name in quotes, as jj takes it for the name of a new bookmark. Without
// them jj refuses some names, such as fix/#12.
func Symbol(name string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
}

// Bookmark returns the revset with the revision of the local bookmark name.
func Bookmark(name string) string {
	return "bookmarks(" + Exact(name) + ")"
}

// RemoteBookmark returns the revset with the revision of the bookmark name on remote.
func RemoteBookmark(name, remote string) string {
	return "remote_bookmarks(" + Exact(name) + ", " + Exact(remote) + ")"
}

// Each returns field, which is a template, for each revision in revset, in the order of jj
// log. Options are more options for that.
func Each(dir, revset, field string, options ...string) ([]string, error) {
	args := append([]string{"log", "--no-graph", "-r", revset, "-T", field + ` ++ "\n"`}, options...)
	output, err := jj.Run(dir, args...)
	if err != nil {
		return nil, err
	}

	return strings.FieldsFunc(output, func(r rune) bool { return r == '\n' }), nil
}

// One returns field for the only revision in revset, and the error is ErrNotOne when there
// is none or more than one.
func One(dir, revset, field string, options ...string) (string, error) {
	values, err := Each(dir, revset, field, options...)
	if err != nil {
		return "", err
	}
	if len(values) != 1 {
		return "", ErrNotOne
	}

	return values[0], nil
}

// ErrNotOne is the error of One for a revset without exactly one revision.
var ErrNotOne = errors.New("not one revision")

// IsEmpty tells whether revset has no revision. Options are as for Each.
func IsEmpty(dir, revset string, options ...string) (bool, error) {
	revisions, err := Each(dir, revset, "commit_id", options...)
	return len(revisions) == 0, err
}
