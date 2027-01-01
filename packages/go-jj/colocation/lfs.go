package colocation

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// checkNoLFS fails when a file with Git attributes that apply to c has files go through
// Git LFS, which jj does not support.
func (c Checkout) checkNoLFS() error {
	files := append(c.attributeFiles(),
		filepath.Join(c.GitDir, "info", "attributes"),
		filepath.Join(c.CommonDir, "info", "attributes"))
	for _, name := range []string{"GIT_ATTR_GLOBAL", "GIT_ATTR_SYSTEM"} {
		file, err := git.Path(c.Root, "var", name)
		if exit, ok := errors.AsType[*git.ExitError](err); ok && exit.Code == 1 {
			continue // Git reads none.
		}
		if err != nil {
			return fmt.Errorf("could not inspect Git attribute configuration: %w", err)
		}
		if file == "" {
			continue
		}

		if !filepath.IsAbs(file) {
			file = filepath.Join(c.Root, file)
		}
		files = append(files, file)
	}

	for _, file := range files {
		content, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("could not inspect Git attributes: %w", err)
		}

		if slices.ContainsFunc(strings.Split(string(content), "\n"), usesLFS) {
			return fmt.Errorf("jj does not support Git LFS, which %s sets up", file)
		}
	}

	return nil
}

// attributeFiles returns the .gitattributes files in c, without those of repositories
// nested in it. Folders that it cannot read are left out.
func (c Checkout) attributeFiles() []string {
	var files []string
	_ = filepath.WalkDir(c.Root, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return fs.SkipDir
		case entry.Name() == ".gitattributes":
			files = append(files, path)
		case !entry.IsDir() || path == c.Root:
		case entry.Name() == ".git" || entry.Name() == ".jj":
			return fs.SkipDir
		default:
			if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
				return fs.SkipDir
			}
		}

		return nil
	})

	return files
}

// usesLFS tells whether a line with a pattern and its attributes sets the filter lfs.
func usesLFS(line string) bool {
	fields := strings.Fields(line)
	return len(fields) > 0 && !strings.HasPrefix(fields[0], "#") && slices.Contains(fields[1:], "filter=lfs")
}
