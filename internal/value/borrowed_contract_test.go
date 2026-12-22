package value_test

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xsdregex"
)

// Reasons ValidateBytes may validate a value from a copy. Any shape or value
// without one must validate from the borrowed bytes.
const (
	copyNoScanner     = "the lexical space has no scanner over borrowed text"
	copyValueSpace    = "the facet compares in the value space"
	copyOctetLength   = "the length facets of a binary type count octets"
	copyExclusive     = "an exclusive bound has no text comparison"
	copyNegativeBound = "a negative decimal bound has no text comparison"
	copyWhitespace    = "the value needs whitespace normalization"
	copyListLength    = "only minLength of an NMTOKENS list has a check on text"
)

// borrowedFacet is one facet a restriction may carry. A restriction holds at
// most one facet per slot.
type borrowedFacet struct {
	name  string
	slot  string
	copy  string
	apply func(testing.TB, *value.FacetText)
}

// borrowedBuiltin is a builtin restricted by each of its facets and by each
// pair of them, and probed with the lexical grid named grid.
type borrowedBuiltin struct {
	name   string
	grid   string
	copy   string
	facets []borrowedFacet
	// list marks a list type: its scanner reads the items between whitespace
	// in the borrowed bytes, so whitespace never causes a copy, and it charges
	// each item besides the value (TestValidateBytesNMTokensListChargesEveryItem).
	list bool
}

func restrictCardinality(name, slot, reason string, n uint32, field func(*value.FacetText) *value.CardinalityFacet) borrowedFacet {
	return borrowedFacet{name: fmt.Sprintf("%s=%d", name, n), slot: slot, copy: reason, apply: func(_ testing.TB, f *value.FacetText) {
		*field(f) = value.CardinalityFacet{Value: n, Present: true}
	}}
}

func restrictMinLength(n uint32) borrowedFacet {
	return restrictCardinality("minLength", "length", "", n, func(f *value.FacetText) *value.CardinalityFacet { return &f.MinLength })
}

func restrictMaxLength(n uint32, reason string) borrowedFacet {
	return restrictCardinality("maxLength", "length", reason, n, func(f *value.FacetText) *value.CardinalityFacet { return &f.MaxLength })
}

func restrictLength(n uint32, reason string) borrowedFacet {
	return restrictCardinality("length", "length", reason, n, func(f *value.FacetText) *value.CardinalityFacet { return &f.Length })
}

func restrictTotalDigits(n uint32) borrowedFacet {
	return restrictCardinality("totalDigits", "totalDigits", "", n, func(f *value.FacetText) *value.CardinalityFacet { return &f.TotalDigits })
}

func restrictFractionDigits(n uint32) borrowedFacet {
	return restrictCardinality("fractionDigits", "fractionDigits", "", n, func(f *value.FacetText) *value.CardinalityFacet { return &f.FractionDigits })
}

func restrictBound(name, slot, lexical, reason string, field func(*value.FacetText) *value.BoundText) borrowedFacet {
	return borrowedFacet{name: name + "=" + lexical, slot: slot, copy: reason, apply: func(_ testing.TB, f *value.FacetText) {
		*field(f) = value.BoundText{Lexical: lexical, Present: true}
	}}
}

func restrictMinInclusive(lexical, reason string) borrowedFacet {
	return restrictBound("minInclusive", "lower", lexical, reason, func(f *value.FacetText) *value.BoundText { return &f.MinInclusive })
}

func restrictMaxInclusive(lexical, reason string) borrowedFacet {
	return restrictBound("maxInclusive", "upper", lexical, reason, func(f *value.FacetText) *value.BoundText { return &f.MaxInclusive })
}

func restrictMinExclusive(lexical string) borrowedFacet {
	return restrictBound("minExclusive", "lower", lexical, copyExclusive, func(f *value.FacetText) *value.BoundText { return &f.MinExclusive })
}

func restrictMaxExclusive(lexical string) borrowedFacet {
	return restrictBound("maxExclusive", "upper", lexical, copyExclusive, func(f *value.FacetText) *value.BoundText { return &f.MaxExclusive })
}

