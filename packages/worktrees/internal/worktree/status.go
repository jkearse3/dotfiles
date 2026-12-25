package worktree

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Trunk is the revision that a new worktree starts on, and a reset one moves to.
const Trunk = "trunk()"

// Status is the state of a worktree.
type Status struct {
	// IsFree tells whether the worktree holds no task: its working copy is on trunk(),
	// with no change and no description.
	IsFree bool
	// Task is what it is for: its newest bookmark, or else its newest description, or ""
	// without either.
	Task string
	// Unsaved are the revisions that no bookmark keeps, the newest first. Without the
	// worktree nothing would lead to them.
	Unsaved []Revision
}

// Revision is a revision of a worktree that is not in trunk().
type Revision struct {
	// ChangeID is short, but only this revision has it.
	ChangeID string
	// Summary is the first line of its description.
	Summary string
	// Bookmarks are those at the revision.
	Bookmarks []string
	// IsKept tells whether a bookmark is at the revision or one that descends from it.
	IsKept  bool
	IsEmpty bool
	// IsBlank tells whether it is a working copy with no change and no description, which
	// jj abandons by itself.
	IsBlank bool
}

// ReadStatus returns the state of w. jj first takes a snapshot of its working copy, so
// that edits count.
func ReadStatus(w Worktree) (Status, error) {
	output, err := jjIn(w, "log", "--no-graph", "-r", Trunk+"..@", "-T", revisionTemplate)
	if err != nil {
		return Status{}, err
	}

	var revisions []Revision
	for line := range strings.Lines(output) {
		var r Revision
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return Status{}, fmt.Errorf("%s: jj log printed %q: %w", w.Label(), line, err)
		}

		revisions = append(revisions, r)
	}

	return statusOf(revisions), nil
}

// revisionTemplate has jj print a revision as a line of JSON.
const revisionTemplate = `"{" ++ join(",",
	'"ChangeID":' ++ json(stringify(change_id.shortest(8))),
	'"Summary":' ++ json(description.first_line()),
	'"Bookmarks":[' ++ local_bookmarks.map(|b| json(b.name())).join(",") ++ "]",
	'"IsKept":' ++ json(self.contained_in("::bookmarks()")),
	'"IsEmpty":' ++ json(empty),
	'"IsBlank":' ++ json(current_working_copy && empty && !description),
) ++ "}\n"`

// statusOf returns the state of a worktree with the revisions, the newest first.
func statusOf(revisions []Revision) Status {
	var status Status
	status.IsFree = !slices.ContainsFunc(revisions, func(r Revision) bool { return !r.IsBlank })

	for _, r := range revisions {
		if !r.IsKept && !r.IsBlank {
			status.Unsaved = append(status.Unsaved, r)
		}
	}

	i := slices.IndexFunc(revisions, func(r Revision) bool { return len(r.Bookmarks) > 0 })
	if i >= 0 {
		status.Task = revisions[i].Bookmarks[0]
		return status
	}

	i = slices.IndexFunc(revisions, func(r Revision) bool { return r.Summary != "" })
	if i >= 0 {
		status.Task = revisions[i].Summary
	}

	return status
}

// CommitID returns the ID of the one commit that the revset names in the checkout of w.
func CommitID(w Worktree, revset string) (string, error) {
	output, err := jjIn(w, "log", "--no-graph", "-r", revset, "-T", `commit_id ++ "\n"`)
	if err != nil {
		return "", err
	}

	ids := strings.Fields(output)
	if len(ids) != 1 {
		return "", fmt.Errorf("%s must resolve to one revision", revset)
	}

	return ids[0], nil
}

// StartOn moves the working copy of w to a new change on revision. jj abandons the old
// one if it is blank.
func StartOn(w Worktree, revision string) error {
	_, err := jjIn(w, "new", revision)
	return err
}
