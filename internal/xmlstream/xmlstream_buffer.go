package xmlstream

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// byteStream tracks line and column positions in bytes, not runes; columns
// inside multibyte UTF-8 sequences report byte offsets. It is the only owner of
// logical line positions: a literal CR or CRLF advances one line in every
// parser mode, while each token mode normalizes its own payload (LF in text,
// comments, and PIs; a space in attribute values).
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
	line int
	// lineStart and crEnd are offset() values. An LF at crEnd completes a CRLF
	// pair and starts no line.
	lineStart int
	crEnd     int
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
	b.r = nil
	b.err = nil
	b.off = 0
	b.end = 0
	b.line = 1
	b.lineStart = 0
	b.crEnd = -1
	b.maxBytes = 0
	b.admittedBytes = 0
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

// ensure returns the non-consuming input window after reading until at least n
// bytes are available, an error is known, or the fixed input buffer is full.
// An error returned with bytes is deferred when the window already satisfies n.
func (b *byteStream) ensure(n int) ([]byte, error) {
	for b.end-b.off < n && b.hasRoom() {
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
// Callers pass n > 0 after proving the bytes contain neither CR nor LF.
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
	b.line += lines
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

func (b *byteStream) pos() (line, column int) {
	return b.line, b.offset() - b.lineStart
}

// nextBytePos reports the line and 1-based byte column of the next unread
// byte, the position a token starting at that byte carries.
func (b *byteStream) nextBytePos() (line, column int) {
	return b.line, b.offset() - b.lineStart + 1
}

// offset reports the logical source position of the next byte.
func (b *byteStream) offset() int {
	return int(b.admittedBytes - int64(b.end-b.off))
}

// Cache interns short parser strings per validation session. Each cache keeps
// at most maxByteStringCacheEntries strings no longer than
// maxByteStringCacheLen bytes in its map, the first it sees, and the recent
// ones in front of the map, and survives Reader.Reset within that bound.
// The name cache holds only validated prefix and local NCName components,
// never expanded names, so every start admission resolves namespace bindings
// anew.
type cache struct {
	state *cacheState
}

const (
	// The ring uses masking and must remain a power of two.
	recentRingEntries     = 8
	recentRingMask        = recentRingEntries - 1
	recentCacheSetBits    = 5
	recentCacheSets       = 1 << recentCacheSetBits
	recentCachePromotions = 1024
)

// Each map key and value share one owned spelling. The value lets a lookup
// using borrowed bytes return the owned string without allocating a copy.
//
// Recent spellings sit in front of the map in one of two forms. A cache starts
// with an 8-entry ring, the cheapest lookup for the few names of a schema
// document or a short instance. After recentCachePromotions ring misses it
// moves them to a two-way table of recentCacheSets sets indexed by a hash of
// the name bytes, which keeps hitting on vocabularies wider than the ring
// whatever order they repeat in.
type cacheState struct {
	interned map[string]string
	table    *[recentCacheSets][2]string
	ring     [recentRingEntries]string
	misses   int
	next     uint8
}

// Intern returns a cached string copy of b when b is small enough to cache.
func (c *cache) Intern(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	state := c.cacheState()
	if state.table != nil {
		return state.internHashed(b)
	}
	if s, ok := state.ringString(b); ok {
		return s
	}
	if len(b) > maxByteStringCacheLen {
		return string(b)
	}
	state.misses++
	if state.misses >= recentCachePromotions {
		state.promote()
		return state.internHashed(b)
	}
	s := state.lookupOrInsert(b)
	state.remember(s)
	return s
}

func (c *cache) cacheState() *cacheState {
	if c.state == nil {
		c.state = &cacheState{interned: make(map[string]string)}
	}
	return c.state
}

func (c *cacheState) internHashed(b []byte) string {
	if len(b) > maxByteStringCacheLen {
		return string(b)
	}
	set := &c.table[nameHash(b)>>(64-recentCacheSetBits)]
	if stringBytesEqual(set[0], b) {
		return set[0]
	}
	if stringBytesEqual(set[1], b) {
		return set[1]
	}
	s := c.lookupOrInsert(b)
	set[1], set[0] = set[0], s
	return s
}

// lookupOrInsert returns the map's spelling of b, or a copy that a full map
// does not keep: the ring or table slot the caller writes then owns it, so a
// spelling first seen after the map filled is reused while it stays recent.
func (c *cacheState) lookupOrInsert(b []byte) string {
	if s, ok := c.interned[string(b)]; ok {
		return s
	}
	s := string(b)
	if len(c.interned) < maxByteStringCacheEntries {
		c.interned[s] = s
	}
	return s
}

func (c *cacheState) ringString(b []byte) (string, bool) {
	for offset := range recentRingEntries {
		index := (int(c.next) + recentRingEntries - 1 - offset) & recentRingMask
		s := c.ring[index]
		if stringBytesEqual(s, b) {
			return s, true
		}
	}
	return "", false
}

func (c *cacheState) remember(s string) {
	c.ring[c.next&recentRingMask] = s
	c.next++
}

func (c *cacheState) promote() {
	c.table = new([recentCacheSets][2]string)
	for offset := range recentRingEntries {
		s := c.ring[(int(c.next)+offset)&recentRingMask]
		if s == "" {
			continue
		}
		set := &c.table[nameHash([]byte(s))>>(64-recentCacheSetBits)]
		set[1], set[0] = set[0], s
	}
	c.ring = [recentRingEntries]string{}
}

// NameSymbols gives a reader the caller's symbol for each name it reads, so
// the caller need not look the name up again. A symbol is opaque to the
// reader and never zero: zero is the reader's answer for a name it holds no
// symbol for.
type NameSymbols interface {
	// NamespaceSymbol returns the symbol of a namespace name; the empty
	// string names no namespace.
	NamespaceSymbol(uri string) uint32
	// LocalSymbol returns the symbol of a local name.
	LocalSymbol(local string) uint32
}

// nameCache is a reader's name cache. With symbols attached it keeps the
// local symbol of every spelling it owns: beside the ring while the cache is
// small, then in a symbolTable that replaces spellings. intern writes every
// slot, so a spelling and its symbol never part.
type nameCache struct {
	spellings   cache
	symbols     NameSymbols
	promoted    *symbolTable
	ringSymbols [recentRingEntries]uint32
}

// symbolTable is the promoted form of a nameCache with symbols: the two-way
// table and the spelling map of a cacheState, each entry with its symbol.
type symbolTable struct {
	interned  map[string]symbolSpelling
	spellings [recentCacheSets][2]string
	symbols   [recentCacheSets][2]uint32
}

type symbolSpelling struct {
	spelling string
	symbol   uint32
}

// intern returns the cached spelling of b and its local symbol, zero when no
// symbols are attached or the spelling is too long to cache.
func (c *nameCache) intern(b []byte) (string, uint32) {
	if c.symbols == nil {
		return c.spellings.Intern(b), 0
	}
	return c.internSymbol(b)
}

func (c *nameCache) internSymbol(b []byte) (string, uint32) {
	if len(b) == 0 {
		return "", 0
	}
	if c.promoted != nil {
		return c.promoted.intern(b, c.symbols)
	}
	state := c.spellings.cacheState()
	for offset := range recentRingEntries {
		slot := (int(state.next) + recentRingEntries - 1 - offset) & recentRingMask
		if s := state.ring[slot]; stringBytesEqual(s, b) {
			return s, c.ringSymbols[slot]
		}
	}
	if len(b) > maxByteStringCacheLen {
		return string(b), 0
	}
	state.misses++
	if state.misses >= recentCachePromotions {
		c.promote(state)
		return c.promoted.intern(b, c.symbols)
	}
	s := state.lookupOrInsert(b)
	symbol := c.symbols.LocalSymbol(s)
	c.ringSymbols[state.next&recentRingMask] = symbol
	state.remember(s)
	return s, symbol
}

// promote replaces the ring and map of state with a symbolTable that owns the
// same spellings.
func (c *nameCache) promote(state *cacheState) {
	table := &symbolTable{interned: make(map[string]symbolSpelling, len(state.interned))}
	for s := range state.interned {
		table.interned[s] = symbolSpelling{spelling: s, symbol: c.symbols.LocalSymbol(s)}
	}
	for offset := range recentRingEntries {
		slot := (int(state.next) + offset) & recentRingMask
		if s := state.ring[slot]; s != "" {
			table.place(nameHash([]byte(s))>>(64-recentCacheSetBits), s, c.ringSymbols[slot])
		}
	}
	c.promoted = table
	c.spellings = cache{}
}

func (t *symbolTable) intern(b []byte, symbols NameSymbols) (string, uint32) {
	if len(b) > maxByteStringCacheLen {
		return string(b), 0
	}
	set := nameHash(b) >> (64 - recentCacheSetBits)
	spellings, setSymbols := &t.spellings[set], &t.symbols[set]
	if stringBytesEqual(spellings[0], b) {
		return spellings[0], setSymbols[0]
	}
	if stringBytesEqual(spellings[1], b) {
		return spellings[1], setSymbols[1]
	}
	entry, ok := t.interned[string(b)]
	if !ok {
		entry.spelling = string(b)
		entry.symbol = symbols.LocalSymbol(entry.spelling)
		if len(t.interned) < maxByteStringCacheEntries {
			t.interned[entry.spelling] = entry
		}
	}
	t.place(set, entry.spelling, entry.symbol)
	return entry.spelling, entry.symbol
}

// place makes s the most recent spelling of set, dropping its older way.
func (t *symbolTable) place(set uint64, s string, symbol uint32) {
	spellings, symbols := &t.spellings[set], &t.symbols[set]
	spellings[1], spellings[0] = spellings[0], s
	symbols[1], symbols[0] = symbols[0], symbol
}

func nameHash(b []byte) uint64 {
	n := len(b)
	h := uint64(n) * 0x9e3779b97f4a7c15
	switch {
	case n > 64:
		for i := 0; i < 32; i += 8 {
			h = mixNameWord(h, binary.LittleEndian.Uint64(b[i:]))
			h = mixNameWord(h, binary.LittleEndian.Uint64(b[n-32+i:]))
		}
	case n >= 8:
		for i := 0; i+8 < n; i += 8 {
			h = mixNameWord(h, binary.LittleEndian.Uint64(b[i:]))
		}
		h = mixNameWord(h, binary.LittleEndian.Uint64(b[n-8:]))
	case n >= 4:
		h = mixNameWord(h, uint64(binary.LittleEndian.Uint32(b))|uint64(binary.LittleEndian.Uint32(b[n-4:]))<<32)
	default:
		var w uint64
		for i, c := range b {
			w |= uint64(c) << (8 * i)
		}
		h = mixNameWord(h, w)
	}
	return h
}

func mixNameWord(h, w uint64) uint64 {
	h = (h ^ w) * 0xbf58476d1ce4e5b9
	return h ^ h>>31
}