func restrictPattern(expr string) borrowedFacet {
	return borrowedFacet{name: "pattern=" + expr, slot: "pattern", apply: func(tb testing.TB, f *value.FacetText) {
		tb.Helper()
		pattern, err := xsdregex.Compile(expr)
		if err != nil {
			tb.Fatal(err)
		}
		f.Patterns = []*value.Pattern{pattern}
	}}
}

func restrictEnumeration(reason string, lexicals ...string) borrowedFacet {
	return borrowedFacet{name: "enumeration=" + strings.Join(lexicals, "|"), slot: "enumeration", copy: reason, apply: func(_ testing.TB, f *value.FacetText) {
		for _, lexical := range lexicals {
			f.Enumeration = append(f.Enumeration, value.LiteralText{Lexical: lexical, Resolver: lawResolver()})
		}
	}}
}

// restrictScanned returns the facets of a primitive whose values are ordered
// and compared in the value space: only its pattern reads the text.
func restrictScanned(pattern, literal string) []borrowedFacet {
	return []borrowedFacet{
		restrictPattern(pattern), restrictMinInclusive(literal, copyValueSpace), restrictMaxInclusive(literal, copyValueSpace),
		restrictEnumeration(copyValueSpace, literal),
	}
}

var borrowedBuiltins = []borrowedBuiltin{
	{name: "string", grid: "string", facets: []borrowedFacet{
		restrictMinLength(1), restrictMaxLength(1, ""), restrictLength(2, ""), restrictPattern("[a-z ]*"), restrictEnumeration("", "a", "ab", "a b"),
	}},
	{name: "normalizedString", grid: "string", facets: []borrowedFacet{
		restrictMinLength(1), restrictMaxLength(1, ""), restrictLength(2, ""), restrictPattern("[a-z ]*"), restrictEnumeration("", "a", "ab", "a b"),
	}},
	{name: "token", grid: "string", facets: []borrowedFacet{
		restrictMinLength(1), restrictMaxLength(1, ""), restrictLength(2, ""), restrictPattern("[a-z ]*"), restrictEnumeration("", "a", "ab", "a b"),
	}},
	{name: "NMTOKEN", grid: "string", facets: []borrowedFacet{
		restrictMinLength(2), restrictMaxLength(1, ""), restrictPattern("[a-z]*"), restrictEnumeration("", "a", "ab"),
	}},
	{name: "Name", grid: "string", facets: []borrowedFacet{
		restrictMinLength(2), restrictMaxLength(1, ""), restrictPattern("[a-z]*"), restrictEnumeration("", "a", "a:b"),
	}},
	{name: "NCName", grid: "string", facets: []borrowedFacet{
		restrictMinLength(2), restrictMaxLength(1, ""), restrictPattern("[a-z]*"), restrictEnumeration("", "a", "ab"),
	}},
	{name: "NMTOKENS", grid: "string", list: true, facets: []borrowedFacet{
		restrictMinLength(2), restrictMaxLength(1, copyListLength),
	}},
	{name: "language", grid: "string", facets: []borrowedFacet{
		restrictMaxLength(1, ""), restrictPattern("[a-z]*"), restrictEnumeration("", "a", "ab"),
	}},
	{name: "boolean", grid: "boolean", facets: []borrowedFacet{restrictPattern("true|false")}},
	{name: "decimal", grid: "decimal", facets: []borrowedFacet{
		restrictTotalDigits(2), restrictFractionDigits(1), restrictPattern("[0-9.]*"), restrictEnumeration(copyValueSpace, "1", "0.5"),
		restrictMinInclusive("0", ""), restrictMaxInclusive("1", ""), restrictMinInclusive("-1", copyNegativeBound), restrictMinExclusive("0"), restrictMaxExclusive("1"),
	}},
	{name: "integer", grid: "integer", facets: []borrowedFacet{
		restrictTotalDigits(2), restrictPattern("[0-9]*"), restrictEnumeration(copyValueSpace, "1", "10"),
		restrictMinInclusive("0", ""), restrictMaxInclusive("9", ""), restrictMinInclusive("-9", ""), restrictMinExclusive("0"),
	}},
	{name: "int", grid: "integer", facets: []borrowedFacet{
		restrictTotalDigits(2), restrictPattern("[0-9]*"), restrictMinInclusive("0", ""), restrictMaxInclusive("9", ""),
	}},
	{name: "nonNegativeInteger", grid: "integer", facets: []borrowedFacet{
		restrictTotalDigits(1), restrictPattern("[0-9]*"), restrictMinInclusive("1", ""), restrictMaxInclusive("9", ""),
	}},
	{name: "float", grid: "float", facets: restrictScanned("[^-]*", "1")},
	{name: "double", grid: "double", facets: restrictScanned("[^-]*", "1")},
	{name: "duration", grid: "duration", facets: restrictScanned("[^-]*", "P1D")},
	{name: "dateTime", grid: "dateTime", facets: restrictScanned("[^Z]*", "2000-01-01T12:00:00")},
	{name: "time", grid: "time", facets: restrictScanned("[^Z]*", "12:00:00")},
	{name: "date", grid: "date", facets: restrictScanned("[^Z]*", "2000-01-02")},
	{name: "gYearMonth", grid: "gYearMonth", facets: restrictScanned("[^Z]*", "2000-02")},
	{name: "gYear", grid: "gYear", facets: restrictScanned("[^Z]*", "2000")},
	{name: "gMonthDay", grid: "gMonthDay", facets: restrictScanned("[^Z]*", "--02-28")},
	{name: "gDay", grid: "gDay", facets: restrictScanned("[^Z]*", "---15")},
	{name: "gMonth", grid: "gMonth", facets: restrictScanned("[^Z]*", "--06")},
	{name: "hexBinary", grid: "hexBinary", facets: []borrowedFacet{
		restrictMaxLength(1, copyOctetLength), restrictPattern("[0-9a-f]*"), restrictEnumeration(copyValueSpace, "0a"),
	}},
	{name: "base64Binary", grid: "base64Binary", facets: []borrowedFacet{
		restrictMaxLength(1, copyOctetLength), restrictPattern("[A-Z=]*"), restrictPattern("[A-Z= ]+"), restrictEnumeration(copyValueSpace, "AQ=="),
	}},
	{name: "anyURI", grid: "anyURI", facets: []borrowedFacet{
		restrictMinLength(1), restrictMaxLength(2, ""), restrictPattern("[a-z]*"), restrictEnumeration("", "a"),
	}},
	{name: "QName", grid: "QName", copy: copyNoScanner, facets: []borrowedFacet{
		restrictPattern("[pq]:.*"), restrictEnumeration("", "p:x"),
	}},
}

