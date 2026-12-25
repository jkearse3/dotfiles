package command_test

import "testing"

func TestFormat(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	d.addStack(t, "one")
	d.repo.Run(t, "describe", "one", "-m", "fix: it\n\nA line\nand another.")

	d.print(t, `--- current
+++ formatted
@@ -1,4 +1,3 @@
 fix: it
 
-A line
-and another.
+A line and another.
`, "description", "format", "-r", "one", "--dry-run")
	d.print(t, "reformatted description of one\n", "description", "format", "-r", "one")
	d.print(t, "description already formatted\n", "description", "format", "-r", "one")
	d.print(t, "reformatted description of one\n", "description", "format", "-r", "one", "--body-width", "10")
	d.fail(t, 1, "commit-message validate failed: ", "description", "format", "-r", "one", "--subject-width", "3")
	d.fail(t, 1, "revision has no description: @\n", "description", "format")
}
