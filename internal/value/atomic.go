package value

import "github.com/jacoelho/xsd/internal/lex"

// parsedValue is transient validation state. It is deliberately separate from
// Value: primitive payloads are needed while parsing and checking facets, but
// retaining the complete tagged payload in every published result made scalar
// and list values unnecessarily large.
//
// typeID keeps the requested type through list and union evaluation.
// Rejected: publishing the requested type ID only at the result entrypoint,
// because matched measurements regressed base64 enumeration construction while
// retained value sizes stayed unchanged. This does not reject other ways to
// remove redundant type transport.
//
// listKey is a list's enumeration key (enumerationKey), nil when no
// enumeration can accept the list, and namespaces the namespace names of the
// list's QName and NOTATION items (listNamespaces). The list builder owns
// both.
//
// The blank word is padding. evalAtomic clears a parsedValue for every atom,
// each item of a list included, and on arm64 the clear of a size that is a
// multiple of 16 bytes measured 6 to 9% slower for each list item than one 8
// bytes over a multiple (BenchmarkProgramListRetention, at 568 to 616
// bytes), so the size is held 8 bytes over one.
type parsedValue struct {
	canonical          string
	identity           string
	ids                string
	idrefs             string
	listKey            []byte
	namespaces         *valueNamespace
	atom               atomicValue
	_                  uint64
	canonicalTextBytes int
	typeID             TypeID
	count              uint32
	isList             bool
	listQualifiedNames bool
	identityReady      bool
}

// atomicValue is one primitive value; kind selects the field that holds it.
//
// The file that declares a primitive's value type owns that primitive's
// order, equality and enumeration key. compareAtomic, equalAtomic and
// appendAtomicEnumerationKey only dispatch on kind. Two values of an ordered
// primitive are equal exactly when its order ranks them equal, except
// durations (durationValue); floatValue states how NaN relates. String,
// boolean, hexBinary, base64Binary, anyURI, QName and NOTATION values have no
// order.
//
// A value type holds a value and representations of it, never a fact that
// only one schema relation reads. Such a fact belongs to the owner of that
// relation, as the day offset of an xs:time bound belongs to boundValue.
type atomicValue struct {
	expandedName atomName
	lexical      lexicalValue
	time         timeValue
	duration     durationValue
	temporal     temporalValue
	decimal      decimalValue
	g            gValue
	float        float64
	// namespaceID is the ExpandedName.NamespaceID the resolver gave the
	// namespace of expandedName.
	namespaceID uint32
	kind        primitiveKind
	boolean     bool
}

// atomName is the name of a QName or NOTATION atom.
type atomName struct {
	Namespace string
	Local     string
}

type lexicalValue struct {
	canonical string
	length    uint32
	// canonicalReady distinguishes compact base64 text from admitted lexical text.
	canonicalReady bool
}

func parseAtomic(out *parsedValue, t *typeDef, normalized string, resolver Resolver, needs primitiveValueNeed) error {
	if err := validateBuiltinDerived(t.builtin, normalized); err != nil {
		return err
	}
	out.atom.kind = t.primitive
	switch t.primitive {
	case primitiveString, primitiveAnyURI, primitiveBoolean, primitiveDecimal, primitiveFloat, primitiveDouble, primitiveDuration:
		return parseScalarAtomic(out, t.primitive, normalized, needs)
	case primitiveDate, primitiveDateTime, primitiveTime, primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return parseTemporalAtomic(out, t.primitive, normalized, needs)
	case primitiveHexBinary, primitiveBase64Binary:
		return parseBinaryAtomic(&out.atom, t.primitive, normalized, needs)
	case primitiveQName, primitiveNotation:
		return parseNameAtomic(&out.atom.expandedName, &out.atom.namespaceID, t.primitive, normalized, resolver)
	default:
		return ErrMetadata
	}
}

func parseScalarAtomic(out *parsedValue, kind primitiveKind, normalized string, needs primitiveValueNeed) error {
	//nolint:exhaustive // parseAtomic routes only scalar primitive kinds here.
	switch kind {
	case primitiveString:
		v, err := parseStringValue(normalized, needs)
		out.atom.lexical = v
		return err
	case primitiveAnyURI:
		v, err := parseAnyURIValue(normalized, needs)
		out.atom.lexical = v
		return err
	case primitiveBoolean:
		v, err := ParseBooleanValue(normalized)
		out.atom.boolean = v
		return err
	case primitiveDecimal:
		var v decimalValue
		var err error
		if needs.has(primitiveNeedCanonical) {
			v, err = parseDecimalCanonical(normalized)
		} else {
			v, err = parseDecimalValue(normalized)
		}
		out.atom.decimal = v
		return err
	case primitiveFloat, primitiveDouble:
		v, err := parseFloatValue(kind, normalized, needs)
		out.atom.float = v.value
		out.canonical = v.canonical
		return err
	case primitiveDuration:
		v, err := parseDurationLexical(normalized)
		out.atom.duration = v
		return err
	default:
		return ErrMetadata
	}
}