type borrowedShape struct {
	builtin borrowedBuiltin
	facets  []borrowedFacet
}

func (s borrowedShape) String() string {
	names := make([]string, len(s.facets))
	for i, facet := range s.facets {
		names[i] = facet.name
	}
	return s.builtin.name + "{" + strings.Join(names, ",") + "}"
}

// copyReason is why every value of the shape is validated from a copy.
func (s borrowedShape) copyReason() string {
	reason := s.builtin.copy
	for _, facet := range s.facets {
		if reason == "" {
			reason = facet.copy
		}
	}
	return reason
}

func (s borrowedShape) readsNormalizedText() bool {
	if s.builtin.name == "base64Binary" {
		return slices.ContainsFunc(s.facets, func(f borrowedFacet) bool { return f.slot == "pattern" })
	}
	return !s.builtin.list
}

// shapes returns the builtin unrestricted, restricted by each facet, and
// restricted by each pair of facets in different slots.
func (b borrowedBuiltin) shapes() []borrowedShape {
	shapes := []borrowedShape{{builtin: b}}
	for i, first := range b.facets {
		shapes = append(shapes, borrowedShape{builtin: b, facets: []borrowedFacet{first}})
		for _, second := range b.facets[i+1:] {
			if first.slot != second.slot {
				shapes = append(shapes, borrowedShape{builtin: b, facets: []borrowedFacet{first, second}})
			}
		}
	}
	return shapes
}

// borrowedForms returns a grid's forms, each also padded with XML whitespace,
// and forms outside most lexical spaces.
func borrowedForms(t *testing.T, grid string) []string {
	t.Helper()
	base, ok := valueLawGrids[grid]
	if !ok {
		t.Fatalf("no lexical grid %q", grid)
	}
	forms := slices.Clone(base)
	for _, form := range base {
		forms = append(forms, "\n  "+form+"\t")
		for i := range form {
			if i != 0 {
				forms = append(forms, form[:i]+" \t\n"+form[i:])
			}
		}
	}
	forms = append(forms, "x y", "1 2", "1\t2", "--", "1.2.3", "+", "a:b", "1a", "%zz")
	slices.Sort(forms)
	return slices.Compact(forms)
}

