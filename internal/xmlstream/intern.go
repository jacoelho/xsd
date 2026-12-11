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
// anew. With symbols attached, every entry the cache owns keeps the local
// symbol of its spelling, so a spelling and its symbol never part.
type cache struct {
	state   *cacheState
	symbols NameSymbols
}

// cachedString is a spelling the cache owns and the local symbol of it, zero
// when the cache has no symbols.
type cachedString struct {
	spelling string
	symbol   uint32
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
	interned map[string]cachedString
	table    *[recentCacheSets][2]cachedString
	ring     [recentRingEntries]cachedString
	misses   int
	next     uint8
}

// intern returns a cached string copy of b when b is small enough to cache.
func (c *cache) intern(b []byte) string {
	s, _ := c.internSymbol(b)
	return s
}

// internSymbol returns the cached spelling of b and its local symbol, zero
// when no symbols are attached or b is too long to cache.
func (c *cache) internSymbol(b []byte) (string, uint32) {
	if len(b) == 0 {
		return "", 0
	}
	state := c.cacheState()
	if state.table != nil {
		return state.internHashed(b, c.symbols)
	}
	for offset := range recentRingEntries {
		entry := state.ring[(int(state.next)+recentRingEntries-1-offset)&recentRingMask]
		if stringBytesEqual(entry.spelling, b) {
			return entry.spelling, entry.symbol
		}
	}
	if len(b) > maxByteStringCacheLen {
		return string(b), 0
	}
	state.misses++
	if state.misses >= recentCachePromotions {
		state.promote()
		return state.internHashed(b, c.symbols)
	}
	entry := state.lookupOrInsert(b, c.symbols)
	state.ring[state.next&recentRingMask] = entry
	state.next++
	return entry.spelling, entry.symbol
}

func (c *cache) cacheState() *cacheState {
	if c.state == nil {
		c.state = &cacheState{interned: make(map[string]cachedString)}
	}
	return c.state
}

func (c *cacheState) internHashed(b []byte, symbols NameSymbols) (string, uint32) {
	if len(b) > maxByteStringCacheLen {
		return string(b), 0
	}
	set := &c.table[recentCacheSet(b)]
	if stringBytesEqual(set[0].spelling, b) {
		return set[0].spelling, set[0].symbol
	}
	if stringBytesEqual(set[1].spelling, b) {
		return set[1].spelling, set[1].symbol
	}
	entry := c.lookupOrInsert(b, symbols)
	set[1], set[0] = set[0], entry
	return entry.spelling, entry.symbol
}

// lookupOrInsert returns the map's entry for b, or a copy that a full map
// does not keep: the ring or table slot the caller writes then owns it, so a
// spelling first seen after the map filled is reused while it stays recent.
func (c *cacheState) lookupOrInsert(b []byte, symbols NameSymbols) cachedString {
	if entry, ok := c.interned[string(b)]; ok {
		return entry
	}
	entry := cachedString{spelling: string(b)}
	if symbols != nil {
		entry.symbol = symbols.LocalSymbol(entry.spelling)
	}
	if len(c.interned) < maxByteStringCacheEntries {
		c.interned[entry.spelling] = entry
	}
	return entry
}

func (c *cacheState) promote() {
	c.table = new([recentCacheSets][2]cachedString)
	for offset := range recentRingEntries {
		entry := c.ring[(int(c.next)+offset)&recentRingMask]
		if entry.spelling == "" {
			continue
		}
		set := &c.table[recentCacheSet([]byte(entry.spelling))]
		set[1], set[0] = set[0], entry
	}
	c.ring = [recentRingEntries]cachedString{}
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

// recentCacheSet returns the set of the two-way recent table that holds the
// spelling b.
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