func parseTemporalAtomic(out *parsedValue, kind primitiveKind, normalized string, needs primitiveValueNeed) error {
	//nolint:exhaustive // parseAtomic routes only temporal primitive kinds here.
	switch kind {
	case primitiveDate:
		v, err := parseDateValue(normalized)
		if err != nil {
			return err
		}
		out.atom.temporal = v.temporal()
		if needs.has(primitiveNeedCanonical) {
			out.canonical = v.canonicalText()
		}
		return nil
	case primitiveDateTime:
		v, err := parseDateTimeValue(normalized)
		if err != nil {
			return err
		}
		out.atom.temporal = v.temporal()
		if needs.has(primitiveNeedCanonical) {
			out.canonical = v.canonicalText()
		}
		return nil
	case primitiveTime:
		v, err := parseTimeValue(normalized)
		out.atom.time = v
		return err
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		v, err := parseGValue(kind, normalized)
		out.atom.g = v
		return err
	default:
		return ErrMetadata
	}
}

func parseBinaryAtomic(out *atomicValue, kind primitiveKind, normalized string, needs primitiveValueNeed) error {
	v, err := parseBinaryValue(kind, normalized, needs)
	out.lexical = v
	return err
}

// parseNameAtomic resolves one expanded name before the NOTATION declaration
// check. The resolver result is revalidated here. Without namespace context
// only an unprefixed NCName resolves, and a nil Notation callback declares no
// notation, so absent context cannot bypass the declaration check.
func parseNameAtomic(out *atomName, namespaceID *uint32, kind primitiveKind, normalized string, resolver Resolver) error {
	notation := kind == primitiveNotation
	if !notation && kind != primitiveQName {
		return ErrMetadata
	}
	name, err := resolveAtomicName(normalized, resolver)
	if err != nil {
		return err
	}
	if notation && (resolver.Notation == nil || !resolver.Notation(name)) {
		return errUndeclaredNotation
	}
	*out = atomName{Namespace: name.Namespace, Local: name.Local}
	*namespaceID = name.NamespaceID
	return nil
}

func resolveAtomicName(normalized string, resolver Resolver) (ExpandedName, error) {
	if resolver.QName == nil {
		if !lex.IsNCName(normalized) {
			return ExpandedName{}, qnameFailure(normalized)
		}
		return ExpandedName{Local: normalized}, nil
	}
	resolved, ok := resolver.QName(normalized)
	if !ok || !lex.IsNCName(resolved.Local) {
		return ExpandedName{}, qnameFailure(normalized)
	}
	return resolved, nil
}

// qnameFailure separates a lexical QName syntax error from a well-formed name
// whose prefix has no binding. It runs only after admission has failed.
func qnameFailure(normalized string) error {
	if _, ok := lex.SplitQName(normalized); !ok {
		return errInvalidQName
	}
	return errUnresolvedQName
}

func atomicCanonical(builtin builtinKind, atom *atomicValue, source string) string {
	if builtin == builtinIntegerLexical {
		return atom.decimal.integerCanonicalText()
	}
	switch atom.kind {
	case primitiveString, primitiveAnyURI, primitiveHexBinary, primitiveBase64Binary:
		return atom.lexical.canonical
	case primitiveBoolean:
		if atom.boolean {
			return booleanCanonicalTrue
		}
		return booleanCanonicalFalse
	case primitiveDecimal:
		return atom.decimal.canonicalText()
	case primitiveDuration:
		// XSD 1.0 has no canonical duration lexical form. Keep the
		// whitespace-normalized source as the lexical projection while the
		// duration coordinates remain the value-space identity.
		return source
	case primitiveTime:
		return atom.time.canonicalText()
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return atom.g.canonicalText()
	case primitiveQName, primitiveNotation:
		return atom.expandedName.Local
	case primitiveDate, primitiveDateTime, primitiveFloat, primitiveDouble:
		// Float and date parsers write requested text directly to parsedValue.
	}
	return ""
}

