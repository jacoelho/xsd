package corpus

import (
	"encoding/json/v2"
	"fmt"
	"io/fs"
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

// decodeJSON decodes the one JSON value of data into v. Every key of data must
// name a declared field, or a map entry, with its exact spelling, and once.
func decodeJSON(data []byte, v any) error {
	return json.Unmarshal(data, v, json.RejectUnknownMembers(true))
}
