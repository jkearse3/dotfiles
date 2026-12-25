package server

import (
	"errors"
	"strings"
	"testing"
)

// A command and a server of different versions of margin have to understand each
// other, so these are the exact messages.
func TestMessages(t *testing.T) {
	t.Parallel()

	const request = `[1,"serve","/a “b”.md"]` + "\n"
	var written strings.Builder
	if err := writeRequest(&written, ActionServe, "/a “b”.md"); err != nil || written.String() != request {
		t.Errorf("wrote the request %s, %v; want %s", written.String(), err, request)
	}
	if a, argument, err := readRequest(strings.NewReader(request)); a != ActionServe || argument != "/a “b”.md" || err != nil {
		t.Errorf("read the request %q, %q, %v", a, argument, err)
	}

	for _, tt := range []struct {
		message string
		text    string
		failure error
	}{
		{`[true,"stopped"]`, "stopped", nil},
		{`[false,"it broke"]`, "", errors.New("it broke")},
	} {
		var written strings.Builder
		if err := writeReply(&written, tt.text, tt.failure); err != nil || written.String() != tt.message+"\n" {
			t.Errorf("wrote the reply %s, %v; want %s", written.String(), err, tt.message)
		}

		text, err := readReply(strings.NewReader(tt.message + "\n"))
		if text != tt.text || (err == nil) != (tt.failure == nil) || err != nil && err.Error() != tt.failure.Error() {
			t.Errorf("read the reply %q, %v; want %q, %v", text, err, tt.text, tt.failure)
		}
	}
}

func TestMessagesItRefuses(t *testing.T) {
	t.Parallel()

	for _, request := range []string{`[2,"serve","/a"]`, `[1,"serve"]`, `[1,"serve","/a",""]`, `[1,"serve",3]`, `[1,2,"/a"]`} {
		if _, _, err := readRequest(strings.NewReader(request)); !errors.Is(err, errIncompatible) {
			t.Errorf("%s: got the error %v", request, err)
		}
	}
	if _, _, err := readRequest(strings.NewReader(`[1,"serve","` + strings.Repeat("a", maxRequestSize) + `"]`)); err == nil {
		t.Error("read a request of any size")
	}

	for _, reply := range []string{`[true]`, `["true","a"]`, `[true,1]`, `{}`} {
		if text, err := readReply(strings.NewReader(reply)); err == nil {
			t.Errorf("%s: got %q; want an error", reply, text)
		}
	}
}