// equalAtomic reports whether a and b are one value of a primitive. Two
// primitives, or a kind that names none, are related only by a corrupt
// program, ErrMetadata.
func equalAtomic(a, b *atomicValue) (bool, error) {
	if a.kind != b.kind {
		return false, ErrMetadata
	}
	switch a.kind {
	case primitiveString, primitiveAnyURI:
		return equalTextValues(&a.lexical, &b.lexical), nil
	case primitiveBoolean:
		return a.boolean == b.boolean, nil
	case primitiveDecimal:
		return equalDecimalValues(a.decimal, b.decimal), nil
	case primitiveFloat, primitiveDouble:
		return equalFloatValues(a.float, b.float), nil
	case primitiveDuration:
		return equalDurationValues(a.duration, b.duration), nil
	case primitiveDate, primitiveDateTime:
		return equalTemporalValues(a.temporal, b.temporal), nil
	case primitiveTime:
		return equalTimeValues(a.time, b.time), nil
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return equalTemporalValues(a.g.temporal(), b.g.temporal()), nil
	case primitiveHexBinary:
		return equalHexBinaryValues(&a.lexical, &b.lexical), nil
	case primitiveBase64Binary:
		return equalBase64BinaryValues(&a.lexical, &b.lexical), nil
	case primitiveQName, primitiveNotation:
		return a.expandedName == b.expandedName, nil
	default:
		return false, ErrMetadata
	}
}

func compareAtomic(a, b *atomicValue) (orderedFacetRelation, error) {
	if a.kind != b.kind {
		return orderedFacetIncomparable, ErrMetadata
	}
	switch a.kind {
	case primitiveDecimal:
		return orderedFacetRelationFromInt(compareDecimalValues(a.decimal, b.decimal)), nil
	case primitiveFloat, primitiveDouble:
		return floatRelation(a.float, b.float), nil
	case primitiveDuration:
		return compareDurationValues(a.duration, b.duration), nil
	case primitiveDate, primitiveDateTime:
		return compareTemporalValues(a.temporal, b.temporal), nil
	case primitiveTime:
		return compareTimePartial(a.time, b.time), nil
	case primitiveGYearMonth, primitiveGYear, primitiveGMonthDay, primitiveGDay, primitiveGMonth:
		return compareTemporalValues(a.g.temporal(), b.g.temporal()), nil
	case primitiveString, primitiveBoolean, primitiveHexBinary, primitiveBase64Binary, primitiveAnyURI, primitiveQName, primitiveNotation:
		return orderedFacetIncomparable, ErrMetadata
	}
	return orderedFacetIncomparable, ErrMetadata
}

// prepareBase64Canonical compacts one document-local value when an
// enumeration comparison needs its value-space spelling. Schema literals are
// parsed with primitiveNeedCanonical and are ready before publication.
func prepareBase64Canonical(binary *lexicalValue) {
	if binary.canonicalReady {
		return
	}
	binary.canonical = removeXMLWhitespace(binary.canonical)
	binary.canonicalReady = true
}

// primitiveKind identifies one of the XSD 1.0 primitive datatype families.
type primitiveKind uint8

const (
	// primitiveString is the xs:string primitive value space.
	primitiveString primitiveKind = iota
	// primitiveBoolean is the xs:boolean primitive value space.
	primitiveBoolean
	// primitiveDecimal is the xs:decimal primitive value space.
	primitiveDecimal
	// primitiveFloat is the xs:float primitive value space.
	primitiveFloat
	// primitiveDouble is the xs:double primitive value space.
	primitiveDouble
	// primitiveDuration is the xs:duration primitive value space.
	primitiveDuration
	// primitiveDateTime is the xs:dateTime primitive value space.
	primitiveDateTime
	// primitiveTime is the xs:time primitive value space.
	primitiveTime
	// primitiveDate is the xs:date primitive value space.
	primitiveDate
	// primitiveGYearMonth is the xs:gYearMonth primitive value space.
	primitiveGYearMonth
	// primitiveGYear is the xs:gYear primitive value space.
	primitiveGYear
	// primitiveGMonthDay is the xs:gMonthDay primitive value space.
	primitiveGMonthDay
	// primitiveGDay is the xs:gDay primitive value space.
	primitiveGDay
	// primitiveGMonth is the xs:gMonth primitive value space.
	primitiveGMonth
	// primitiveHexBinary is the xs:hexBinary primitive value space.
	primitiveHexBinary
	// primitiveBase64Binary is the xs:base64Binary primitive value space.
	primitiveBase64Binary
	// primitiveAnyURI is the xs:anyURI primitive value space.
	primitiveAnyURI
	// primitiveQName is the xs:QName primitive value space.
	primitiveQName
	// primitiveNotation is the xs:NOTATION primitive value space.
	primitiveNotation
)
