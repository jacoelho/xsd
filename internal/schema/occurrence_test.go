package schema

import (
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/diagnostictext"
	"github.com/jacoelho/xsd/internal/vocab"
	"github.com/jacoelho/xsd/xsderrors"
)

// occurrenceTag is the minOccurs and maxOccurs of one start tag, written in
// that order.
type occurrenceTag struct {
	MinOccurs    string
	MaxOccurs    string
	HasMinOccurs bool
	HasMaxOccurs bool
}

func admitOccurrenceTag(element, parent string, tag occurrenceTag, limits compileLimits) (occurrence, error) {
	admission := newOccurrenceAdmission(xml.Name{Space: vocab.XSDNamespaceURI, Local: element}, xml.Name{Space: vocab.XSDNamespaceURI, Local: parent}, limits.MaxFiniteOccurs)
	if tag.HasMinOccurs {
		if err := admission.admitAttribute(vocab.XSDAttrMinOccurs, tag.MinOccurs); err != nil {
			return occurrence{}, err
		}
	}
	if tag.HasMaxOccurs {
		if err := admission.admitAttribute(vocab.XSDAttrMaxOccurs, tag.MaxOccurs); err != nil {
			return occurrence{}, err
		}
	}
	return admission.complete()
}

func TestOccurrenceAdmissionOfParticle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		attrs    occurrenceTag
		limits   compileLimits
		want     occurrence
		wantCode xsderrors.Code
		wantText string
	}{
		{
			name: "defaults",
			want: occurrence{Min: 1, Max: 1},
		},
		{
			name:  "trims XML whitespace and plus",
			attrs: occurrenceTag{MinOccurs: "\t+0002\n", MaxOccurs: "\r0003 ", HasMinOccurs: true, HasMaxOccurs: true},
			want:  occurrence{Min: 2, Max: 3},
		},
		{
			name:  "zero",
			attrs: occurrenceTag{MinOccurs: "0", MaxOccurs: "0", HasMinOccurs: true, HasMaxOccurs: true},
			want:  occurrence{},
		},
		{
			name:  "unbounded",
			attrs: occurrenceTag{MinOccurs: "2", MaxOccurs: " unbounded\t", HasMinOccurs: true, HasMaxOccurs: true},
			want:  occurrence{Min: 2, Unbounded: true},
		},
		{
			name:     "max less than min",
			attrs:    occurrenceTag{MinOccurs: "2", MaxOccurs: "1", HasMinOccurs: true, HasMaxOccurs: true},
			wantCode: xsderrors.CodeSchemaOccurrence,
			wantText: "maxOccurs is less than minOccurs",
		},
		{
			name:     "min over uint32 above default max",
			attrs:    occurrenceTag{MinOccurs: "4294967296", HasMinOccurs: true},
			wantCode: xsderrors.CodeSchemaOccurrence,
			wantText: "maxOccurs is less than minOccurs",
		},
		{
			name:     "min over uint32 with unbounded max",
			attrs:    occurrenceTag{MinOccurs: "4294967296", MaxOccurs: "unbounded", HasMinOccurs: true, HasMaxOccurs: true},
			wantCode: xsderrors.CodeSchemaLimit,
			wantText: "minOccurs exceeds uint32 limit",
		},
		{
			name:     "max over uint32",
			attrs:    occurrenceTag{MaxOccurs: "4294967296", HasMaxOccurs: true},
			wantCode: xsderrors.CodeSchemaLimit,
			wantText: "maxOccurs exceeds uint32 limit",
		},
		{
			name:     "max over configured limit",
			attrs:    occurrenceTag{MaxOccurs: "11", HasMaxOccurs: true},
			limits:   compileLimits{MaxFiniteOccurs: 10},
			wantCode: xsderrors.CodeSchemaLimit,
			wantText: "maxOccurs exceeds MaxFiniteOccurs=10",
		},
		{
			name:   "max equals configured limit",
			attrs:  occurrenceTag{MaxOccurs: "10", HasMaxOccurs: true},
			limits: compileLimits{MaxFiniteOccurs: 10},
			want:   occurrence{Min: 1, Max: 10},
		},
		{
			name:  "max uint32 accepted",
			attrs: occurrenceTag{MaxOccurs: "4294967295", HasMaxOccurs: true},
			want:  occurrence{Min: 1, Max: ^uint32(0)},
		},
		{name: "long zero prefixes", attrs: occurrenceTag{MinOccurs: strings.Repeat("0", 1024) + "2", MaxOccurs: strings.Repeat("0", 1024) + "3", HasMinOccurs: true, HasMaxOccurs: true}, want: occurrence{Min: 2, Max: 3}},
		{name: "long all zero", attrs: occurrenceTag{MinOccurs: strings.Repeat("0", 1024), MaxOccurs: strings.Repeat("0", 1024), HasMinOccurs: true, HasMaxOccurs: true}},
		{name: "negative zero min", attrs: occurrenceTag{MinOccurs: "-0", HasMinOccurs: true}, want: occurrence{Max: 1}},
		{name: "negative zero max below default min", attrs: occurrenceTag{MaxOccurs: "-0", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: "maxOccurs is less than minOccurs"},
		{name: "negative zero bounds", attrs: occurrenceTag{MinOccurs: "-0", MaxOccurs: "-0", HasMinOccurs: true, HasMaxOccurs: true}},
		{name: "long negative zero with whitespace", attrs: occurrenceTag{MinOccurs: "\t-" + strings.Repeat("0", 1024) + "\n", MaxOccurs: "\r-" + strings.Repeat("0", 1024) + " ", HasMinOccurs: true, HasMaxOccurs: true}},
		{name: "huge magnitude", attrs: occurrenceTag{MaxOccurs: strings.Repeat("9", 256), HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaLimit, wantText: "maxOccurs exceeds uint32 limit"},
		{name: "minimum limit error first", attrs: occurrenceTag{MinOccurs: "4294967296", MaxOccurs: "4294967297", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaLimit, wantText: "minOccurs exceeds uint32 limit"},
		{name: "ordering before configured cap", attrs: occurrenceTag{MinOccurs: "12", MaxOccurs: "11", HasMinOccurs: true, HasMaxOccurs: true}, limits: compileLimits{MaxFiniteOccurs: 10}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: "maxOccurs is less than minOccurs"},
		{name: "ordering before uint32 cap", attrs: occurrenceTag{MinOccurs: "4294967297", MaxOccurs: "4294967296", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: "maxOccurs is less than minOccurs"},
		{name: "ordering over uint32 by digit count", attrs: occurrenceTag{MinOccurs: "+00010000000000", MaxOccurs: "9999999999", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: "maxOccurs is less than minOccurs"},
		{name: "ordering over uint32 by digits", attrs: occurrenceTag{MinOccurs: "9999999999", MaxOccurs: "5000000000", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: "maxOccurs is less than minOccurs"},
		{name: "ordered over uint32 is a limit", attrs: occurrenceTag{MinOccurs: "0005000000000", MaxOccurs: "10000000000", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaLimit, wantText: "minOccurs exceeds uint32 limit"},
		{name: "equal over uint32 is a limit", attrs: occurrenceTag{MinOccurs: "9999999999", MaxOccurs: "+09999999999", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaLimit, wantText: "minOccurs exceeds uint32 limit"},
		{name: "uint32 cap with large configured cap", attrs: occurrenceTag{MaxOccurs: "4294967296", HasMaxOccurs: true}, limits: compileLimits{MaxFiniteOccurs: ^uint64(0)}, wantCode: xsderrors.CodeSchemaLimit, wantText: "maxOccurs exceeds uint32 limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := admitOccurrenceTag(vocab.XSDElemElement, vocab.XSDElemSequence, tt.attrs, tt.limits)
			if tt.wantCode != "" {
				expectDiagnostic(t, err, xsderrors.CategorySchema, tt.wantCode)
				if !strings.Contains(err.Error(), tt.wantText) {
					t.Fatalf("occurrence admission error = %v, want text %q", err, tt.wantText)
				}
				return
			}
			if err != nil {
				t.Fatalf("occurrence admission error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("occurrence admission = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestOccurrenceAdmissionOfAllGroupAndMember(t *testing.T) {
	t.Parallel()

	const (
		groupText  = "xs:all occurrence must be zero or one"
		memberText = "xs:all particles cannot repeat"
	)
	tests := []struct {
		name     string
		element  string
		parent   string
		attrs    occurrenceTag
		limits   compileLimits
		want     occurrence
		wantCode xsderrors.Code
		wantText string
	}{
		{name: "all defaults", element: "all", parent: "complexType", want: occurrence{Min: 1, Max: 1}},
		{name: "all optional", element: "all", parent: "complexType", attrs: occurrenceTag{MinOccurs: "0", HasMinOccurs: true}, want: occurrence{Max: 1}},
		{name: "all minOccurs two", element: "all", parent: "complexType", attrs: occurrenceTag{MinOccurs: "2", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs zero", element: "all", parent: "complexType", attrs: occurrenceTag{MinOccurs: "0", MaxOccurs: "0", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs unbounded", element: "all", parent: "complexType", attrs: occurrenceTag{MaxOccurs: "unbounded", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all minOccurs above uint32", element: "all", parent: "complexType", attrs: occurrenceTag{MinOccurs: "4294967296", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs above uint32", element: "all", parent: "complexType", attrs: occurrenceTag{MaxOccurs: "4294967296", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs above configured limit", element: "all", parent: "complexType", attrs: occurrenceTag{MaxOccurs: "3", HasMaxOccurs: true}, limits: compileLimits{MaxFiniteOccurs: 2}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all at the lowest configured limit", element: "all", parent: "complexType", limits: compileLimits{MaxFiniteOccurs: 1}, want: occurrence{Min: 1, Max: 1}},
		{name: "all minOccurs range before maxOccurs limit", element: "all", parent: "complexType", attrs: occurrenceTag{MinOccurs: "2", MaxOccurs: "4294967296", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "member optional", element: "element", parent: "all", attrs: occurrenceTag{MinOccurs: "0", MaxOccurs: "1", HasMinOccurs: true, HasMaxOccurs: true}, want: occurrence{Max: 1}},
		{name: "member absent", element: "element", parent: "all", attrs: occurrenceTag{MinOccurs: "0", MaxOccurs: "0", HasMinOccurs: true, HasMaxOccurs: true}, want: occurrence{}},
		{name: "member maxOccurs two", element: "element", parent: "all", attrs: occurrenceTag{MaxOccurs: "2", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: memberText},
		{name: "member maxOccurs unbounded", element: "element", parent: "all", attrs: occurrenceTag{MaxOccurs: "unbounded", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: memberText},
		{name: "member minOccurs two", element: "element", parent: "all", attrs: occurrenceTag{MinOccurs: "2", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: memberText},
		{name: "member minOccurs above uint32", element: "element", parent: "all", attrs: occurrenceTag{MinOccurs: "4294967296", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: memberText},
		{name: "member maxOccurs above uint32", element: "element", parent: "all", attrs: occurrenceTag{MaxOccurs: "4294967296", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: memberText},
		{name: "member maxOccurs above configured limit", element: "element", parent: "all", attrs: occurrenceTag{MaxOccurs: "2", HasMaxOccurs: true}, limits: compileLimits{MaxFiniteOccurs: 1}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: memberText},
		{name: "member maxOccurs below minOccurs", element: "element", parent: "all", attrs: occurrenceTag{MinOccurs: "1", MaxOccurs: "0", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: "maxOccurs is less than minOccurs"},
		{name: "element of a sequence repeats", element: "element", parent: "sequence", attrs: occurrenceTag{MaxOccurs: "2", HasMaxOccurs: true}, want: occurrence{Min: 1, Max: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := admitOccurrenceTag(tt.element, tt.parent, tt.attrs, tt.limits)
			if tt.wantCode != "" {
				expectDiagnostic(t, err, xsderrors.CategorySchema, tt.wantCode)
				if !strings.Contains(err.Error(), tt.wantText) {
					t.Fatalf("occurrence admission error = %v, want text %q", err, tt.wantText)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("occurrence admission = %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}

func TestOccurrenceOfModelGroupReferenceIsDecidedWithTheReferencedCompositor(t *testing.T) {
	t.Parallel()

	const (
		groupText    = "xs:all occurrence must be zero or one"
		relationText = "maxOccurs is less than minOccurs"
	)
	tests := []struct {
		name     string
		kind     modelKind
		attrs    occurrenceTag
		limits   compileLimits
		want     occurrence
		wantCode xsderrors.Code
		wantText string
	}{
		{name: "all defaults", kind: modelAll, want: occurrence{Min: 1, Max: 1}},
		{name: "all optional", kind: modelAll, attrs: occurrenceTag{MinOccurs: "0", HasMinOccurs: true}, want: occurrence{Max: 1}},
		{name: "all minOccurs two", kind: modelAll, attrs: occurrenceTag{MinOccurs: "2", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs unbounded", kind: modelAll, attrs: occurrenceTag{MaxOccurs: "unbounded", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all minOccurs above uint32", kind: modelAll, attrs: occurrenceTag{MinOccurs: "4294967296", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs above uint32", kind: modelAll, attrs: occurrenceTag{MaxOccurs: "4294967296", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all maxOccurs above configured limit", kind: modelAll, attrs: occurrenceTag{MaxOccurs: "3", HasMaxOccurs: true}, limits: compileLimits{MaxFiniteOccurs: 2}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "all range before relation", kind: modelAll, attrs: occurrenceTag{MinOccurs: "2", MaxOccurs: "1", HasMinOccurs: true, HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: groupText},
		{name: "sequence repeats", kind: modelSequence, attrs: occurrenceTag{MinOccurs: "2", MaxOccurs: "unbounded", HasMinOccurs: true, HasMaxOccurs: true}, want: occurrence{Min: 2, Unbounded: true}},
		{name: "sequence maxOccurs above uint32", kind: modelSequence, attrs: occurrenceTag{MaxOccurs: "4294967296", HasMaxOccurs: true}, wantCode: xsderrors.CodeSchemaLimit, wantText: "maxOccurs exceeds uint32 limit"},
		{name: "choice maxOccurs above configured limit", kind: modelChoice, attrs: occurrenceTag{MaxOccurs: "3", HasMaxOccurs: true}, limits: compileLimits{MaxFiniteOccurs: 2}, wantCode: xsderrors.CodeSchemaLimit, wantText: "maxOccurs exceeds MaxFiniteOccurs=2"},
		{name: "sequence relation before cap", kind: modelSequence, attrs: occurrenceTag{MinOccurs: "4294967296", HasMinOccurs: true}, wantCode: xsderrors.CodeSchemaOccurrence, wantText: relationText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			admission := admitModelGroupReferenceTag(t, tt.attrs, tt.limits)
			if nothing, err := admission.referencesNothing(); nothing || err != nil {
				t.Fatalf("referencesNothing() = %t, %v, want false, nil", nothing, err)
			}
			got, err := admission.completeReference(tt.kind)
			if tt.wantCode != "" {
				expectDiagnostic(t, err, xsderrors.CategorySchema, tt.wantCode)
				if !strings.Contains(err.Error(), tt.wantText) {
					t.Fatalf("completeReference() error = %v, want text %q", err, tt.wantText)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("completeReference() = %+v, %v, want %+v", got, err, tt.want)
			}
		})
	}
}

func TestModelGroupReferenceWithMaxOccursZeroReferencesNothing(t *testing.T) {
	t.Parallel()

	nothing, err := admitModelGroupReferenceTag(t, occurrenceTag{MinOccurs: "0", MaxOccurs: "0", HasMinOccurs: true, HasMaxOccurs: true}, compileLimits{}).referencesNothing()
	if !nothing || err != nil {
		t.Fatalf("referencesNothing() = %t, %v, want true, nil", nothing, err)
	}
	nothing, err = admitModelGroupReferenceTag(t, occurrenceTag{MaxOccurs: "0", HasMaxOccurs: true}, compileLimits{}).referencesNothing()
	expectDiagnostic(t, err, xsderrors.CategorySchema, xsderrors.CodeSchemaOccurrence)
	if nothing {
		t.Fatal("referencesNothing() = true for minOccurs above maxOccurs 0")
	}
}

func admitModelGroupReferenceTag(t *testing.T, tag occurrenceTag, limits compileLimits) *occurrenceAdmission {
	t.Helper()
	admission := newOccurrenceAdmission(xml.Name{Space: vocab.XSDNamespaceURI, Local: vocab.XSDElemGroup}, xml.Name{Space: vocab.XSDNamespaceURI, Local: vocab.XSDElemSequence}, limits.MaxFiniteOccurs)
	if !admission.deferred() {
		t.Fatal("xs:group start tag decides its occurrence before the group resolves")
	}
	if tag.HasMinOccurs {
		if err := admission.admitAttribute(vocab.XSDAttrMinOccurs, tag.MinOccurs); err != nil {
			t.Fatalf("admit minOccurs: %v", err)
		}
	}
	if tag.HasMaxOccurs {
		if err := admission.admitAttribute(vocab.XSDAttrMaxOccurs, tag.MaxOccurs); err != nil {
			t.Fatalf("admit maxOccurs: %v", err)
		}
	}
	return &admission
}

func TestOccurrenceLexicalForm(t *testing.T) {
	t.Parallel()

	overflow := strings.Repeat("9", 256)
	tests := []struct {
		name          string
		attr          string
		value         string
		wantCount     uint64
		wantUnbounded bool
		wantInvalid   bool
	}{
		{name: "minOccurs count", attr: "minOccurs", value: "\t+0002\n", wantCount: 2},
		{name: "minOccurs negative zero", attr: "minOccurs", value: "-0"},
		{name: "minOccurs word", attr: "minOccurs", value: "x", wantInvalid: true},
		{name: "minOccurs unbounded", attr: "minOccurs", value: "unbounded", wantInvalid: true},
		{name: "minOccurs negative", attr: "minOccurs", value: "-1", wantInvalid: true},
		{name: "minOccurs negative zero with suffix", attr: "minOccurs", value: "-0x", wantInvalid: true},
		{name: "minOccurs sign only", attr: "minOccurs", value: "-", wantInvalid: true},
		{name: "minOccurs empty", attr: "minOccurs", value: "", wantInvalid: true},
		{name: "maxOccurs count", attr: "maxOccurs", value: "\r0003 ", wantCount: 3},
		{name: "maxOccurs unbounded", attr: "maxOccurs", value: " unbounded\t", wantUnbounded: true},
		{name: "maxOccurs decimal", attr: "maxOccurs", value: "1.5", wantInvalid: true},
		{name: "maxOccurs negative", attr: "maxOccurs", value: "-1", wantInvalid: true},
		{name: "maxOccurs negative zero decimal", attr: "maxOccurs", value: "-0.0", wantInvalid: true},
		{name: "maxOccurs overflow with malformed tail", attr: "maxOccurs", value: overflow + "x", wantInvalid: true},
		{name: "maxOccurs capitalised unbounded", attr: "maxOccurs", value: "Unbounded", wantInvalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got maxOccursValue
			var err error
			if tt.attr == "minOccurs" {
				got.count, err = parseMinOccursLexical(tt.value)
			} else {
				got, err = parseMaxOccursLexical(tt.value)
			}
			if tt.wantInvalid {
				assertOccurrenceDiagnostic(t, err, "invalid "+tt.attr+" "+diagnostictext.Quote(tt.value))
				return
			}
			if err != nil {
				t.Fatalf("%s %q error = %v", tt.attr, tt.value, err)
			}
			if got.count.value != tt.wantCount || got.unbounded != tt.wantUnbounded {
				t.Fatalf("%s %q = %+v, want count %d unbounded %t", tt.attr, tt.value, got, tt.wantCount, tt.wantUnbounded)
			}
		})
	}
}

func TestOccurrenceOverflowIsLexicallyValid(t *testing.T) {
	t.Parallel()

	overflow := strings.Repeat("9", 256)
	minimum, err := parseMinOccursLexical(overflow)
	if err != nil || minimum.value <= maxUint32Value {
		t.Fatalf("minOccurs overflow = %+v, %v, want a count above uint32", minimum, err)
	}
	maximum, err := parseMaxOccursLexical(overflow)
	if err != nil || maximum.unbounded || maximum.count.value <= maxUint32Value {
		t.Fatalf("maxOccurs overflow = %+v, %v, want a count above uint32", maximum, err)
	}
}

func assertOccurrenceDiagnostic(tb testing.TB, err error, message string) {
	tb.Helper()
	d, ok := errors.AsType[*xsderrors.Error](err)
	if !ok || d.Category() != xsderrors.CategorySchema || d.Code() != xsderrors.CodeSchemaOccurrence || d.Message() != message {
		tb.Fatalf("diagnostic = %v, want schema.occurrence %q", err, message)
	}
}

func BenchmarkOccurrenceAdmission(b *testing.B) {
	zeros := strings.Repeat("0", 4096)
	cases := []struct {
		name, min, max string
		want           occurrence
	}{
		{"Short", "+2", "+4", occurrence{Min: 2, Max: 4}},
		{"LongZeros", "+" + zeros + "1", "+" + zeros + "4", occurrence{Min: 1, Max: 4}},
		{"AllZero", zeros, zeros, occurrence{}},
	}
	for _, c := range cases {
		b.Run(c.name, func(b *testing.B) {
			attrs := occurrenceTag{MinOccurs: c.min, MaxOccurs: c.max, HasMinOccurs: true, HasMaxOccurs: true}
			var last occurrence
			pre, err := admitOccurrenceTag(vocab.XSDElemElement, vocab.XSDElemSequence, attrs, compileLimits{})
			if err != nil || pre != c.want {
				b.Fatalf("preflight %v %v", pre, err)
			}
			b.ReportAllocs()
			for b.Loop() {
				var err error
				last, err = admitOccurrenceTag(vocab.XSDElemElement, vocab.XSDElemSequence, attrs, compileLimits{})
				if err != nil {
					b.Fatal(err)
				}
			}
			if last != c.want {
				b.Fatalf("postflight %v", last)
			}
		})
	}
	b.Run("OverflowMalformed", func(b *testing.B) {
		const value = "42949672960x"
		const message = `invalid maxOccurs "42949672960x"`
		_, err := parseMaxOccursLexical(value)
		assertOccurrenceDiagnostic(b, err, message)
		b.ReportAllocs()
		for b.Loop() {
			_, err = parseMaxOccursLexical(value)
			if err == nil {
				b.Fatal("malformed maxOccurs was accepted")
			}
		}
		assertOccurrenceDiagnostic(b, err, message)
	})
}
