package schema

// attributeFieldNames answers whether an identity-constraint field path of
// the schema can select an attribute by its name, from the attribute field
// paths the dispatch indexes by name test.
type attributeFieldNames struct {
	dispatch *IdentityDispatchRead
	names    *nameTable
}

func (n *attributeFieldNames) selects(name QName) bool {
	attributes := &n.dispatch.attributes
	if len(attributes.any) != 0 {
		return true
	}
	if _, ok := attributes.exact[name]; ok {
		return true
	}
	if len(attributes.namespace) == 0 {
		return false
	}
	_, ok := attributes.namespace[n.names.Namespace(name.namespace)]
	return ok
}
