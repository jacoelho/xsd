package valuebench

import (
	"testing"

	"github.com/jacoelho/xsd/internal/value"
)

func BenchmarkProgramInputRequirementsUnconstrainedString(b *testing.B) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	stringType := value.BuiltinType(value.PrimitiveString)
	intType, ok := builtinTypeID("int")
	if !ok {
		b.Fatal("missing int builtin")
	}
	define := func(spec typeText) value.TypeID {
		id, err := builder.Reserve()
		if err != nil {
			b.Fatalf("Reserve() error = %v", err)
		}
		if err := completeText(builder, id, spec); err != nil {
			b.Fatal(err)
		}
		return id
	}
	union := define(typeText{Union: []value.TypeID{stringType, intType}, Base: value.NoType, ListItem: value.NoType})
	facet := define(typeText{
		Base: stringType, ListItem: value.NoType,
		Facets: facetText{Enumeration: []literalText{{Lexical: "value"}}},
	})
	program, err := sealAll(builder)
	if err != nil {
		b.Fatal(err)
	}
	for _, test := range []struct {
		name string
		id   value.TypeID
		want bool
	}{
		{name: "builtin", id: stringType, want: true},
		{name: "union", id: union},
		{name: "facet", id: facet},
	} {
		b.Run(test.name, func(b *testing.B) {
			if requirements, kept := program.InputRequirements(test.id); !kept || requirements.UnconstrainedString != test.want {
				b.Fatalf("InputRequirements() = %+v, %t; want a kept type with UnconstrainedString %t", requirements, kept, test.want)
			}
			b.ReportAllocs()
			for b.Loop() {
				requirements, _ := program.InputRequirements(test.id)
				benchmarkUnconstrainedStringResult = requirements.UnconstrainedString
			}
		})
	}
}

var benchmarkUnconstrainedStringResult bool
