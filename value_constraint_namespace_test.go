package xsd_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/jacoelho/xsd"
)

func TestQNameConstraintSessionReuseAndConcurrentEngineValidation(t *testing.T) {
	const schema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:p="urn:p">
  <xs:simpleType name="Declared"><xs:union memberTypes="xs:string xs:QName"/></xs:simpleType>
  <xs:simpleType name="Actual"><xs:restriction base="xs:QName"><xs:enumeration value="p:x"/></xs:restriction></xs:simpleType>
  <xs:element name="root" type="Declared" fixed="p:x"/>
</xs:schema>`
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(schema)))
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	session, err := engine.NewSession(xsd.ValidateOptions{})
	if err != nil {
		t.Fatalf("NewSession() error = %v", err)
	}
	valid := `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:p="urn:p" xsi:type="Actual"/>`
	invalid := `<root xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:p="urn:other" xsi:type="Actual"/>`
	for _, test := range []struct {
		name string
		doc  string
		want bool
	}{
		{name: "success", doc: valid, want: true},
		{name: "failure", doc: invalid},
		{name: "reuse after failure", doc: valid, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := session.Validate(strings.NewReader(test.doc))
			if (err == nil) != test.want {
				t.Fatalf("Validate() error = %v, want valid %v", err, test.want)
			}
		})
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 25 {
				if err := engine.Validate(strings.NewReader(valid)); err != nil {
					t.Errorf("concurrent valid Validate() error = %v", err)
				}
				if err := engine.Validate(strings.NewReader(invalid)); err == nil {
					t.Error("concurrent invalid Validate() succeeded")
				}
			}
		})
	}
	wg.Wait()
}
