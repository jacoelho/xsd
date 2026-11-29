package xmlstream

import "github.com/jacoelho/xsd/internal/lex"

const utf8BOMLen = 3

// xmlDeclarationPrefixLen is the minimum bytes needed to recognize "<?xml ".
const xmlDeclarationPrefixLen = len("<?xml ")

// hasUTF8BOM reports whether buf begins with the UTF-8 byte order mark.
func hasUTF8BOM(buf []byte) bool {
	return len(buf) >= utf8BOMLen && buf[0] == 0xEF && buf[1] == 0xBB && buf[2] == 0xBF
}

// startsXMLDeclaration reports whether buf starts with an XML declaration.
func startsXMLDeclaration(buf []byte) bool {
	const declLen = len("<?xml")
	return len(buf) > declLen &&
		buf[0] == '<' &&
		buf[1] == '?' &&
		buf[2] == 'x' &&
		buf[3] == 'm' &&
		buf[4] == 'l' &&
		lex.IsXMLWhitespaceByte(buf[declLen])
}
