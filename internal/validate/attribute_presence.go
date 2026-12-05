package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
)

// attributeSeen records which attribute slots the element being read carries:
// in mask for a type of at most 64 uses, and otherwise in the session's stamps,
// where a slot is present when its stamp is generation.
type attributeSeen struct {
	stamps     []uint32
	mask       uint64
	generation uint32
}

// attributePresence owns the stamps of a session. Starting an element takes
// the next generation, which forgets every slot without writing one.
type attributePresence struct {
	stamps     []uint32
	generation uint32
}

func (p *attributePresence) begin(set *schema.AttributeUseSetRead) attributeSeen {
	if set.UseCount() <= 64 {
		return attributeSeen{}
	}
	return p.beginWide(set)
}

func (p *attributePresence) beginWide(set *schema.AttributeUseSetRead) attributeSeen {
	// Validation reads the presence of a slot of these two lists only, and
	// mark records nothing for a slot past the mask.
	if set.RequiredSlots().Len() == 0 && set.AbsentValueSlots(true).Len() == 0 {
		return attributeSeen{}
	}
	return p.next(set.UseCount())
}

func (p *attributePresence) next(uses int) attributeSeen {
	if len(p.stamps) < uses {
		p.stamps = make([]uint32, uses)
	}
	p.generation++
	if p.generation == 0 {
		clear(p.stamps)
		p.generation = 1
	}
	return attributeSeen{stamps: p.stamps, generation: p.generation}
}

func (p *attributePresence) release(maxRetainedLen int) {
	if len(p.stamps) > maxRetainedLen {
		p.stamps = nil
	}
}

func (s *attributeSeen) mark(slot int) {
	if s.stamps != nil {
		s.stamps[slot] = s.generation
		return
	}
	s.mask |= uint64(1) << slot
}

func (s *attributeSeen) has(slot int) bool {
	if s.stamps != nil {
		return s.stamps[slot] == s.generation
	}
	return s.mask&(uint64(1)<<slot) != 0
}

const (
	attributeWildcardNoMatch attributeWildcardDisposition = iota
	attributeWildcardSkip
	attributeWildcardDeclared
	attributeWildcardLaxMissing
	attributeWildcardStrictMissing
)
