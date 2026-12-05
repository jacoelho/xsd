package validate

import (
	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/value"
)

// valueRequest is how the session asks the value program for one simple
// value: the projections the session reads from the result, whether the
// program reads an owned spelling from the reader's value cache instead of the
// borrowed bytes, and how a fixed value constraint compares with the result.
type valueRequest struct {
	needs value.Needs
	owned bool
	fixed fixedComparison
}

type fixedComparison uint8

const (
	noFixedValue fixedComparison = iota
	// fixedByValue compares the identity projections of the two values.
	fixedByValue
	// fixedByText compares the accepted spelling with the canonical text of
	// the fixed value.
	fixedByText
)

// valueUse is what the session does with one simple value of a type with the
// given input requirements.
type valueUse struct {
	target identityValueTarget
	input  value.InputRequirements
	// fixed reports that a fixed value constraint compares with the value.
	fixed bool
}

// attributeRequest returns the request for an attribute value. An identity
// field reads the identity projection, and so does a fixed value, except that
// an accepted lexical form of a LexicalCanonical type is its own canonical
// value: with no field to serve, its spelling is compared and nothing is
// projected. The reader caches the spelling of every attribute value, so the
// program reads that spelling whenever it would copy the borrowed bytes.
func (u valueUse) attributeRequest() valueRequest {
	var request valueRequest
	if u.fixed {
		request.fixed = fixedByValue
		if !u.target.needsIdentity() && u.input.LexicalCanonical {
			request.fixed = fixedByText
		}
	}
	if u.target.needsIdentity() || request.fixed == fixedByValue {
		request.needs = value.NeedIdentity
	}
	request.owned = request.needs != 0 || request.fixed == fixedByText || u.retainsSpelling() || !u.input.BorrowedText
	return request
}

// elementRequest returns the request for the text of an element. An identity
// field reads the identity projection; a fixed value reads it too, and quotes
// the canonical form in its diagnostic. Element text is interned only when
// the result keeps its spelling.
func (u valueUse) elementRequest() valueRequest {
	var request valueRequest
	if u.target.needsIdentity() {
		request.needs = value.NeedIdentity
	}
	if u.fixed {
		request.fixed = fixedByValue
		request.needs = value.NeedIdentity | value.NeedCanonical
	}
	request.owned = u.retainsSpelling() || request.needs != 0 && u.input.UnconstrainedString
	return request
}

// retainsSpelling reports that the value program resolves a QName or projects
// an ID or IDREF, which it does from an owned spelling.
func (u valueUse) retainsSpelling() bool {
	return u.input.NeedsQName || u.input.DocumentIdentity
}

func (s *session) validateSimpleValueBytes(id schema.SimpleTypeID, lexical []byte, input value.InputRequirements, request valueRequest) (value.Value, error) {
	program := s.rt.ValueProgram()
	resolve := s.simpleValueQNameResolver(input)
	if request.owned {
		return program.Validate(id, s.reader.InternBytes(lexical), resolve, request.needs, s.limits.evaluation(&s.patternTotal), &s.valueScratch)
	}
	return program.ValidateBytes(id, lexical, resolve, request.needs, s.limits.evaluation(&s.patternTotal), &s.valueScratch)
}

func (s *session) validateOwnedSimpleValue(id schema.SimpleTypeID, lexical string, input value.InputRequirements, needs value.Needs) (value.Value, error) {
	return s.rt.ValueProgram().Validate(id, lexical, s.simpleValueQNameResolver(input), needs, s.limits.evaluation(&s.patternTotal), &s.valueScratch)
}

// fixedValueEqual compares in value space; valid is false when either side
// lacks identity. Validation owns this policy for attribute and element paths.
func fixedValueEqual(actual, fixed value.Value) (equal, valid bool) {
	if !actual.HasIdentity() || !fixed.HasIdentity() {
		return false, false
	}
	return actual.Equal(fixed), true
}
