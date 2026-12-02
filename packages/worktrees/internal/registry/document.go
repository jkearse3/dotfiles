package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"
)

// object is a JSON object of the registry read one level deep: its members in
// file order, each key and value kept as the text it was read from, so
// writing it back keeps unknown keys, number literals, and string escapes as
// they were written. Only members a change sets are written anew.
type object struct {
	members []member
}

// member is one key of an object with its value. rawKey and value are JSON
// text: rawKey the key's string literal, value any JSON value.
type member struct {
	key    string
	rawKey json.RawMessage
	value  json.RawMessage
}

// decodeDocument reads TEXT as the registry's JSON document. It fails with a
// message naming the line and column of the first syntax error, such as NaN
// or a trailing comma, and when an object anywhere in it repeats a key.
func decodeDocument(text []byte) (json.RawMessage, error) {
	var document json.RawMessage
	if err := json.Unmarshal(text, &document); err != nil {
		if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
			line, column := position(text, syntax.Offset)
			return nil, fmt.Errorf("it is not valid JSON: %s at line %d, column %d", syntax, line, column)
		}
		return nil, fmt.Errorf("it is not valid JSON: %w", err)
	}
	if err := checkKeysUnique(document); err != nil {
		return nil, err
	}
	return document, nil
}

// position returns the line and column, both counted from 1 and the column
// in characters, of the character encoding/json read last before failing
// after OFFSET bytes of TEXT.
func position(text []byte, offset int64) (int, int) {
	before := text[:min(offset, int64(len(text)))]
	_, lastSize := utf8.DecodeLastRune(before)
	before = before[:len(before)-lastSize]
	lineStart := bytes.LastIndexByte(before, '\n') + 1
	return bytes.Count(before, []byte("\n")) + 1, utf8.RuneCount(before[lineStart:]) + 1
}

// checkKeysUnique fails when an object anywhere in VALUE, valid JSON, holds a
// key more than once, which encoding/json would silently resolve to the last
// value.
func checkKeysUnique(value json.RawMessage) error {
	var children []json.RawMessage
	switch {
	case isObject(value):
		read, err := decodeObject(value)
		if err != nil {
			return err
		}
		for _, member := range read.members {
			children = append(children, member.value)
		}
	case bytes.HasPrefix(value, []byte("[")):
		if err := json.Unmarshal(value, &children); err != nil {
			return err
		}
	}
	for _, child := range children {
		if err := checkKeysUnique(child); err != nil {
			return err
		}
	}
	return nil
}

// isObject reports whether VALUE, valid JSON as encoding/json hands it out
// without leading space, is an object.
func isObject(value json.RawMessage) bool {
	return bytes.HasPrefix(value, []byte("{"))
}

// decodeObject reads VALUE, a valid JSON object, one level deep. It fails
// when the object holds a key more than once.
func decodeObject(value json.RawMessage) (*object, error) {
	decoder := json.NewDecoder(bytes.NewReader(value))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}

	read := &object{}
	for decoder.More() {
		// The key's literal starts at the first quote after the previous
		// member, past the space and comma between them.
		previousEnd := decoder.InputOffset()
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, _ := token.(string)
		keyEnd := decoder.InputOffset()
		keyStart := previousEnd + int64(bytes.IndexByte(value[previousEnd:keyEnd], '"'))
		if _, found := read.get(key); found {
			return nil, fmt.Errorf("key %q appears more than once in one object", key)
		}

		var memberValue json.RawMessage
		if err := decoder.Decode(&memberValue); err != nil {
			return nil, err
		}
		read.members = append(read.members, member{
			key:    key,
			rawKey: value[keyStart:keyEnd],
			value:  memberValue,
		})
	}
	return read, nil
}

// get returns the value of KEY, and whether the object has it.
func (o *object) get(key string) (json.RawMessage, bool) {
	for _, member := range o.members {
		if member.key == key {
			return member.value, true
		}
	}
	return nil, false
}

// set gives KEY the value VALUE, in place when the object has KEY, else as a
// new last member.
func (o *object) set(key string, value json.RawMessage) {
	for index, member := range o.members {
		if member.key == key {
			o.members[index].value = value
			return
		}
	}
	o.members = append(o.members, member{
		key:    key,
		rawKey: encodeString(key),
		value:  value,
	})
}

// delete removes KEY, if the object has it.
func (o *object) delete(key string) {
	for index, member := range o.members {
		if member.key == key {
			o.members = append(o.members[:index], o.members[index+1:]...)
			return
		}
	}
}

// rename gives the member KEY the key NEWKEY in place, keeping its value and
// position.
func (o *object) rename(key, newKey string) {
	for index, member := range o.members {
		if member.key == key {
			o.members[index].key = newKey
			o.members[index].rawKey = encodeString(newKey)
			return
		}
	}
}

// encode returns the object as compact JSON, each member as its text.
func (o *object) encode() json.RawMessage {
	encoded := []byte("{")
	for index, member := range o.members {
		if index > 0 {
			encoded = append(encoded, ',')
		}
		encoded = append(encoded, member.rawKey...)
		encoded = append(encoded, ':')
		encoded = append(encoded, member.value...)
	}
	return append(encoded, '}')
}

// stringValue returns VALUE's text when it is a JSON string.
func stringValue(value json.RawMessage) (string, bool) {
	var text string
	if !bytes.HasPrefix(value, []byte(`"`)) || json.Unmarshal(value, &text) != nil {
		return "", false
	}
	return text, true
}

// encodeString returns TEXT as a JSON string literal, with non-ASCII
// characters and <, >, and & written as they are.
func encodeString(text string) json.RawMessage {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	// Encoding a string cannot fail.
	_ = encoder.Encode(text)
	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))
}
