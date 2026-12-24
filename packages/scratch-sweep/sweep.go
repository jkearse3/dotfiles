package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// kind is a kind of build output that can be made again.
type kind struct {
	name string
	// matches reports whether dir is build output of this kind.
	matches func(dir string) bool
	// protects reports whether dir, which no kind matches, has to stay as it is with
	// everything in it.
	protects func(dir string) bool
	// lockFiles returns the files a build locks while it writes to dir, as paths
	// relative to it.
	lockFiles func(dir string) []string
}

// kinds are all kinds of build output the program knows.
var kinds = []kind{cargo}

// buildDir is a directory of build output.
type buildDir struct {
	path string
	kind kind
	usage
}

// usage is what a directory takes and when it was last written.
type usage struct {
	// bytes is the space on disk, with a file of several names counted once.
	bytes int64
	// lastWrite is the latest one to anything in the directory, or to itself.
	lastWrite time.Time
	// idle is how long that was ago.
	idle time.Duration
}

// String returns the path and kind of d, and its usage once that was measured.
func (d buildDir) String() string {
	if d.lastWrite.IsZero() {
		return fmt.Sprintf("%s (%s)", d.path, d.kind.name)
	}

	return fmt.Sprintf("%s (%s, %s, last activity %s, %s ago)", d.path, d.kind.name,
		formatBytes(d.bytes), d.lastWrite.Format("2006-01-02 15:04"), formatDuration(d.idle))
}

func formatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}

	size := float64(n) / 1024
	for _, unit := range []string{"KiB", "MiB", "GiB"} {
		if size < 1024 {
			return fmt.Sprintf("%.1f %s", size, unit)
		}

		size /= 1024
	}

	return fmt.Sprintf("%.1f TiB", size)
}

// findBuildDirs returns the directories in roots that one of kinds matches, and why
// it could not look into others. It follows no links, and looks neither into a
// match nor into what a kind protects.
func findBuildDirs(roots []string, kinds []kind) (dirs []buildDir, unreadable []error) {
	for _, root := range roots {
		// It fails only as the function does, which is never.
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				unreadable = append(unreadable, err)
				return fs.SkipDir
			}
			if !entry.IsDir() {
				return nil
			}

			for _, k := range kinds {
				if k.matches(path) {
					dirs = append(dirs, buildDir{
						path: path,
						kind: k,
					})

					return fs.SkipDir
				}
			}

			for _, k := range kinds {
				if k.protects(path) {
					return fs.SkipDir
				}
			}

			return nil
		})
	}

	return dirs, unreadable
}

// sweep is what decides whether a build directory can go.
type sweep struct {
	// idleFor is how long nothing may have been written to it, or 0 for any time.
	idleFor time.Duration
	// findUsers returns the files and directories in use now, as usersOf does.
	findUsers func() (map[fileID]process, error)
}

// setAside claims dir and moves it to a hidden directory beside it, whose path it
// returns. A build that waited for the locks then starts afresh, instead of writing
// to a directory that is being deleted.
func (s sweep) setAside(dir *buildDir) (string, error) {
	release, err := s.claim(dir)
	if err != nil {
		return "", err
	}
	defer release()

	hidden := filepath.Join(filepath.Dir(dir.path), ".scratch-sweep-"+rand.Text())

	return hidden, os.Rename(dir.path, hidden)
}

// claim measures dir and takes its locks if it is idle and no process uses it, and
// returns the function that releases them. Otherwise the error says why dir has to
// stay.
func (s sweep) claim(dir *buildDir) (release func(), err error) {
	dir.usage, err = measure(dir.path)
	if err != nil {
		return nil, fmt.Errorf("cannot measure: %w", err)
	}

	if s.idleFor > 0 && dir.idle < s.idleFor {
		return nil, fmt.Errorf("written %s ago, within --idle-for %s",
			formatDuration(dir.idle), formatDuration(s.idleFor))
	}

	release, err = lock(dir.path, dir.kind.lockFiles(dir.path))
	if err != nil {
		return nil, fmt.Errorf("locked: %w", err)
	}

	if err := s.checkProcesses(dir.path); err != nil {
		release()
		return nil, err
	}

	return release, nil
}

// checkProcesses fails when a process uses dir, or when that is unknown.
func (s sweep) checkProcesses(dir string) error {
	users, err := s.findUsers()
	if err != nil {
		return fmt.Errorf("cannot check running processes: %w", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("cannot check running processes: %w", err)
	}

	if p, used := users[idOf(info)]; used {
		return fmt.Errorf("in use by pid %s (%s inside)", p.pid, p.role)
	}

	return nil
}

// measure returns the usage of dir, without what it cannot read in there.
func measure(dir string) (usage, error) {
	counted := map[fileID]bool{}

	var u usage
	now := time.Now()
	err := filepath.WalkDir(dir, func(_ string, entry fs.DirEntry, err error) error {
		if entry == nil {
			return err
		}
		if err != nil {
			return fs.SkipDir
		}

		info, err := entry.Info()
		if err == nil {
			if info.ModTime().After(u.lastWrite) {
				u.lastWrite = info.ModTime()
			}

			stat := info.Sys().(*syscall.Stat_t)
			id := idOf(info)
			if !counted[id] {
				u.bytes += stat.Blocks * 512
			}
			if stat.Nlink > 1 {
				counted[id] = true
			}
		}

		return nil
	})

	u.idle = now.Sub(u.lastWrite)

	return u, err
}

// lock takes the lock of each of files, which are relative to dir, and returns the
// function that releases them. It fails when someone else holds one, and creates
// none that is missing.
func lock(dir string, files []string) (release func(), err error) {
	var held []*os.File
	release = func() {
		for _, file := range held {
			// Closing would not free the lock while a program that is being started has
			// the file open too.
			_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
			_ = file.Close()
		}
	}

	for _, name := range files {
		file, err := os.OpenFile(filepath.Join(dir, name), os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			release()
			return nil, err
		}

		held = append(held, file)
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			release()
			return nil, fmt.Errorf("%s is held", name)
		}
	}

	return release, nil
}