const xmlWhitespace = " \t\r\n"

// whitespaceCopyReason reports whether form differs from its normal form
// under mode by more than surrounding whitespace a collapse removes.
func whitespaceCopyReason(mode value.WhitespaceMode, form string) string {
	if mode == value.WhitespacePreserve {
		return ""
	}
	if mode == value.WhitespaceCollapse {
		form = strings.Trim(form, xmlWhitespace)
	}
	if strings.ContainsAny(form, xmlWhitespace) {
		return copyWhitespace
	}
	return ""
}

// borrowedProbe compares the borrowed and string entries of one type.
type borrowedProbe struct {
	t          *testing.T
	name       string
	program    *value.Program
	id         value.TypeID
	whitespace value.WhitespaceMode
	scratch    value.Scratch
}

func (s borrowedShape) probe(t *testing.T) *borrowedProbe {
	t.Helper()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	id, whitespace := restrictBuiltin(t, builder, s.builtin.name, s.facets)
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	return &borrowedProbe{t: t, name: s.String(), program: program, id: id, whitespace: whitespace}
}

// restrictBuiltin completes a chain of restrictions over a builtin, one per
// step, and returns the most derived type with the builtin's whitespace mode.
func restrictBuiltin(t *testing.T, builder *value.Builder, name string, steps ...[]borrowedFacet) (value.TypeID, value.WhitespaceMode) {
	t.Helper()
	base, ok := value.BuiltinTypeByName(name)
	if !ok {
		t.Fatalf("unknown builtin %q", name)
	}
	view, ok := builder.TypeView(base)
	if !ok {
		t.Fatalf("builtin %s has no type view", name)
	}
	for _, step := range steps {
		var facets value.FacetText
		for _, facet := range step {
			facet.apply(t, &facets)
		}
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		if completeErr := value.CompleteText(builder, id, value.TypeText{
			Base: base, ListItem: value.NoType, Facets: facets,
		}); completeErr != nil {
			t.Fatalf("restriction of %s: Complete = %v", name, completeErr)
		}
		base = id
	}
	return base, view.Whitespace
}

func (p *borrowedProbe) bytes(form string, work uint64) error {
	_, err := p.program.ValidateBytes(p.id, []byte(form), lawResolver(), 0, value.EvaluationLimits{Work: work, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}, &p.scratch)
	return err
}

// admitsAlike checks that AdmitBytes decides a type exactly when it is read
// from borrowed text and resolves no QName, and then accepts, rejects and
// charges what ValidateBytes does.
func (p *borrowedProbe) admitsAlike(form string) {
	p.t.Helper()
	input, ok := p.program.InputRequirements(p.id)
	if !ok {
		p.t.Fatalf("%s: no input requirements", p.name)
	}
	size := uint64(len(form))
	for _, work := range []uint64{16 << 20, size + 1, size} {
		limits := lawLimits()
		limits.Work = work
		decided, got := p.program.AdmitBytes(p.id, []byte(form), limits, &p.scratch)
		if want := input.BorrowedText && !input.NeedsQName; decided != want {
			p.t.Errorf("%s: AdmitBytes(%q) decided = %v, want %v", p.name, form, decided, want)
		}
		var want error
		if decided {
			want = p.bytes(form, work)
		}
		if !sameValueOutcome(got, want) {
			p.t.Errorf("%s: AdmitBytes(%q) with work %d = %v, want %v", p.name, form, work, got, want)
		}
	}
}

// agrees checks that every entry decides form alike, with one diagnostic, and
// reports whether they accept it.
func (p *borrowedProbe) agrees(form string) bool {
	p.t.Helper()
	p.admitsAlike(form)
	_, want := p.program.Validate(p.id, form, lawResolver(), 0, lawLimits(), &p.scratch)
	if got := p.bytes(form, 16<<20); !sameValueOutcome(got, want) {
		p.t.Errorf("%s: ValidateBytes(%q) = %v, Validate = %v", p.name, form, got, want)
		return false
	}
	return want == nil
}

