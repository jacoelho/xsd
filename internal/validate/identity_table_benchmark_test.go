package validate

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
)

func BenchmarkNestedIdentityTablePropagation(b *testing.B) {
	const constraint schema.IdentityConstraintID = 1
	for _, depth := range []int{16, 64, 256} {
		b.Run(fmt.Sprintf("depth_%d", depth), func(b *testing.B) {
			keys := make([]string, depth)
			for i := range keys {
				keys[i] = strconv.Itoa(i)
			}
			b.ReportAllocs()
			for b.Loop() {
				scopes := make([]identityScope, depth)
				for i := range scopes {
					scopeDepth := i + 1
					scopes[i].depth = scopeDepth
					scopes[i].tables = map[schema.IdentityConstraintID]map[string]identityTableEntry{
						constraint: {keys[i]: {node: uint64(scopeDepth), originDepth: scopeDepth}},
					}
				}
				var evaluation identityEvaluation
				evaluation.scopes = scopes
				for len(evaluation.scopes) > 1 {
					last := len(evaluation.scopes) - 1
					if _, err := evaluation.closeScopes(evaluation.scopes[last].depth, identityTestPaths, func(err error) error { return err }); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
