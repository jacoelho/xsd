package schema

// ElementFrameRead is the immutable schema projection needed to initialize
// one validation element frame, the Frame of a TypeStart. The fields are
// values copied from published schema tables, so changing one cannot mutate
// the Schema.
//
// SimpleContent is NoSimpleType when the effective type has no simple
// content. TextContent carries the element declaration's default/fixed
// constraint flags. Content is the initial child content-model state of a
// complex type, which always has a content model, and zero for a simple type.
type ElementFrameRead struct {
	SimpleContent SimpleTypeID
	TextContent   ElementTextContent
	Content       contentFrame
}
