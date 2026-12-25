package command

import (
	"net/url"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/margin/internal/document"
)

func TestOpenBrowser(t *testing.T) {
	const address = "http://localhost:1/T/a.md"
	const show = `printf '%s' "${0##*/}"; printf ' <%s>' "$@"`
	t.Setenv("PATH", pathWith(t, "open", show))
	t.Setenv("PATH", pathWith(t, "rex", show))
	t.Setenv("PATH", pathWith(t, "browser", show))

	for _, tt := range []struct {
		browser string
		inRex   bool
		want    string
	}{
		{"", false, "open <" + address + ">"},
		{"", true, "rex <open> <" + address + ">"},
		{"browser", true, "browser <" + address + ">"},
		{"browser --new-tab", false, "browser <--new-tab> <" + address + ">"},
		{"browser %s --wait", false, "browser <" + address + "> <--wait>"},
		{`browser -a "Some App" '%s'`, false, "browser <-a> <Some App> <" + address + ">"},
		{`browser -a Some\ App "%s"`, false, "browser <-a> <Some App> <" + address + ">"},
		{`browser '--app=%s'`, false, "browser <--app=" + address + ">"},
	} {
		var output strings.Builder
		if err := openBrowser(address, tt.browser, tt.inRex, &output); err != nil || output.String() != tt.want {
			t.Errorf("$BROWSER=%s, in Rex %t: got %s, %v; want %s", tt.browser, tt.inRex, output.String(), err, tt.want)
		}
	}

	if err := openBrowser(address, "exit 3 #", false, &strings.Builder{}); err == nil {
		t.Error("got no error from an opener that fails")
	}
}

// No name of a file may become part of the command that $BROWSER is.
func TestOpenBrowserWithAnyName(t *testing.T) {
	t.Setenv("PATH", pathWith(t, "browser", `printf '%s' "$1"`))
	var name strings.Builder
	for char := '!'; char <= '~'; char++ {
		name.WriteRune(char)
	}
	path := "/docs/~ `id` $HOME " + name.String() + "\n.md"
	address := document.Document{
		Root:  "/docs",
		Path:  path,
		Token: "T",
	}.URL("http://localhost:1")

	for _, browser := range []string{"browser", "browser %s", "browser '%s'", `browser "%s"`} {
		var output strings.Builder
		if err := openBrowser(address, browser, false, &output); err != nil {
			t.Errorf("$BROWSER=%s: %v", browser, err)
		}
		if got, err := url.PathUnescape(output.String()); err != nil || got != "http://localhost:1/T"+strings.TrimPrefix(path, "/docs") {
			t.Errorf("$BROWSER=%s: got %s, %v", browser, output.String(), err)
		}
	}
}
