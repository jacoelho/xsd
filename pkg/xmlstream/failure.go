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
// a reader error that wraps or joins io.EOF is a failure like any other and
// reports true.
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

// Error is a failure of a Reader method and where it occurred. Every error
// [Reader.Reset] and [Reader.Next] return is an *Error, except the io.EOF that
// ends a complete document. [LimitOf], [UnsupportedFeatureOf],
// [DocumentFailureOf], [IsInputFailure] and [IsMisuse] classify it, also when
// the caller has wrapped it.
type Error struct {
	// Err is the cause. It wraps the error of the caller's io.Reader when
	// that reader failed.
	Err error
	// Line and Column locate the failure, both starting at 1; Column counts
	// bytes. Both are zero for a misuse that has no position in a document.
	Line   int64
	Column int64
	misuse bool
}

// Error returns the text of the cause, without the position.
func (e *Error) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// positionedParserError reports a failure of the document at line and column.
// The tokenizer is at line 0 before its first input and at column 0 before
// the first byte of a line, while zero in an Error means no position.
func positionedParserError(cause error, line, column int64) error {
	return &Error{Line: max(line, 1), Column: max(column, 1), Err: cause}
}

// misuseError reports a misuse of the reader, at line and column when the
// reader has a position.
func misuseError(cause error, line, column int64) error {
	return &Error{misuse: true, Line: line, Column: column, Err: cause}
}

// inputError marks a failure of the caller's io.Reader, as opposed to a
// failure of the document. readUnderlying wraps every reader error other than
// io.EOF itself and reports a count outside the buffer it passed. It is the
// only way a reader error is classified as an input failure.
type inputError struct{ cause error }

func (e *inputError) Error() string { return e.cause.Error() }

func (e *inputError) Unwrap() error { return e.cause }

func errNilReader() error { return &inputError{cause: errXMLInputNilReader} }

// ownError returns the first *Error this package built in err's chain, never
// one inside what the caller's reader returned.
func ownError(err error) (*Error, bool) {
	found := (*Error)(nil)
	originates(err, func(e error) bool {
		boundary, ok := e.(*Error) //nolint:errorlint // origin walk inspects each node, never entering *inputError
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
