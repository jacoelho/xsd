package value

import (
	"errors"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/xsderrors"
)

// builtinDerivedInput is the projection needed to validate built-in simple
// types whose lexical rules are layered on top of a primitive datatype.
type builtinDerivedInput struct {
	Norm string
	Kind BuiltinKind
}

func skipLeadingZeros[T byteText](s T, start, end int) int {
	for start < end && s[start] == '0' {
		start++
	}
	return start
}

// validateBuiltinDerived validates lexical rules attached to built-in simple
// types. Primitive parsing remains caller-owned until the datatype engine moves
// behind the runtime boundary.
func validateBuiltinDerived(in builtinDerivedInput) error {
	switch in.Kind {
	case BuiltinInteger:
		return validateIntegerLexical(in.Norm)
	case builtinNameLexical:
		return validateXMLNameLexical(in.Norm)
	case builtinNCNameLexical:
		return validateNCNameLexical(in.Norm)
	case builtinEntity:
		return validateEntityLexical(in.Norm)
	case builtinNMTOKENLexical:
		return validateNMTOKENLexical(in.Norm)
	case builtinLanguageLexical:
		return validateLanguageLexical(in.Norm)
	case BuiltinNone:
		return nil
	default:
	}
	return nil
}

func validateXMLNameLexical(normalized string) error {
	if !lex.IsXMLName(normalized) {
		return errors.New(msgInvalidName)
	}
	return nil
}

func validateNCNameLexical(normalized string) error {
	if !lex.IsNCName(normalized) {
		return errors.New(msgInvalidNCName)
	}
	return nil
}

func validateNMTOKENLexical(normalized string) error {
	if !lex.IsNMTOKEN(normalized) {
		return errors.New(msgInvalidNMTOKEN)
	}
	return nil
}

func validateLanguageLexical(normalized string) error {
	if !lex.IsLanguage(normalized) {
		return errors.New(msgInvalidLanguage)
	}
	return nil
}

func validateEntityLexical(normalized string) error {
	if err := validateNCNameLexical(normalized); err != nil {
		return err
	}
	return errUnsupportedEntity
}

// errUnsupportedEntity is the only unsupported diagnostic that evaluation
// creates. It reaches union member selection unwrapped, which recognises it
// by identity; the terminal boundaries classify with xsderrors.IsUnsupported.
var errUnsupportedEntity = xsderrors.Unsupported(xsderrors.CodeUnsupportedEntity, msgUnsupportedEntity, nil)
