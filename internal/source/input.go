package source

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"os"

	"github.com/jacoelho/xsd/xsderrors"
)

// OpenInput opens s for bounded streaming. A non-nil Input owns the opened
// source until Finish or Discard is called. The returned result is non-zero
// only when opening or source admission fails before an Input can be returned.
// maxBytes is a normalized limit and is never negative.
func (s Source) OpenInput(maxBytes int64) (*Input, ReadResult) {
	switch s.kind {
	case sourceBytes:
		if int64(len(s.data)) > maxBytes {
			return nil, ReadResult{LimitExceeded: true}
		}
		return newBytesInput(s.data, s.digest, maxBytes), ReadResult{}
	case sourceOpener, sourceFile:
		if s.open == nil {
			return nil, ReadResult{
				Err: xsderrors.New(xsderrors.CodeSchemaRead, "schema source opener is nil", nil),
			}
		}
		return s.openSourceInput(maxBytes)
	case sourceInvalid:
	}
	return nil, ReadResult{
		Err: xsderrors.New(xsderrors.CodeSchemaRead, "schema source is invalid", nil),
	}
}

func (s Source) openSourceInput(maxBytes int64) (*Input, ReadResult) {
	r, err := s.open()
	if err != nil {
		// An opener error makes the reader meaningless; the opener owns any
		// resource it acquired before failing.
		return nil, ReadResult{Err: err, OpenNotFound: errorIsOnly(err, os.ErrNotExist)}
	}
	if r == nil {
		return nil, ReadResult{
			Err: xsderrors.New(xsderrors.CodeSchemaRead, "schema opener returned a nil reader", nil),
		}
	}
	return newInput(r, maxBytes), ReadResult{}
}

// ReadResult reports a bounded source acquisition. Bytes and Digest describe
// the raw source bytes consumed, including a first byte beyond maxBytes when
// a streamed source exceeds the limit, the only case in which Bytes exceeds
// maxBytes. An in-memory source longer than maxBytes is refused unread:
// LimitExceeded is set and Bytes is zero. Together Bytes and Digest are the
// content identity callers compare across reopenings; equality relies on
// SHA-256 collision resistance, not an exact byte comparison. Err holds only
// what the source's opener, reader and closer returned; crossing maxBytes sets
// LimitExceeded and is not an error of the source.
type ReadResult struct {
	Err           error
	Bytes         int64
	Digest        [sha256.Size]byte
	LimitExceeded bool
	// OpenNotFound reports an exclusively not-found opener error.
	OpenNotFound bool
}

const sourceInputBufferSize = 32 << 10

const maxConsecutiveEmptySchemaReads = 100

// errInputLimit ends a Read that crossed the byte bound. The bound's owner
// names the limit from ReadResult.LimitExceeded; this error only stops the
// reader.
var errInputLimit = errors.New("schema input exceeds its byte bound")

// Input is one bounded, forward-only view of a schema source. It retains
// reader state and digest state, never the source bytes. The owner must use
// the pointer linearly and must not copy or use it concurrently. The owner
// ends the input with Finish or Discard on every exit; the first of them
// closes the source and a later Discard does nothing. Discard is only for an
// input whose content and read failures are irrelevant, because a limit has
// already ended the load or a panic is unwinding the owner. An owner whose
// parse of the input fails still calls Finish, whose read, close and limit
// failures take precedence over the parse failure.
type Input struct {
	stream  io.ReadCloser
	digest  hash.Hash
	readErr error
	memory  bytes.Reader
	final   ReadResult

	memoryDigest [sha256.Size]byte
	max          int64
	memoryBytes  int64
	bytes        int64
	emptyReads   int

	inMemory      bool
	limitExceeded bool
	phase         inputPhase
}

// inputPhase is the Input lifecycle. Legal progress:
//
//	invalid -> failed            first Read or Finish of a zero Input
//	reading -> ended | failed    end of input, or read error, no progress, limit
//	any unfinished -> finished   Finish or Discard
//
// Entering failed sets readErr to the cause the source gave, which is nil when
// only the byte limit ended the input. seal is the only entry to finished and
// freezes final, which every later Finish returns.
type inputPhase uint8

const (
	// inputInvalid is the zero value: an Input not built by OpenInput. Its
	// first use fails it.
	inputInvalid inputPhase = iota
	// inputReading may yield more bytes.
	inputReading
	// inputEnded saw end of input within the bound.
	inputEnded
	// inputFailed saw a read error, no progress, or the byte limit.
	inputFailed
	// inputFinished closed and detached the source; final is frozen.
	inputFinished
)

func newInput(reader io.ReadCloser, maxBytes int64) *Input {
	return &Input{
		stream: reader,
		max:    maxBytes,
		digest: sha256.New(),
		phase:  inputReading,
	}
}

func newBytesInput(data []byte, digest [sha256.Size]byte, maxBytes int64) *Input {
	input := &Input{
		max:          maxBytes,
		memoryDigest: digest,
		memoryBytes:  int64(len(data)),
		inMemory:     true,
		phase:        inputReading,
	}
	input.memory.Reset(data)
	return input
}

// Read implements io.Reader. It exposes at most the first maxBytes bytes plus
// one probe byte so callers can distinguish an exact boundary from overflow.
func (in *Input) Read(p []byte) (int, error) {
	switch in.phase {
	case inputFinished:
		return 0, io.EOF
	case inputInvalid:
		in.fail(invalidInputError())
		return 0, in.readErr
	case inputReading, inputEnded, inputFailed:
	}
	if len(p) == 0 {
		return 0, nil
	}
	switch in.phase {
	case inputFailed:
		if in.limitExceeded {
			return 0, errInputLimit
		}
		return 0, in.readErr
	case inputEnded:
		return 0, io.EOF
	case inputInvalid, inputReading, inputFinished:
	}

	p = in.bound(p)
	n, err := in.readChunk(p)
	if n > 0 {
		in.record(p[:n])
	}
	return n, in.readResult(err)
}

