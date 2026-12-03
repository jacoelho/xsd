package schema

// ElementStartInfo is the runtime-published data needed to start validating an
// element declaration.
type ElementStartInfo struct {
	typ        TypeID
	Block      DerivationMask
	Abstract   bool
	Nillable   bool
	Fixed      bool
	hasDefault bool
}

// TypeInfo is the runtime-published data needed to start validating a runtime
// type.
type TypeInfo struct {
	Block       DerivationMask
	Abstract    bool
	Unavailable bool
}

// TypeStart is the runtime-published data that starts an element assessed by
// Type: how the type restricts the start, and the initial state of the
// element frame.
type TypeStart struct {
	Frame ElementFrameRead
	Type  TypeID
	Info  TypeInfo
	// EmptyAttributesComplete reports that an element with no attributes
	// satisfies the type's attribute uses and receives no default or fixed
	// attribute value that validation can observe.
	EmptyAttributesComplete bool
}
