package schema

import (
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestAdmittedWildcardDenotesItsNamespaces(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		namespace  string
		absent     bool
		target     string
		process    ProcessContents
		wantMode   wildcardMode
		wantNS     []string
		wantOther  string
		wantNoName bool
	}{
		{name: "absent namespace is any", absent: true, wantMode: wildcardAny, wantNoName: true},
		{name: "other uses target namespace", namespace: "##other", target: "urn:t", wantMode: wildcardOther, wantOther: "urn:t"},
		{name: "local", namespace: "##local", wantMode: wildcardLocal, wantNoName: true},
		{name: "target namespace", namespace: "##targetNamespace", target: "urn:t", wantMode: wildcardTargetNamespace, wantNS: []string{"urn:t"}},
		{
			name:      "list normalizes XML whitespace and duplicates",
			namespace: "urn:b\t##local\nurn:a\rurn:b ##targetNamespace",
			target:    "urn:t",
			process:   ProcessLax,
			wantMode:  wildcardList,
			wantNS:    []string{"", "urn:b", "urn:a", "urn:t"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			names, nameErr := newNameTable(64, []string{EmptyNamespaceURI}, nil)
			if nameErr != nil {
				t.Fatal(nameErr)
			}
			interner := newNameInterner(&names)
			if tt.wantNoName {
				interner = nameInterner{}
			}
			var syntax wildcardNamespaceSyntax
			if !tt.absent {
				var err error
				if syntax, err = parseWildcardNamespaceSyntax(tt.namespace); err != nil {
					t.Fatalf("parseWildcardNamespaceSyntax(%q) error = %v", tt.namespace, err)
				}
			}
			got, err := newWildcardRuntime(interner, syntax, tt.process, tt.target)
			if err != nil {
				t.Fatalf("newWildcardRuntime() error = %v", err)
			}
			if got.Mode != tt.wantMode || got.Process != tt.process {
				t.Fatalf("newWildcardRuntime() = %#v, want mode %d process %d", got, tt.wantMode, tt.process)
			}
			if tt.wantOther != "" && got.OtherThan != wildcardNamespaceIDForTest(t, &names, tt.wantOther) {
				t.Fatalf("OtherThan = %d, want namespace %q", got.OtherThan, tt.wantOther)
			}
			if tt.wantNS != nil {
				var want []namespaceID
				for _, uri := range tt.wantNS {
					want = append(want, wildcardNamespaceIDForTest(t, &names, uri))
				}
				if !slices.Equal(got.Namespaces, want) {
					t.Fatalf("Namespaces = %v, want %v", got.Namespaces, want)
				}
			}
		})
	}
}

func TestWildcardRequiresNamespaceInternerWhenInterning(t *testing.T) {
	t.Parallel()

	_, err := newWildcardRuntime(nameInterner{}, wildcardNamespaceSyntax{mode: wildcardOther}, processStrict, "")
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

func wildcardNamespaceIDForTest(t *testing.T, names *nameTable, uri string) namespaceID {
	t.Helper()
	id, ok := names.LookupNamespace(uri)
	if !ok {
		t.Fatalf("namespace was not interned: %q", uri)
	}
	return id
}

func TestWildcardNamespaceSyntax(t *testing.T) {
	t.Parallel()

	for _, value := range []string{"", "##any", "##other", "##local", "##targetNamespace", "urn:b\t##local\nurn:a\rurn:b ##targetNamespace"} {
		if _, err := parseWildcardNamespaceSyntax(value); err != nil {
			t.Errorf("parseWildcardNamespaceSyntax(%q) = %v, want no error", value, err)
		}
	}
	for value, token := range map[string]string{
		"##bogus":       "##bogus",
		"urn:a ##bogus": "##bogus",
		"urn:a %zz":     "%zz",
		"##any urn:a":   "##any",
		"urn:a ##other": "##other",
		" ##any":        "##any",
	} {
		_, err := parseWildcardNamespaceSyntax(value)
		if err == nil {
			t.Errorf("parseWildcardNamespaceSyntax(%q) accepted the value", value)
			continue
		}
		expectInvalidAttributeMessage(t, err, "invalid wildcard namespace "+diagnostictext.Quote(token))
	}
}

func TestWildcardProcessContentsSyntax(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]ProcessContents{"strict": processStrict, "lax": ProcessLax, "skip": ProcessSkip} {
		got, err := parseWildcardProcessContents(value)
		if err != nil || got != want {
			t.Errorf("processContents %q = %d, %v, want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"", "open", "Lax", " lax"} {
		_, err := parseWildcardProcessContents(value)
		if err == nil {
			t.Errorf("processContents %q was accepted", value)
			continue
		}
		expectInvalidAttributeMessage(t, err, "invalid processContents")
	}
}
