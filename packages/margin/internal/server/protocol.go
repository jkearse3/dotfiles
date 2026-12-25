package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Action is what a command asks the server to do. The comments say what for, and
// what the reply is.
type Action string

const (
	ActionServe       Action = "serve"       // the path of a file: its URL, after giving it a link
	ActionOpenID      Action = "open-id"     // an ID: the document's URL
	ActionPromptID    Action = "prompt-id"   // an ID: the document's path
	ActionIndex       Action = "index"       // nothing: the URL of the list of documents
	ActionList        Action = "list"        // a width in columns: a table; nothing: all details
	ActionCompletions Action = "completions" // nothing: a line for each ID, with its title
	ActionClose       Action = "close"       // a path: nothing, after retiring its link
	ActionCloseID     Action = "close-id"    // an ID: nothing, after retiring its link
	ActionStatus      Action = "status"      // nothing: a line about the server
	ActionStop        Action = "stop"        // nothing: "stopped", unless documents have a link
	ActionForceStop   Action = "force-stop"  // nothing: "stopped"
)

// protocolVersion is the version of the messages below: a request is the JSON list
// [version, action, argument], and its reply [done, text], where text says what went
// wrong when done is false. A server outlives the command that started it, so another
// version of margin may be at the other end.
const protocolVersion = 1

// maxRequestSize is far above any path.
const maxRequestSize = 1 << 16

var errIncompatible = errors.New("incompatible request. Stop the running version of Margin first")

func writeRequest(w io.Writer, a Action, argument string) error {
	return json.NewEncoder(w).Encode([]any{protocolVersion, a, argument})
}

func readRequest(r io.Reader) (a Action, argument string, err error) {
	var fields []any
	if err := json.NewDecoder(io.LimitReader(r, maxRequestSize)).Decode(&fields); err != nil {
		return "", "", err
	}

	if len(fields) != 3 || fields[0] != float64(protocolVersion) {
		return "", "", errIncompatible
	}

	name, isName := fields[1].(string)
	argument, isArgument := fields[2].(string)
	if !isName || !isArgument {
		return "", "", errIncompatible
	}

	return Action(name), argument, nil
}

// writeReply replies with text, or with failure when that is set.
func writeReply(w io.Writer, text string, failure error) error {
	if failure != nil {
		text = failure.Error()
	}

	return json.NewEncoder(w).Encode([]any{failure == nil, text})
}

// readReply returns the text of the reply, as an error when the server failed.
func readReply(r io.Reader) (string, error) {
	var fields []any
	if err := json.NewDecoder(r).Decode(&fields); err != nil {
		return "", err
	}

	if len(fields) == 2 {
		done, isDone := fields[0].(bool)
		text, isText := fields[1].(string)
		switch {
		case isDone && isText && done:
			return text, nil
		case isDone && isText:
			return "", errors.New(text)
		}
	}

	return "", fmt.Errorf("the server gave no valid reply: %v", fields)
}
