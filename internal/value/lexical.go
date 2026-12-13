package value

import (
	"github.com/jacoelho/xsd/internal/lex"
	"github.com/jacoelho/xsd/xsderrors"
)

func validateStringLexical[T byteText](kind builtinKind, text T) error {
	switch kind {
	case builtinNoLexical:
		return nil
	case builtinLanguageLexical:
		if !lex.IsLanguage(text) {
			return errInvalidLanguage
		}
	case builtinNameLexical:
		if !lex.IsXMLName(text) {
			return errInvalidName
		}
	case builtinNCNameLexical, builtinEntity:
		return validateNCNameLexical(kind, text)
	case builtinNMTOKENLexical:
		if !lex.IsNMTOKEN(text) {
			return errInvalidNMTOKEN
		}
	case builtinIntegerLexical:
		return ErrMetadata
	}
	return nil
}

func validateNCNameLexical[T byteText](kind builtinKind, text T) error {
	if !lex.IsNCName(text) {
		return errInvalidNCName
	}
	if kind == builtinEntity {
		return errUnsupportedEntity
	}
	return nil
}

// errUnsupportedEntity is the only unsupported diagnostic that evaluation
// creates. It reaches union member selection unwrapped, which recognises it
// by identity; the terminal boundaries classify with xsderrors.IsUnsupported.
var errUnsupportedEntity = xsderrors.New(xsderrors.CodeUnsupportedEntity, "ENTITY requires DTD entity declarations, which are not supported", nil)

// byteText lets lexical validators accept strings and borrowed byte slices.
type byteText interface {
	~string | ~[]byte
}
