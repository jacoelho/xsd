package validate_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/schema"
	"github.com/jacoelho/xsd/internal/source"
	"github.com/jacoelho/xsd/internal/validate"
)

func BenchmarkSessionValidateAllContent(b *testing.B) {
	for _, width := range []int{4, 16, 64, 256, 1024} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			pool := validate.NewSessionPool(compileSources(b, schema.Options{}, source.Bytes("all.xsd", []byte(allContentSchema(width, "", "")))))
			session, err := pool.NewSession(validate.Options{})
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
