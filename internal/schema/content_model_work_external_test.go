package schema_test

import "github.com/jacoelho/xsd/internal/schema"

func unlimitedContentModelWork(int) error { return nil }

func publishSchema(build *schema.SchemaBuild) (*schema.Schema, error) {
	return schema.PublishSchema(build, unlimitedContentModelWork)
}
