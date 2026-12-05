package xmlstream

import (
	"errors"
)

// DocumentFailure identifies the document-structure rule a Reader failure
// broke. The set is closed; consumers choose their own text and codes for
// each in one exhaustive switch.
type DocumentFailure uint8

const (
	// DocumentNoRoot is a document that ended with no root element.
	DocumentNoRoot DocumentFailure = iota + 1
	// DocumentMultipleRoots is a second root element.
	DocumentMultipleRoots
	// DocumentUnclosedElements is a document that ended inside an element.
	DocumentUnclosedElements
	// DocumentTextOutsideRoot is character data outside the root element.
	DocumentTextOutsideRoot
	// DocumentCDATAOutsideRoot is a CDATA section outside the root element.
	DocumentCDATAOutsideRoot
	// DocumentReferenceOutsideRoot is a character or entity reference outside
	// the root element.
	DocumentReferenceOutsideRoot
)

// DocumentFailureOf reports which document-structure rule err broke. An error
// returned by the caller's reader is never classified, whatever its chain
// contains.
func DocumentFailureOf(err error) (DocumentFailure, bool) {
	switch {
	case originatesSentinel(err, errNoRoot):
		return DocumentNoRoot, true
	case originatesSentinel(err, errMultipleRoots):
		return DocumentMultipleRoots, true
	case originatesSentinel(err, errUnclosedElements):
		return DocumentUnclosedElements, true
	case originatesSentinel(err, errTextOutsideRoot):
		return DocumentTextOutsideRoot, true
	case originatesSentinel(err, errCDATAOutsideRoot):
		return DocumentCDATAOutsideRoot, true
	case originatesSentinel(err, errReferenceOutsideRoot):
		return DocumentReferenceOutsideRoot, true
	}
	return 0, false
}

var (
	errNoRoot               = errors.New("XML document has no root element")
	errMultipleRoots        = errors.New("XML document has multiple root elements")
	errUnclosedElements     = errors.New("XML document has unclosed elements")
	errTextOutsideRoot      = errors.New("character data outside the document element")
	errCDATAOutsideRoot     = errors.New("CDATA outside the document element")
	errReferenceOutsideRoot = errors.New("reference outside the document element")
)
