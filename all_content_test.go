package xsd_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd"
)

func allContentSchema(width int, declarations, particles string) string {
	var doc strings.Builder
	doc.WriteString(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">`)
	doc.WriteString(declarations)
	doc.WriteString(`<xs:element name="root"><xs:complexType><xs:all>`)
	doc.WriteString(particles)
	for i := range width {
		fmt.Fprintf(&doc, `<xs:element name="e%d" type="xs:string" minOccurs="0"/>`, i)
	}
	doc.WriteString(`</xs:all></xs:complexType></xs:element></xs:schema>`)
	return doc.String()
}

func allContentDocument(width int, middle string) string {
	var doc strings.Builder
	doc.WriteString(`<root>`)
	for i := width - 1; i >= 0; i-- {
		fmt.Fprintf(&doc, `<e%d/>`, i)
	}
	doc.WriteString(middle)
	doc.WriteString(`</root>`)
	return doc.String()
}

func TestAllContentSessionValidatesAfterRejectedDocuments(t *testing.T) {
	t.Parallel()
	const width = 65
	engine, err := xsd.Compile(xsd.Bytes("all.xsd", []byte(allContentSchema(width, `<xs:element name="head" type="xs:string" abstract="true"/><xs:element name="member" type="xs:string" substitutionGroup="head"/>`, `<xs:element ref="head"/>`))))
	if err != nil {
		t.Fatal(err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	valid := allContentDocument(width, `<member/>`)
	for _, rejected := range []string{"", `<head/>`, `<e0/><member/>`, `<member/><member/>`, `<other/><member/>`} {
		if err := session.Validate(strings.NewReader(allContentDocument(width, rejected))); err == nil {
			t.Fatalf("Validate() with %q beside the optional elements = nil, want an error", rejected)
		}
		if err := session.Validate(strings.NewReader(valid)); err != nil {
			t.Fatalf("Validate() after the rejected document with %q = %v", rejected, err)
		}
	}
}

func BenchmarkSessionValidateAllContent(b *testing.B) {
	for _, width := range []int{4, 16, 64, 256, 1024} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			engine, err := xsd.Compile(xsd.Bytes("all.xsd", []byte(allContentSchema(width, "", ""))))
			if err != nil {
				b.Fatal(err)
			}
			session, err := engine.NewSession(xsd.ValidateOptions{})
			if err != nil {
				b.Fatal(err)
			}
			doc := allContentDocument(width, "")
			var reader strings.Reader
			reader.Reset(doc)
			if err := session.Validate(&reader); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(doc)))
			for b.Loop() {
				reader.Reset(doc)
				if err := session.Validate(&reader); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
