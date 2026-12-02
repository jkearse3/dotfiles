package worktree

import (
	"fmt"
	"strings"
)

// Revision is one revision between trunk() and a worktree's working copy.
type Revision struct {
	ChangeID      string
	IsWorkingCopy bool
	IsEmpty       bool
	IsDescribed   bool
	// IsBookmarked is whether a local bookmark points at this revision or one
	// of its descendants.
	IsBookmarked bool
	Bookmarks    []string
	Summary      string
}

// isPlaceholder reports whether the revision is an empty, undescribed
// working copy, which holds nothing.
func (r Revision) isPlaceholder() bool {
	return r.IsWorkingCopy && r.IsEmpty && !r.IsDescribed
}

// Status is a worktree's revisions from trunk() to its working copy, newest
// first; empty when the working copy is itself in trunk().
type Status struct {
	Revisions []Revision
}

// IsFree reports whether the worktree holds no task: at most an empty,
// undescribed working copy on trunk().
func (s Status) IsFree() bool {
	for _, revision := range s.Revisions {
		if !revision.isPlaceholder() {
			return false
		}
	}
	return true
}

// Unsaved returns the revisions resetting the worktree could orphan: those
// not in trunk() and under no bookmark. An empty, undescribed working copy
// holds nothing, so it never counts.
func (s Status) Unsaved() []Revision {
	var unsaved []Revision
	for _, revision := range s.Revisions {
		if !revision.IsBookmarked && !revision.isPlaceholder() {
			unsaved = append(unsaved, revision)
		}
	}
	return unsaved
}

// Task returns what the worktree is working on: its newest bookmark, else
// its newest description's first line, else empty.
func (s Status) Task() string {
	for _, revision := range s.Revisions {
		if len(revision.Bookmarks) > 0 {
			return revision.Bookmarks[0]
		}
	}
	for _, revision := range s.Revisions {
		if revision.Summary != "" {
			return revision.Summary
		}
	}
	return ""
}

// One record per revision, fields split by the ASCII unit separator and
// records by the record separator, so a description's first line cannot
// break them.
const (
	statusField  = "\x1f"
	statusRecord = "\x1e"
)

const statusTemplate = `change_id.shortest(8) ++ "\x1f"` +
	` ++ if(current_working_copy, "1", "0") ++ "\x1f"` +
	` ++ if(empty, "1", "0") ++ "\x1f"` +
	` ++ if(description, "1", "0") ++ "\x1f"` +
	` ++ if(self.contained_in("::bookmarks()"), "1", "0") ++ "\x1f"` +
	` ++ local_bookmarks.map(|b| b.name()).join(",") ++ "\x1f"` +
	` ++ description.first_line() ++ "\x1e"`

// ReadStatus returns WORKTREE's state, first snapshotting its working copy so
// unrecorded edits count. It fails with jj's message when jj fails, such as
// for a stale working copy.
func ReadStatus(worktree Worktree) (Status, error) {
	output, err := jj(worktree, "log", "--no-graph", "-r", Trunk+"..@", "-T", statusTemplate)
	if err != nil {
		return Status{}, err
	}

	records := strings.Split(output, statusRecord)
	var status Status
	for _, record := range records[:len(records)-1] {
		fields := strings.Split(record, statusField)
		if len(fields) != 7 {
			return Status{}, fmt.Errorf("%s: jj log printed an unexpected record %q", worktree.Label, record)
		}
		var bookmarks []string
		for name := range strings.SplitSeq(fields[5], ",") {
			if name != "" {
				bookmarks = append(bookmarks, name)
			}
		}
		status.Revisions = append(status.Revisions, Revision{
			ChangeID:      fields[0],
			IsWorkingCopy: fields[1] == "1",
			IsEmpty:       fields[2] == "1",
			IsDescribed:   fields[3] == "1",
			IsBookmarked:  fields[4] == "1",
			Bookmarks:     bookmarks,
			Summary:       fields[6],
		})
	}
	return status, nil
}
