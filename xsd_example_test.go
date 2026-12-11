package xsd_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

const publicAPISchema = `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:element name="root" type="xs:int"/></xs:schema>`

type readmeResolver map[string]xsd.SchemaSource

func (r readmeResolver) ResolveSchema(_ string, location string) (xsd.SchemaSource, error) {
	source, ok := r[location]
	if !ok {
		return xsd.SchemaSource{}, xsderrors.ErrSchemaNotFound
	}
	return source, nil
}

func ExampleCompile() {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(publicAPISchema)))
	if err != nil {
		fmt.Println(err)
		return
	}
	err = engine.Validate(strings.NewReader(`<root>7</root>`))
	fmt.Println("valid:", err == nil)
	// Output: valid: true
}

func ExampleCompileWithOptions() {
	engine, err := xsd.CompileWithOptions(xsd.CompileOptions{
		MaxSchemaDepth:                256,
		MaxSchemaAttributes:           256,
		MaxSchemaTokenBytes:           4 << 20,
		MaxSchemaSourceBytes:          64 << 20,
		MaxSchemaDependencySteps:      1_000_000,
		MaxSchemaNames:                100_000,
		MaxFiniteOccurs:               1_000_000,
		MaxContentModelStates:         16_384,
		MaxContentModelAnalysisSteps:  16_777_216,
		MaxSubstitutionClosureEntries: 1_000_000,
		MaxSimpleUnionMemberEntries:   1_000_000,
	},
		xsd.Bytes("schema.xsd", []byte(publicAPISchema)))

	if err != nil {
		fmt.Println(err)
		return
	}
	err = engine.Validate(strings.NewReader(`<root>7</root>`))
	fmt.Println("valid:", err == nil)
	// Output: valid: true
}

func ExampleOpen() {
	engine, err := xsd.Compile(xsd.Open("schema.xsd", func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(publicAPISchema)), nil
	}))

	if err != nil {
		fmt.Println(err)
		return
	}
	err = engine.Validate(strings.NewReader(`<root>42</root>`))
	fmt.Println("valid:", err == nil)
	// Output: valid: true
}

func ExampleBytes() {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(publicAPISchema)))
	if err != nil {
		fmt.Println(err)
		return
	}
	err = engine.Validate(strings.NewReader(`<root>42</root>`))
	fmt.Println("valid:", err == nil)
	// Output: valid: true
}

func ExampleSchemaSource_WithResolver() {
	schema := []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:include schemaLocation="types.xsd"/>
  <xs:element name="root" type="Root"/>
</xs:schema>`)
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", schema).WithResolver(readmeResolver{
		"types.xsd": xsd.Bytes("types.xsd", []byte(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:complexType name="Root"><xs:sequence/></xs:complexType>
</xs:schema>`)),
	}.ResolveSchema))

	if err != nil {
		fmt.Println(err)
		return
	}
	err = engine.Validate(strings.NewReader(`<root/>`))
	fmt.Println("valid:", err == nil)
	// Output: valid: true
}

func Example_diagnostics() {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(publicAPISchema)))
	if err != nil {
		fmt.Println(err)
		return
	}
	err = engine.Validate(strings.NewReader(`<root>x</root>`))
	if xerr, ok := errors.AsType[*xsderrors.Error](err); ok {
		fmt.Println(xerr.Category())
		fmt.Println(xerr.Code())
	}
	// Output:
	// validation
	// validation.facet
}

func ExampleEngine_Validate() {
	engine, err := xsd.Compile(xsd.Bytes("schema.xsd", []byte(publicAPISchema)))
	if err != nil {
		fmt.Println(err)
		return
	}
	docs := []string{`<root>1</root>`, `<root>2</root>`, `<root>3</root>`}
	var wg sync.WaitGroup
	errs := make(chan error, len(docs))
	for _, doc := range docs {
		wg.Go(func() {
			errs <- engine.Validate(strings.NewReader(doc))
		})
	}
	wg.Wait()
	close(errs)
	valid := true
	for err := range errs {
		if err != nil {
			valid = false
		}
	}
	fmt.Println("valid:", valid)
	// Output: valid: true
}
