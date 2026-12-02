package schema

// wildcardFieldNodes is how many attributes of one element a wildcard name
// test takes before the fields of its paths read nothing more from that
// element: a field that selects a second node is in error whatever it selects
// after it (cvc-identity-constraint clause 3).
const wildcardFieldNodes = 2

// attributeFieldObservers decides, for the uses of one attribute-use set read
// in slot order, whether an identity-constraint field can observe the value
// each gives an element that omits the attribute. It reads the attribute
// field paths the dispatch indexes by name test.
//
// A field path that names the attribute observes the value. A path that ends
// in a wildcard name test observes it only until the test has selected
// wildcardFieldNodes attributes of the element. A use that is not required
// and has a default or fixed value gives every element of the type its
// attribute, written or absent, and each wildcard name test that matches its
// name selects it. So the observers count those uses, and a use that only
// wildcard name tests select is observed while fewer than wildcardFieldNodes
// of the uses before it are selected by every one of those tests.
type attributeFieldObservers struct {
	dispatch *IdentityDispatchRead
	names    *nameTable
	// inNamespace counts the valued uses of the set by namespace, for the
	// namespaces a prefix:* test names, and valued counts them all. Both stop
	// at wildcardFieldNodes.
	inNamespace map[namespaceID]uint8
	valued      uint8
}

// startSet forgets the uses of the set read before.
func (o *attributeFieldObservers) startSet() {
	o.valued = 0
	clear(o.inNamespace)
}

// tests reports which name tests of the attribute field paths select name: a
// test that names it, a prefix:* test of its namespace, and a * test.
func (o *attributeFieldObservers) tests(name QName) (named, namespace, anyName bool) {
	attributes := &o.dispatch.attributes
	_, named = attributes.exact[name]
	if len(attributes.namespace) != 0 {
		_, namespace = attributes.namespace[o.names.Namespace(name.namespace)]
	}
	return named, namespace, len(attributes.any) != 0
}

// observe counts the valued use named name, the next of the set, and reports
// whether a field can observe its absent value.
func (o *attributeFieldObservers) observe(name QName) bool {
	named, namespace, anyName := o.tests(name)
	earlier := o.valued
	o.valued = min(o.valued+1, wildcardFieldNodes)
	if namespace {
		earlier = o.inNamespace[name.namespace]
		if earlier < wildcardFieldNodes {
			if o.inNamespace == nil {
				o.inNamespace = make(map[namespaceID]uint8)
			}
			o.inNamespace[name.namespace] = earlier + 1
		}
	}
	return named || (namespace || anyName) && earlier < wildcardFieldNodes
}
