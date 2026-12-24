package main

import (
	"container/heap"
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// vocabulary holds the tokens of an encoding by their bytes, each with its rank.
// The pair of tokens that makes up the one with the lowest rank is merged first.
type vocabulary map[string]int

// readVocabulary reads a file in tiktoken's format, where each line has the base64
// of a token's bytes and its rank.
func readVocabulary(path string) (vocabulary, error) {
	file, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the vocabulary: %w", err)
	}

	v := make(vocabulary, 200_000)
	for line := range strings.Lines(string(file)) {
		encoded, number, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		token, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("read the vocabulary: line %q: %w", line, err)
		}

		rank, err := strconv.Atoi(number)
		if err != nil {
			return nil, fmt.Errorf("read the vocabulary: line %q: %w", line, err)
		}

		v[string(token)] = rank
	}

	return v, nil
}

// count returns the number of tokens that encode text. Special tokens, such as
// <|endoftext|>, count as the ordinary text they are.
func (v vocabulary) count(text string) int {
	n := 0
	for _, piece := range split(text) {
		n += v.countPiece(piece)
	}

	return n
}

// countPiece returns the number of tokens left of piece when it is taken apart into
// bytes and no pair next to each other makes up a token any more. Its time grows
// little faster than piece, which may be a whole file.
func (v vocabulary) countPiece(piece string) int {
	if _, ok := v[piece]; ok {
		return 1
	}

	// Where the token after and before the one at an index starts. A token that was
	// merged into the one before it has itself after it.
	n := len(piece)
	next, previous := make([]int, n+1), make([]int, n+1)
	for i := range next {
		next[i], previous[i] = i+1, i-1
	}

	var queue pairs
	push := func(start int) {
		end := next[next[start]]
		if end > n {
			return
		}

		if rank, ok := v[piece[start:end]]; ok {
			heap.Push(&queue, pair{rank, start, end})
		}
	}
	for start := range n {
		push(start)
	}

	tokens := n
	for len(queue) > 0 {
		p := heap.Pop(&queue).(pair)
		second := next[p.start]
		if next[second] != p.end {
			continue // One of its tokens is part of another since.
		}

		next[p.start], next[second] = p.end, second
		previous[p.end] = p.start
		tokens--

		push(p.start)
		if p.start > 0 {
			push(previous[p.start])
		}
	}

	return tokens
}

// pair is two tokens next to each other that make up the token with this rank.
type pair struct {
	rank       int
	start, end int
}

// pairs is a heap with the pair to merge next on top: the one with the lowest rank,
// and the first of several.
type pairs []pair

func (p pairs) Len() int { return len(p) }

func (p pairs) Less(i, j int) bool {
	if p[i].rank != p[j].rank {
		return p[i].rank < p[j].rank
	}

	return p[i].start < p[j].start
}

func (p pairs) Swap(i, j int) { p[i], p[j] = p[j], p[i] }

func (p *pairs) Push(x any) { *p = append(*p, x.(pair)) }

func (p *pairs) Pop() any {
	last := len(*p) - 1
	x := (*p)[last]
	*p = (*p)[:last]

	return x
}
