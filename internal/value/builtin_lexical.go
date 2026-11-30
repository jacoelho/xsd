package value

import (
	"errors"

	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/xsderrors"
)

func skipLeadingZeros[T byteText](s T, start, end int) int {
	for start < end && s[start] == '0' {
		start++
	}
	return start
}

// validateBuiltinDerived validates normalized against the lexical rule that a
// built-in simple type layers on its primitive.
func validateBuiltinDerived(kind builtinKind, normalized string) error {
	switch kind {
	case builtinIntegerLexical:
		return validateIntegerLexical(normalized)
	case builtinNameLexical:
		return validateXMLNameLexical(normalized)
	case builtinNCNameLexical:
		return validateNCNameLexical(normalized)
	case builtinEntity:
		return validateEntityLexical(normalized)
	case builtinNMTOKENLexical:
		return validateNMTOKENLexical(normalized)
	case builtinLanguageLexical:
		return validateLanguageLexical(normalized)
	case builtinNoLexical:
		return nil
	}
	return ErrMetadata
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