func sameValueOutcome(got, want error) bool {
	if got == nil || want == nil {
		return got == nil && want == nil
	}
	if got.Error() != want.Error() {
		return false
	}
	for _, class := range []error{value.ErrFacet, value.ErrMetadata, value.ErrLimit} {
		if errors.Is(got, class) != errors.Is(want, class) {
			return false
		}
	}
	return true
}

// copies checks that an accepted form is validated from a copy exactly when
// reason names why.
func (p *borrowedProbe) copies(form, reason string) {
	p.t.Helper()
	// A string of fewer than two bytes converts without allocating, so its
	// copy cannot be observed.
	if len(form) < 2 {
		return
	}
	raw := []byte(form)
	limits := value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}
	allocs := testing.AllocsPerRun(3, func() {
		if _, err := p.program.ValidateBytes(p.id, raw, lawResolver(), 0, limits, &p.scratch); err != nil {
			p.t.Fatalf("%s: ValidateBytes(%q) = %v", p.name, form, err)
		}
	})
	switch {
	case reason == "" && allocs != 0:
		p.t.Errorf("%s: ValidateBytes(%q) allocations = %v, want 0", p.name, form, allocs)
	case reason != "" && allocs == 0:
		p.t.Errorf("%s: ValidateBytes(%q) did not allocate; the stated reason to copy is stale: %s", p.name, form, reason)
	}
}

// chargesOnce checks that a form validated from borrowed bytes is charged its
// byte length plus one, like the string entry.
func (p *borrowedProbe) chargesOnce(form string) {
	p.t.Helper()
	work := uint64(len(form)) + 1
	if err := p.bytes(form, work); err != nil {
		p.t.Errorf("%s: ValidateBytes(%q) with work %d = %v, want accepted", p.name, form, work, err)
	}
	// A work limit of zero is no limit at all, so an empty form has no smaller one.
	if work == 1 {
		return
	}
	if err := p.bytes(form, work-1); !errors.Is(err, value.ErrLimit) {
		p.t.Errorf("%s: ValidateBytes(%q) with work %d = %v, want ErrLimit", p.name, form, work-1, err)
	}
}

func TestBorrowedEntryAgreesWithStringEntry(t *testing.T) {
	for _, builtin := range borrowedBuiltins {
		t.Run(builtin.name, func(t *testing.T) {
			forms := borrowedForms(t, builtin.grid)
			var unrestricted []string
			for _, shape := range builtin.shapes() {
				probe := shape.probe(t)
				if input, ok := probe.program.InputRequirements(probe.id); !ok || input.BorrowedText != (shape.copyReason() == "") {
					t.Errorf("%s: BorrowedText = %v, %v; its reason to copy every value is %q", shape, input.BorrowedText, ok, shape.copyReason())
				}
				var accepted []string
				for _, form := range forms {
					if !probe.agrees(form) {
						continue
					}
					accepted = append(accepted, form)
					reason := shape.copyReason()
					if shape.readsNormalizedText() {
						reason = cmp.Or(reason, whitespaceCopyReason(probe.whitespace, form))
					}
					probe.copies(form, reason)
					if reason == "" && !builtin.list {
						probe.chargesOnce(form)
					}
				}
				switch {
				case len(shape.facets) == 0:
					unrestricted = accepted
				case len(accepted) == 0:
					t.Errorf("%s accepts no form", shape)
				case len(shape.facets) == 1 && len(accepted) == len(unrestricted):
					t.Errorf("%s rejects no form its builtin accepts", shape)
				}
			}
		})
	}
}

