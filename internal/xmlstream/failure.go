package xmlstream

import (
	"errors"
	"io"
)

// IsEOF reports whether err is io.EOF itself. Reader.Next returns io.EOF itself
// at the end of input; every other error, one that wraps or joins io.EOF
// included, is a failure.
func IsEOF(err error) bool { return err == io.EOF } //nolint:errorlint // identity is the rule

// IsMisuse reports whether err is a reader lifecycle or configuration misuse:
// a call out of sequence, on an inactive Reader, with an invalid
// configuration, or for an attribute value the configuration skips. It is a
// defect of the calling code, never of the document.
// An error returned by the caller's reader is never classified, whatever its
// chain contains.
func IsMisuse(err error) bool {
	boundary, ok := ownError(err)
	return ok && boundary.misuse
}

// IsInputFailure reports whether err is a failure of the caller's io.Reader
// (a read error, a count outside its buffer, no progress, or a nil reader)
// rather than of the document.
// It reports false when LimitOf or UnsupportedFeatureOf classifies err. Those
// two checks matter only for this package's own limit or unsupported error
// joined with a reader failure, which keeps its precedence; a caller's reader
// error is never classified by them. It also reports false for io.EOF itself;
// a reader error that wraps or joins io.EOF is marked by readUnderlying like
// any other reader error and reports true.
func IsInputFailure(err error) bool {
	if _, ok := UnsupportedFeatureOf(err); ok {
		return false
	}
	if _, ok := LimitOf(err); ok {
		return false
	}
	_, ok := errors.AsType[*inputError](err)
	return ok
}

// errXMLInputNilReader reports a nil XML input reader.
var errXMLInputNilReader = errors.New("xml input reader is nil")

// boundaryError is a positioned XML boundary failure. It wraps the tokenizer or
// namespace failure so errors.Is/errors.As continue to expose its details.
// [Reader.ErrorPos] reports its position. Its cause is never nil:
// positionedParserError and misuseError build every boundaryError, and each
// caller passes a non-nil cause.
type boundaryError struct {
	cause  error
	line   int
	column int
	misuse bool
}

func (e *boundaryError) Error() string { return e.cause.Error() }

func (e *boundaryError) Unwrap() error { return e.cause }

// positionedParserError reports a failure of the document at line and column.
func positionedParserError(cause error, line, column int) error {
	return &boundaryError{line: line, column: column, cause: cause}
}

// misuseError reports a misuse of the reader, at line and column when the
// reader has a position.
func misuseError(cause error, line, column int) error {
	return &boundaryError{misuse: true, line: line, column: column, cause: cause}
}

// inputError marks a failure of the caller's io.Reader, as opposed to a
// failure of the document. readUnderlying wraps every reader error other than
// io.EOF itself and reports a count outside the buffer it passed. It is the
// only way a reader error is classified as an input failure.
type inputError struct{ cause error }

func (e *inputError) Error() string { return e.cause.Error() }

func (e *inputError) Unwrap() error { return e.cause }

func errNilReader() error { return &inputError{cause: errXMLInputNilReader} }

// ownError returns the first *boundaryError this package built in err's chain, never
// one inside what the caller's reader returned.
func ownError(err error) (*boundaryError, bool) {
	found := (*boundaryError)(nil)
	originates(err, func(e error) bool {
		boundary, ok := e.(*boundaryError) //nolint:errorlint // origin walk inspects each node, never entering *inputError
		if ok && boundary != nil {
			found = boundary
			return true
		}
		return false
	})
	return found, found != nil
}

func originatesSentinel(err, target error) bool {
	return originates(err, func(e error) bool { return e == target }) //nolint:errorlint // sentinel identity
}

// originates reports whether match holds for err or an error it wraps,
// without descending into an *inputError: what the caller's reader
// returned is never classified as this package's own failure. It walks
// Unwrap() error and Unwrap() []error only and deliberately ignores Is/As
// methods on intermediate errors: this package's sentinels are plain
// values it wraps itself.
func originates(err error, match func(error) bool) bool {
	if err == nil {
		return false
	}
	if _, ok := err.(*inputError); ok { //nolint:errorlint // origin boundary, inspected per node
		return false
	}
	if match(err) {
		return true
	}
	switch x := err.(type) { //nolint:errorlint // origin walk inspects each node
	case interface{ Unwrap() error }:
		return originates(x.Unwrap(), match)
	case interface{ Unwrap() []error }:
		for _, e := range x.Unwrap() {
			if originates(e, match) {
				return true
			}
		}
	}
	return false
}
