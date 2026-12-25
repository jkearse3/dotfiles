package comment

import "testing"

func TestComposePrompt(t *testing.T) {
	t.Parallel()

	five, nine := 5, 9
	comments := []Comment{
		{
			Passage: Passage{Quote: " loopback address\n", Prefix: "the", Suffix: "only."},
			Body:    "Name the interface.",
			Status:  StatusOpen,
		},
		{
			Passage: Passage{Quote: "Plan"},
			Body:    "Already fine.",
			Status:  StatusResolved,
		},
		{
			Passage: Passage{Quote: "It never listens\nelsewhere.", LineHint: &five},
			Body:    "\nSay how this is enforced.  \n\nA test, maybe?\n",
			Status:  StatusOpen,
		},
		{
			Passage: Passage{Quote: "gone"},
			Body:    "Bring it back.",
			Status:  StatusOpen,
		},
		{
			Passage: Passage{Quote: "loopback address", Prefix: "The client dials the ", LineHint: &nine},
			Body:    "Which one?",
			Status:  StatusOpen,
		},
	}
	source := "# Plan\n\nThe server binds the loopback address\nonly.\n\nIt **never** listens\nelsewhere.\n"

	want := "Review comments on `/repo/docs/plan.md`, each quoting the passage it is about:\n" + `
1. Line 3:
   > loopback address
   Name the interface.

2. Near line 5:
   > It never listens
   > elsewhere.
   Say how this is enforced.

   A test, maybe?

3. Location unknown:
   > gone
   Bring it back.

4. Near line 9:
   > loopback address
   Which one?
`
	if got := composePrompt("/repo/docs/plan.md", source, comments); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	if got := composePrompt("/repo/docs/plan.md", source, comments[1:2]); got != "" {
		t.Errorf("got %q for a resolved comment", got)
	}
}
