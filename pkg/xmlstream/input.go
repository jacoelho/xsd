package xmlstream

import (
	"errors"
	"fmt"
	"io"
)

// byteStream tracks line and column positions in bytes, not runes; columns
// inside multibyte UTF-8 sequences report byte offsets. It is the only owner of
// logical line positions: a literal CR or CRLF advances one line in every
// parser mode, while each token mode normalizes its own payload (LF in
// character data, a space in attribute values).
type byteStream struct {
	// r is nil only while detached. parser.reset rejects a nil reader and
	// Reader reads from an active parser only, so no read tests it.
	r   io.Reader
	err error
	// buf grows on demand so small inputs such as schema documents do not
	// allocate and clear the full window.
	buf  []byte
	off  int
	end  int
	line int64
	// lineStart and crEnd are offset() values. An LF at crEnd completes a CRLF
	// pair and starts no line.
	lineStart int64
	crEnd     int64
	maxBytes  int64
	// admittedBytes excludes the single overflow probe so offsets refer only
	// to bytes exposed to tokenization. It never exceeds a positive maxBytes
	// and always covers the unread window buf[off:end].
	admittedBytes int64
}

const (
	xmlInitialInputBufferSize   = 4 * 1024
	xmlInputBufferSize          = 64 * 1024
	maxConsecutiveEmptyXMLReads = 100
)

func (b *byteStream) reset(r io.Reader, maxBytes int64) {
	b.r = r
	b.err = nil
	b.off = 0
	b.end = 0
	b.line = 1
	b.lineStart = 0
	b.crEnd = -1
	b.maxBytes = maxBytes
	b.admittedBytes = 0
}

func (b *byteStream) detach() {
	b.reset(nil, 0)
}

// read admits at most maxBytes raw input bytes to the parser. It may consume
// one additional byte from the caller to prove that the limit was exceeded,
// but that byte is never exposed to tokenization. When the boundary-crossing
// read also fails, both causes are retained. A zero count always comes with
// an error.
func (b *byteStream) read(p []byte) (int, error) {
	if b.maxBytes > 0 {
		if remaining := b.maxBytes - b.admittedBytes; int64(len(p)) > remaining {
			p = p[:remaining+1]
		}
	}
	n, err := b.readUnderlying(p)
	if n == 0 {
		return 0, err
	}
	if b.maxBytes <= 0 {
		b.admittedBytes += int64(n)
		return n, err
	}
	remaining := b.maxBytes - b.admittedBytes
	if int64(n) <= remaining {
		b.admittedBytes += int64(n)
		return n, err
	}
	admitted := int(remaining)
	b.admittedBytes += remaining
	limitErr := errXMLInputLimit
	if err != nil {
		limitErr = errors.Join(limitErr, err)
	}
	return admitted, limitErr
}

func (b *byteStream) readUnderlying(p []byte) (int, error) {
	for range maxConsecutiveEmptyXMLReads {
		n, err := b.r.Read(p)
		if n < 0 || n > len(p) {
			return 0, invalidReadCount(n, len(p), err)
		}
		// End of input is io.EOF itself, as for io.ReadAll and
		// internal/source; a wrapped or joined EOF is a reader failure.
		if err != nil && err != io.EOF {
			err = &inputError{cause: err}
		}
		if n != 0 || err != nil {
			return n, err
		}
	}
	return 0, &inputError{cause: io.ErrNoProgress}
}

// invalidReadCount reports a count the caller's reader returned that is not a
// number of bytes of its buffer, joined with the error returned beside it.
func invalidReadCount(n, size int, readErr error) error {
	err := fmt.Errorf("reader returned count %d for a buffer of %d bytes", n, size)
	if readErr != nil {
		err = errors.Join(err, readErr)
	}
	return &inputError{cause: err}
}

// admitByteOrderMark discards a UTF-8 byte order mark and rejects a UTF-16
// one. The XML declaration is left to the parser.
func (b *byteStream) admitByteOrderMark() error {
	peek, err := b.initialXMLBytes()
	if err != nil {
		return err
	}
	if startsUTF16(peek) {
		return errUnsupportedNonUTF8
	}
	return nil
}

func (b *byteStream) initialXMLBytes() ([]byte, error) {
	peek, err := b.peekByteOrderMark()
	if err != nil && !IsEOF(err) {
		return nil, err
	}
	if !hasUTF8BOM(peek) {
		return peek, nil
	}
	b.discardUTF8BOM()
	peek, err = b.peekByteOrderMark()
	if err != nil && !IsEOF(err) {
		return nil, err
	}
	return peek, nil
}

const utf8BOMLen = 3

// hasUTF8BOM reports whether buf begins with the UTF-8 byte order mark.
func hasUTF8BOM(buf []byte) bool {
	return len(buf) >= utf8BOMLen && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF
}

func startsUTF16(peek []byte) bool {
	return len(peek) >= 2 &&
		(peek[0] == 0xFE && peek[1] == 0xFF || peek[0] == 0xFF && peek[1] == 0xFE)
}

