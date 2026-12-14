package xmlstream

import (
	"errors"

	"github.com/jacoelho/xsd/internal/diagnostictext"
)

// UnsupportedFeature names a well-formed XML feature this reader rejects
// because the project contract excludes it. The set is closed: consumers map
// it with exhaustive switches, so a new feature fails lint at every consumer.
type UnsupportedFeature uint8

const (
	// UnsupportedDTD reports a document type declaration in the prolog. A
	// '<!DOCTYPE' in content or after the root element is not well-formed
	// and is a syntax failure, not this feature.
	UnsupportedDTD UnsupportedFeature = iota + 1
	// UnsupportedNonUTF8 reports a declared or detected non-UTF-8 encoding.
	UnsupportedNonUTF8
	// UnsupportedXMLVersion reports an XML version other than 1.0. The error
	// text names the version and is the consumer-visible message.
	UnsupportedXMLVersion
	// UnsupportedEntityReference reports a reference to an undeclared general
	// entity. Without DTD support no general entity can be declared.
	UnsupportedEntityReference
)

// UnsupportedFeatureOf classifies err, as returned by this package's readers
// and decoders. An error returned by the caller's reader is never classified, whatever its
// chain contains.
func UnsupportedFeatureOf(err error) (UnsupportedFeature, bool) {
	switch {
	case originatesSentinel(err, errUnsupportedDTD):
		return UnsupportedDTD, true
	case originatesSentinel(err, errUnsupportedNonUTF8):
		return UnsupportedNonUTF8, true
	case originatesSentinel(err, errUnsupportedEntityReference):
		return UnsupportedEntityReference, true
	}
	if originates(err, func(e error) bool { _, ok := e.(unsupportedXMLVersionError); return ok }) { //nolint:errorlint // origin walk
		return UnsupportedXMLVersion, true
	}
	return 0, false
}

var (
	errUnsupportedDTD             = errors.New("DTD declarations are not supported")
	errUnsupportedEntityReference = errors.New("unsupported entity reference")
	// errUnsupportedNonUTF8 reports XML input that declares or uses a non-UTF-8 encoding.
	errUnsupportedNonUTF8 = errors.New("xml input must be UTF-8")
)

// unsupportedXMLVersionError reports an XML version this tokenizer does not
// support. version is already bounded and escaped by diagnostictext, so
// every consumer of Error() inherits the bound.
type unsupportedXMLVersionError struct{ version string }

func newUnsupportedXMLVersionError(version string) unsupportedXMLVersionError {
	return unsupportedXMLVersionError{version: string(diagnostictext.AppendEscaped(nil, version))}
}

func (e unsupportedXMLVersionError) Error() string {
	return "XML version " + e.version + " is not supported"
}
