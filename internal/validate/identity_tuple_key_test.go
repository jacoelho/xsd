package validate

import "testing"

func TestIdentityTupleKeysOfDistinctRowsWithOneFieldCountDiffer(t *testing.T) {
	t.Parallel()
	tuples := [][]string{
		{"a", "b"},
		{"ab", ""},
		{"", "ab"},
		{"a\x1fb", "c"},
		{"a", "b\x1fc"},
		{"\x01a", "b"},
		{"\x01", "a\x01b"},
		{"", "\x01a\x01b"},
		{"a", "b", "c"},
		{"a\x1fb", "c", ""},
		{"a", "b\x1fc", ""},
		{"a", "", "\x01b\x01c"},
		{"", "a", "\x01b\x01c"},
		{"a\x01b", "", "c"},
	}
	type tableKey struct {
		key    string
		fields int
	}
	seen := make(map[tableKey][]string, len(tuples))
	for _, tuple := range tuples {
		fields := make([]identityFieldValue, len(tuple))
		for i, field := range tuple {
			fields[i] = identityFieldValue{value: field, textBytes: len(field), state: identityFieldPresent}
		}
		key, err := identityTupleKey(identityTestContext("/row", 1, 1), fields, testIdentityLimits)
		if err != nil {
			t.Fatalf("identityTupleKey(%q) error = %v", tuple, err)
		}
		row := tableKey{key: key, fields: len(tuple)}
		if other, shared := seen[row]; shared {
			t.Errorf("tuples %q and %q share the key %q", other, tuple, key)
		}
		seen[row] = tuple
	}
}
