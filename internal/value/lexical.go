package value

import (
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/xsderrors"
)

// validateBuiltinDerived validates normalized against the lexical rule that a
// built-in simple type layers on its primitive.
func validateBuiltinDerived(kind builtinKind, normalized string) error {
	switch kind {
	case builtinIntegerLexical:
		return validateIntegerLexical(normalized)
	case builtinEntity:
		return validateEntityLexical(normalized)
	case builtinLanguageLexical:
		return validateLanguageLexical(normalized)
	case builtinNameLexical, builtinNCNameLexical, builtinNMTOKENLexical:
		return validateNameLexical(kind, []byte(normalized))
	case builtinNoLexical:
		return nil
	}
	return ErrMetadata
}

// validateNameLexical checks text against the Name, NCName or NMTOKEN rule
// that kind names; any other kind is ErrMetadata.
func validateNameLexical(kind builtinKind, text []byte) error {
	switch kind { //nolint:exhaustive // validateBuiltinDerived handles the other kinds.
	case builtinNameLexical:
		if !lex.IsXMLName(text) {
			return errInvalidName
		}
	case builtinNCNameLexical:
		if !lex.IsNCName(text) {
			return errInvalidNCName
		}
	case builtinNMTOKENLexical:
		if !lex.IsNMTOKEN(text) {
			return errInvalidNMTOKEN
		}
	default:
		return ErrMetadata
	}
	return nil
}

func validateLanguageLexical(normalized string) error {
	if !lex.IsLanguage(normalized) {
		return errInvalidLanguage
	}
	return nil
}

func validateEntityLexical(normalized string) error {
	if !lex.IsNCName(normalized) {
		return errInvalidNCName
	}
	return errUnsupportedEntity
}

// errUnsupportedEntity is the only unsupported diagnostic that evaluation
// creates. It reaches union member selection unwrapped, which recognises it
// by identity; the terminal boundaries classify with xsderrors.IsUnsupported.
var errUnsupportedEntity = xsderrors.New(xsderrors.CodeUnsupportedEntity, "ENTITY requires DTD entity declarations, which are not supported", nil)

// byteText lets lexical validators accept strings and borrowed byte slices.
type byteText interface {
	~string | ~[]byte
}
