package xmlstream

import (
	"encoding/binary"
)

// cache interns short strings for one Reader. Each cache keeps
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
	maxByteStringCacheEntries = 512
	maxByteStringCacheLen     = 256
)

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

// intern returns a cached string copy of b when b is small enough to cache.
func (c *cache) intern(b []byte) string {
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
	set := &c.table[recentCacheSet(b)]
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
		set := &c.table[recentCacheSet([]byte(s))]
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

// intern returns the cached spelling of b and its local symbol, zero when no
// symbols are attached or the spelling is too long to cache.
func (c *nameCache) intern(b []byte) (string, uint32) {
	if c.symbols == nil {
		return c.spellings.intern(b), 0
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
			table.place(recentCacheSet([]byte(s)), s, c.ringSymbols[slot])
		}
	}
	c.promoted = table
	c.spellings = cache{}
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

func (t *symbolTable) intern(b []byte, symbols NameSymbols) (string, uint32) {
	if len(b) > maxByteStringCacheLen {
		return string(b), 0
	}
	set := recentCacheSet(b)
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

// recentCacheSet returns the set of the two-way recent table that holds the
// spelling b, in a cacheState and in a symbolTable alike.
func recentCacheSet(b []byte) uint64 {
	return nameHash(b) >> (64 - recentCacheSetBits)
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

func stringBytesEqual(s string, b []byte) bool {
	return s == string(b)
}
