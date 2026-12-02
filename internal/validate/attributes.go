package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/vocab"
)

// xsiAttribute is the role the XSI namespace gives an attribute name.
type xsiAttribute uint8

const (
	notXSIAttribute xsiAttribute = iota
	xsiNilAttribute
	xsiTypeAttribute
	xsiSchemaLocationAttribute
	xsiNoNamespaceSchemaLocationAttribute
)

func xsiAttributeOf(name xml.Name) xsiAttribute {
	if name.Space != vocab.XSINamespaceURI {
		return notXSIAttribute
	}
	switch name.Local {
	case vocab.XSIAttrNil:
		return xsiNilAttribute
	case vocab.XSIAttrType:
		return xsiTypeAttribute
	case vocab.XSIAttrSchemaLocation:
		return xsiSchemaLocationAttribute
	case vocab.XSIAttrNoNamespaceSchemaLocation:
		return xsiNoNamespaceSchemaLocationAttribute
	default:
		return notXSIAttribute
	}
}

func (a xsiAttribute) schemaLocationHint() bool {
	return a == xsiSchemaLocationAttribute || a == xsiNoNamespaceSchemaLocationAttribute
}

// attributeSeen tracks declared attributes seen on one element.
type attributeSeen struct {
	list []bool
	mask uint64
}

func newAttributeSeenWithScratch(n int, scratch *[]bool) attributeSeen {
	if n <= 64 {
		return attributeSeen{}
	}
	if n > maxRetainedSliceCap {
		return attributeSeen{list: make([]bool, n)}
	}
	if cap(*scratch) < n {
		*scratch = make([]bool, n)
	} else {
		*scratch = (*scratch)[:n]
		clear(*scratch)
	}
	return attributeSeen{list: *scratch}
}

func (s *attributeSeen) mark(slot int) bool {
	if s.list != nil {
		if s.list[slot] {
			return false
		}
		s.list[slot] = true
		return true
	}
	bit := uint64(1) << slot
	if s.mask&bit != 0 {
		return false
	}
	s.mask |= bit
	return true
}

func (s *attributeSeen) has(slot int) bool {
	if s.list != nil {
		return s.list[slot]
	}
	return s.mask&(uint64(1)<<slot) != 0
}

type attributeWildcardDisposition uint8

const (
	attributeWildcardNoMatch attributeWildcardDisposition = iota
	attributeWildcardSkip
	attributeWildcardDeclared
	attributeWildcardLaxMissing
	attributeWildcardStrictMissing
)

type attributeWildcardMatch struct {
	attribute   schema.AttributeID
	disposition attributeWildcardDisposition
}

func matchAttributeWildcard(rt *schema.Schema, wildcard schema.WildcardID, name schema.RuntimeName) (attributeWildcardMatch, bool) {
	if wildcard == schema.NoWildcard {
		return attributeWildcardMatch{}, true
	}
	w, ok := rt.WildcardView(wildcard)
	if !ok {
		return attributeWildcardMatch{}, false
	}
	if !w.AllowsURI(name.Namespace()) {
		return attributeWildcardMatch{}, true
	}
	var missing attributeWildcardDisposition
	switch w.Process() {
	case schema.ProcessSkip:
		return attributeWildcardMatch{disposition: attributeWildcardSkip}, true
	case schema.ProcessStrict:
		missing = attributeWildcardStrictMissing
	case schema.ProcessLax:
		missing = attributeWildcardLaxMissing
	default:
		return attributeWildcardMatch{}, false
	}
	if q, known := name.QName(); known {
		attribute, found, valid := rt.GlobalAttribute(q)
		if !valid {
			return attributeWildcardMatch{}, false
		}
		if found {
			return attributeWildcardMatch{
				attribute:   attribute,
				disposition: attributeWildcardDeclared,
			}, true
		}
	}
	return attributeWildcardMatch{disposition: missing}, true
}
