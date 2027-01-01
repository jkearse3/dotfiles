package checkout_test

import (
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}
