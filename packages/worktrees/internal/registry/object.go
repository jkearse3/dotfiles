package registry

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
)

// object is a JSON object. It keeps the order of its members, and that of the members
// of their values.
type object []member

type member struct {
	name  string
	value jsontext.Value
}

// parseObject reads an object. It refuses one that has a name twice, at any depth.
func parseObject(text []byte) (object, error) {
	var value jsontext.Value
	if err := json.Unmarshal(text, &value); err != nil {
		syntax, ok := errors.AsType[*jsontext.SyntacticError](err)
		if !ok {
			return nil, err
		}

		line := 1 + bytes.Count(text[:syntax.ByteOffset], []byte("\n"))
		return nil, fmt.Errorf("line %d is no valid JSON: %w", line, syntax.Err)
	}
	if value.Kind() != '{' {
		return nil, errors.New("it must be a JSON object")
	}

	var o object
	err := json.Unmarshal(value, &o)

	return o, err
}

// UnmarshalJSONFrom implements json.UnmarshalerFrom.
func (o *object) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	if _, err := decoder.ReadToken(); err != nil { // This is the opening brace.
		return err
	}

	for decoder.PeekKind() != '}' {
		name, err := decoder.ReadToken()
		if err != nil {
			return err
		}

		m := member{name: name.String()} // The next read overwrites name.
		value, err := decoder.ReadValue()
		if err != nil {
			return err
		}

		m.value = value.Clone()
		*o = append(*o, m)
	}

	_, err := decoder.ReadToken()

	return err
}

// MarshalJSONTo implements json.MarshalerTo.
func (o object) MarshalJSONTo(encoder *jsontext.Encoder) error {
	if err := encoder.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}

	for _, m := range o {
		if err := encoder.WriteToken(jsontext.String(m.name)); err != nil {
			return err
		}
		if err := encoder.WriteValue(m.value); err != nil {
			return err
		}
	}

	return encoder.WriteToken(jsontext.EndObject)
}

func (o object) index(name string) int {
	return slices.IndexFunc(o, func(m member) bool { return m.name == name })
}

// with returns o with the value for the member name, which comes last if it is new.
func (o object) with(name string, value any) (object, error) {
	text, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}

	changed := slices.Clone(o)
	if i := o.index(name); i >= 0 {
		changed[i].value = text
		return changed, nil
	}

	return append(changed, member{name, text}), nil
}
