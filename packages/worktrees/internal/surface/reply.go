package surface

import (
	"bytes"
	"encoding/json"
)

// RequestJSON returns BODY, a request to a terminal app, as the compact JSON
// the app's command line takes, keys sorted. BODY's values are strings,
// booleans, and maps of them. <, >, and & are written as they are, since a
// request can appear in a command worktrees prints for the user to run.
func RequestJSON[Value any](body map[string]Value) string {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(body); err != nil {
		// Requests hold only strings and booleans, which always encode.
		panic(err)
	}
	return string(bytes.TrimSuffix(encoded.Bytes(), []byte("\n")))
}

// Reply is a JSON object a terminal app's command printed. Its accessors
// read what the app sent loosely: a missing or mistyped field reads as empty,
// so one odd field never stops a listing.
type Reply map[string]any

// ParseReply reads TEXT as JSON, returning an empty Reply when it holds
// something other than an object.
func ParseReply(text string) (Reply, error) {
	var value any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		return nil, err
	}
	object, _ := value.(map[string]any)
	return Reply(object), nil
}

// Object returns the object at KEY.
func (r Reply) Object(key string) Reply {
	object, _ := r[key].(map[string]any)
	return Reply(object)
}

// List returns the objects in the list at KEY.
func (r Reply) List(key string) []Reply {
	values, _ := r[key].([]any)
	objects := make([]Reply, 0, len(values))
	for _, value := range values {
		object, _ := value.(map[string]any)
		objects = append(objects, Reply(object))
	}
	return objects
}

// String returns the string at KEY.
func (r Reply) String(key string) string {
	text, _ := r[key].(string)
	return text
}

// IsNull reports whether KEY is missing or null.
func (r Reply) IsNull(key string) bool {
	return r[key] == nil
}