// peekByteOrderMark returns the non-consuming input window after reading until
// a UTF-8 byte order mark could be recognized, an error is known, or the fixed
// input buffer is full. An error returned with bytes is deferred when the
// window already holds that many bytes.
func (b *byteStream) peekByteOrderMark() ([]byte, error) {
	for b.end-b.off < utf8BOMLen && b.hasRoom() {
		if b.err != nil {
			return b.buf[b.off:b.end], b.err
		}
		read, err := b.read(b.buf[b.end:])
		b.end += read
		b.err = err
		if read == 0 {
			return b.buf[b.off:b.end], err
		}
	}
	return b.buf[b.off:b.end], nil
}

func (b *byteStream) hasRoom() bool {
	return b.end < len(b.buf) || b.growWindow()
}

// growWindow sizes a first window to the whole input when the reader states
// its length, so an input that fits in the largest window is read without
// allocating and discarding smaller ones.
func (b *byteStream) growWindow() bool {
	if len(b.buf) >= xmlInputBufferSize {
		return false
	}
	size := max(xmlInitialInputBufferSize, 2*len(b.buf))
	if remaining, ok := statedLength(b.r); ok && len(b.buf) == 0 {
		size = max(size, remaining)
	}
	buf := make([]byte, min(size, xmlInputBufferSize))
	copy(buf, b.buf[:b.end])
	b.buf = buf
	return true
}

// holdsRest reports whether the consumed window can take the rest of an
// input whose reader states its length, so refilling it needs no larger one.
func (b *byteStream) holdsRest() bool {
	remaining, ok := statedLength(b.r)
	return ok && len(b.buf) > 0 && remaining <= len(b.buf)
}

// statedLength reports the unread length a reader such as *bytes.Reader or
// *strings.Reader states. A negative length states nothing.
func statedLength(r io.Reader) (int, bool) {
	sized, ok := r.(interface{ Len() int })
	if !ok {
		return 0, false
	}
	n := sized.Len()
	return n, n >= 0
}

func (b *byteStream) discardUTF8BOM() {
	copy(b.buf, b.buf[utf8BOMLen:b.end])
	b.end -= utf8BOMLen
	b.off = 0
	b.lineStart = b.offset()
}

// take inlines, which readByte does not, so token transitions try it first and
// leave a byte outside the window, or one up to '\r', to readByte.
func (b *byteStream) take() (byte, bool) {
	if b.off < b.end {
		if c := b.buf[b.off]; c > '\r' {
			b.off++
			return c, true
		}
	}
	return 0, false
}

func (b *byteStream) readByte() (byte, error) {
	if b.off == b.end {
		if err := b.fill(); err != nil {
			return 0, err
		}
	}
	c := b.buf[b.off]
	b.off++
	if c-'\n' <= '\r'-'\n' {
		b.lineBreak(c)
	}
	return c, nil
}

// peekByte returns the next byte without consuming it or changing the
// logical source position. Keeping lookahead in the input window avoids
// restoring a byte's line/column snapshot after a speculative read.
func (b *byteStream) peekByte() (byte, error) {
	if b.off == b.end {
		if err := b.fill(); err != nil {
			return 0, err
		}
	}
	return b.buf[b.off], nil
}

func (b *byteStream) buffered() ([]byte, error) {
	if err := b.fill(); err != nil {
		return nil, err
	}
	return b.buf[b.off:b.end], nil
}

func (b *byteStream) fill() error {
	if b.off != b.end {
		return nil
	}
	if b.err != nil {
		// Keep the stored error terminal. In particular, a limit probe leaves
		// admittedBytes at maxBytes, so retrying here would issue another read.
		return b.err
	}
	if b.end == len(b.buf) && !b.holdsRest() {
		b.growWindow()
	}
	n, err := b.read(b.buf)
	b.err = err
	if n == 0 {
		return err
	}
	b.off = 0
	b.end = n
	return nil
}

// consumeBuffered advances past n bytes previously returned by buffered.
// Callers prove the bytes contain neither CR nor LF.
func (b *byteStream) consumeBuffered(n int) {
	b.off += n
}

// consumeBufferedLF advances over a run of literal LF bytes. XML line
// normalization makes each LF a logical line boundary, so the run can update
// positions in one operation while retaining the same source offsets.
func (b *byteStream) consumeBufferedLF(n int) {
	if n == 0 {
		return
	}
	lines := n
	if b.offset() == b.crEnd {
		// The first LF completes a preceding CRLF pair and therefore does not
		// start another logical line. The remaining literal LF bytes do.
		lines--
	}
	b.off += n
	b.line += int64(lines)
	b.lineStart = b.offset()
}

func (b *byteStream) lineBreak(c byte) {
	switch c {
	case '\r':
		b.line++
		b.lineStart = b.offset()
		b.crEnd = b.lineStart
	case '\n':
		if b.offset()-1 != b.crEnd {
			b.line++
		}
		b.lineStart = b.offset()
	}
}

func (b *byteStream) pos() (line, column int64) {
	return b.line, b.offset() - b.lineStart
}

// nextBytePos reports the line and 1-based byte column of the next unread
// byte, the position a token starting at that byte carries.
func (b *byteStream) nextBytePos() (line, column int64) {
	return b.line, b.offset() - b.lineStart + 1
}

// offset reports the logical source position of the next byte.
func (b *byteStream) offset() int64 {
	return b.admittedBytes - int64(b.end-b.off)
}
