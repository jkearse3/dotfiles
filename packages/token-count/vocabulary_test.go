package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCountPiece(t *testing.T) {
	t.Parallel()

	v := vocabulary{
		"a":    0,
		"b":    1,
		"c":    2,
		"bc":   3,
		"ab":   4,
		"aa":   5,
		"aab":  6,
		"abab": 7,
		"abcc": 8,
		"cba":  9,
		"d":    10,
		"dd":   11,
		"ddc":  12,
		"cab":  13,
	}
	for piece, want := range map[string]int{
		"a":      1,
		"ac":     2, // a c
		"cba":    1, // The whole piece, though no pair leads to it.
		"cbab":   3, // c b ab
		"abc":    2, // a bc, because bc has the lower rank.
		"ababab": 2, // abab ab
		"aaab":   2, // aa ab
		"aaaa":   2, // aa aa
		"aaaac":  3, // aa aa c
		"abcab":  3, // a bc ab
		"aabc":   2, // aa bc
		"ddcb":   2, // ddc b, where dd and c become a pair after a merge.
		"dcab":   2, // d cab, where c and ab do.
		"dddc":   3, // dd d c, because the first dd comes first.
	} {
		if got := v.countPiece(piece); got != want {
			t.Errorf("%q: got %d; want %d", piece, got, want)
		}
	}
}

// A file may be one piece, and checking every pair after each merge takes minutes.
func TestCountPieceIsFastForLongOnes(t *testing.T) {
	t.Parallel()

	v := vocabulary{
		"a":        0,
		"aa":       1,
		"aaaa":     2,
		"aaaaaaaa": 3,
	}
	if got, want := v.countPiece(strings.Repeat("a", 1<<20)), 1<<17; got != want {
		t.Errorf("got %d; want %d", got, want)
	}
}

func TestReadVocabulary(t *testing.T) {
	t.Parallel()

	got, err := readVocabulary(writeVocabulary(t, "YQ== 0\n/w== 1\nIGE= 12\n"))
	if want := (vocabulary{"a": 0, "\xff": 1, " a": 12}); err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}

	for _, content := range []string{"YQ==\n", "YQ== x\n", "YQ 0\n", "\n"} {
		if _, err := readVocabulary(writeVocabulary(t, content)); err == nil {
			t.Errorf("%q: got no error", content)
		}
	}
}

func writeVocabulary(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "vocabulary")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}
