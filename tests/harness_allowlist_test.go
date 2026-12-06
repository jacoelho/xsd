package tests_test

import (
	"strings"
	"testing"
)

func TestParseUnsupportedAllowlistAcceptsSchemaAndInstance(t *testing.T) {
	data := strings.Join([]string{
		"instance\tcase-a\tcase-a.v\tunsupported.dtd",
		"schema\tcase-b\tunsupported.xsd_1_1",
		"",
	}, "\n")
	unsupported, err := parseUnsupportedAllowlist(data)
	if err != nil {
		t.Fatalf("parseUnsupportedAllowlist() error = %v", err)
	}
	if len(unsupported) != 2 {
		t.Fatalf("len(unsupported) = %d, want 2", len(unsupported))
	}
	if err := unsupported.use(unsupportedKey{kind: unsupportedInstance, caseID: "case-a", instance: "case-a.v"}, "unsupported.dtd"); err != nil {
		t.Fatalf("use() error = %v", err)
	}
	if err := unsupported.use(unsupportedKey{kind: unsupportedSchema, caseID: "case-b"}, "unsupported.xsd_1_1"); err != nil {
		t.Fatalf("use() error = %v", err)
	}
}

func TestParseUnsupportedAllowlistRejectsBadLines(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
	}{
		{
			name: "malformed schema",
			data: "schema\tcase\n",
			want: "want 3",
		},
		{
			name: "schema with a source column",
			data: "schema\tw3c\tw3c/case\tunsupported.dtd\n",
			want: "want 3",
		},
		{
			name: "instance with a source column",
			data: "instance\tw3c\tw3c/case\tcase.v\tunsupported.dtd\n",
			want: "want 4",
		},
		{
			name: "unsorted",
			data: "schema\tcase-b\tunsupported.dtd\ninstance\tcase-a\tcase-a.v\tunsupported.dtd\n",
			want: "not sorted",
		},
		{
			name: "duplicate key",
			data: "schema\tcase\tunsupported.dtd\nschema\tcase\tunsupported.xsd_1_1\n",
			want: "duplicates",
		},
		{
			name: "unknown kind",
			data: "document\tcase\tunsupported.dtd\n",
			want: "unknown kind",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseUnsupportedAllowlist(tt.data)
			if err == nil {
				t.Fatal("parseUnsupportedAllowlist() succeeded")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseUnsupportedAllowlist() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestUnsupportedAllowlistUseRequiresKnownCode(t *testing.T) {
	key := unsupportedKey{kind: unsupportedSchema, caseID: "case"}
	unsupported := unsupportedAllowlist{
		key: {code: "unsupported.dtd"},
	}
	if err := unsupported.use(key, "unsupported.xsd_1_1"); err == nil {
		t.Fatal("use() accepted wrong code")
	}
	if err := unsupported.use(unsupportedKey{kind: unsupportedSchema, caseID: "other"}, "unsupported.dtd"); err == nil {
		t.Fatal("use() accepted unlisted key")
	}
	if err := unsupported.use(key, "unsupported.dtd"); err != nil {
		t.Fatalf("use() error = %v", err)
	}
	if !unsupported[key].used {
		t.Fatal("use() did not mark entry used")
	}
}
