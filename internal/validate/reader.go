package validate

import (
	"errors"
	"io"
	"strconv"

	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

// streamError is the single mapping from xmlstream reader errors to instance
// diagnostics. It classifies by origin, so a caller reader's error is never
// taken for this package's own failure whatever its chain carries. Order:
// reader misuse (internal.invariant), reader limits ('<option>=<n> exceeded'), unsupported features,
// caller-reader failures (validation.read, including a nil reader; exclusive),
// document-structure failures (xmlstream.DocumentFailureOf), and finally well-formedness failures.
// A failure is located at reader.ErrorPos(err) and the current path of
// document; a nil input reader stays unlocated.
func streamError(reader *xmlstream.Reader, err error, document pathSource, limits validationLimits) error {
	if xmlstream.IsMisuse(err) {
		return xsderrors.InternalInvariant("xml reader lifecycle misuse", err)
	}
	line, col := reader.ErrorPos(err)
	path := document.pathString()
	if limit, ok := xmlstream.LimitOf(err); ok {
		option, configured, known := readerLimitOption(limit, limits)
		if !known {
			return xsderrors.InternalInvariant("unknown xmlstream limit", err)
		}
		return xsderrors.WithLocation(path, line, col, xsderrors.New(xsderrors.CodeValidationLimit, option+"="+strconv.FormatInt(configured, 10)+" exceeded", err))
	}
	if feature, ok := xmlstream.UnsupportedFeatureOf(err); ok {
		return xsderrors.WithLocation(path, line, col, unsupportedInstanceFeature(feature, err))
	}
	if xmlstream.IsInputFailure(err) {
		if errors.Is(err, xmlstream.ErrXMLInputNilReader) {
			return xsderrors.New(xsderrors.CodeValidationRead, msgReaderNil, nil)
		}
		return xsderrors.WithLocation(path, line, col, xsderrors.New(xsderrors.CodeValidationRead, "read instance document", err))
	}
	if failure, ok := xmlstream.DocumentFailureOf(err); ok {
		return xsderrors.WithLocation(path, line, col, documentFailureDiagnostic(failure, err))
	}
	return xsderrors.WithLocation(path, line, col, xsderrors.New(xsderrors.CodeValidationXML, "", err))
}

// documentFailureDiagnostic returns the diagnostic of a document-structure
// failure. The end-of-document failures carry no cause, because the reader's
// text restates the message.
func documentFailureDiagnostic(failure xmlstream.DocumentFailure, err error) error {
	switch failure {
	case xmlstream.DocumentTextOutsideRoot:
		return xsderrors.New(xsderrors.CodeValidationXML, msgTextOutsideRoot, err)
	case xmlstream.DocumentCDATAOutsideRoot:
		return xsderrors.New(xsderrors.CodeValidationXML, msgCDATAOutsideRoot, err)
	case xmlstream.DocumentReferenceOutsideRoot:
		return xsderrors.New(xsderrors.CodeValidationXML, msgReferenceOutsideRoot, err)
	case xmlstream.DocumentMultipleRoots:
		return xsderrors.New(xsderrors.CodeValidationXML, msgMultipleRoots, nil)
	case xmlstream.DocumentNoRoot:
		return xsderrors.New(xsderrors.CodeValidationXML, msgNoRoot, nil)
	case xmlstream.DocumentUnclosedElements:
		return xsderrors.New(xsderrors.CodeValidationXML, msgUnclosedElement, nil)
	}
	return xsderrors.InternalInvariant("unknown xmlstream document failure", err)
}

func unsupportedInstanceFeature(feature xmlstream.UnsupportedFeature, err error) error {
	switch feature {
	case xmlstream.UnsupportedDTD:
		return xsderrors.New(xsderrors.CodeUnsupportedDTD, "", err)
	case xmlstream.UnsupportedNonUTF8:
		return xsderrors.New(xsderrors.CodeUnsupportedNonUTF8, msgInstanceUTF8, err)
	case xmlstream.UnsupportedXMLVersion:
		return xsderrors.New(xsderrors.CodeUnsupportedXMLVersion, err.Error(), nil)
	case xmlstream.UnsupportedEntityReference:
		return xsderrors.New(xsderrors.CodeUnsupportedExternalEntity, msgExternalEntity, err)
	}
	return xsderrors.InternalInvariant("unknown xmlstream unsupported feature", err)
}

// resetInstanceReader starts reader on one instance document under the
// instance limits. Session validation and the schema-free well-formedness check
// both start here, so they enforce the same reader limits and classify reset
// failures the same way. document holds no open element, so a prologue
// failure is located at the document root path.
func resetInstanceReader(reader *xmlstream.Reader, r io.Reader, document pathSource, limits validationLimits) error {
	if err := reader.Reset(r, limits.readerConfig()); err != nil {
		return streamError(reader, err, document, limits)
	}
	return nil
}

// readerLimitOption maps every reader limit to the instance option that
// configured it, and reports false for a limit the reader does not define.
func readerLimitOption(limit xmlstream.Limit, limits validationLimits) (option string, configured int64, ok bool) {
	switch limit {
	case xmlstream.LimitInputBytes:
		return optionMaxInstanceBytes, limits.InstanceBytes, true
	case xmlstream.LimitTokenBytes:
		return optionMaxInstanceTokenBytes, limits.InstanceTokenBytes, true
	case xmlstream.LimitAttrs:
		return optionMaxInstanceAttributes, int64(limits.InstanceAttributes), true
	case xmlstream.LimitDepth:
		return optionMaxInstanceDepth, int64(limits.InstanceDepth), true
	}
	return "", 0, false
}
