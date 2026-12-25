package comment

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/margin/internal/assets"
)

// The page and the message for an agent have to find a passage at the same place, so
// anchor.js has to give the same answers.
func TestFindPassage(t *testing.T) {
	t.Parallel()

	line := func(n int) *int { return &n }
	tests := []struct {
		name string
		Passage
		text string // with | where the passage is
	}{
		{
			"text was added before it",
			Passage{"every night", "Keys rotate ", " at two.", line(2)},
			"Intro.\nSomething new.\nKeys rotate |every night at two.\n",
		},
		{
			"it was edited away",
			Passage{"every night", "Keys rotate ", " at two.", line(2)},
			"Intro.\nKeys rotate weekly at two.\n",
		},
		{
			"most context wins over the nearest line",
			Passage{"rotate the token daily", "Then it must ", ".\n", line(1)},
			"When it must rotate the token daily.\n\nThen it must |rotate the token daily.\n",
		},
		{
			"the nearest line wins when the context is the same",
			Passage{"same words", "", " here\n", line(5)},
			"x\nsame words here\ny\nz\n|same words here\n",
		},
		{
			"the first wins when nothing tells them apart",
			Passage{"same words", "", " here\n", nil},
			"|same words here\nsame words here\n",
		},
		{
			"unrelated text that reads the same",
			Passage{"the token", "Deploys run nightly. Then ", " expires after an hour.", line(1)},
			"Deploys run nightly. Tokens last one hour.\nElsewhere: renew the token when asked.\n",
		},
		{
			"all of little context is enough",
			Passage{"Title", "", " one", line(1)},
			"|Title one\n",
		},
		{
			"less than all of little context is not",
			Passage{"Title", "", " one", line(1)},
			"Title two\n",
		},
		{
			"places that overlap",
			Passage{"aba", "x ab", "", nil},
			"aba x ab|aba\n",
		},
		{
			"context counts characters, not bytes",
			Passage{"plan", "€€€ ", " and then some", line(1)},
			"€€€ plan\n",
		},
		{
			"all of little context that is not ASCII",
			Passage{"plan", "€€€ ", "", line(1)},
			"€€€ |plan\n",
		},
		{
			"line breaks in other places",
			Passage{"Run this:\ngo test\n", "\nIntro.\n", "\n\nDone.", nil},
			"Intro.\n\n|Run this:go  test\n\nDone.",
		},
		{
			"only white space around it is left",
			Passage{"note", "\n", "\n\n", nil},
			"|note",
		},
		{
			"nothing but its indentation is left",
			Passage{"on = true;", "{\n    a = 1;\n    ", "\n    b = 2;\n}", nil},
			"{\n    c = 3;\n    on = false;\n    d = 4;\n}\n\nOr set:\n\n    on = true;\n    e = 5;\n",
		},
		{
			"a quote that ends with a character that is not ASCII",
			Passage{"costs 5 €", "", " a month", nil},
			"It |costs 5 € a month.\n",
		},
		{
			"an empty quote",
			Passage{"", "", "", nil},
			"text",
		},
		{
			"a quote of white space",
			Passage{" \n", "", "", nil},
			"some text",
		},
	}

	type input struct {
		Passage Passage `json:"passage"`
		Text    string  `json:"text"`
	}
	var inputs []input
	for i := range tests {
		inputs = append(inputs, input{tests[i].Passage, strings.Replace(tests[i].text, "|", "", 1)})
	}

	var inPage []int
	runAnchor(t, inputs, &inPage, `input.map(({ passage, text }) => {
		const lineAt = (offset) => text.slice(0, offset).split("\n").length;
		const found = locateQuote(text, passage, lineAt);
		return found === null ? -1 : Buffer.byteLength(text.slice(0, found.start));
	})`)

	for i, tt := range tests {
		want := strings.Index(tt.text, "|")
		if got := tt.find(inputs[i].Text); got != want {
			t.Errorf("%s: got %d; want %d", tt.name, got, want)
		}
		if inPage[i] != want {
			t.Errorf("%s: anchor.js got %d; want %d", tt.name, inPage[i], want)
		}
	}
}

func TestPageKeepsContextOfAPassage(t *testing.T) {
	t.Parallel()

	text := strings.Repeat("a", 40) + "QUOTE" + strings.Repeat("b", 40)
	var got []Passage
	runAnchor(t, text, &got, `[quoteWithContext(input, 40, 45), quoteWithContext(input, 1, 84)]`)

	want := []Passage{
		{Quote: "QUOTE", Prefix: strings.Repeat("a", 32), Suffix: strings.Repeat("b", 32)},
		{Quote: text[1:84], Prefix: "a", Suffix: "b"},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %+v; want %+v", got[i], want[i])
		}
	}
}

// runAnchor stores the value of a JavaScript expression, which may use the functions
// of anchor.js and input, in output.
func runAnchor(t *testing.T, input, output any, expression string) {
	t.Helper()

	script, err := assets.Files.ReadFile("anchor.js")
	if err != nil {
		t.Fatal(err)
	}

	content, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}

	node := exec.Command("node", "-")
	node.Stdin = strings.NewReader(string(script) + "\nconst input = " + string(content) +
		";\nconsole.log(JSON.stringify(" + expression + "));\n")
	node.Stderr = t.Output()
	result, err := node.Output()
	if err != nil {
		t.Fatal(err)
	}

	if err := json.Unmarshal(result, output); err != nil {
		t.Fatal(err)
	}
}
