package value

import (
	"strconv"
	"strings"

	"github.com/jacoelho/xsd/xsderrors"
)

// ListIdentity composes the identity of a list value from its items in
// order: Key and TextBytes return what Value.IdentityKey and
// Value.IdentityTextBytes return for the list of those items. Each item is
// length-framed so adjacent item keys cannot collide. The zero value is the
// empty list. A ListIdentity must not be copied after its first Append.
type ListIdentity struct {
	framed    strings.Builder
	textBytes int
	digits    [20]byte
}

// Append adds item, a value validated with NeedIdentity, as the next item. It
// returns an internal invariant error for an item that has no identity, is a
// list, or holds QName or NOTATION values, whose namespace names a list holds
// apart from its items.
func (l *ListIdentity) Append(item Value) error {
	if !item.HasIdentity() || item.facts.has(valueList|valueQualifiedNames) {
		return xsderrors.InternalInvariant("list identity item is not an atom free of qualified names", nil)
	}
	l.appendAtom(item.facts.identityKind(), item.identity, item.IdentityTextBytes())
	return nil
}

// Key returns the identity key of the list.
func (l *ListIdentity) Key() string { return listIdentityTag + l.framed.String() }

// TextBytes returns the identity text length of the list: its items' and one
// separating space between each two.
func (l *ListIdentity) TextBytes() int { return l.textBytes }

func (l *ListIdentity) appendAtom(kind primitiveKind, identity string, textBytes int) {
	l.countItem(textBytes)
	appendPrimitiveIdentityItemFrame(&l.framed, kind, len(identity), &l.digits)
	l.framed.WriteString(identity)
}

// appendName appends a QName or NOTATION item that the list writes by the
// number of its namespace (writeNameReference).
func (l *ListIdentity) appendName(kind primitiveKind, number uint32, local string, textBytes int) {
	l.countItem(textBytes)
	appendPrimitiveIdentityItemFrame(&l.framed, kind, nameReferenceBytes(number, local), &l.digits)
	writeNameReference(&l.framed, number, local)
}

func (l *ListIdentity) countItem(textBytes int) {
	if l.framed.Len() != 0 {
		l.textBytes++
	}
	l.textBytes += textBytes
}

// XML 1.0 character data cannot contain the record separator. A string can
// therefore be its own key, even when empty. Every other primitive and every
// list carries a tag containing that separator. The list tag starts with a
// byte outside the primitiveKind range (I-017).
const (
	identitySeparator = '\x1e'
	listIdentityTag   = "\xff" + string(identitySeparator)
)

func primitiveIdentityTag(kind primitiveKind) string {
	if kind == primitiveString {
		return ""
	}
	return string([]byte{byte(kind), identitySeparator})
}

func primitiveIdentityKey(kind primitiveKind, canonical string) string {
	return primitiveIdentityTag(kind) + canonical
}

// appendPrimitiveIdentityItemFrame starts a list item whose identity spelling
// has spellingBytes bytes; the caller writes the spelling next.
func appendPrimitiveIdentityItemFrame(b *strings.Builder, kind primitiveKind, spellingBytes int, digits *[20]byte) {
	tag := primitiveIdentityTag(kind)
	b.Write(strconv.AppendInt(digits[:0], int64(spellingBytes)+int64(len(tag)), 10))
	b.WriteByte(':')
	b.WriteString(tag)
}
