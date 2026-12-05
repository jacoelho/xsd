package corpus

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
	"strings"
)

func readJSON(fsys fs.FS, name string, v any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	if err := decodeJSON(data, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// decodeJSON decodes the one JSON value of data into v. encoding/json matches
// keys case-insensitively, keeps the last of repeated keys and ignores keys v
// does not declare; decodeJSON rejects all three, so every key of data names
// a declared field, or a map entry, with its exact spelling, and once.
func decodeJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("data after the JSON value")
	}
	keys, err := objectKeys(data)
	if err != nil {
		return err
	}
	canonical, err := json.Marshal(v)
	if err != nil {
		return err
	}
	declared, err := objectKeys(canonical)
	if err != nil {
		return err
	}
	for path, key := range keys {
		if _, ok := declared[path]; !ok {
			return fmt.Errorf("key %q differs in case from the field it sets", key)
		}
	}
	return nil
}

// objectKeys returns every object key of the JSON value data by its path
// from the root, so a key is compared only with the key at its own place, and
// fails if one object holds two keys that encoding/json would match to one
// field: equal ones, or ones equal ignoring case.
func objectKeys(data []byte) (map[string]string, error) {
	all := make(map[string]string)
	var stack []keyFrame
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return all, nil
		}
		if err != nil {
			return nil, err
		}
		if key, ok := objectKey(stack, tok); ok {
			top := &stack[len(stack)-1]
			if err := top.addKey(key); err != nil {
				return nil, fmt.Errorf("%w at byte %d", err, dec.InputOffset())
			}
			all[top.memberPath()] = key
			continue
		}
		stack = nextFrames(stack, tok)
	}
}

// keyFrame is an open object or array of the objectKeys walk at path. An
// object maps the lowercased form of each of its keys to the key and names
// its member by the last key; an array names it by its index.
type keyFrame struct {
	keys      map[string]string
	path      string
	member    string
	index     int
	expectKey bool
}

// memberPath returns the path of the member f is reading: a key is quoted,
// so no key reads as an index or as two path elements.
func (f *keyFrame) memberPath() string {
	if f.keys == nil {
		return f.path + "/" + strconv.Itoa(f.index)
	}
	return f.path + "/" + f.member
}

func objectKey(stack []keyFrame, tok json.Token) (string, bool) {
	key, ok := tok.(string)
	if !ok || len(stack) == 0 || !stack[len(stack)-1].expectKey {
		return "", false
	}
	return key, true
}

func (f *keyFrame) addKey(key string) error {
	folded := strings.ToLower(key)
	if prev, seen := f.keys[folded]; seen {
		return fmt.Errorf("object repeats key %q as %q", prev, key)
	}
	f.keys[folded] = key
	f.member = strconv.Quote(key)
	f.expectKey = false
	return nil
}

// nextFrames returns stack after a token that is not an object key: the token
// opens or closes a frame, and a completed value makes an object expect a key
// and an array move to its next index.
func nextFrames(stack []keyFrame, tok json.Token) []keyFrame {
	path := ""
	if top := len(stack) - 1; top >= 0 {
		path = stack[top].memberPath()
	}
	switch tok {
	case json.Delim('{'):
		return append(stack, keyFrame{keys: make(map[string]string), path: path, expectKey: true})
	case json.Delim('['):
		return append(stack, keyFrame{path: path})
	case json.Delim('}'), json.Delim(']'):
		stack = stack[:len(stack)-1]
	}
	if top := len(stack) - 1; top >= 0 {
		if stack[top].keys != nil {
			stack[top].expectKey = true
		} else {
			stack[top].index++
		}
	}
	return stack
}
