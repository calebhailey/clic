package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
)

type object map[string]json.RawMessage

// Keep siblings opaque, including their original number tokens and duplicate members.
func parseObject(data []byte) (object, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	start, err := d.Token()
	if err != nil {
		return nil, err
	}
	if start != json.Delim('{') {
		return nil, fmt.Errorf("expected a JSON object")
	}
	result := object{}
	for d.More() {
		start := d.InputOffset()
		k, err := d.Token()
		if err != nil {
			return nil, err
		}
		key, ok := k.(string)
		if !ok {
			return nil, fmt.Errorf("expected object key")
		}
		if !validKeyEscapes(data[start:d.InputOffset()]) {
			return nil, fmt.Errorf("unpaired Unicode surrogate in object key")
		}
		if _, found := result[key]; found {
			return nil, fmt.Errorf("duplicate JSON key %q", key)
		}
		var raw json.RawMessage
		if err := d.Decode(&raw); err != nil {
			return nil, err
		}
		result[key] = raw
	}
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	if len(bytes.Trim(data[d.InputOffset():], " \t\r\n")) != 0 {
		return nil, fmt.Errorf("unexpected trailing JSON data")
	}
	return result, nil
}

// encoding/json silently substitutes U+FFFD for unpaired surrogates.
// Check the validated token before a write can rename an unrelated key.
func validKeyEscapes(token []byte) bool {
	for i := 0; i < len(token); i++ {
		if token[i] != '\\' {
			continue
		}
		i++
		if token[i] != 'u' {
			continue
		}
		first, _ := strconv.ParseUint(string(token[i+1:i+5]), 16, 16)
		i += 4
		if !utf16.IsSurrogate(rune(first)) {
			continue
		}
		if i+6 >= len(token) || string(token[i+1:i+3]) != "\\u" {
			return false
		}
		second, _ := strconv.ParseUint(string(token[i+3:i+7]), 16, 16)
		if utf16.DecodeRune(rune(first), rune(second)) == utf8.RuneError {
			return false
		}
		i += 6
	}
	return true
}

func parseRoot(data []byte) (object, error) {
	if len(bytes.Trim(data, " \t\r\n")) == 0 {
		return object{}, nil
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("invalid UTF-8 in JSON")
	}
	return parseObject(data)
}

// Decode all objects requested by Get with the same duplicate checks
// as path traversal. Unknown siblings elsewhere remain opaque.
func decode(raw json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return decodeValue(d)
}

func decodeValue(d *json.Decoder) (any, error) {
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		result := map[string]any{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			key := k.(string) // The source token was validated while decoding the raw member.
			if _, ok := result[key]; ok {
				return nil, fmt.Errorf("duplicate JSON key %q", key)
			}
			result[key], err = decodeValue(d)
			if err != nil {
				return nil, err
			}
		}
		_, err = d.Token()
		return result, err
	case json.Delim('['):
		items := []any{}
		for d.More() {
			item, err := decodeValue(d)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		_, err = d.Token()
		return items, err
	default:
		return token, nil
	}
}

type shape uint8

const (
	scalar shape = iota
	objectValue
	flatArray
	objectArray
	arrayOfArrays
)

func structure(raw json.RawMessage) shape {
	if len(raw) == 0 {
		return scalar
	}
	switch raw[0] {
	case '{':
		return objectValue
	case '[':
		var items []json.RawMessage
		// Both existing and proposed values have already passed JSON validation.
		_ = json.Unmarshal(raw, &items)
		for _, v := range items {
			if v[0] == '{' {
				return objectArray
			}
			if v[0] == '[' {
				return arrayOfArrays
			}
		}
		return flatArray
	}
	return scalar
}

func (s shape) description() string {
	switch s {
	case objectValue:
		return "an object"
	case objectArray:
		return "an array containing objects"
	case arrayOfArrays:
		return "an array containing arrays"
	case flatArray:
		return "a flat array"
	default:
		return "a scalar"
	}
}

func (s shape) protectsAgainst(next json.RawMessage) bool {
	switch s {
	case objectValue:
		return structure(next) != objectValue
	case flatArray:
		return next != nil && next[0] != '['
	case objectArray, arrayOfArrays:
		shape := structure(next)
		return shape != objectArray && shape != arrayOfArrays
	}
	return false
}

// A nil replacement means deletion. JSON null is a non-nil token.
func (o object) edit(path []string, depth int, next json.RawMessage, override bool) (bool, error) {
	key := path[depth]
	old := o[key]
	if old == nil && next == nil {
		return false, nil
	}
	if depth+1 < len(path) {
		child := object{}
		if old != nil {
			var err error
			child, err = parseObject(old)
			if err != nil {
				return false, fmt.Errorf("%q: %w", key, err)
			}
		}
		changed, err := child.edit(path, depth+1, next, override)
		if !changed || err != nil {
			return false, err
		}
		next, err = json.Marshal(child)
		if err != nil {
			return false, err
		}
	} else if !override {
		existing := structure(old)
		if existing.protectsAgainst(next) {
			return false, &StructureError{Path: append([]string(nil), path...), Existing: existing.description()}
		}
	}
	if next == nil {
		delete(o, key)
	} else {
		o[key] = next
	}
	return true, nil
}
