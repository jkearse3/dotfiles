package checkout

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
)

// identity is the author that Git has for a checkout, whose configuration can depend on
// where its Git directory is. jj's can only depend on the path of the checkout.
type identity struct {
	name, email string
	// signingKey is the SSH key that Git signs commits with, or "" when it does not.
	signingKey string
}

func (i identity) String() string {
	signing := "disabled"
	if i.signingKey != "" {
		signing = "enabled"
	}

	return i.email + " (signing " + signing + ")"
}

// setting is a line of jj's configuration.
type setting struct {
	name, value string
}

// settings returns those that have jj do what Git does.
func (i identity) settings() []setting {
	author := []setting{{"user.name", i.name}, {"user.email", i.email}}
	if i.signingKey == "" {
		return append(author, setting{"signing.backend", "none"}, setting{"revsets.git-sign-on-push", "none()"})
	}

	return append(author,
		setting{"signing.backend", "ssh"},
		setting{"signing.key", i.signingKey},
		setting{"revsets.git-sign-on-push", "~signed() & mine()"})
}

// identity returns the author that Git has for c, or nil without a name or an email
// address.
func (c checkout) identity() (*identity, error) {
	var i identity
	var signs, format, key string
	for _, option := range []struct {
		value *string
		args  []string
	}{
		{&i.name, []string{"user.name"}},
		{&i.email, []string{"user.email"}},
		{&signs, []string{"--type=bool", "commit.gpgSign"}},
		{&format, []string{"gpg.format"}},
		{&key, []string{"user.signingKey"}},
	} {
		value, err := git.Path(c.root, append([]string{"config", "--get"}, option.args...)...)
		if exit, ok := errors.AsType[*git.ExitError](err); ok && exit.Code == 1 {
			continue // It is not set.
		}
		if err != nil {
			return nil, err
		}

		*option.value = value
	}

	if i.name == "" || i.email == "" {
		return nil, nil
	}
	if signs == "true" && format == "ssh" {
		i.signingKey = key
	}

	return &i, nil
}

// identityToMirror returns the identity that Ensure gives the repository of s, or nil
// when it has none to give, or the repository has it.
func (s state) identityToMirror() (*identity, error) {
	i, err := s.identity()
	if i == nil || err != nil {
		return nil, err
	}
	if s.need != nothing && s.need != marker {
		return i, nil // jj cannot read its configuration yet.
	}

	missing, err := s.missingSettings(*i)
	if len(missing) == 0 || err != nil {
		return nil, err
	}

	return i, nil
}

// mirrorIdentity gives the repository of c the author and the signing that Git has. In a
// new one it also gives them to the empty revision in the working copy.
func (c checkout) mirrorIdentity(isNew bool) error {
	i, err := c.identity()
	if i == nil || err != nil {
		return err
	}

	missing, err := c.missingSettings(*i)
	if err != nil {
		return err
	}
	for _, s := range missing {
		// jj reads the value as TOML, where true is no text. A JSON string always is.
		value, err := json.Marshal(s.value)
		if err != nil {
			return fmt.Errorf("could not write %s: %w", s.name, err)
		}
		if _, err := jj.Run(c.root, "config", "set", "--ignore-working-copy", "--repo", s.name, string(value)); err != nil {
			return err
		}
	}

	if !isNew {
		return nil
	}
	isDone, err := revset.IsEmpty(c.root, fmt.Sprintf("@ & empty() ~ (author_name(%s) & author_email(%s))",
		revset.Exact(i.name), revset.Exact(i.email)), "--ignore-working-copy")
	if isDone || err != nil {
		return err
	}
	_, err = jj.Run(c.root, "metaedit", "--update-author")

	return err
}

// missingSettings returns the settings of i that the repository of c lacks, even where
// the user's configuration has the same.
func (c checkout) missingSettings(i identity) ([]setting, error) {
	output, err := jj.Run(c.root, "config", "list", "--ignore-working-copy", "--repo", "--include-overridden",
		"-T", `"{" ++ json(name) ++ ":" ++ json(value) ++ "}\n"`)
	if err != nil {
		return nil, err
	}
	lines, err := jj.Decode[map[string]any](output)
	if err != nil {
		return nil, fmt.Errorf("could not read the settings of the repository: %w", err)
	}

	current := map[string]any{}
	for _, line := range lines {
		maps.Copy(current, line)
	}

	var missing []setting
	for _, s := range i.settings() {
		if current[s.name] != s.value {
			missing = append(missing, s)
		}
	}

	return missing, nil
}