// TestBorrowedEntryFollowsEffectiveBound covers a restriction of a type that
// already bounds the same side: the most derived bound decides whether the
// side compares against borrowed text.
func TestBorrowedEntryFollowsEffectiveBound(t *testing.T) {
	for _, test := range []struct {
		name, builtin string
		base, derived []borrowedFacet
		copy          string
	}{
		{
			name: "inclusive within exclusive", builtin: "decimal",
			base: []borrowedFacet{restrictMinExclusive("0")}, derived: []borrowedFacet{restrictMinInclusive("1", "")},
		},
		{
			name: "non-negative within negative", builtin: "decimal",
			base: []borrowedFacet{restrictMinInclusive("-5", "")}, derived: []borrowedFacet{restrictMinInclusive("0", "")},
		},
		{
			name: "both sides narrowed", builtin: "decimal",
			base:    []borrowedFacet{restrictMinInclusive("0", ""), restrictMaxInclusive("10", "")},
			derived: []borrowedFacet{restrictMinInclusive("0.5", ""), restrictMaxInclusive("1", "")},
		},
		{
			name: "bound inherited unchanged", builtin: "decimal",
			base: []borrowedFacet{restrictMaxInclusive("1", "")}, derived: []borrowedFacet{restrictFractionDigits(1)},
		},
		{
			name: "exclusive within inclusive", builtin: "decimal",
			base: []borrowedFacet{restrictMinInclusive("0", "")}, derived: []borrowedFacet{restrictMinExclusive("0")}, copy: copyExclusive,
		},
		{
			name: "negative within negative", builtin: "decimal",
			base: []borrowedFacet{restrictMinInclusive("-5", "")}, derived: []borrowedFacet{restrictMinInclusive("-1", "")}, copy: copyNegativeBound,
		},
		{
			name: "negative upper within non-negative", builtin: "decimal",
			base: []borrowedFacet{restrictMaxInclusive("5", "")}, derived: []borrowedFacet{restrictMaxInclusive("-1", copyNegativeBound)}, copy: copyNegativeBound,
		},
		{
			name: "integer inclusive within exclusive", builtin: "integer",
			base: []borrowedFacet{restrictMinExclusive("-10")}, derived: []borrowedFacet{restrictMinInclusive("-1", "")},
		},
		{
			name: "builtin bound narrowed twice", builtin: "int",
			base: []borrowedFacet{restrictMaxInclusive("10", "")}, derived: []borrowedFacet{restrictMaxInclusive("1", "")},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			base, _ := restrictBuiltin(t, builder, test.builtin, test.base)
			derived, whitespace := restrictBuiltin(t, builder, test.builtin, test.base, test.derived)
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			probe := &borrowedProbe{t: t, name: test.name, program: program, id: derived, whitespace: whitespace}
			inherited := &borrowedProbe{t: t, name: test.name + " base", program: program, id: base, whitespace: whitespace}
			accepted, narrowed := 0, 0
			grid := "decimal"
			if test.builtin != "decimal" {
				grid = "integer"
			}
			for _, form := range borrowedForms(t, grid) {
				if !probe.agrees(form) {
					if inherited.bytes(form, 16<<20) == nil {
						narrowed++
					}
					continue
				}
				accepted++
				reason := cmp.Or(test.copy, whitespaceCopyReason(whitespace, form))
				probe.copies(form, reason)
				if reason == "" {
					probe.chargesOnce(form)
				}
			}
			if accepted == 0 || narrowed == 0 {
				t.Errorf("accepted %d forms and rejected %d its base accepts; want both above zero", accepted, narrowed)
			}
		})
	}
}

func TestBorrowedEntryNamesTheDerivedEnumerationThatRejectsAPaddedValue(t *testing.T) {
	inherited := []borrowedFacet{restrictEnumeration("", "a", "ab")}
	narrowed := []borrowedFacet{restrictEnumeration("", "ab")}
	for _, builtin := range []string{"token", "NMTOKEN", "Name", "NCName", "anyURI"} {
		t.Run(builtin, func(t *testing.T) {
			builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
			base, _ := restrictBuiltin(t, builder, builtin, inherited)
			derived, whitespace := restrictBuiltin(t, builder, builtin, inherited, narrowed)
			program, err := value.SealAll(builder)
			if err != nil {
				t.Fatal(err)
			}
			probe := &borrowedProbe{t: t, name: builtin, program: program, id: derived, whitespace: whitespace}
			inheritedProbe := &borrowedProbe{t: t, name: builtin + " base", program: program, id: base, whitespace: whitespace}
			accepted, narrowedPadded := 0, 0
			for _, form := range borrowedForms(t, "string") {
				if probe.agrees(form) {
					accepted++
					continue
				}
				if inheritedProbe.bytes(form, 16<<20) == nil && strings.Trim(form, xmlWhitespace) != form {
					narrowedPadded++
				}
			}
			if accepted == 0 || narrowedPadded == 0 {
				t.Errorf("accepted %d forms and rejected %d padded forms its base accepts; want both above zero", accepted, narrowedPadded)
			}

			const want = `value " a " is not one of ["ab"]`
			if got := probe.bytes(" a ", 16<<20); got == nil || got.Error() != want {
				t.Errorf("ValidateBytes(%q) = %v, want %s", " a ", got, want)
			}
			if _, got := program.Validate(derived, " a ", lawResolver(), 0, lawLimits(), &probe.scratch); got == nil || got.Error() != want {
				t.Errorf("Validate(%q) = %v, want %s", " a ", got, want)
			}
		})
	}
}

