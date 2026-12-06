package value_test

import (
	"errors"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/xsderrors"
)

func TestUnionWithoutAcceptingMemberReportsUnsupportedEntity(t *testing.T) {
	builder := value.NewBuilder(value.BuilderOptions{MaxPatternWork: 1 << 30, MaxTotalPatternWork: 1 << 62})
	entity, _ := value.BuiltinTypeByName("ENTITY")
	entities, _ := value.BuiltinTypeByName("ENTITIES")
	decimal := value.BuiltinDecimal
	boolean := value.BuiltinBoolean
	union := func(members ...value.TypeID) value.TypeID {
		t.Helper()
		id, err := builder.Reserve()
		if err != nil {
			t.Fatal(err)
		}
		if err := value.CompleteText(builder, id, value.TypeText{Union: members, Base: value.NoType, ListItem: value.NoType}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	types := map[string]value.TypeID{
		"entity between rejecting members": union(decimal, entity, boolean),
		"entity last":                      union(decimal, boolean, entity),
		"entity in a nested union":         union(decimal, union(boolean, entity)),
		"list of entities":                 union(decimal, entities),
		"entity first":                     union(entity, decimal),
	}
	supported := union(decimal, boolean)
	program, err := value.SealAll(builder)
	if err != nil {
		t.Fatal(err)
	}
	limits := func() value.EvaluationLimits {
		return value.EvaluationLimits{Work: 16 << 20, PatternWork: 1 << 30, PatternTotal: value.PatternTotalForTest()}
	}
	for name, id := range types {
		_, stringErr := program.Validate(id, "name", value.Resolver{}, 0, limits(), new(value.Scratch))
		_, bytesErr := program.ValidateBytes(id, []byte("name"), value.Resolver{}, 0, limits(), new(value.Scratch))
		for entry, err := range map[string]error{"Validate": stringErr, "ValidateBytes": bytesErr} {
			diagnostic, ok := errors.AsType[*xsderrors.Error](err)
			if !ok || !xsderrors.IsUnsupported(err) || diagnostic.Code() != xsderrors.CodeUnsupportedEntity {
				t.Errorf("%s: %s = %v, want %s", name, entry, err, xsderrors.CodeUnsupportedEntity)
			}
		}
	}
	if _, err := program.Validate(supported, "name", value.Resolver{}, 0, limits(), new(value.Scratch)); err == nil || xsderrors.IsUnsupported(err) {
		t.Errorf("union without ENTITY = %v, want a value error that is not unsupported", err)
	}
}