// Len reports the unread length of an in-memory source, exact because
// OpenInput refuses one longer than its bound, and a negative length, which
// states nothing, for a streamed source. internal/xmlstream sizes its input
// window from it.
func (in *Input) Len() int {
	if !in.inMemory {
		return -1
	}
	return in.memory.Len()
}

// Finish drains unread input within the same bound, closes the source once,
// detaches it, and returns a stable result on every subsequent call. Draining
// reports the read and limit failures of input a parser left unread.
func (in *Input) Finish() ReadResult {
	switch in.phase {
	case inputFinished:
		return in.final
	case inputInvalid:
		in.fail(invalidInputError())
	case inputReading:
		if in.inMemory {
			// Byte-backed sources are immutable and were checked against max at
			// open time. Their complete identity is already known, so a partial
			// parser read needs no drain or allocation.
			in.bytes = in.memoryBytes
			in.phase = inputEnded
		} else {
			in.drain()
		}
	case inputEnded, inputFailed:
	}
	return in.seal(in.closeSource())
}

// Discard closes the source without reading further, detaches it, and returns
// the close error. It ends an input whose content is not needed. The input is
// then finished: Read returns io.EOF and Finish returns the same terminal
// result, whose Bytes and Digest cover only what was consumed and are not a
// content identity. Discard after Finish or Discard returns nil.
func (in *Input) Discard() error {
	if in.phase == inputFinished {
		return nil
	}
	closeErr := in.closeSource()
	in.seal(closeErr)
	return closeErr
}

// seal is the only transition to inputFinished: it releases the in-memory
// source and freezes the result, including any close failure.
func (in *Input) seal(closeErr error) ReadResult {
	if in.inMemory {
		in.memory.Reset(nil)
	}
	in.final = in.result(closeErr)
	in.phase = inputFinished
	return in.final
}

func (in *Input) fail(err error) {
	in.readErr = err
	in.phase = inputFailed
}

func (in *Input) drain() {
	buf := make([]byte, sourceInputBufferSize)
	for in.phase == inputReading {
		if _, err := in.Read(buf); err != nil {
			return
		}
	}
}

// closeSource detaches the stream before closing it, so a closer that panics
// is not closed again by the Discard of an owner that ends the input on its
// way out.
func (in *Input) closeSource() error {
	stream := in.stream
	if stream == nil {
		return nil
	}
	in.stream = nil
	return stream.Close()
}

func (in *Input) bound(p []byte) []byte {
	if in.max == math.MaxInt64 {
		return p
	}
	// Permit one byte beyond the configured bound as the overflow probe. A
	// reading Input holds bytes <= max: the read that crosses max fails it.
	allowed := in.max - in.bytes + 1
	if allowed < int64(len(p)) {
		p = p[:allowed]
	}
	return p
}

func (in *Input) readChunk(p []byte) (int, error) {
	var n int
	var err error
	if in.inMemory {
		n, err = in.memory.Read(p)
	} else {
		n, err = in.stream.Read(p)
	}
	if n < 0 || n > len(p) {
		return 0, invalidReadCount(n, len(p), err)
	}
	if n != 0 || err != nil {
		in.emptyReads = 0
		return n, err
	}
	in.emptyReads++
	if in.emptyReads >= maxConsecutiveEmptySchemaReads {
		return 0, io.ErrNoProgress
	}
	return 0, nil
}

// invalidReadCount reports a count the source's reader returned that is not a
// number of bytes of its buffer, joined with the error returned beside it.
func invalidReadCount(n, size int, readErr error) error {
	err := fmt.Errorf("schema source reader returned count %d for a buffer of %d bytes", n, size)
	if readErr != nil {
		err = errors.Join(err, readErr)
	}
	return err
}

func (in *Input) readResult(err error) error {
	if in.overLimit() {
		in.limitExceeded = true
		if err == io.EOF { //nolint:errorlint // Only bare EOF is end of input.
			err = nil
		}
		in.fail(err)
		return errInputLimit
	}
	if err == io.EOF { //nolint:errorlint // Wrapped EOF is a source read failure; match io.ReadAll.
		// Returning EOF with data is legal, and lets callers stop without
		// another read while Finish still observes ordinary EOF.
		in.phase = inputEnded
		return io.EOF
	}
	if err != nil {
		in.fail(err)
	}
	return err
}

func (in *Input) record(data []byte) {
	n := int64(len(data))
	if n > math.MaxInt64-in.bytes {
		in.bytes = math.MaxInt64
	} else {
		in.bytes += n
	}
	if !in.inMemory {
		_, _ = in.digest.Write(data)
	}
}

func (in *Input) overLimit() bool {
	return in.max != math.MaxInt64 && in.bytes > in.max
}

func (in *Input) result(closeErr error) ReadResult {
	result := ReadResult{
		Err:           in.readErr,
		Bytes:         in.bytes,
		Digest:        in.digestSum(),
		LimitExceeded: in.limitExceeded,
	}
	if closeErr != nil {
		if result.Err == nil {
			result.Err = closeErr
		} else {
			result.Err = errors.Join(result.Err, closeErr)
		}
	}
	return result
}

func (in *Input) digestSum() [sha256.Size]byte {
	if in.inMemory {
		return in.memoryDigest
	}
	var result [sha256.Size]byte
	if in.digest == nil {
		return result
	}
	copy(result[:], in.digest.Sum(result[:0]))
	return result
}

func invalidInputError() error {
	return xsderrors.New(xsderrors.CodeSchemaRead, "schema input is invalid", nil)
}