func unionOfBuiltins(t *testing.T, members ...string) (*value.Program, value.TypeID) {
	t.Helper()
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	ids := make([]value.TypeID, len(members))
	for i, name := range members {
		id, ok := value.BuiltinTypeByName(name)
		if !ok {
			t.Fatalf("unknown builtin %q", name)
		}
		ids[i] = id
	}
	union, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if completeErr := value.CompleteText(builder, union, value.TypeText{Union: ids, Base: value.NoType, ListItem: value.NoType}); completeErr != nil {
		t.Fatal(completeErr)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	return program, union
}

func TestAdmitBytesLeavesTypesWhoseValuesAreReadUndecided(t *testing.T) {
	for _, name := range []string{"QName", "ID", "IDREF", "IDREFS"} {
		t.Run(name, func(t *testing.T) {
			program, union := unionOfBuiltins(t, "int", name)
			builtin, _ := value.BuiltinTypeByName(name)
			var scratch value.Scratch
			for _, id := range []value.TypeID{builtin, union} {
				for _, form := range []string{"1", "a", "p:x", "a b", ""} {
					if decided, err := program.AdmitBytes(id, []byte(form), lawLimits(), &scratch); decided || err != nil {
						t.Errorf("type %d: AdmitBytes(%q) = %v, %v, want undecided", id, form, decided, err)
					}
				}
			}
		})
	}
}

func TestUnionMemberRejectedByLexicalFormDoesNotAllocate(t *testing.T) {
	tests := []struct {
		members []string
		lexical string
	}{
		{members: []string{"int", "date"}, lexical: "2024-02-29"},
		{members: []string{"date", "int"}, lexical: "42"},
		{members: []string{"dateTime", "date"}, lexical: "2024-02-29"},
		{members: []string{"time", "dateTime", "date"}, lexical: "2024-02-29"},
	}
	for _, first := range []string{
		"boolean", "decimal", "integer", "float", "double", "duration", "hexBinary", "base64Binary",
		"Name", "NCName", "NMTOKEN", "dateTime", "time", "date", "gYearMonth", "gYear", "gMonthDay", "gDay", "gMonth",
	} {
		tests = append(tests, struct {
			members []string
			lexical string
		}{members: []string{first, "string"}, lexical: "n/a"})
	}
	for _, test := range tests {
		t.Run(strings.Join(test.members, ",")+"/"+test.lexical, func(t *testing.T) {
			program, union := unionOfBuiltins(t, test.members...)
			first, _ := value.BuiltinTypeByName(test.members[0])
			var scratch value.Scratch
			limits := lawLimits()
			raw := []byte(test.lexical)
			if _, err := program.ValidateBytes(first, raw, value.Resolver{}, 0, limits, &scratch); err == nil {
				t.Fatalf("the first member accepts %q", test.lexical)
			}
			if allocs := testing.AllocsPerRun(10, func() {
				if _, err := program.ValidateBytes(union, raw, value.Resolver{}, 0, limits, &scratch); err != nil {
					t.Fatalf("ValidateBytes(%q) = %v", test.lexical, err)
				}
			}); allocs != 0 {
				t.Errorf("ValidateBytes(%q) allocations = %v, want 0", test.lexical, allocs)
			}
			if allocs := testing.AllocsPerRun(10, func() {
				if _, err := program.Validate(union, test.lexical, value.Resolver{}, 0, limits, &scratch); err != nil {
					t.Fatalf("Validate(%q) = %v", test.lexical, err)
				}
			}); allocs != 0 {
				t.Errorf("Validate(%q) allocations = %v, want 0", test.lexical, allocs)
			}
		})
	}
}

// TestUnionLedByEachBuiltinCopiesOnlyForANamedReason covers the union of each
// builtin with xs:string, which accepts every form: the borrowed entry copies
// a value only when the builtin has no scanner or the value holds whitespace,
// and a form the builtin rejects costs neither entry an allocation.
func TestUnionLedByEachBuiltinCopiesOnlyForANamedReason(t *testing.T) {
	for _, builtin := range borrowedBuiltins {
		t.Run(builtin.name, func(t *testing.T) {
			program, union := unionOfBuiltins(t, builtin.name, "string")
			first, _ := value.BuiltinTypeByName(builtin.name)
			probe := &borrowedProbe{t: t, name: "union{" + builtin.name + ",string}", program: program, id: union}
			member := &borrowedProbe{t: t, name: builtin.name, program: program, id: first}
			if input, ok := program.InputRequirements(union); !ok || input.BorrowedText != (builtin.copy == "") {
				t.Errorf("%s: BorrowedText = %v, %v; its reason to copy every value is %q", probe.name, input.BorrowedText, ok, builtin.copy)
			}
			resolver, limits := lawResolver(), lawLimits()
			rejected := 0
			for _, form := range borrowedForms(t, builtin.grid) {
				if !probe.agrees(form) {
					t.Errorf("%s rejects %q, which xs:string accepts", probe.name, form)
					continue
				}
				reason := builtin.copy
				if strings.ContainsAny(form, xmlWhitespace) {
					reason = cmp.Or(reason, copyWhitespace)
				}
				probe.copies(form, reason)
				if strings.ContainsAny(form, xmlWhitespace) || member.bytes(form, 16<<20) == nil {
					continue
				}
				rejected++
				if allocs := testing.AllocsPerRun(3, func() {
					if _, err := program.Validate(union, form, resolver, 0, limits, &probe.scratch); err != nil {
						t.Fatalf("%s: Validate(%q) = %v", probe.name, form, err)
					}
				}); allocs != 0 {
					t.Errorf("%s: Validate(%q) allocations = %v after its first member rejects the form, want 0", probe.name, form, allocs)
				}
			}
			everyForm := builtin.name == "string" || builtin.name == "normalizedString" || builtin.name == "token"
			if rejected == 0 && !everyForm {
				t.Errorf("%s rejects no form without whitespace", builtin.name)
			}
		})
	}
}

// TestBorrowedUnionEntryAgreesWithStringEntry covers a union whose members
// carry facets checked on borrowed text: a value its first member accepts
// validates from the borrowed bytes whenever it holds no whitespace.
func TestBorrowedUnionEntryAgreesWithStringEntry(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	decimal, _ := restrictBuiltin(t, builder, "decimal", []borrowedFacet{
		restrictTotalDigits(2), restrictFractionDigits(1), restrictPattern("[0-9.]*"), restrictMinInclusive("0", ""),
	})
	date, _ := restrictBuiltin(t, builder, "date", []borrowedFacet{restrictPattern("[^Z]*")})
	members := []value.TypeID{decimal, date}
	union, err := builder.Reserve()
	if err != nil {
		t.Fatal(err)
	}
	if completeErr := value.CompleteText(builder, union, value.TypeText{
		Union: members,
		Base:  value.NoType, ListItem: value.NoType,
	}); completeErr != nil {
		t.Fatal(completeErr)
	}
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	probe := &borrowedProbe{t: t, name: "union{decimal,date}", program: program, id: union}
	first := &borrowedProbe{t: t, name: "first member", program: program, id: members[0]}
	accepted := 0
	for _, form := range append(borrowedForms(t, "decimal"), borrowedForms(t, "date")...) {
		if !probe.agrees(form) {
			continue
		}
		accepted++
		if first.bytes(form, 16<<20) != nil {
			continue
		}
		reason := ""
		if strings.ContainsAny(form, xmlWhitespace) {
			reason = copyWhitespace
		}
		probe.copies(form, reason)
	}
	if accepted == 0 {
		t.Fatal("the union accepts no form")
	}
}
