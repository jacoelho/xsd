# Interpretation records separate from approved corrections

The [approved correction layer](corrected-reading.md) applies published XSD
1.0 errata. The records here explain source questions that arise during
corpus review. A closed issue is not, by itself, a new normative XSD 1.0
amendment. Selected corrections below follow the
[selected-correction policy](SOURCES.md#selected-corrections). Their adoption
does not claim publication as Second Edition errata.

<a id="processor-tie-break"></a>
**Processor tie-break.** Precedence is: explicit specification text, then
adopted corrections, then accepted W3C test-suite expectations, then measured
processor behaviour. When the earlier sources leave a reading doubtful and
Xerces-J, .NET, xmlschema and libxml2 all give the same result, a record follows
that result. When they disagree, it follows Xerces-J, then .NET, then libxml2,
taking the first that has a result. libxml2 is permissive, so its agreement alone is weak evidence.
Outside that agreement, xmlschema results are diagnostic only.

## I-001 — complex types with simple content as identity fields

The published [identity rule](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
says the selected field node has a simple type; nearby prose speaks of its
content/value being simple. [W3C issue 10236](https://www.w3.org/Bugs/Public/show_bug.cgi?id=10236)
records the resulting ambiguity and the WG's earlier conclusion that simple
content of a complex type was intended to participate. The issue is marked
for both 1.0 and 1.1; its 2010 resolution adds a clarification entry to the
1.1 change list, rather than publishing an additional Second Edition erratum.

Concrete pair: an integer `v` field and a `v` with complex simple content
extending integer, both containing `1`. The documented WG interpretation
admits both as value-bearing fields. An element-only complex `v` containing
an `x` child is a distinct nonsimple negative. **Status:** adopted WG clarification, already implemented. Both kinds of
simple content supply typed field values. The corpus pairs equal and distinct
integers across these declarations and retains the nonsimple negative. This is
an explicit correction to the literal baseline, not an additional published
Second Edition erratum.

A mixed complex type has no simple content either, so a field that selects an
element of one is invalid, whether the element holds text, also the text its
`fixed` constraint requires, or is nilled. Observed: xmlschema 4.3.2 accepts a
`unique` field that selects such an element; Xerces-J 2.12.2, .NET 10.0.14 and
libxml2 2.9.13 reject it. Cases:
`project/identity/field-mixed-complex-element/*`.

## I-002 — fields inside a skipped subtree

**Status:** explicitly adopt [issue 1937](https://www.w3.org/Bugs/Public/show_bug.cgi?id=1937)
and the final [identity rule](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cvc-identity-constraint)
as a selected semantic correction. The issue is tagged 1.1 only; this is not a
claim that the published 1.0 cardinality rule already contains the exemption.

Skipped selector nodes are absent from the target set. Skipped field nodes
supply neither values nor cardinality contributions. This includes attributes
admitted by a skip wildcard and all descendants/attributes under an element
admitted by skip. An assessed selected row still needs complete field values
for `key`; unique/keyref omit incomplete tuples. Any number of skipped fields
may accompany one assessed typed field, but two assessed nodes remain invalid.

Skip already excludes descendant assessment, so the correction removes no
valid typed descendants. XML syntax and namespace checks still apply. Lax
missing declarations are distinct from skip: their attributes hold unknown
field values (I-022).
The four intrinsic XSI attributes on an assessed element remain typed even
with a skip attribute wildcard; attributes under a skipped element do not
contribute identity values. Treating absent type information as an empty
string remains forbidden.

The adopted correction outranks processor behaviour. Observed with Xerces-J
2.12.2 and xmlschema 4.3.2: Xerces-J gives an attribute admitted by a skip
wildcard the field value `null`, so a key whose field selects only such
attributes is satisfied and a keyref row holding one reports a missing key, and
it accepts two assessed attributes under one field
([I-022](#i-022--undeclared-lax-attributes-are-unknown-field-values)).
xmlschema counts skipped children and attributes as field nodes, reporting
multiple values, and takes an `xsi:nil` under a skipped element as a field
value. Cases: `project/corrections-skip-field-assessment`.

## I-003 — nilled field values

**Status:** adopted value-absence correction from
[issue 2219](https://www.w3.org/Bugs/Public/show_bug.cgi?id=2219), qualified
against the final [identity rule](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cvc-identity-constraint).

A selected nilled simple/simple-content element has no field value. Its tuple
is incomplete: `unique` and `keyref` omit it, while `key` requires a value.
A nonnilled empty string remains a value and can collide with another empty
string. Selecting a nilled node still counts for field cardinality; selecting
it and another node for one field is invalid. Nilled element-only complex
content does not gain a simple type through this correction.

The final 2012 key rule still excludes fields assessed through nillable element
declarations, even for nonnilled instances. That declaration rule remains in
force. Physical attribute fields such as `@xsi:nil` retain their typed values.
The separate skipped-subtree adoption is in I-002. Neither is a new approved
XSD 1.0 erratum.

Observed with .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13: xmlschema and
libxml2 reject two nilled fields under `unique`, xmlschema comparing them as
empty strings, and .NET does not count a nilled node toward field cardinality
when it comes first, accepting it followed by a value or by a second nilled
node. Xerces-J 2.12.2 gives the
project result. Cases: `project/corrections-unique-nilled-as-missing`.

## I-004 — published member-minimum rule

**Status:** adopt the bounded repair in
[R-240](https://www.w3.org/2001/05/xmlschema-rec-comments.html#pfiNSRecurseCheckCardinality),
not the XSD 1.1 replacement restriction algorithm.

Published [NSRecurseCheckCardinality](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-NSRecurseCheckCardinality)
compares every immediate member with the original wildcard, as well as checking
the aggregate range. The WG acknowledged that the original member minimum can
reject a group whose aggregate satisfies the wildcard. The Second Edition and
its approved errata do not publish the proposed replacement.

The library compares immediate members with a temporary copy of the wildcard
whose minimum is zero. Its maximum, namespace constraint and processing
strength remain intact. The group aggregate must still restrict the original
wildcard range. This admits an all group with required `a` and optional `b`
against wildcard 1..2, while retaining aggregate and namespace opponents.
Validator acceptance does not waive independent recursive wildcard restrictions.

## I-005 — implicit substitution-choice order

**Status:** adopt the generated-choice order waiver proposed in
[R-122](https://www.w3.org/2001/05/xmlschema-rec-comments.html#pfiSubGrpRestrict)
and Thompson's [2002 reply](https://lists.w3.org/Archives/Public/www-xml-schema-comments/2002JanMar/0512.html).
This is an explicit library interpretation, not published Second Edition errata.

Published substitution expansion builds a choice from an unordered set, while
RecurseLax asks for ordered mapping. The waiver applies to a generated choice
on either operand. Explicit source siblings retain their order, including when
pointless-group removal flattens a generated choice beside them. A waiver must
not spread to an enclosing explicit choice or permit crossing its boundaries.

The comparison view retains contiguous generated-member spans. Functional
RecurseLax matching can share a target within a waived comparison; it does not
acquire RecurseUnordered's separate injectivity rule. Membership, occurrence,
block/final, type and wildcard restrictions remain independent. Source-order
and declaration-order opponents protect this boundary. The bounded matching
implementation and work accounting are documented at `validateContentRestriction`
in [`internal/schema`](../../internal/schema/content_restriction.go), not in the
historical proposal.

The waiver is an adopted correction, which outranks processor behaviour.
Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2
2.9.13: .NET and xmlschema keep the order of generated choices and reject the
waived reorderings. Xerces-J accepts reorderings of a generated choice in the
base but rejects a reversed generated choice in the derived type and a generated
choice mapped onto a wildcard (`rcase-RecurseLax.2`). libxml2 checks no particle
restriction ([I-028](#i-028--content-model-checks)) and accepts the opponents
that cross an explicit boundary. Cases: `project/corrections-span-*`.

## I-006 — XSD/XSI schema references

**Status:** adopted XSD 1.0 correction from W3C issues 1890 and 4363.

Printed Second Edition [QName resolution](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-resolve)
requires the containing target namespace or an import, without an express
built-in exception. W3C [issue 1890](https://www.w3.org/Bugs/Public/show_bug.cgi?id=1890)
and [issue 4363](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4363) explicitly
apply to both 1.0 and 1.1. The Working Group adopted import-free access for the
entire XSD and XSI namespaces in May 2007. The rule appears in
[XSD 1.1 QName resolution](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#src-resolve),
but not in the published Second Edition errata. The library deliberately adopts
this correction under the policy in [SOURCES.md](SOURCES.md#selected-corrections).

A schema reference into either namespace needs no import. Ordinary component
lookup still enforces the requested kind and expanded name; missing components
retain their ordinary error or unavailability policy.
A supplied custom component in the XSD namespace therefore needs an explicit
source but no import; matching a built-in type's local name in another symbol
space cannot select that type. Canonical builtins remain immutable, also beside a
declaration of their name
([I-057](#i-057--a-declaration-of-a-built-in-types-name-leaves-the-built-in-in-force)), and supplied
XSI attribute declarations remain forbidden. The four intrinsic XSI declarations
are available without obtaining an XSI schema document. Unknown XSI attribute
references still fail lookup.

XML, XLink and other foreign namespaces retain ordinary import authorization
and explicit-source assembly. An explicit XSD/XSI import retains ordinary
source-resolution, namespace-matching, failure and budget rules. Neither the
reference exemption nor intrinsic availability authorizes HTTP acquisition or
instance-directed component loading.

The library therefore knows no `xml:*` attribute declarations unless an
explicit source supplies them, and an undeclared `xml:lang` is assessed like any
other attribute
([cvc-complex-type](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-complex-type)
clause 3, [cvc-type](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-type)
clause 3.1.1). .NET 10.0.14 admits `xml:*` attributes without declarations and
resolves an `xml:lang` reference without an import, only warning; .NET and
xmlschema 4.3.2 resolve `xml:lang` from a built-in `xml.xsd` that the explicit
sources do not supply. Xerces-J 2.12.2 and libxml2 2.9.13 agree with the
project. Cases: `project/namespace-declarations-xml-missing-ref`,
`project/namespace-declarations-xml-missing-wildcard-strict`,
`project/namespace-declarations-xml-reference-without-import`,
`project/attributes/xml-reference-without-import-implicit-prefix`,
`project/runtime-rejects-undeclared-xml-namespace-attributes` and
`project/structures-simple-four-xsi-attributes`.

[Built-in Attribute Declarations §3.2.7](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#d0e3067)
states that "there are four attribute declarations present in every schema by
definition", so a reference such as `ref="xsi:type"` resolves without an XSI
schema document; the adopted correction removes only the import. Accepted W3C
`msMeta/Additional_w3c.xml` addB182, a schema document whose target namespace
is the XML Schema namespace, shows that explicit sources can supply further
components in that namespace. Text and correction decide these cases, so
processor results do not. Observed with Xerces-J 2.12.2, .NET 10.0.14 and
libxml2 2.9.13: none resolves a reference to an intrinsic XSI declaration.
Xerces-J and libxml2 report it unresolved, or the missing import when there is
none, and .NET reports the attribute undeclared. Xerces-J also requires an
import for a reference to a supplied XSD-namespace component. Cases:
`project/builtin-xsi-known-reference-without-import`,
`project/builtin-xsi-required-*` and `project/xsd-components-*-without-import`.

## I-007 — XSI attribute uses and PSVI contributions

**Status:** adopted XSD 1.0 defaulting correction from W3C issue 4363;
physical assessment and required presence retain their existing rules.

The [XSI declaration restriction](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#no-xsi)
forbids supplied XSI attribute declarations. The intrinsic declarations have no
value constraints. Their types are QName (`type`), boolean (`nil`), anyURI
(`noNamespaceSchemaLocation`) and an anonymous list of anyURI (`schemaLocation`).
A reference can carry a default/fixed constraint; construction still validates
that constraint against the declared datatype and source representation rules.
For example, `xsi:nil` with `default="bogus"` is a schema error, and a required
use cannot specify a default. QName literals need only be valid bound QNames;
ignored `xsi:type` constraints do not cause type lookup or element-start processing.

Printed [Attribute Default Value](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#sic-attrDefault)
has no XSI exclusion. [Issue 4363, comment 4](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4363#c4)
identifies that PSVI consequence; comment 7 records the June 2007 decision that
XSI default/fixed values are neither applied nor checked. The library adopts its
defaulting exclusion, as expressed in
[XSD 1.1](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#sic-attrDefault),
without adopting unrelated 1.1 features. Absent XSI attributes contribute no
synthesized identity value, type selection, nil state or location hint.

A physical `xsi:schemaLocation` is assessed only as a list of anyURI, and
`xsi:noNamespaceSchemaLocation` as one anyURI, on assessed elements. The
attribute's type makes any item count valid and no constraint records an
even-count rule; Xerces-J, .NET, xmlschema and libxml2 accept an odd count
(corpus case `xsi-schema-location-hint-syntax`). An item is still an anyURI:
`%zz` is not, since the escaping procedure leaves `%` in place and
[RFC 2396 §2.4.1](https://www.rfc-editor.org/rfc/rfc2396#section-2.4.1) admits
it only before two hexadecimal digits. Hints on skip-processed content
are not assessed, consistent with `xsi:nil` and `xsi:type` being ignored there.
An element whose start fails fatally before attribute assessment gets no hint
diagnostic.

[Complex-type validity clause 3](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#c-aam)
excludes exactly these four names from ordinary attribute-use checking, so a
physical value does not acquire a use's fixed-value check. Its intrinsic lexical
and element-start rules still apply. Clause 4 independently requires physical
presence for every required use. A physically present invalid value still counts
as present. Names outside the four intrinsic declarations follow ordinary
attribute and wildcard assessment, including skip wildcards.

Physical intrinsic attributes participate in typed identity checks.
[Element assessment](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-assess-elt)
assesses associated attributes; [attribute assessment](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-assess-attr)
can resolve their intrinsic declarations without a local use. Thus `@xsi:nil`
compares boolean values, `@xsi:type` compares expanded QNames, and
`@xsi:schemaLocation` compares ordered URI lists. The key rule excluding nillable
element fields does not exclude attribute fields on a nilled element.

The [XSI declaration restriction](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#no-xsi)
applies to a declaration whose {target namespace} is the XSI namespace, so an
unqualified local declaration in a schema with that target namespace is
admitted. These rules, §3.2.7 and the adopted correction decide the cases
below, so processor results do not. Observed with Xerces-J 2.12.2, .NET
10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J, .NET and libxml2 reject every schema that references an intrinsic
  XSI declaration ([I-006](#i-006--xsdxsi-schema-references)), so they assess
  none of its instances.
- xmlschema synthesizes an absent XSI attribute from a use's default or fixed
  value and checks a physical one against a use's fixed value. It accepts
  supplied declarations in the XSI namespace, including a qualified local one,
  and an invalid default or fixed `xsi:nil` value. It compares `@xsi:type` and
  `@xsi:nil` fields by spelling, compares an `@xsi:schemaLocation` field as a
  string that equals no anyURI list, finds no anyURI keyref value in a key over
  an `@xsi:noNamespaceSchemaLocation` field, and does not reject an invalid
  anyURI item in `xsi:schemaLocation`.
- .NET, xmlschema and libxml2 accept the item `%zz` in `xsi:schemaLocation` and
  `xsi:noNamespaceSchemaLocation`, also on an unknown element that a lax
  wildcard admits; Xerces-J rejects it.
- .NET and libxml2 select no node for an `@xsi:*` field, so a key on one reports
  a missing field and a unique constraint on one never collides.
- .NET rejects an unqualified local attribute named `nil` in a schema whose
  target namespace is the XSI namespace, and an XSI attribute other than the
  four intrinsic ones that a skip wildcard admits.

Cases: `project/builtin-xsi-absent-defaults-no-intrinsic-replay`,
`project/builtin-xsi-absent-fixed-boolean-key`,
`project/builtin-xsi-constraint-qname-not-type-reference`,
`project/builtin-xsi-constraint-uri-list-not-hint-pairs`,
`project/builtin-xsi-default-qname-key-values`,
`project/builtin-xsi-default-schema-location-list-key`,
`project/builtin-xsi-forbidden-declaration-*`,
`project/builtin-xsi-invalid-nil-default`, `project/builtin-xsi-invalid-nil-fixed`,
`project/builtin-xsi-local-nil-qualified`, `project/builtin-xsi-local-nil-unqualified`,
`project/builtin-xsi-physical-hint-list-key`, `project/builtin-xsi-physical-nil-key`,
`project/builtin-xsi-physical-type-unique`,
`project/builtin-xsi-present-fixed-value-exemption`,
`project/builtin-xsi-unknown-instance-skip`,
`project/identity/xsi-hint-anyuri-keys`,
`project/xsi-schema-location-hint-syntax` and
`project/xsi-schema-location-hint-lax-unknown`.

## I-008 — prohibited attribute use with fixed

**Status:** published XSD 1.0 mapping; conflicting upstream expectation retained
as provenance.

Both local-declaration and reference branches of
[attribute mapping §3.2.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-attribute)
say that `use="prohibited"` corresponds to no component. Neither branch makes an
exception for `fixed`. The [representation constraint](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-attribute)
separately forbids `default` unless use is optional; it does not turn a
prohibited fixed source item into an optional use.

The conditional mapping also supplies no declaration type, fixed value or
reference target to validate for that item. The compiler therefore skips
target lookup, declaration-name restrictions and datatype/fixed compatibility
checks. Source syntax and representation constraints remain mandatory, including
QName lexical/binding admission, `name`/`ref` exclusivity, type-source exclusivity
and default placement. An inline `simpleType` independently maps to a component
and retains its own constructor, reference and facet checks. Global declarations
remain independently validated even when referenced only by prohibited items.

The library therefore creates no use or synthesized value for a prohibited
fixed item. Under complex-type restriction its name filters only inherited base
uses; it cannot erase an explicit local or group use. Under extension it cannot
remove an inherited use. Attribute groups export actual uses, not prohibition
directives. These effects are independent of source order. An actual ordinary
attribute is assessed through any other applicable use or wildcard; without either it fails. A skip wildcard can admit
it without checking the discarded fixed value or datatype. Intrinsic XSI
attributes retain their independent instance rules and also receive no
synthesized value from the discarded item.

W3C `w3c/msMeta/Attribute_w3c.xml/attP031` marks its instance valid even though the
actual attribute has only a prohibited fixed source item and no wildcard.
Xerces-J, .NET and libxml2 reject the instance; xmlschema accepts it, keeping
the prohibited item as a declaration.
The corpus expects invalid under the published mapping and preserves the
original valid result in `instance.oracle.w3c`, with its reason and source.
The upstream result is interoperability evidence, not replacement normative
text. An absent attribute remains a distinct valid witness.

The element, model group reference and compositor mappings (§3.3.2, §3.7.2,
§3.8.2) give an `xs:element`, `xs:group`, `xs:all`, `xs:choice` or `xs:sequence`
with `minOccurs` and `maxOccurs` 0 no component in the same words, and the
library reads them the same way: the item's own
references and value constraints are not resolved or checked, while its source
syntax, the rules decided at its start tag, and the definitions nested in it
(an inline type definition, identity constraints) keep their own mapping.
[I-023](#i-023--unresolved-references) lists the cases.

The mapping decides the prohibited-attribute cases below, so processor results
do not. Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and
libxml2 2.9.13:

- Xerces-J and xmlschema resolve a prohibited item's type and check its fixed
  value against that type and against a referenced declaration's fixed value.
  Xerces-J, .NET and libxml2 apply the XSI declaration restriction to a
  prohibited qualified local item.
- xmlschema keeps the prohibited item as a declaration. It reports a duplicate
  beside a local or group use of the same name, compares it with an inherited
  use under extension, supplies its fixed value to an absent attribute, checks
  an attribute that a skip wildcard or an intrinsic XSI declaration admits
  against that fixed value, and rejects a physical XSI attribute that a
  prohibited reference names.
- .NET reports a duplicate for a prohibited and a required local item of one
  name in a restriction, and accepts an invalid inline simple type under a
  prohibited item.
- libxml2 rejects an inline simple type under a prohibited item, which the
  schema for schemas admits.
- Xerces-J, .NET, xmlschema and libxml2 apply xmlns Not Allowed
  ([no-xmlns](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#no-xmlns)),
  a constraint on attribute declaration components, to a prohibited item named
  `xmlns` in a complex type or an attribute group.
- Xerces-J and libxml2 reject the prohibited XSI references
  ([I-006](#i-006--xsdxsi-schema-references)), and .NET selects no node for an
  `@xsi:*` field ([I-007](#i-007--xsi-attribute-uses-and-psvi-contributions)).

Cases: `project/builtin-xsi-prohibited-fixed-no-use`,
`project/builtin-xsi-prohibited-maps-no-use`, `project/prohibited-fixed-*`,
`project/prohibited-no-component-invalid-boolean-fixed-prohibited`,
`project/prohibited-no-component-inline-type-dropped-before-live-types`,
`project/prohibited-no-component-inline-type-only-unavailable-item`,
`project/prohibited-no-component-inline-type-reuses-placeholder`,
`project/prohibited-no-component-inline-type-unavailable-item`,
`project/prohibited-no-component-invalid-inline-type`,
`project/prohibited-no-component-missing-xsd-type-prohibited`,
`project/prohibited-no-component-qualified-xsi-local`,
`project/prohibited-no-component-reference-fixed-mismatch-prohibited`,
`project/prohibited-no-component-valid-inline-type`,
`project/prohibited-no-component-xmlns-name-prohibited`,
`project/schema-syntax/xmlns-attribute-name/attribute-group-prohibited` and
`project/schema-syntax/xmlns-attribute-name/local-padded-name-prohibited`.

## I-009 — fixed attribute-use values

**Status:** adopt typed-value equality from the later
[Attribute Use Locally Valid rule](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cvc-au).

The published 1.0 use rule compares normalized spelling with a canonical lexical
form; the declaration rule already compares values. Ordinary use-owned fixed
constraints now use the same typed equality. Integer `+001` equals `1`, boolean
`1` equals `true`, and ordered lists compare item values. Type facets still
validate the supplied spelling first. String whitespace, list order, unequal
numbers and QName namespace differences remain observable negatives. XSI's
separate intrinsic assessment and no-synthesis policy remain in I-007.

This does not transfer declaration-only ID-default prohibitions to attribute
uses, which [DCS-Q001](#dcs-q001) keeps qualified. Type validity of the
constraint's literal belongs to DCS-Q001's Simple Default Valid correction.

Observed: xmlschema 4.3.2 compares a fixed QName by spelling, so an instance
value whose prefix binds the same namespace fails; Xerces-J 2.12.2 gives the
project result. Cases: `project/corrections-fixed-qname`. On
`project/attributes/fixed-qualified-value-policy` xmlschema rejects an equal
fixed NOTATION and equal lists of QName and of NOTATION items written with
another prefix, and accepts the fixed spelling `p:n` when the instance binds `p`
to another enumerated namespace and when the instance leaves `p` unbound, so
that only the string member of a `union(QName, string)` validates it. .NET
10.0.14 gives the project result there, and Xerces-J rejects the schema
([I-019](#i-019--schema-document-identity-is-the-resolved-location)).

## I-010 — restricted unions retain their constraints

**Status:** adopt the restricted-union correction identified in Structures
[G.1.8](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#changes)
and [simple derivation](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cos-st-derived-ok).
The [pure-union definition](https://www.w3.org/TR/2014/REC-xquery-30-20140408/#dt-pure-union-type)
also distinguishes constrained intermediate unions.

An effective pattern or enumeration restriction cannot be bypassed by using a
member type as `xsi:type` or as a substitution-group member's type. Ordinary
identity and restriction through the declared base chain remain valid. A
facet-free restriction of a constrained union still inherits its constraints.
Nested union construction preserves such a constrained node instead of
flattening away its facets. Facet-free unions retain ordered, deduplicated
flattening, and an independent unconstrained alternative remains usable.

The adopted correction outranks processor behaviour. Observed with Xerces-J
2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13: Xerces-J accepts an
`xsi:type` member type that bypasses a restricted union's enumeration or
pattern, a substitution-group member whose type is a member of the head's
restricted union, and a complex restriction that narrows an attribute or
element typed by a restricted union to a member type; libxml2 accepts that
restriction for an element, because it checks no particle restriction
([I-028](#i-028--content-model-checks)). Xerces-J and libxml2 accept the bypassing `xsi:type` for a
restricted union nested in another union. xmlschema loses the constraint under a facet-free restriction of
a restricted union. .NET rejects a union whose member is a restricted union.
libxml2 also rejects an `xsi:type` member of a facet-free union on an element
typed by a facet-free restriction of that union. Cases:
`project/corrections-restricted-union-nested`,
`project/attributes/restriction-of-union-type/member-of-restricted-union`,
`project/content-models/restriction-of-union-type/member-of-restricted-union`,
`project/corrections-restricted-union-xsi`,
`project/corrections-union-substitution-bad-member` and
`project/datatypes/unions/restricted-union-xsi-type-member`.

## I-011 — regex metacharacter grammar

**Status:** adopt the brace/bar consistency repair. The
[F&O 3.1 correction note](https://www.w3.org/TR/2017/REC-xpath-functions-31-20170321/#regex-syntax)
explicitly identifies missing braces as an XSD 1.0 error.

Bare braces are metacharacters, escaped braces are literals, and unescaped bar
introduces alternation. The existing parser already implements this reading.
This does not import XPath regex anchors: `^` and `$` remain literal XSD
characters. Unicode versions and other XPath regex extensions are independent.

Unescaped dash is a literal only as the first term of a positive group,
immediately before `]`, or immediately before the `-[` that starts subtraction.
It never starts a range (`[--a]` is rejected) and never ends one at `[`, `]` or
end of input. `[a--[b]]` is `{a, -}` minus `{b}`, `[a-z--[b-z]]` is `{a, -}`,
`[--[a]]` is a first-term dash minus `{a}`, and an escaped `\-` follows ordinary
range rules.

Datatypes F.1 allows a literal dash "only at the beginning or end of a positive
character group"; this record treats the end of the `posCharGroup` operand of a
subtraction as such an end. The accepted W3C test `msMeta/Regex_w3c.xml` reF56
(`[a-z--[b-z]]` valid) decides it, and reF57 (`[a--b]` invalid) bounds it. The
[processor tie-break](#processor-tie-break) was considered and does not apply:
an accepted W3C expectation outranks processor behaviour. Xerces rejects both
dash-before-subtraction shapes; following it would require recording reF56 as
a project correction without specification grounding. Fixtures:
`project/datatypes/regex-dash-subtraction-after-range-end` and
`project/datatypes/regex-dash-range-leading`.

Observed with .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13: .NET reads `^`
and `$` as anchors. .NET, xmlschema and libxml2 accept a bare `}`, and .NET and
libxml2 a bare `{`. .NET and libxml2 start a range at a dash, accepting
`[--a]` and rejecting `[a--[b]]` as a reversed range. The correction and the
W3C expectations decide these cases, so processor results do not. Cases:
`project/corrections-regex-bare-close-brace`,
`project/corrections-regex-bare-open-brace` and
`project/corrections-regex-literals-and-alternation`.

## Remaining source-integration boundaries

These are qualifications, not alternative permitted policies or approved
repairs. Success/failure alone cannot observe disputed PSVI/component properties.
Fixture outcomes remain in the corpus manifest.

| Record | Source and retained boundary |
| --- | --- |
| Complex-type annotations | Structures [type annotations](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#ct-annotations), [XML mapping](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-type) and [absence convention](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#key-null): required annotation set versus absent no-annotation mapping. Do not invent an annotation, equate absence with empty or reject an otherwise admitted constructor to conceal it. |
| Element validity outcome connective | [Element validity outcome](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#e-validity) lacks the connective between nested declaration/type-route clauses. Ordinary applicable-route readings remain conditional; no approved AND/OR repair or blanket rejection follows. Descendant and assessment-attempted conditions remain independent. |
| IBS-Q001 — root ID eligibility and successful declaration validation | [Eligibility](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#key-eas) depends on successful declaration validation; [bindings](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#iib-binding) use ID-valued attributes/children, while [cvc-id](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-id) forbids empty bindings. A directly ID-typed root's own value can create an ownerless key conditional on that same success. Preserve the success/contribution question; invent no phase, root-self owner or blanket ID-element rejection. An independently eligible IDREF can create an unambiguously empty binding. |
| <a id="ids-q001"></a>IDS-Q001 — identity-component resolution | The later `src-resolve` list repairs the omitted identity-component kind. Adopt that clarification, already implemented: keyrefs resolve to supplied key/unique definitions; wrong category, missing target, arity and tuple checks remain. Existing `idH035` protects keyref-to-keyref rejection. No new indexing algorithm follows. Xerces-J accepts a global keyref whose `refer` names a keyref declared in a named model group, while .NET, xmlschema and libxml2 reject it (`project/identity/keyref-refer-resolution/refer-category/global-keyref-refers-keyref-in-group`). |
| Selector/field XPath spelling | [Selector](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#c-selector-xpath)/[field](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#c-fields-xpaths) components allow whitespace/expanded axes more broadly than normative Appendix A patterns. Distinct component and XML-representation phases must both be reconciled; component permission alone does not prove XML spelling admission. |
| Empty `xml:lang` in schema documents | Dated [documentation mapping](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#element-documentation) and XML Second Edition support nonempty xml:lang; Appendix A imports an XML declaration. The 2009 revision of xml.xsd allows empty but does not establish the 2004 imported body. Preserve source selection, not generic XML rejection or automatic later-version acceptance. |
| CMP-Q001 — empty import namespace | An [import](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-import) with present-empty namespace has anyURI syntax, and no Structures constraint names it, so the text alone is doubtful. Accepted W3C `msMeta/Schema_w3c.xml` schZ014_a, a schema without targetNamespace whose only child is `<xsd:import namespace=""/>`, expects invalid (accepted 2006-07-16), and that expectation decides it, as its sibling schZ014_b decides the empty targetNamespace in [I-041](#i-041--empty-target-namespace): a present `namespace` whose collapsed value is empty is a schema error, used or not. Empty is not absent; ordinary obtained-referent matching still applies. Observed on the same document (`project/namespace-schema-import-namespace-cannot-be-empty`): Xerces-J 2.12.2 and libxml2 2.9.13 accept, .NET 10.0.14 rejects the empty value and xmlschema 4.3.2 rejects it under its absent-namespace rule. With a targetNamespace present, Xerces-J, xmlschema and libxml2 accept and only .NET rejects. |
| Attribute-group redefine contributions | Attribute-group [redefine clause 7.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#c-agrere) uses ordinary mapping, including nonself group contributions; its note describes explicit-only children. No inheritance from the original group is settled. The note alone does not justify rejecting otherwise matching nonself references. |
| <a id="dcs-q001"></a>DCS-Q001 — value-constraint type validity | Local [attribute mapping](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-attribute) puts a constraint on the use, while declaration rules ([a-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#a-props-correct) and [e-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#e-props-correct) clause 2) require "the canonical lexical representation of its value" to be valid, and [Use correctness](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#au-props-correct) has no type-validity clause. The 1.0 canonical rule is undefined for types without a canonical representation (duration, the g* types, anyURI, QName, NOTATION, the string family). **Type validity:** the selected [Simple Default Valid](SOURCES.md#selected-corrections) correction decides it at element declarations, attribute declarations and attribute uses alike: "V.{lexical form} is ·valid· with respect to T" and "V.{lexical form} maps to V.{value}"; the canonical form is not checked. This is an adopted correction, so the processor tie-break is not reached. Present fixed values use the selected typed equality in I-009. Case: `project/corrections-fixed-pattern-type-validity` (local attribute `fixed="1"` on a boolean restricted by pattern `1`: valid; Xerces-J rejects it, checking the canonical `true` against the pattern). Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13 on 56 controls (`project/attributes/value-constraint-type-validity/*`) covering local, global and referenced attributes, global and local elements, default and fixed, and boolean, decimal, float, integer, dateTime, hexBinary, duration, gYear, list and union types: Xerces-J checks its canonical string, so it rejects every control whose literal satisfies the pattern while that string does not, including duration (`PT60S` as `P0Y0M0DT0H0M60S`) and gYear (`2000+00:00` as `2000Z`), which have no 1.0 canonical representation; .NET, xmlschema and libxml2 accept them. When the literal fails the pattern and the canonical form satisfies it, every provider rejects, except libxml2, which does not check a use-level `fixed` on an attribute reference. **ID defaults:** whether declaration-only ID-default prohibitions transfer to attribute uses remains source-qualified; preserve the ID-default probes as qualified, not universal acceptance or rejection. DTD ID-default rules and E1-56 do not bridge these properties. |
| PSVI-Q001 — union-member PSVI scope | E1-56 full/lightweight union-member scope; owned by [corrected reading](corrected-reading.md#e1-56-applied-reading). |
| Same-type affiliation under head exclusions | Under both head exclusions, formal [element/type derivation](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#e-props-correct) admits type identity while §3.3.1 nomination prose forbids any affiliation. Same-type affiliation remains source-qualified; a prohibited nonempty derivation is a separate negative. |
| Anonymous identity / wildcard algebra | The [component identity note](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#no-identity) leaves some anonymous identity choices incomplete. [Multi-value wildcard algebra](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-aw-union) requires expressible pairwise intermediates without a complete operand order; a mathematically expressible final set does not prove a chosen fold valid. |

## Datatype and observation qualifications

The [published Datatypes](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html)
and [source editions](SOURCES.md) supply the following boundaries. Unresolved
does not mean arbitrary processor choice.

| Boundary | Oracle treatment |
| --- | --- |
| Regex Unicode version | Record Unicode version and baseline versus encouraged later support for changed categories/later blocks. A later block is not automatically a mandatory rejection. [I-054](#i-054--category-escapes-use-unicode-1700-and-d-and-w-keep-the-characters-the-w3c-suite-pins) records the version of each escape. |
| Canonical zero and union overlap | Generic one-to-one canonical representation needs integration with decimal/integer minus-zero wording and overlapping integer/decimal union members. Conventional outputs are not disproved; two policies are not thereby permitted. Explicit nonPositiveInteger and float/double zero rules remain determined. Acceptance/member metadata cannot prove an ambiguous canonical output. |
| Unsigned aliases / single-member union / gMonth | Complete Appendix A unsigned definitions supply signed integer aliases with bounds; preserve the prose seam. Concrete component/representation rules allow one union member despite informal “greater than 1”. Published gMonth form is `--MM`; historical deleted `--MM--` is excluded. |
| <a id="temporal-boundaries"></a>Temporal boundaries | No lexical form has a second 60 ([I-048](#i-048--the-seconds-field-never-admits-60)), so Appendix E's arithmetic for a leap second has no input. **BCE leap years.** A year's leap status is that of [Appendix E](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#adding-durations-to-dateTimes)'s `maximumDayInMonthFor`: the signed year as written is leap when divisible by 400, or by 4 and not by 100, so `-0004` and `-0400` are leap and `-0001`, `-0005`, `-0100` and `-0401` are not. The text is doubtful: §3.2.7 computes values "using the Gregorian algorithm" from 0001-01-01 without settling BCE years, and its note, which calls `-0001` "the year 1 BCE" and 1 BCE "a leap year", supports a proleptic, astronomical count instead. No adopted correction applies and no accepted W3C test has a BCE month-day, so the processor tie-break settles it by Xerces-J, which applies Appendix E. One leap status governs lexical admission of February 29, timezone normalization across a month end, order, bounds, enumeration and equality. There is still no year 0: the day after `-0001-12-31` is `0001-01-01`. Cases: `project/temporal-year-boundaries` (its `bce-*` phases) and `project/datatypes/temporal/bce-leap-year/*`. Xerces-J and libxml2 give the project result in each; xmlschema does too except across the year boundary, where it counts a year 0 and rejects `-0001-12-31T23:00:00-02:00` as `0001-01-01T01:00:00Z`. .NET rejects every negative year, in instances and facet literals, so it gives no evidence either way. Time identity across a day boundary is [I-045](#i-045--a-time-value-is-its-timezone-normalized-time-of-day)'s and g* identity across a calendar-unit boundary [I-059](#i-059--a-g-value-is-its-timezone-normalized-starting-instant)'s. Mixed-zone dateTime separation exactly 14 hours is incomparable under the explicit opening rule. Date example sign/direction discrepancies do not override operative offset/interval definitions. |
| <a id="time-midnight"></a>Time midnight — [R-127](https://www.w3.org/2001/05/xmlschema-rec-comments.html#pfiTimeMidnight) | [Issue 2116](https://www.w3.org/Bugs/Public/show_bug.cgi?id=2116) identifies the conflict between §3.2.8's arbitrary-date ordering of `00:00:00` and `24:00:00` and §3.2.8.2's midnight canonical form. R-127 was classified a clarification with erratum, and the selected baseline carries no published correction. The W3C text and tests decide the midnight ([I-047](#i-047--hour-24-is-midnight)), second 60 ([I-048](#i-048--the-seconds-field-never-admits-60)) and same-side ([I-049](#i-049--same-side-restriction-clauses-order-time-bounds-by-un-wrapped-time)) questions; where they leave what a `time` value is doubtful ([I-045](#i-045--a-time-value-is-its-timezone-normalized-time-of-day)), the processor tie-break settles it by Xerces-J. [I-046](#i-046--times-with-and-without-a-timezone) orders a time with a timezone against one without. |
| <a id="duration-equality-and-order"></a>Duration equality and order | Duration equality is value identity, as for every value space: §4.2.1 requires that “if a = b, then a and b cannot be distinguished (i.e., equality is identity)”, while §3.2.6.2 defines only the strict order, x < y iff s+x < s+y for each of four reference dateTimes. Identity is taken between (months, seconds) pairs, the value space of [XSD 1.1 §I.4](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/datatypes.html#changes), which lets “clearly equivalent durations like P2Y and P24M” have the same value; read literally, the six coordinates of §3.2.6 would also distinguish `P1Y` from `P12M`, which no processor does for bound facets and no W3C test requires. [XSD 1.1 §3.3.6.1](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/datatypes.html#duration) confirms that “two duration values are equal if and only if they are identical”; its preceding sentence, which orders a pair “equal” when all four sums are equal, contradicts that for pairs such as `P400Y` and `P146097D`, whose sums coincide at every reference dateTime, and is not selected. With §4.2.2, under which “a <> b is used to indicate the case when a != b and neither a < b nor b < a”, such a pair is unequal and incomparable. Every schema-level equality between duration bounds is therefore identity: the equality that admits an exclusive restatement (“or be equal to {value} in {base type definition}”, §4.3.8, §4.3.9) and the equality under a fixed base bound (“cannot specify a value for maxInclusive other than {value}”, §4.3.7.1 and its siblings), as for enumeration. `P400Y` neither restates nor keeps a fixed `P146097D`, nor the reverse: a derived exclusive bound equal to the base's only in order is an ordinary literal outside the base value space (`project/datatypes/bounds/exclusive-equal-maxExclusive-duration-years-over-days`, `project/datatypes/bounds/exclusive-equal-maxExclusive-duration-days-over-years`, `project/datatypes/bounds/exclusive-equal-minExclusive-duration-years-over-days`, `project/datatypes/bounds/exclusive-equal-minExclusive-duration-days-over-years`) and changes a fixed bound (`project/datatypes/bounds/fixed-maxInclusive-duration-years-over-days`, `project/datatypes/bounds/fixed-minInclusive-duration-days-over-years`, `project/datatypes/bounds/fixed-maxExclusive-duration-days-over-years`, `project/datatypes/bounds/fixed-minExclusive-duration-years-over-days`), while `P12M` restates `P1Y` and `PT24H` restates `P1D` (`project/datatypes/bounds/exclusive-equal-maxExclusive-duration-months-for-years`, `project/datatypes/bounds/exclusive-equal-minExclusive-duration-hours-for-day`, `project/datatypes/bounds/fixed-maxInclusive-duration-months-for-years`, `project/datatypes/bounds/fixed-minInclusive-duration-hours-for-day`, `project/datatypes/bounds/fixed-maxExclusive-duration-months-for-years`). An order-equal pair is not less, so it fails an exclusive bound. Whether it satisfies an inclusive bound is doubtful: §4.3.7.3 asks for a value “chronologically less than or equal to {value}”, which the equal sums satisfy, while §4.2.2 makes the pair incomparable and §3.2.6.3 counts an indeterminate comparison as false. The processor tie-break settles it: Xerces-J admits it, as does xmlschema, so it is admitted as a facet literal and as an instance value (`project/datatypes/bounds/restrict-maxInclusive-duration-years-at-days` valid, `project/datatypes/bounds/restrict-maxInclusive-duration-years-under-exclusive-days` invalid, `project/datatypes/bounds/instance-maxExclusive-duration-order-equal`); .NET and libxml2 order the pair strictly and do not observe the question. The asymmetry with equality is deliberate: §4.2.1 settles equality without doubt, so the tie-break is never reached there. A pair incomparable in order, such as `P1M` and `P30D`, satisfies no bound and restates nothing (§3.2.6.3, “indeterminate comparisons should be considered as "false"”; `project/datatypes/bounds/exclusive-equal-maxExclusive-duration-incomparable`, `project/datatypes/bounds/fixed-maxInclusive-duration-incomparable`). xmlschema agrees except on the incomparable restatement, where it lets an indeterminate comparison pass. Xerces-J takes order-equal durations for equal values in both relations, which §4.2.1 rules out. .NET orders durations as day counts with 365-day years and 30-day months, and libxml2 by a day range, so neither observes this pair's equality; libxml2 also rejects every restated exclusive bound. libxml2 orders `P400Y` above `P146097D`: it accepts a derived `maxExclusive` `P146097D` under `P400Y` and a derived `minExclusive` `P400Y` under `P146097D`, and rejects a derived `maxInclusive` `P400Y` under `P146097D`. An element fixed value compares by the same identity (`project/elements/fixed-value-space-duration`): `PT24H` and `PT86400S` equal a fixed `P1D` and `P12M` a fixed `P1Y`, while `P365D` differs from `P1Y` and `P146097D` from `P400Y`. A union's fixed value is the value of the first member that accepts the constraint (`project/elements/fixed-value-space-duration-union`), so `PT24H` equals a fixed `P1D` when `duration` comes first and differs from it when `string` does. Xerces-J accepts `P146097D` for a fixed `P400Y`, and .NET `P365D` for a fixed `P1Y`. libxml2 compares element fixed values by spelling, so it rejects `PT24H`, `PT86400S` and `P12M`, also through the union, and it does not collapse the white space around a `duration`, so it rejects ` P1D ` as no duration. |
| Duration / truncation prose | Duration's total-order paragraph refers to a timezone that its grammar lacks; invent no feasible timezone branch. Appendix D's right-truncation list omits gYearMonth despite its explicit type definition; specific grammars still govern. |
| Fundamental facets | Preserve printed property formulas separately from mathematical value-set cardinality: fixed-length integer lists classify finite; enumeration/pattern alone do not trigger atomic finite classification; Appendix C labels gMonth countably infinite. Union ordered explicitly excludes anySimpleType as common ancestor while bounded does not; add no unprinted common-primitive exclusion. Boolean validity cannot expose these component properties. |
| <a id="bounds"></a>Bounds | Repeated equal exclusive endpoints have explicit allowance; do not substitute generic instance validity. A `minExclusive` or `maxExclusive` equal to the effective same facet of the base is admitted without base value-space membership, so the base's digit and enumeration facets and its bounds of that same facet do not apply to it. The valid-restriction clauses still compare it with the base's other bounds (`project/datatypes/bounds/exclusive-equal-maxExclusive-empty-base`), and the base pattern still applies to its spelling, as for every facet literal (`project/datatypes/bounds/exclusive-equal-maxExclusive-outside-base-pattern`). Restatement equality is value equality: for `time` the equality of [I-045](#i-045--a-time-value-is-its-timezone-normalized-time-of-day), and for `duration` value identity (Duration equality and order above). A `time` literal with the value of the base facet restates it on whatever day its spelling places it, so the base's enumeration does not apply to it (`project/datatypes/bounds/exclusive-equal-maxExclusive-time-earlier-day-outside-base-enumeration`, `project/datatypes/bounds/exclusive-equal-minExclusive-time-later-day-outside-base-enumeration` valid, as Xerces-J and .NET find; xmlschema and libxml2 reject them). The same-side clause of [I-049](#i-049--same-side-restriction-clauses-order-time-bounds-by-un-wrapped-time) still orders the restatement against the base bound by un-wrapped time: one spelled on the day that does not loosen the base is admitted (`project/datatypes/bounds/exclusive-equal-maxExclusive-time-same-spelling`, `project/datatypes/bounds/exclusive-equal-maxExclusive-time-earlier-day`, `project/datatypes/bounds/exclusive-equal-minExclusive-time-later-day`), and one spelled on the day that loosens it is rejected (`project/datatypes/bounds/exclusive-equal-maxExclusive-time-later-day`, `project/datatypes/bounds/exclusive-equal-maxExclusive-time-later-day-negative-offset`, `project/datatypes/bounds/exclusive-equal-minExclusive-time-earlier-day`), where Xerces-J accepts it. Incomparable restriction endpoints need their actual prohibited-comparison wording. Inherited opposite lower-bound kinds retain the same-datatype versus same-step scope question; no blanket rewrite/rejection follows. Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13 on `project/datatypes/bounds/exclusive-equal-*`: libxml2 requires a derived `minExclusive` or `maxExclusive` to lie strictly inside the same facet of the base, so it rejects every restatement, and also applies the base's enumeration and digit facets to it; xmlschema applies the base's enumeration, `totalDigits` and `fractionDigits` to a restatement, and does not take a `dateTime` restatement written in another timezone as equal; .NET does not compare a derived bound with a base bound of another kind (a `maxExclusive` or `minInclusive` against the base `minExclusive`) and does not apply the base pattern to a facet literal; Xerces-J applies clause 4 only through base value-space membership, so a restatement that empties the range passes, and it accepts the `time` restatements spelled on the day that loosens the base. |
| URI / language / precision | No implicit percent decoding, case folding, normalization or absolutization establishes anyURI equality. No modern language registry rejection follows from its historical pattern. [Double extrema, overflow and documented precision](SOURCES.md#floating-point-source-versions) remain separately qualified. |
| <a id="entity-member-selection"></a>ENTITY member selection / [10662](https://www.w3.org/Bugs/Public/show_bug.cgi?id=10662) | Full later ENTITY-context assessment is not adopted. In an `ENTITY|string` union a lexical NCName such as `missing` cannot prove normative string fallback: the later [Datatype Valid](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/datatypes.html#cvc-datatype-valid) and [String Valid](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cvc-simple-type) rules separate datatype-valid member selection from ENTITY assessment against document declarations. The current unsupported ENTITY result occurs before facets, so making it immediately terminal could suppress legitimate fallback after an enclosing list or restricted union fails its datatype rules. A complete phase change would need nested value propagation and explicit facet-literal construction semantics; it is not selected under the DTD-unsupported contract. Conformance fallback witnesses use a non-NCName; NCName observations remain qualified evidence without conformance credit. |
| <a id="observation-product-modality"></a>Observation / product / modality | Missing public canonical/PSVI/component output is unobservable, not covered. Product exclusions and resource/precision refusals are not datatype-invalid oracles. Compatibility recommendations, discouraged constructs and generic error/recovery permissions do not waive explicit must/conformance requirements or create rejection rules. A finite `minOccurs` or `maxOccurs` above 4294967295 is a library resource limit, the runtime `uint32` cap of [resource limits](../RESOURCE_LIMITS.md), not a validity rule: nonNegativeInteger admits it. `project/architecture-maxoccurs-above-uint32-is-schema-limit` (`maxOccurs="4294967296"`) is accepted by .NET 10.0.14 and xmlschema 4.3.2; `project/architecture-minoccurs-above-uint32-is-schema-limit` (`minOccurs="4294967296"`) is accepted by .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13. Xerces-J 2.12.2 rejects both at its own `int` limit, and libxml2 rejects the `maxOccurs` case. The refusal applies only where the attribute's type is nonNegativeInteger and no rule of the start tag rejects the count whatever its magnitude. The schema for schemas narrows `minOccurs` and `maxOccurs` of `xs:all` and of an element directly in it to 0 or 1, so a larger count there is outside the type and is `schema.occurrence` (`project/schema-syntax/all-occurrence/own-max-above-uint32`, `project/schema-syntax/all-occurrence/own-min-above-uint32`, `project/schema-syntax/all-occurrence/member-min-above-uint32`, `project/schema-syntax/all-occurrence/member-max-above-uint32`, `w3c/msMeta/ModelGroups_w3c.xml/mgAa006`, `w3c/msMeta/ModelGroups_w3c.xml/mgAb006`); a `minOccurs` above `maxOccurs`, written or by default, is `schema.occurrence` too (`project/schema-syntax/occurrence-values/min-above-uint32-default-max`, `project/schema-syntax/occurrence-values/min-above-max-above-uint32`). A reference to an `xs:all` group takes that group's range ([All Group Limited](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-all-limited)) once the group it names resolves, so a larger count on it is `schema.occurrence` whatever its magnitude too (`project/schema-syntax/all-occurrence/reference-max-above-uint32`, `project/schema-syntax/all-occurrence/reference-min-above-uint32`). Xerces-J, .NET, xmlschema and libxml2 reject all eight project cases. Where neither rule applies the count is a limit: .NET and xmlschema accept `project/schema-syntax/occurrence-values/min-below-max-above-uint32` (`minOccurs="4294967296"`, `maxOccurs="4294967297"`), and Xerces-J and libxml2 reject the values at their own integer limits. An XML version other than `1.0` is a product exclusion (`unsupported.xml_version`, [I-020](#i-020--xml-name-characters-follow-the-fifth-edition)), not invalidity: the `xml-1-1` instance of `project/xml/opt-out-instance-forms` is valid, as Xerces-J, xmlschema and libxml2 find, and .NET rejects the version number `1.1`. A `maxLength` above 4294967295 and a pattern whose compiled form exceeds the fixed compile bounds of [resource limits](../RESOURCE_LIMITS.md) are library resource limits too: xmlschema and libxml2 accept `project/schema-syntax/facet-values/maxlength-above-uint32`, and Xerces-J, .NET, xmlschema and libxml2 accept `project/schema-syntax/facet-values/pattern-above-compile-limit`. Below the limit, Xerces-J rejects `maxLength` and `maxOccurs` of 4294967295 at its `int` limit and libxml2 rejects that `maxOccurs`, which the library admits (`project/schema-syntax/facet-values/maxlength-uint32`, `project/schema-syntax/occurrence-values/max-uint32`); both reject the `maxOccurs` values of `project/content-models/particle-restriction/occurrence-range/nsrecurse-total-uint32-equal` and `project/content-models/particle-restriction/occurrence-range/nsrecurse-total-past-uint32-unbounded`, which .NET and xmlschema accept. `project/architecture-derived-model-particles-exceed-dependency-budget` exceeds `MaxSchemaDependencySteps`, a library resource limit; xmlschema and libxml2 accept it. A chain of 1,025 simple types, each a restriction of the next, a list of the head of such a chain, or a union of the next, is one component over the fixed component dependency depth of [resource limits](../RESOURCE_LIMITS.md), a library resource limit whichever way the type names sort (`project/dependency-depth-*-chain-1025-*`); Xerces-J, .NET and libxml2 accept those six schemas and the six of 1,024 types the library admits (`project/dependency-depth-*-chain-1024-*`). xmlschema gives no verdict on any of the twelve: it ends in a Python `RecursionError`, as it does on a restriction chain of 100 types and does not on one of 85. The W3C cases whose valid expectation the corpus replaces by such a refusal are measured on the same terms. `w3c/msMeta/Additional_w3c.xml/addB099`, `w3c/msMeta/Group_w3c.xml/groupF009v`, `w3c/msMeta/Group_w3c.xml/groupH009v`, `w3c/msMeta/Group_w3c.xml/groupJ009v`, `w3c/msMeta/Group_w3c.xml/groupL009v`, `w3c/msMeta/Group_w3c.xml/groupN009v`, `w3c/msMeta/Particles_w3c.xml/particlesZ033_a` and `w3c/msMeta/Particles_w3c.xml/particlesZ035_a` have a `minOccurs` or `maxOccurs` above 4294967295: .NET and xmlschema accept them, and Xerces-J and libxml2 reject the value as not a valid `nonNegativeInteger` at their own integer limits. `w3c/msMeta/Particles_w3c.xml/particlesZ033_d`, `w3c/msMeta/Particles_w3c.xml/particlesZ036_b1` and `w3c/msMeta/Particles_w3c.xml/particlesZ036_b2` exceed `MaxContentModelStates`; Xerces-J, .NET, xmlschema and libxml2 accept all three schemas, and Xerces-J then fails in its content-model builder on the instances of the two `particlesZ036` cases, so it gives no instance verdict. `w3c/msMeta/Additional_w3c.xml/addB194` exceeds `MaxContentModelStates` compiling the content model of its type `BUXDYORKPDNSSJGSZRIRKVXSFQNYMZQMDQRFEMNBDSIaESKJXZKYXJV`, a sequence repeated up to 3224 times of an element repeated up to 3503 times and a wildcard repeated up to 3198 times; Xerces-J, .NET, xmlschema and libxml2 accept the schema. |

Required XSD 1.0 result, WG interpretation, XSD 1.1 change, processor choice,
unspecified behavior and unavailable observation remain distinct evidence
classes. Corpus deviations at these seams must cite the published rule and
its qualification; neither the implementation nor another validator is the oracle.

## I-012 — anySimpleType constructor membership

**Status:** retained, source-qualified XSD 1.0 library interpretation; not an
approved erratum or an adoption of the XSD 1.1 constructor exclusions.

The 2004 [simple ur-type](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#Simple_Type_Definitions)
has absent variety, while [cos-st-restricts 2.1 and 3.1](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-st-restricts)
require suitable varieties for list items and union members. Literal combination
of these rules excludes `anySimpleType` from both constructors.

The [W3C stE053 metadata](https://github.com/w3c/xsdtests/blob/3d686a51975b4136fc957e1f006aefbe85a8a410/msMeta/SimpleType_w3c.xml) expressly expects its union containing
`anySimpleType` to be valid in 1.0 and invalid in 1.1. The library retains that
1.0 union interpretation. It also retains list-item acceptance, whose historical
support is weaker and remains disputed. These are explicit qualifications,
not consequences of the internal scalar representation or processor voting.

The final [1.1 construction rules](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#atomic-vs-list)
do not establish a published 1.0 amendment. Separate constructor witnesses and
ordinary atomic controls record the list and union differences. A future change
requires resolving the versioned source conflict; it must not follow merely
from the operational variety assigned to builtin `anySimpleType`.

Observed: Xerces-J 2.12.2 and .NET 10.0.14 accept both constructors, xmlschema
4.3.2 rejects the list and libxml2 2.9.13 rejects both. stE053 decides the
union. For the list item the sources stay doubtful, and the
[processor tie-break](#processor-tie-break) follows Xerces-J, which accepts it.
Cases: `project/datatypes/type-derivation/list-anysimpletype-constructor` and
`project/datatypes/type-derivation/union-anysimpletype-constructor`.

## I-013 — QName element constraints in instance scope

[cvc-elt](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-elt)
clause 5.1.2 validates an element that has no children with "the canonical lexical
representation of the {value constraint} value used as its normalized value"
against the actual type definition, with or without `xsi:type`.
[QName](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#QName)
has no canonical representation, and the clause does not say which namespace
bindings resolve the spelling. Approved E1-56 changes the default and PSVI
wording without settling that. The text is doubtful, so the
[processor tie-break](#processor-tie-break) decides.

An element default or fixed value whose actual type reads namespace bindings
(QName, NOTATION, or a type built from them) is validated against the actual type with
its schema spelling resolved in the element's instance namespace scope. A
missing prefix is unresolved and a rebound prefix gives the value in the bound
namespace, which the actual type's facets then check. Attribute defaults are
not revalidated (Attribute Default Value adds the declared value), so their
instance scope does not matter.

Cases: `project/qname-constraint-instance-context`. Xerces-J, .NET, xmlschema
and libxml2 all reject a missing or rebound prefix under `xsi:type`
(`default-missing-prefix`, `default-rebound-prefix`, `fixed-missing-prefix`)
and accept a prefix bound to the namespace the actual type admits
(`default-bound-prefix`, `default-other-binding`, `fixed-other-binding`), so
their agreement decides those. Without `xsi:type` they split: Xerces-J,
xmlschema and libxml2 reject a missing prefix and a rebound prefix that the
declared type's facets exclude (`no-xsi-type-missing-prefix`,
`fixed-no-xsi-type-missing-prefix`, `declared-facet-rebound-prefix`), while .NET
uses the schema value and accepts them; the library follows Xerces-J.
xmlschema rejects an attribute default whose prefix the instance does not bind
(`attribute-default-missing-prefix`); Xerces-J, .NET and libxml2 accept it, and
so does the library.

The value that validation gives the spelling is the element's identity-constraint
value.
[cvc-identity-constraint](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
clause 3 takes a key-sequence from "the type-determined values (as defined in
[XML Schemas: Datatypes]) of the [schema normalized value]", and under
[E1-56](corrected-reading.md#e1-56-applied-reading) that property of an element
to which clause 5.1 applied is the constraint's lexical form, read as if it were
the element's content. A defaulted QName therefore enters a key with the
expanded name its spelling has in the instance scope, under the declared type
and under `xsi:type`. Given the instance-scope reading above, clause 3 and the
correction decide it, so processor results do not.
Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:
Xerces-J enters the expanded name the schema document gives the constraint,
with or without `xsi:type`, and .NET does so without `xsi:type`, so each rejects
a keyref that names the instance expanded name and accepts one that names the
schema's. xmlschema and libxml2 give the project result. Case:
`project/datatypes/qname/constraint-identity-instance-expanded-name`.

## I-014 — xsi:type under element wildcards

**Status:** selected WG correction 4299 to the XSD 1.0 baseline; existing
library behavior, separately from published Second Edition errata.

The printed [element-assessment rule](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-assess-elt)
permits assessment through a known `xsi:type` without an element declaration.
If neither declaration nor type assessment succeeds, it permits lax assessment
with `anyType` unless the subtree is skipped. This leaves the outcome of an
unresolved type name unclear: `cvc-elt` clause 4 applies to a declaration that
this element lacks.

[Issue 4299](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4299#c2), classified
1.0/1.1, records the WG's 23 March 2007 decision to require physical `xsi:type`
values to resolve to type definitions. The rule appears in
[2012 `cvc-attribute`, clause 5](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cvc-attribute).
The library deliberately adopts that bounded correction. Assessed physical
`xsi:type` must be a valid QName naming an available type, including beneath a
lax wildcard. Its selected type must be nonabstract and its constraints still
apply. QName-valued schema defaults and fixed constraints do not trigger this
physical-instance lookup.

A strict wildcard can obtain strict assessment through the known type route;
it does not always need an element declaration. Lax fallback still assesses
declared descendants. Skip leaves its subtree unassessed, including physical
XSI values; XML and namespace well-formedness remain required. None of these
routes waives wildcard namespace matching or loads schemas from instance hints
or network URLs. The library reports assessment failures without exposing a
PSVI validity property; failure is not a claim that every enclosing laxly
assessed item has the PSVI value `invalid`.

Xerces-J 2.12.2 gives the project result in every case listed. .NET 10.0.14
accepts, with a warning, an element under a lax wildcard whose `xsi:type` names
no type or an abstract type. libxml2 2.9.13 rejects an element under a strict
wildcard that has no global declaration but a known `xsi:type`. Cases:
`project/elements/xsi-type-boundaries/wildcard-strict-type-assessment` and
`project/elements/xsi-type-boundaries/wildcard-lax-type-assessment`.

## I-015 — ordered-bound consistency and unordered values

**Status:** the text does not decide unordered endpoints; the
[processor tie-break](#processor-tie-break) selects the Xerces-J reading.

The same-step consistency rules for [minInclusive/maxInclusive](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#minInclusive-less-than-equal-to-maxInclusive)
and [minExclusive/maxExclusive](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#minExclusive-less-than-equal-to-maxExclusive)
prohibit a lower value greater than the upper value. Equal endpoints therefore
permit both-inclusive and both-exclusive pairs; the latter describes an empty
value space. Mixed inclusive/exclusive pairs prohibit equality as well.

The rule captions use less-than-or-equal notation, but the prose prohibits
the opposite comparison. For unordered values these formulations are not
equivalent, and the providers split. The library follows Xerces-J and the
captions: a same-step pair is consistent only when the order relates the lower
value to the upper value as the caption requires, so incomparable endpoints
are a schema error. That covers finite/NaN pairs for float and double, a zoned
and an unzoned `dateTime` within fourteen hours of each other, and `P1Y` with
`P365D`. Equal endpoints are comparable, so a NaN/NaN inclusive pair stays
consistent and admits NaN through equality.

Facet-literal admission against the base type, fixed facets, and restriction
narrowing remain separate obligations. In particular, a bound declared in a
later restriction cannot bypass a base bound merely because the resulting pair
would be allowed when declared together.

The same holds wherever the order is partial. A bound facet admits a value only
when the order relates it to the bound as the facet requires, and an
incomparable pair satisfies no bound. NaN therefore satisfies only an inclusive
NaN bound, through equality, and no other value satisfies a NaN bound. A zoned
and an unzoned `dateTime` within fourteen hours of each other, the endpoints
included, are incomparable, since §3.2.7.4 orders them only when one is less
or greater than the other at every offset from `+14:00` to `-14:00`
([Temporal boundaries](#temporal-boundaries)), and `P1Y` is incomparable with
`P365D` ([Duration equality and order](#duration-equality-and-order)). A NaN
bound declared under a base `minInclusive` of 0 lies outside the base value
space. Xerces-J 2.12.2 gives the project result in every case listed. Observed
with .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- .NET and xmlschema admit NaN under every finite bound and every value under a
  NaN bound, and order the mixed-timezone and duration pairs.
- libxml2 admits NaN under a finite `minInclusive`, non-NaN values under a NaN
  `maxInclusive` or `maxExclusive`, and the mixed-timezone values at and inside
  the boundary.
- .NET accepts an equal `minExclusive` and `maxInclusive`, or `minInclusive`
  and `maxExclusive`, in one step.
- xmlschema and libxml2 accept the NaN bound outside the base value space.
- On a same-step pair of incomparable endpoints xmlschema accepts every case;
  .NET accepts every case except a finite `minInclusive` with a NaN
  `maxInclusive`; libxml2 accepts the incomparable `duration` and `dateTime`
  pairs other than `minInclusive` with `maxExclusive`, and a NaN upper bound,
  and rejects a NaN lower bound.

Cases: `project/datatypes/bounds/conformance-minexclusive-maxinclusive-equal`,
`project/datatypes/bounds/conformance-mininclusive-maxexclusive-equal`,
`project/datatypes/bounds/incomparable-pair-*`,
`project/datatypes/bounds/inherited-opposing-unordered-nan`,
`project/datatypes/numeric/nan-ordered-bounds/*`,
`project/datatypes/temporal/mixed-zone-boundary/*`,
`project/double-bounds-nan-equal`, `project/double-bounds-nan-lower`,
`project/double-bounds-nan-upper` and
`project/runtime-duration-partial-order-strict`.

## I-016 — recursive ID-ness

**Status:** selected reading from [W3C bug 10662](https://www.w3.org/Bugs/Public/show_bug.cgi?id=10662)
and the XSD 1.1 [ID-related types](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#ch_id)
clarification (§G.1.7; [§3.17.5.2](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#sic-id));
the XSD 1.0 ID prohibitions are retained, and attribute defaults bind IDREFs as
accepted W3C `idZ012` expects (below).

XSD 1.0 states its ID rules for types "derived from ID", which literally
excludes lists and unions while [cvc-id](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-id)
still requires their values to be tracked. One predicate now decides ID-ness at
schema and run time. A simple type carries ID when it is `xs:ID`, is derived from
a type that carries ID, is a list whose item type carries ID, or is a union with
a member that carries ID. IDREF carriage follows the same recursion.

The type-level predicate drives every schema-time and static rule:

- no default or fixed value on an ID-carrying element declaration
  ([e-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#e-props-correct)),
  attribute declaration or attribute use
  ([a-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#a-props-correct));
- at most one ID-carrying attribute use per attribute set
  ([ct-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#ct-props-correct));
- wildcard attributes are counted by their declaration's type
  ([cvc-complex-type](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-complex-type)
  5.1 and 5.2), so two `union(int, ID)` wildcard attributes conflict even when
  both values select `int`.

The ID/IDREF table stays value-level: a union contributes the projections of its
selected member, and a list contributes each item's. A `union(int, ID)` value `1`
adds no ID; a `list(ID)` value `a b` adds two, so duplicates within one list are
rejected and an IDREF may target a list item.

Xerces-J and xmlschema mostly agree; .NET and libxml2 apply the literal
"derived from ID" reading and accept defaults on ID unions and duplicate list
items. The literal 1.0 reading was rejected because it leaves a default on an
ID-carrying union able to create duplicate IDs and splits ID-ness between
schema checks and the cvc-id table. Fixtures:
`tests/corpus/project/identity/id-carriers/` and the corrected
`w3c/msMeta/SimpleType_w3c.xml/stE072`. The accepted W3C test expects that
schema valid, and its title notes it is "possibly invalid in XSD 1.0"; the
adopted correction outranks the test, and Xerces-J and xmlschema reject it,
while .NET and libxml2 accept it under the literal reading.

[cvc-id](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-id)
clauses 1 and 2 require every IDREF value assessed under an IDREF-carrying type
to name an ID in the document, and an ID value to occur once, whether it comes
from an attribute, element simple content, a type selected by `xsi:type` or a
lax wildcard's declaration. An attribute that is itself valid binds its ID also
when its element must not have it (cvc-complex-type 5.1 and 5.2): an IDREF may
name it, and another item with that ID is a duplicate. An element's default or fixed value counts: under
[cvc-elt](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-elt)
clause 5.1.2 the element is validated with that value as its content. An
attribute's default or fixed value counts too. The text alone is doubtful: the
[ID/IDREF table](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-id)
takes its eligible item set from items "successfully validated with respect to
an attribute declaration as per Attribute Locally Valid", which an attribute
supplied by an attribute use's default or fixed value never undergoes, and XSD
1.1 §G.1.7 presents "The validation rules for values of type xs:IDREF,
xs:ENTITY, or xs:ENTITIES are now enforced on default values" as a change. The
accepted W3C expectation `w3c/msMeta/IdentityConstraint_w3c.xml/idZ012` (an
`xs:IDREFS` attribute with `default="abc"` on an empty `root`, expected
invalid) decides it, and accepted W3C expectations rank above the
[processor tie-break](#processor-tie-break), which is therefore not reached: an
attribute absent from the instance and supplied by a default or fixed value
contributes to identity-constraint key-sequences and binds its IDREF values,
which must name an ID. This holds for local, global and referenced attribute
declarations, `fixed` as well as `default`, and IDREF restrictions, `xs:IDREFS`,
IDREF lists and `union(int, IDREF)`. Observed with Xerces-J 2.12.2, .NET
10.0.14, xmlschema 4.3.2 and libxml2 2.9.13: Xerces-J adds no ID/IDREF binding
for an attribute supplied by a default or fixed value, so it accepts each
missing target such an attribute names, while it resolves element defaults and
physical attributes; .NET and xmlschema count attribute defaults, and .NET
throws `InvalidCastException` on a `union(int, IDREF)` attribute default.
Cases: `project/corrections-default-list-union-idref` (instances
`attribute-missing-target` and `element-missing-target` are invalid),
`project/identity/default-idref-binding/defaults`,
`project/identity/default-idref-binding/identity-fields` and
`project/identity/default-idref-binding/id-attribute-default` (an `xs:ID`
attribute default is a schema error, so a default never supplies an ID). libxml2
2.9.13 never resolves IDREF values in schema validation (a single `xs:IDREF`
attribute naming no ID is accepted), tracks only attribute IDs (two `xs:ID`
elements with equal content are accepted), and treats only `xs:ID` itself, not
its restrictions, as ID for the value-constraint and one-ID-per-attribute-set
rules. On the wildcard rule of cvc-complex-type clause 5.2 it reports
"Unimplemented block", or nothing when either attribute's type is a restriction
of `xs:ID` or a union with an ID member.
xmlschema 4.3.2 applies clause 5.2 only to ID attributes
that are present, while the rule counts every ID-carrying use in {attribute
uses}. Xerces-J 2.12.2 reports each. .NET 10.0.14 and xmlschema report the
unresolved IDREF and the element ID duplicates. Their list and union
differences are the carriage differences described above. .NET adds no ID for
an item of a list of `union(int, ID)`, so it accepts a repeated item and
rejects an IDREF naming one, and it resolves no item of a list of
`union(int, IDREF)`, so it accepts an attribute or element value of that type,
physical or defaulted, naming no ID.
xmlschema reports distinct ID items of a list of `union(int, ID)`
as duplicated, and counts each item of an `xs:ID` list attribute as an ID
attribute, so it rejects a two-item value as more than one ID attribute. Cases:
`project/identity/conformance-idrefs-repeated-builtin`,
`project/identity/conformance-idrefs-repeated-two`,
`project/identity/isolated-activation/dynamic`,
`project/identity/isolated-activation/lax`,
`project/identity/selected-default-idref/default`,
`project/identity/selected-default-idref/fixed`,
`project/identity/id-carriers/element-content`,
`project/identity/id-carriers/list-id`, `project/identity/id-carriers/union-id`,
`project/attributes/conformance-global-id-derived-default`,
`project/attributes/conformance-global-id-derived-fixed`,
`project/attributes/conformance-group-distinct-uses-two-id-types`,
`project/attributes/wildcard-id-declared-lax`,
`project/attributes/wildcard-id-declared-strict`,
`project/attributes/wildcard-id-use-order`,
`project/attributes/wildcard-id-rejected-value-in-identity`,
`project/attributes/wildcard-id-effective-uses/*` (the declared use or the
wildcard attribute is derived from `xs:ID`, or the use comes from an attribute
group or a base type) and `project/identity/id-carriers/union-idref/*`.

On the carriage cases Xerces-J 2.12.2 gives the project result, and the
[processor tie-break](#processor-tie-break) supports the selected reading.
.NET 10.0.14 and libxml2 2.9.13 accept a default on an ID-carrying union,
including one whose ID member is declared later in the document. On wildcard
attributes .NET, xmlschema 4.3.2 and libxml2 accept two union attributes whose
values select the `int` member, and a list and a union carrier together, and
libxml2 accepts a list carrier beside a declared ID. .NET, xmlschema and
libxml2 also accept a wildcard attribute beside a declared use when one of the
two is `xs:ID` and the other a `union(ID, int)`
(`project/attributes/wildcard-id-effective-uses/declared-union-carries-id`,
`project/attributes/wildcard-id-effective-uses/wildcard-union-carries-id`).
libxml2 also accepts a
dangling IDREF under an enumeration of `xs:IDREF`. Cases:
`project/identity/id-carriers/forward-member-default-id`,
`project/identity/id-carriers/union-id-default`,
`project/identity/id-carriers/wildcard-carriers` and
`project/datatypes/enumeration/large-group-name-family-types`.

## I-017 — list identity and equality

**Status:** adopted [selected correction](SOURCES.md#selected-corrections):
XSD 1.0 identity-constraint
[value equality](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
of lists uses the XSD 1.1 [list identity](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#identity)
of Datatypes §2.2.1 and the list rule of
[§2.2.2](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#equality),
without its length-one identification.

XSD 1.0 Datatypes §2.5.1.2 and §4.2.1 and cvc-identity-constraint do not say
whether lists of different item types are equal. XSD 1.1 states the rule: two
lists are the same "if they are the same sequence of atomic values", and "there
is only one empty list".

Two lists are equal when they have the same length and their items are
pairwise equal. Empty lists are therefore equal whatever their item types. A
list never equals an atomic value: the empty list differs from the empty string,
and the one-item list `a` differs from the string `a`. The XSD 1.1 rule that
treats an atomic value as a length-one list was rejected because XSD 1.0 has
no such identification and it would make keys depend on whether a field's type
is atomic or a list.

Value equality and the comparable identity key are one contract: lists carry a
reserved tag outside the primitive-kind range, and each item carries its own
primitive kind. The correction is adopted rather than the processor tie-break
because Xerces-J's observed rule makes keys depend on item-type shape, which
the paragraph above rejects: it keeps lists unequal when their item types have
different primitive categories, and when one has a union item type and the
other an atomic one, even with equal items.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2
2.9.13:

- Xerces-J and .NET keep empty lists of `xs:int` and `xs:string` items
  distinct, and one-item and empty lists of a `union(int, string)` item type
  distinct from lists of `xs:int` or `xs:string` items; both equate empty
  `xs:int` and `xs:integer` lists, two lists of `xs:string` items under
  different list types, and union-item lists whose members are reordered.
  Xerces-J rejects an atomic `xs:int` keyref to a one-item `xs:int` list key.
- .NET, xmlschema and libxml2 equate a one-item list with an atomic value.
- xmlschema equates empty lists whatever their item types, and lists with
  equal items whatever their item types.
- libxml2 fails on every empty-list attribute ("No precomputed value
  available").
- xmlschema keeps the one-item `xs:duration` lists `P1Y` and `P12M` distinct
  when a union validates them through its list member, and equates them as
  values of the list type itself
  ([Duration equality and order](#duration-equality-and-order)).

Cases: `project/identity/list-identity-keys`,
`project/identity/duration-value-space/unique-union-of-list` and
`project/identity/list-identity-item-types/*` (key, unique and keyref over
empty and one-item lists of `xs:int`, `xs:integer`, `xs:string` and union item
types, against each other and against atomic values).

## I-018 — nilled requires a governing declaration

**Status:** literal reading of XSD 1.0
[cvc-elt](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-elt)
clause 3 and
[cvc-assess-elt](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-assess-elt).

Clause 3 of Element Locally Valid (Element) applies only to an element with a
governing element declaration. An element assessed by type alone (a lax
wildcard match without a declaration, an `xs:anyType` child, or an undeclared
root selected by `xsi:type`) is never nilled: `xsi:nil` is still checked as an
`xs:boolean`, and the element's content is validated against its type. So
`xsi:nil="true"` with content is valid there, and `xsi:nil="true"` on an empty
`xs:int` element is invalid. A declared non-nillable element still rejects
`xsi:nil="true"`.

Xerces-J agrees on every fixture. .NET and libxml2 do not check `xsi:nil` as
`xs:boolean` without a declaration; xmlschema treats such an element as a
non-nillable declaration, except that it treats an element under a lax
wildcard with `xsi:type` as nillable, accepting it empty and rejecting it with
content. libxml2 2.9.13 also does not assess an undeclared
validation root through `xsi:type` and rejects it. Cases:
`project/elements/xsi-nil-without-declaration` and, for libxml2's undeclared
root, `project/namespace-undeclared-root-can-be-assessed-by-xsi-type`.

## I-019 — schema document identity is the resolved location

**Status:** include identity is the adopted XSD 1.1 Structures
[§4.2.3](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/structures.html#compound-schema)
correction ([selected corrections](SOURCES.md#selected-corrections)): "If two
`<include>` elements specify the same schema location (after resolving relative
URI references) then they refer to the same schema document. If they specify
different schema locations, then they refer to different schema documents,
unless the implementation is able to determine that the two URIs are references
to the same resource".
XSD 1.0 has no identity rule. Applying the same identity to imports and explicit
roots is a library choice: 1.0 §4.2.3 and 1.1 §4.2.6 both leave applications free to
"ignore all but the first `<import>` for a given namespace".

A schema document is identified by its resolved source key. References that
resolve to one key are one document, contributing its components once. Distinct
keys are distinct documents even when their bytes are identical, so two copies
declaring the same global component violate
[sch-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#sch-props-correct)
clause 2 (`schema.duplicate`). Callers that need copies at several locations
(for example two hints to `xml.xsd`) treated as one document map them to one key
in their resolver.

Rejected: content-fingerprint deduplication, because identical bytes do not
imply an identical include/import closure (relative references resolve against
each location); and keeping only the first document per namespace, because the
result depends on load order and hides genuine conflicts.

The library therefore applies resolved-location identity to includes, imports
and explicit roots alike. Imports of one namespace from distinct locations are
distinct documents; when they declare the same global component they conflict
under sch-props-correct clause 2. The sources permit keeping only the first
import, and Xerces-J, libxml2 and xmlschema do so; processing every import is
the other choice that latitude permits, not a doubtful reading, so the
[processor tie-break](#processor-tie-break) is not reached, and the
first-import choice is rejected for the reasons above. Fixtures: the `project/namespace-duplicate-*`
and `namespace-shared-include-*`/`namespace-repeated-import-*` cases in
`tests/corpus/project/namespaces/`. Observed with Xerces-J 2.12.2, .NET 10.0.14,
xmlschema 4.3.2 and libxml2 2.9.13:

- `project/namespace-duplicate-include-locations-conflict` (invalid): all four
  reject.
- `project/namespace-duplicate-identical-target-namespace-sources-conflict`
  (invalid; byte-identical documents as two explicit roots): Xerces-J accepts,
  keeping one grammar per target namespace; .NET and xmlschema reject; libxml2
  takes one root and reports blocked.
- `project/namespace-duplicate-import-locations-conflict` (invalid; one
  namespace imported from two locations): Xerces-J, xmlschema and libxml2
  accept, libxml2 warning that it skips the second import; .NET rejects.
- `project/schema-id-document-local` (valid; two no-namespace explicit roots):
  Xerces-J keeps only the first root, in either order and whether or not their
  `schema/@id` values collide, so it rejects the instance of the second root's
  element (`second`); .NET and xmlschema accept; libxml2 takes one root and
  reports blocked.

The explicit roots of one compilation supply one component set, independent of
their order. An `<import>` without `schemaLocation` is satisfied by any root
that supplies the namespace: [§4.2.3](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#composition-schemaImport)
says that without it "the schema author is leaving the identification of that
schema to the instance, application or user", and the explicit sources are the
caller's identification. The text delegates identification rather than
leaving a reading doubtful, so the [processor tie-break](#processor-tie-break)
is not reached. The library's identification is the whole root set, so the
verdict does not depend on root order:
`project/namespace-declarations-xml-locationless-roots`,
`project/namespace-declarations-xlink-locationless-roots` and their `-reversed`
twins compile one source set in both root orders,
`TestNamespaceAttributeSourceResolution` in
`internal/schema/schema_namespace_attributes_external_test.go`
compiles it through a resolver, and load-order dependence is
a rejected alternative in [ARCHITECTURE.md](../../ARCHITECTURE.md). Xerces-J
2.12.2 (`XMLSchemaFactory.newSchema(Source[])`) loads roots in order and
reports `src-resolve` when the referencing root precedes the supplier, so it
gives both verdicts for one source set: it rejects importer-then-supplier and
accepts supplier-then-importer, and it accepts when the import names an
explicit `schemaLocation`. .NET 10.0.14 and xmlschema 4.3.2 accept in either
order, and libxml2 2.9.13 takes one root and reports blocked. Cases:
`project/attribute-group-wildcard-expressible`,
`project/local-attribute-wildcard-expressible`,
`project/attributes/fixed-qualified-value-policy` (the root whose enumeration
names the notations precedes the roots that declare them),
`project/namespace-declarations-xlink-locationless-roots`,
`project/namespace-declarations-xml-locationless-roots`, their supplier-first
variants `project/attribute-group-wildcard-expressible-reversed`,
`project/local-attribute-wildcard-expressible-reversed`,
`project/namespace-declarations-xlink-locationless-roots-reversed` and
`project/namespace-declarations-xml-locationless-roots-reversed`, which Xerces-J
accepts,
`project/namespaces/locationless-import-root-order/importer-then-supplier`
(Xerces-J rejects),
`project/namespaces/locationless-import-root-order/supplier-then-importer`,
`project/xsd-components-attribute-group-imported`,
`project/xsd-components-attribute-imported`,
`project/xsd-components-element-imported`,
`project/xsd-components-group-imported` and
`project/xsd-components-type-imported`. In the five `xsd-components-*-imported`
cases the supplier of the XML Schema namespace components is the second root:
Xerces-J reports `src-resolve` in manifest order and accepts with the supplier
first, so the cause is root order, not the namespace
([I-006](#i-006--xsdxsi-schema-references) owns the import exemption); .NET and
xmlschema accept and libxml2 reports blocked.

## I-020 — XML name characters follow the Fifth Edition

**Status:** selected edition for name characters. XSD 1.0 cites
[XML 1.0 Second Edition](https://www.w3.org/TR/2000/REC-xml-20001006/); the
library uses the
[Fifth Edition](https://www.w3.org/TR/2008/REC-xml-20081126/#NT-NameStartChar)
`NameStartChar` and `NameChar` productions instead.

One name grammar, owned by `internal/lex`, serves XML parsing, `xs:Name`,
`xs:NCName`, `xs:NMTOKEN`, QName parts, schema component names and the regex
`\i` and `\c` classes. Mixing editions would accept documents whose element
names fail as `xs:Name` values. The Fifth Edition is the edition current XML
parsers accept, and it accepts every Second Edition name used in practice.
Only name characters change: the XML declaration grammar and every other
dependency stay as described in [SOURCES.md](SOURCES.md). In particular
`VersionNum` keeps the Second Edition production [26], so a well-formed version
other than `1.0` (such as `1.1`, `1.5` or `1.0.0`) is `unsupported.xml_version`,
while a malformed one (`""`, `1,0`) and a malformed `EncName` are XML
well-formedness errors. The Fifth Edition `1.x`-as-1.0 rule is not adopted.

In their name datatypes Xerces-J, .NET and libxml2 use Second Edition classes
and reject characters such as U+0132, U+2070 and U+10000, and xmlschema uses
Fifth Edition classes except for supplementary characters. U+00D7 is excluded
in every edition (`project/datatypes/name-fifth-edition-chars`).
In element and attribute names the XML parsers of Xerces-J 2.12.2, .NET 10.0.14
and xmlschema 4.3.2 reject U+02FF and U+037F as well as supplementary
characters, and the parser of libxml2 2.9.13 admits all of them
(`project/xml/qname-admission-fifth-edition-ranges`).
In the regex `\c` class Xerces-J 2.12.2, .NET 10.0.14 and libxml2 2.9.13 reject
U+0346 and U+203F after a name start, which only the Fifth Edition makes name
characters, and xmlschema 4.3.2 accepts them
(`project/datatypes/regex/conformance-shorthand-xml-name`).

Accepted W3C expectations decide the edition, so the
[processor tie-break](#processor-tie-break) does not apply.
`msMeta/Regex_w3c.xml` reZ006i expects its `\c` instance valid for XML 1.0,
citing bug 13606 and the Fifth Edition name characters. Saxon
`XmlVersions.testSet` xv100c and xv100i (whose metadata references the XSD 1.1
drafts) support the same classes.

## I-021 — chameleon reference checks use the effective target namespace

**Status:** source-qualified reading of
[src-include](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-include)
clause 2.1 and
[src-import](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-import)
clauses 1.1–1.2, chosen by the [processor tie-break](#processor-tie-break).

Both clauses name the `targetNamespace` [attribute] of the enclosing `<schema>`
and predate the chameleon transformation, so the sources leave a chameleon's
own references doubtful. A chameleon is checked as the document it becomes in
each target context: in a view adopting `urn:t` it may include `urn:t` or
no-namespace documents, may import without `namespace`, and may not import
`urn:t`. In its no-namespace view the ordinary rules apply. A document included
into several namespaces must satisfy the checks in every view.

Rejected: checking the declared (absent) attribute literally. It makes the
reference validity of a document independent of its includer, but every
measured processor rejects it on at least one shape; libxml2 applies the
effective namespace to include only, so, directly or through a transitive
include, it admits a chameleon's import of the adopted namespace and rejects its import without
`namespace`. Xerces-J 2.12.2 gives the project result on the transitive shapes.
Fixtures: `project/composition/chameleon-includes-same-tns`,
`project/composition/chameleon-imports-effective-ns`,
`project/composition/chameleon-import-without-namespace`,
`project/composition/chameleon-transitive-import-effective-ns` and
`project/composition/chameleon-transitive-import-without-namespace`.

## I-022 — undeclared lax attributes are unknown field values

**Status:** source-qualified reading of
[cvc-identity-constraint](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
clause 3 for attributes that
[lax assessment](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-assess-attr)
leaves without a declaration, chosen by the
[processor tie-break](#processor-tie-break).

Clause 3 requires a selected field node to have a simple type. An attribute
admitted by a lax wildcard with no matching declaration has no type at all, so
the sources leave its field value doubtful: an error, a string, or nothing.
Such a field holds an *unknown* value:

- it is a selected node, so `key` field presence holds and a key's nillable
  rule still applies;
- it equals no value, so a row holding one never takes part in `unique` or
  `key` duplicates and a key row holding one can be referenced by nothing;
- a `keyref` row holding one matches no key and reports the keyref failure;
- it adds no field cardinality: a typed or nilled node selected by the same
  field supersedes it, two unknown nodes stay unknown, and two typed nodes
  remain multiple values. Clause 3's one-member limit is stated together with
  its simple-type requirement, so it shares that doubt. The measured rows
  decide it: Xerces, .NET and libxml2 accept a typed and an unknown node under
  one field (`v-typed-and-unknown-same-node`), and all four providers accept two
  unknown nodes (`v-two-unknown-one-field`);
- an absent field outranks it, so the row is incomplete.

This applies only to lax assessment without a declaration. Skip-admitted
attributes follow I-002 and supply nothing. Strict wildcards without a
declaration and disallowed attributes are invalid attributes, and the fields
selecting them are invalid.

Rejected:

- the literal no-simple-value error. All four providers accept equal undeclared
  attributes of an element that a lax element wildcard admits under `unique`
  (`v-lax-equal`).
- string comparison. Xerces, .NET and libxml2 accept equal undeclared values
  under `unique`.
- treating the field as absent. Xerces and .NET accept a key whose only field is
  an undeclared lax attribute.

The project departs from Xerces twice:

- Xerces accepts two typed attributes selected by one field on one node. The
  clause 3 limit of one node is explicit, so the project reports multiple
  values, as .NET, libxml2 and xmlschema do.
- Xerces matches an unknown keyref value to an unknown key value (both `null`).
  Under this reading an unknown value equals nothing. .NET and libxml2 also
  reject that instance, though on the key.

Other providers depart from the project as follows:

- xmlschema compares an undeclared attribute that an attribute wildcard admits
  by its string. It reports equal ones as duplicates under `unique` and `key`
  (`v-attribute-wildcard-equal`, `v-two-field-unknown-equal`,
  `v-unknown-key-rows-equal`), matches keyref and key values through them
  (`i-unknown-key-and-unknown-ref`, `i-unknown-key-row-not-referable`,
  `i-unknown-ref-equals-key`, `i-two-field-ref-one-unknown`), and reports
  multiple values when one is selected beside a typed node
  (`v-typed-and-unknown-same-node`, `v-typed-and-unknown-different-nodes`). It
  also checks a keyref row whose other field is absent, reporting the value
  `(None, '2')` not found (`v-two-field-ref-unknown-and-absent`).
- libxml2 treats an undeclared lax attribute as absent: a key field selecting
  one fails because not all fields evaluate to a node (`v-lax-present`,
  `v-lax-equal`, `v-two-field-unknown-equal`, `v-unknown-key-rows-equal`), and a
  keyref row holding one raises no keyref error (`i-unknown-ref-equals-key`,
  `i-two-field-ref-one-unknown`).
- .NET reports a key field selecting an undeclared attribute that an attribute
  wildcard admits as an empty node (`v-two-field-unknown-equal`,
  `v-unknown-key-rows-equal`), and a keyref row holding one raises no keyref
  error (`i-unknown-ref-equals-key`, `i-two-field-ref-one-unknown`).
- .NET and xmlschema accept a key row with no field node on an element that a
  lax element wildcard admits without a declaration (`i-lax-missing`).
- Xerces accepts a key whose only field selects an attribute that a skip
  wildcard admits (`i-skip-attribute-present`).

Fixtures: `project/identity/undeclared-attribute-field-unique`,
`project/identity/undeclared-attribute-field-key`,
`project/identity/undeclared-attribute-field-keyref` and, for two typed
attributes under one field, `project/structures-field-distinct-attribute-union`.
Per-instance dissent is recorded as manifest `oracle` metadata.

## I-023 — unresolved references

**Status:** source-qualified reading of
[QName resolution](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-resolve)
and [Missing Sub-components §5.3](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#conformance-missing),
following the accepted W3C expectations of `w3c/saxonMeta/Missing.testSet`.
The record orders its sources as the [processor tie-break](#processor-tie-break)
does and defines no precedence of its own.

`src-resolve` requires every QName reference to resolve. §5.3 describes how
"the resolution of such QNames may fail, resulting in one or more values of or
containing absent where a component is mandated", and modifies assessment of
an item validated against a component "any of whose properties has or contains
such an absent value": an attribute fails as if clause 1 of Attribute Locally
Valid had failed, an element as if clause 1 of Element Locally Valid (Element)
had failed. The schema therefore loads with the property absent, as the
accepted W3C expectations confirm: `missing001` (element `type`), `missing002`
(`substitutionGroup`), `missing003` (element `type` with `substitutionGroup`)
and `missing006` (list `itemType`) are valid. They also decide the reference
kinds the schema cannot carry absent: `missing004` and `missing005` (simple and
complex `base`) are invalid, and `w3c/msMeta` `elemL002`, `groupB008`, `attE002`, `attgC008` and
`idC038` reject an unresolved element, model group, attribute and attribute
group reference and keyref `refer`. Xerces-J, .NET, xmlschema and libxml2
reject all six Missing schemas; an accepted W3C expectation outranks processor
behaviour, so their results are manifest `oracle` metadata on those cases.

| Reference | Unresolved | Source |
| --- | --- | --- |
| `type` on an element declaration, list `itemType` | Loads; an item assessed against the declaration or type is invalid | W3C `missing001`, `missing003`, `missing006` |
| `substitutionGroup` | Loads; the member has no substitution group affiliation and, without its own type, validates as `anyType` (below) | W3C `missing002`, both of whose instances are valid |
| `type` on an attribute declaration; union `memberTypes`; `default` or `fixed` on a declaration whose type is missing | Loads; an item assessed against the declaration or union is invalid, and the value constraint is not checked (`project/composition/unresolved-references/attribute-type-missing`, `project/composition/unresolved-references/union-member-missing`, `project/composition/unresolved-references/element-type-missing-default`, `project/composition/unresolved-references/attribute-type-missing-value-constraint`, a substitution-group member that takes the missing type of its head, `project/composition/unresolved-references/substitution-member-unavailable-head-*`, and a list of such a union, `project/unavailable-scalar-union-list`) | §5.3: a failed resolution leaves the property “absent”, and only an item “validated with respect to a component [...] any of whose properties has or contains such an absent value” fails. The text decides it, as W3C `missing001` and `missing006` confirm for element `type` and list `itemType`, so processor results do not; Xerces-J, .NET, xmlschema and libxml2 reject each schema, which the cases record as `oracle` metadata |
| `base` | Rejected | W3C `missing004`, `missing005` |
| `ref` of an `xs:element`, `xs:group`, `xs:attribute` (use other than prohibited) or `xs:attributeGroup` that maps to a component; keyref `refer` | Rejected (`project/composition/unresolved-references/element-ref-missing`, `group-ref-missing`, `attribute-ref-missing`, `attribute-group-ref-missing`, `keyref-refer-missing`) | W3C `elemL002`, `groupB008`, `attE002`, `attgC008`, `idC038`; Xerces-J, .NET, xmlschema and libxml2 reject each project case |
| `xs:group ref` with `minOccurs` and `maxOccurs` 0; `xs:attribute ref` with `use="prohibited"` | Not resolved and not import-authorized, and a group that refers to itself only through such a reference is not circular (`project/composition/unresolved-references/group-ref-zero-unimported`, `project/group-zero-occurrence-absent-content`, `project/group-zero-occurrence-choice`, `project/group-zero-occurrence-mutual`, `project/group-zero-occurrence-self`, `project/prohibited-no-component-missing-imported-attribute-prohibited`) | §3.7.2: such a group reference "corresponds to no component at all", and [I-008](#i-008--prohibited-attribute-use-with-fixed), so there is no reference to resolve and no particle for Model Group Correct clause 2 to follow. The text decides it, so processor results do not; .NET accepts the group reference, Xerces-J, xmlschema and libxml2 reject it, and Xerces-J and xmlschema report a circular group through it. Xerces-J, xmlschema and libxml2 reject a prohibited attribute `ref` that names no declaration, which .NET ignores with a warning |
| A name in the XML Schema namespace | Rejected (`project/composition/unresolved-references/xsd-namespace-type-missing`, `xsd-namespace-member-missing`) | The name needs no import ([I-006](#i-006--xsdxsi-schema-references)), and an explicit source may supply further components in the namespace (W3C addB182), but here neither a builtin nor an explicit source supplies it. §5.3 does not distinguish namespaces, so the text alone leaves the tolerance doubtful; an accepted W3C expectation decides it for a union member: `msMeta/SimpleType_w3c.xml` stK002 (member `xsd:timeDuration`) is invalid, and with that name replaced by a builtin the library compiles the schema, so the name is its only defect. No accepted witness has an element or attribute `type` as its only defect, so for `xsd-namespace-type-missing` the processor tie-break settles it by Xerces-J, which rejects, although it reports the missing import (`src-resolve.4.2`) that I-006 removes; .NET, xmlschema and libxml2 also reject both project cases. Library owner: `unresolvedTypeReference` |
| A name in a namespace the document does not import | Rejected (`project/composition/unresolved-references/type-unimported-namespace`) | `src-resolve` clause 4 applies before any of the tolerances above |
| `ref`, `type`, `default` and `fixed` of an `xs:element` with `minOccurs` and `maxOccurs` 0 | Not resolved, not import-authorized and not checked. The rules decided at its start tag and at every start tag inside it still apply: its QName syntax and prefix bindings, the occurrence relation and the `xs:all` range, XPath, pattern, a repeated facet, size and `xs:whiteSpace` values, and namespace declaration names. The definitions nested in it keep their own mapping and checks: its inline type definition, as for a prohibited attribute, and its identity constraints, which map to identity-constraint definitions and take part in name uniqueness, are evaluated for no instance element, and resolve a keyref `refer` that names them as any other identity constraint does; a keyref value never matches one. As no particle, it takes part in no Element Declarations Consistent, Unique Particle Attribution or particle restriction check (`project/content-models/element-zero-occurrence/*`) | §3.3.2 maps the item to “no component at all”, as §3.7.2 does for the group reference above, and §3.11.2 maps every `xs:key`, `xs:unique` and `xs:keyref` to an identity-constraint definition. The text decides it, so processor results do not. Of the schemas that a skipped `ref`, `type`, `default` or `fixed` would otherwise make invalid, Xerces-J rejects every one, .NET accepts all, xmlschema only the NOTATION type, and libxml2 only the missing reference and the NOTATION type. All four agree on the identity-constraint schemas; on the keyref instances .NET rejects the absent value and xmlschema fails with an internal error. On the particle checks Xerces-J rejects the zero-count restriction particle, xmlschema the Element Declarations Consistent case and libxml2 the wildcard case, and libxml2 accepts the base whose only particle is zero-count. .NET accepts the inline types that their own or a nested member type's facet rules make invalid, which Xerces-J, xmlschema and libxml2 reject. On an inline list type whose only missing reference is its item type, .NET accepts the schema and Xerces-J, xmlschema and libxml2 reject it; all four reject a schema in which a live list type also names a missing item type, as they reject every missing list item type (above). The inline list type of an `xs:attribute` with `use="prohibited"` follows the same rule: it maps to its own simple type definition, which no declaration holds. Xerces-J and xmlschema reject a schema in which it is the only reference to a missing item type and .NET accepts it (`project/prohibited-no-component-inline-type-only-unavailable-item`); Xerces-J, .NET and xmlschema reject a schema in which it and a live list type name a missing item type, in either order (`project/prohibited-no-component-inline-type-unavailable-item`, `project/prohibited-no-component-inline-type-reuses-placeholder`); libxml2 rejects all three for the reason [I-008](#i-008--prohibited-attribute-use-with-fixed) records |
| `xs:all`, `xs:choice` or `xs:sequence` with `minOccurs` and `maxOccurs` 0 | Maps to no particle, so its enclosing model group has none there. Element Declarations Consistent, Unique Particle Attribution and the circular-group rule of Model Group Correct clause 2 do not reach its children, so a group reference inside it creates no circularity. Its children still map by their own occurrence and keep their own checks: value constraints, facets, `src-resolve`, and identity constraints, which a keyref may still name (`project/compositor-zero-*`) | §3.8.2 maps each compositor to a particle “unless minOccurs=maxOccurs=0, in which case the item corresponds to no component at all”, and Model Group Correct clause 2 forbids “within the {particles} of a group” a particle at any depth “whose {term} is the group itself”. The text decides it, so processor results do not. Xerces-J 2.12.2 and xmlschema 4.3.2 report circularity through the compositor, and xmlschema applies Element Declarations Consistent and Unique Particle Attribution across it. .NET 10.0.14 skips every check below it and cannot resolve a keyref to a key declared there. libxml2 2.9.13 skips a repeated facet. Xerces-J agrees with the project on every descendant check |

A tolerated missing `substitutionGroup` head leaves `{substitution group
affiliation}`, an optional property, absent. The §3.3.2 `{type definition}`
mapping gives a declaration without its own type the type of its head,
otherwise the ur-type, and does not say which branch an unresolved head takes;
without an explicit `type` or inline type, the member validates with `anyType`.
With a resolved head, an omitted member type is inherited through the
affiliation chain before value constraints are checked; it does not fall back
to `anyType` while the head's type is still being completed. Evidence:
`TestSubstitutionMemberWithMissingHeadUsesDefaultType` in
`internal/schema/schema_compile_external_test.go`.

## I-024 — printed primitive-type summary

**Status:** published-text discrepancy; Part 2 definitions govern. Not an
approved erratum or a new primitive inventory.

[Structures §3.14.7](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#d0e16395)
prints `number` in its primitive list and omits `decimal`, `QName` and
`NOTATION`; its earlier
[simple-type example](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#Simple_Type_Definitions)
also uses `xs:number`. The same summary says primitive facets are empty. Its
own reference points to the actual
[Part 2 primitive definitions](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#built-in-primitive-datatypes),
which include decimal, QName and NOTATION. Part 2's
[whiteSpace rules](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#rf-whiteSpace)
specify preserve for string and fixed collapse for the other atomic primitives.
The [Appendix A primitive sketches](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#schema)
are informative displays of those definitions.

The library follows the Part 2 definitions: the printed summary supplies no
`xs:number` builtin and does not remove required whitespace processing. No
approved amendment replaces that paragraph.

## I-025 — identity values of unrelated restrictions

**Status:** published formal rule governs over introductory prose; not a new
equality policy or approved patch.

The [§3.11.1 introduction](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#Identity-constraint_Definition_details)
says differing-type values can be equal only when one type derives from the
other. The formal
[Identity-constraint Satisfied](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
rule compares tuples through Part 2
[Equal](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#equal)
on type-determined values.

Two independently defined restrictions of integer that both supply `1` hold the
same integer value, so no declared-field-type ancestry veto applies. Two
distinct simple children `v` and `w`, selected by `v|w` with field `.`, supply
equal complete tuples for one `unique` constraint. Different declared type
names do not leave this result unspecified.

## I-026 — element declarations consistent counts declarations

**Status:** source-qualified reading of
[Element Declarations Consistent](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-element-consistent),
resolved by the normative
[schema for schemas](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#normative-schemaSchema)
and corroborated by the final
[XSD 1.1 wording](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cos-element-consistent).

The 1.0 text names "two or more element declaration particles with the same
{name} and {target namespace}", but particles have neither property, and its
implicit-containment definition speaks of containing an element declaration.
Read as a particle count, the rule would reject the schema for schemas itself:
`xs:schema` references `xs:annotation`, whose type is anonymous, from two
particles. XSD 1.1 states the rule over "two or more element declarations". The
library compares distinct element declaration components: one declaration
reached through several `ref` particles, repeated or nested group references,
base and extension particles, or implicit substitution-group containment
(a head referenced twice, or a head and its member) counts once. Distinct
same-named declarations, global or local, still need one named top-level type.
No other XSD 1.1 EDC clause is adopted: the wildcard clause, type tables and
open content stay out of scope.

Rejected: counting particles literally. It invalidates the normative schema for
schemas and a common authoring pattern, and no measured processor applies it.
Fixtures: `project/structures-edc-reused-anonymous` and
`project/content-models/edc-same-declaration/*`; the distinct-declaration
opponents are `project/structures-edc-two-anonymous`,
`project/content-models/edc-same-declaration/global-ref-and-local-anonymous`,
`project/content-models/edc-same-declaration/two-groups-distinct-local-anonymous`,
`project/content-models/edc-content-model-scope/model-and-its-nested-group` and
`project/content-models/edc-content-model-scope/model-and-its-named-group`.
libxml2 2.9.13 accepts every distinct-declaration opponent, same-named
declarations whose types are distinct, anonymous or named, including
`project/content-models/edc-same-declaration/local-different-named-types`;
Xerces-J 2.12.2 rejects each.

[§3.8.6](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#coss-modelGroup)
requires that "all model groups" satisfy the rule, and the {model group} of a
named model group definition is one whether or not any complex type refers to
it, so a named group whose declarations conflict is invalid unreferenced. The
text decides the scope, so processor results do not. Xerces-J 2.12.2, .NET
10.0.14 and xmlschema 4.3.2 reject such a group only once a complex type refers
to it, and accept it unreferenced, with named or anonymous types, directly or
in a nested compositor (`project/content-models/edc-group-definition/unreferenced-*`).
libxml2 2.9.13 accepts it referenced as well
(`project/content-models/edc-group-definition/referenced-conflicting-types`).

## I-027 — derivation control and actual substitution groups

**Status:** published XSD 1.0 rules; the text decides each case except union
membership under clause 2.3, which the
[processor tie-break](#processor-tie-break) settles below.

[Substitution Group OK (Transitive)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-equiv-derived-ok-rec)
clause 2.3 blocks a member D for a head C when any derivation method involved in
deriving D's type from C's type is in the union of the blocking constraint, C's
type's {prohibited substitutions} and the {prohibited substitutions} "of any
intermediate {type definition}s in the derivation". The method set is the whole
chain's: an intermediate type that blocks extension blocks D even when the
extension step lies above that intermediate. The blocking constraint is the
{disallowed substitutions} of the head being substituted. The `block` of an
intermediate element applies only when that element is itself the head.

[Element Locally Valid (Element)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-elt)
clause 4.3 derives an `xsi:type` from the declared type "given the union of the
{disallowed substitutions} and the {type definition}'s {prohibited
substitutions}", through every step down to the declared type and no further,
including when the declared type is `xs:anyType` or `xs:anySimpleType`. An
atomic type derives from `xs:anyType` by restriction.
[Type Derivation OK (Simple)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-st-derived-ok)
clause 2.1 makes a set containing restriction block every distinct simple type,
including a member type selected by `xsi:type` under a union.
[Element Declaration Properties Correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#e-props-correct)
clause 4 checks a member's type against the head's {substitution group
exclusions}, and cvc-elt clause 2 rejects an abstract declaration, nilled or not.

**Union membership.** Whether membership in a union contributes a derivation
method to clause 2.3 is doubtful. Type Derivation OK (Simple) clause 2.1 makes
a block set containing restriction block every distinct simple type, while its
clause 2.2.4 derives a member type from its union by membership, which is no
{base type definition} step. No adopted correction decides it, and no accepted
W3C test does: the union-typed heads of `particlesZ012`, `particlesZ015` and
`particlesZ020` have no block, `elemT071` and `elemT072` are unblocked, and
`addB114` exercises only `xsi:type`. The processor tie-break settles it by
Xerces-J: for clause 2.3 the method set is the base-chain steps from D's type to
C's type or, when C's type is a union, to the member that D's type derives
from, through nested unions; membership itself contributes no method. A head
with `block="restriction"` therefore accepts a member typed by a member of its
union, and blocks a member whose type restricts that member type.
Element Declaration Properties Correct clause 4 (`final`) and cvc-elt clause 4.3
(`xsi:type`) still treat every distinct simple type as restriction. Cases:
`project/elements/substitution-union-member-restriction-block` (instance
`member-blocked` is valid) and `project/elements/substitution-union-member/*`.
Xerces-J gives the project result on each, except that it accepts
`restricted-union-head-member-is-union-member`, whose head type is a union
restricted by a facet that [I-010](#i-010--restricted-unions-retain-their-constraints)
gives no members. .NET treats membership as restriction under a block, and also
blocks a complex extension of a member type under `block="restriction"`.
xmlschema treats membership as restriction under a block and as extension under
`block="extension"` and `final="extension"`, and accepts a member typed by an
inner union of the head's union type. libxml2 times out on the union-headed
schemas whose member it accepts.
A facet-free simple-content restriction defines no new simple type, so only the
base complex type's `final` applies to it
([Derivation Valid (Restriction, Complex)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#derivation-ok-restriction)
clause 1).

The [Substitution Group](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-equiv-class)
definition makes a head's ·substitution group· the members of its affiliation
closure whose {abstract} is false and that are validly substitutable under the
head's {disallowed substitutions}. Every rule that reads the term links to that
definition: implicit containment for
[Element Declarations Consistent](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-element-consistent)
and Unique Particle Attribution, and the generated choice of
[Particle Valid (Restriction)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-particle-restrict)
clause 2.1, which clause 2.2 may then find pointless. An abstract member
therefore conflicts with nothing under Element Declarations Consistent, and an
abstract head with one concrete member becomes a choice of that member alone.
Xerces-J counts abstract declarations in both places, and the definition
decides against it.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J keeps abstract declarations in implicit containment and in the
  clause 2.1 choice, and agrees with the project otherwise.
- .NET and xmlschema accept an `xsi:type` that names a member of the declared
  union type on an element with `block="restriction"`
  (`project/elements/xsi-type-boundaries/union-list-member-versus-item`).
- .NET ignores type {prohibited substitutions} for substitution, checks element
  blocks per affiliation link instead of against the head being substituted,
  ignores the element block set under `xsi:type` when the declared type is a
  ur-type, ignores the head's {substitution group exclusions}, accepts a nilled
  abstract declaration and omits implicit containment from Element
  Declarations Consistent. It rejects a restriction that replaces an element
  by a reference to an abstract head whose substitution group holds only that
  element.
- xmlschema ignores intermediate type blocks, extends a restriction block or
  `final` past the declared type, drops members reached through an abstract or
  blocking intermediate element, keeps abstract declarations in particle
  restriction and rejects a complex simple-content type under a union. It
  omits implicit containment from Element Declarations Consistent, and accepts
  a restriction that replaces a head particle by a member particle with
  `maxOccurs="2"`.
- libxml2 checks only the last derivation step against the head type's block,
  omits implicit containment and particle restriction, applies a simple base's
  `final` to a facet-free simple-content restriction, and cannot construct a
  simple-content restriction of an extension of `xs:anySimpleType`.

Cases: `project/elements/chains-block-owners-*`, `project/elements/chains-depth3-*`,
`project/elements/continuation-type-block-*`, `project/elements/handoffs-xsi-*`,
`project/elements/handoffs-affiliation-s-restriction`,
`project/content-models/chains-affiliation-middle-*`,
`project/content-models/implicit-substitution-consistency/abstract-member`, `project/content-models/implicit-substitution-consistency/conflicting-type`, `project/content-models/implicit-substitution-consistency/transitive-conflicting-type`,
`project/content-models/substitution-intermediate-type-*`,
`project/content-models/substitution-anonymous-type-membership/head-type-block-extension-complex-member`,
`project/content-models/substitution-boundaries/abstract-blocked-intermediate`,
`project/content-models/substitution-normalize-both-ranges-d-literal-member`,
`project/content-models/substitution-normalize-mapandsum-dab-repeated-first`,
`project/content-models/substitution-normalize-mapandsum-dba-repeated-first`,
`project/content-models/oracle-ordering-both-singleton-ranges`,
`project/content-models/oracle-ordering-both-singleton-unit`,
`project/content-models/oracle-ordering-derived-singleton-control`,
`project/namespace-substitution-group-declared-type-blocks-restriction`,
`project/namespace-substitution-group-simple-content-any-type-head-final-restriction`,
`project/namespace-substitution-group-simple-content-complex-type-derives-from-simple-head`,
`project/namespace-substitution-group-transitive-intermediate-block`,
`project/namespace-xsi-type-allows-simple-type-for-any-type`,
`project/simple-content-final-base-without-facets` and
`project/structures-abstract-declaration-and-actual-type`.

## I-028 — content-model checks

**Status:** published XSD 1.0 rules with no interpretive question, except the
cases the [processor tie-break](#processor-tie-break) settles below.

The library applies
[Unique Particle Attribution](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-nonambig),
[Element Declarations Consistent](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-element-consistent)
(counted as in [I-026](#i-026--element-declarations-consistent-counts-declarations)),
[Particle Valid (Restriction)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-particle-restrict)
with its pointless-group clause 2.2 and every case it dispatches to
([NameAndTypeOK](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-NameAndTypeOK),
[Recurse](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-Recurse),
RecurseLax, RecurseUnordered,
[MapAndSum](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-MapAndSum),
NSCompat, NSSubset with
[Wildcard Subset](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-ns-subset),
and [NSRecurseCheckCardinality](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-NSRecurseCheckCardinality)
as [I-004](#i-004--published-member-minimum-rule) repairs it), the empty-content
clause 5.3 of
[Derivation Valid (Restriction, Complex)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#derivation-ok-restriction)
and the content-type clause 1.4 of
[Derivation Valid (Extension)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-ct-extends).
A particle with `minOccurs` and `maxOccurs` 0 maps to no component
(§3.3.2), so it admits no element, and a named model group needs a model group
(§3.7.2). Where a particle shared through two group references makes Unique
Particle Attribution doubtful (`project/structures-group-two-ref-choice`), the
processor tie-break settles it by Xerces-J, which agrees with the project:
each reference to a group holds the group's particles as particles of its
own, as each reference to a global element declaration is a particle of its
own. Two such particles that can validate the same item after the same items
compete, however the content model nests and repeats them, while one particle
reached under different repetition counts competes with none. Xerces-J
rejects every one of these cases in which two particles compete; .NET and
xmlschema accept each of them, and libxml2 rejects only the two `zz`
particles before different `c` particles. All four accept one particle that a
repeated sequence reaches in either of two repetitions
(`project/content-models/upa-references/*`).
Two particles also compete when only some divisions of the preceding items into
repetitions let the later one follow: after three `a` elements, a group repeated
exactly three times and holding one or two `a` elements is complete under one
division and continues under another
(`project/content-models/nested-counts/exact-minimum-attribution-ambiguous`).
Xerces-J, .NET and xmlschema reject that schema, and libxml2 accepts it.
Unique Particle Attribution compares the particles that can match the last
element of a nested group with the particles that may follow it, and within a
nested sequence only its last particle that is not emptiable and the particles
after it can match that element, however the sequence is nested: in a
sequence, a group reference, a choice or an extension. All four providers
agree on these cases except that libxml2 accepts two equal `##other` wildcards
that compete across a nested sequence
(`project/content-models/attribution/nested-sequence-tail/*`).

Under
[RecurseAsIfGroup](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-RecurseAsIfGroup)
the derived element particle `element` of
`w3c/msMeta/Particles_w3c.xml/particlesZ001`, 0..unbounded, is wrapped in a
choice of range 1..1 and compared by RecurseLax with the base choice, whose
`element` branch is 1..1; Occurrence Range OK fails, so the schema is invalid.
The accepted W3C expectation is valid, but the test's title calls it an
invalid restriction that becomes valid in XSD 1.1. Xerces-J, .NET and xmlschema
reject it; libxml2 accepts it.

**Single-member all groups (rule P).** Clause 2.2 of Particle Valid
(Restriction) calls a group with one member pointless, and its prose names the
particle's range for `sequence` and `choice` but not for `all`, so whether an
`all` with one member and `minOccurs="0"` is pointless is doubtful. The
processor tie-break settles it by Xerces-J, with which .NET agrees on every
control: a single-member `all` is pointless only where the particle containing
it has {min occurs} and {max occurs} 1, as for `sequence` and `choice`. An
`all` with `minOccurs="0"` keeps its group and range and goes through the case
table; its range is not folded into its member. So a sequence of one optional
element does not restrict an optional single-member `all`
(`project/content-models/pointless-groups/singleton-all-outer-optional`,
invalid), while an optional sequence restricts it through RecurseUnordered, and
a required `all`, sequence or choice of one member reduces to that member.
Cases: `project/content-models/pointless-groups/optional-singleton-all-occurrence`
and `project/content-models/pointless-groups/singleton-all-occurrence/*`.
libxml2 accepts every one of these schemas.

**Declared pointless groups.** Clause 2.2 of Particle Valid (Restriction)
ignores pointless groups, and its text does not say whether a group is tested
as declared or again once its own pointless children are ignored: a choice of
a wildcard and an empty choice has two members as declared and one after the
empty choice is ignored. No adopted correction or accepted W3C test decides
it, so the processor tie-break settles it by Xerces-J
(`XSConstraints.getNonUnaryGroup` and `gatherChildren`). A group is a pointless
singleton only when it is declared with one member and its particle is 1..1,
and that test is not repeated after its children are reduced. A group
declared with no members is pointless as clause 2.2.1 states: a sequence or
all always, a choice only with `minOccurs="0"`, in each case whatever its
`maxOccurs`. The text decides this, so it is not settled by the tie-break, and
Xerces-J departs from it: `gatherChildren` keeps every group whose particle is
not 1..1 before testing whether it is empty, and so rejects a derived
sequence that adds an optional or repeated empty choice or a repeated empty
sequence (`derived-seq-a-optemptychoice-b`,
`derived-seq-a-optrepemptychoice-b`, `derived-seq-a-repemptyseq-b`,
`derived-seq-a-optrepemptyseq-b`, `derived-seq-ab-repemptyseq`,
`derived-seq-a-repemptyseq-b03`) and a derived choice that holds a repeated
empty sequence beside an element, alone or within a sequence
(`derived-choice-a-repemptyseq`, `derived-seq-choice-a-repemptyseq`,
`derived-seq-c-choice-a-repemptyseq`) or an optional empty choice beside an
element (`derived-cho-a-optemptychoice-vs-cho-ab`), which
.NET, xmlschema and libxml2 accept. Such a group also adds nothing to the effective
total range of the group holding it: Effective Total Range (§3.8.6) makes a
maximum unbounded only when the repeated part is non-zero. Within its parent, a 1..1
child group of the same compositor is replaced by its members, and a 1..1
child group that contains no element or wildcard is ignored when it matches
the empty sequence. Such a group matches nothing when it is a required choice
declared with no members, or a choice none of whose members matches the
empty sequence, such as a choice of required empty choices
([I-042](#i-042--empty-choice)); it is then ignored only inside a choice. A
group that is not 1..1 and is declared with members stays a group whatever
members are left, as Xerces-J keeps it, so an optional group of empty groups
in a derived sequence maps to no base particle. Such a group still admits the
empty sequence when its declared members did, since Xerces-J reads Particle
Emptiable on the declared group: a base choice with `maxOccurs="2"` of empty
sequences may be left out of a restriction, while the same choice added to a
derived sequence maps to no base particle. A group that keeps some of its
members keeps its declared count range in the same way: a base choice of an
empty sequence and `b` may be left out of a restriction
(`base-seq-choice-emptyseq-elt`, `base-seq-repchoice-emptyseq-elt`), which
Xerces-J, xmlschema and libxml2 accept and .NET rejects, and a derived choice
with `maxOccurs="2"` of an empty sequence and `b` has the effective total range
0..2, so it does not restrict a base wildcard with range 1..2
(`derived-seq-a-repchoice-emptyseq-elt-vs-any`), which Xerces-J rejects and
.NET, xmlschema and libxml2 accept. The choice that clause 2.1
generates for a substitution group is not declared and still reduces to its
only member
([I-027](#i-027--derivation-control-and-actual-substitution-groups)). Cases:
`project/content-models/pointless-groups/declared/*`. Xerces-J gives the
project result in every case except those I-042 owns and the empty groups
that are not 1..1 above; .NET and libxml2
accept every invalid restriction in the set except that .NET rejects
`base-seq-choice-emptychoice-elt`; xmlschema accepts the invalid
restrictions of a base with an ignored group beside a wildcard, keeps
singleton groups in a derived type (`derived-*-nested-elt`, invalid there) and
keeps a derived choice of a required empty choice and an empty sequence
(`derived-seq-a-choiceofemptychoiceandseq-b`, invalid there), although it
ignores a derived empty sequence (`derived-seq-a-empty-b`).

**Occurrence ranges.** Particle Valid (Restriction) has no rule that compares
the aggregate range of the derived content with the base's; each case of its
table owns one range rule. NameAndTypeOK clause 2, NSCompat clause 2 and
NSSubset clause 1 compare the two particles' own ranges by Occurrence Range
OK; Recurse, RecurseLax and RecurseUnordered clause 1 compare the groups'
ranges; MapAndSum clause 2 compares its product range; and
NSRecurseCheckCardinality clause 2 compares the effective total range of the
derived group, read as declared, with the wildcard's own range, before
[I-004](#i-004--published-member-minimum-rule) zeroes the minimum for the
members. A pointless member therefore adds nothing to a derived choice: a
choice of `a` and an empty sequence, in any position, or of `a` and an empty
choice with `minOccurs="0"`, restricts a choice of `a` and `b`, while a choice
of an empty sequence and an optional `a` does not, since the optional `a` does
not restrict the required one (`project/content-models/pointless-groups/declared/derived-cho-*-vs-cho-*`).
The text decides these. Each range rule has a case with equal ranges and cases
one step outside on the minimum and on the maximum
(`project/content-models/particle-restriction/occurrence-range/*`). Xerces-J,
.NET and xmlschema agree on every one; libxml2 accepts every invalid one.

**Pointless content particle.** Particle Valid (Restriction) clause 2.2.1
makes a sequence or `all` whose {particles} is empty pointless, and the
particle of a {content type} is not exempt. A group reference is not empty
explicit content (§3.4.2 clause 2.1 lists only the `all`, `sequence` and
`choice` elements), so a restriction whose content is a reference to a group
whose model group is `<xs:sequence/>` or `<xs:all/>` has an element-only
{content type} whose particle clause 2.2.1 ignores. The text does not say how
the restriction is then compared, and accepted W3C test `msMeta` mgE014
decides it: a sequence whose only element has `minOccurs` and `maxOccurs` 0,
the same component, restricts a sequence of one optional element (also
`project/content-models/element-zero-occurrence/restriction-derived-particle-zero-count`).
The ignored particle leaves nothing to compare, and the restriction is valid
exactly when the base particle is emptiable, for `all` as for `sequence`,
since clause 2.2.1 treats them alike. A mixed restriction with empty explicit
content compares the same way. The base particle is not ignored. Xerces-J
instead sends the empty group through the case table, and so rejects an empty
`all` against an optional sequence (Forbidden all:sequence), an empty sequence
against an optional sequence of a required element (Recurse clause 2.2), and
an empty sequence or `all` against a base that reduces to an optional element
(Forbidden sequence:element and all:element), as it rejects mgE014 and the
mixed restriction; xmlschema
rejects the first two. .NET and libxml2 accept them all. All four reject an
empty `all` against a base that is not emptiable, and accept an inline
`<xs:all/>`, which is empty content decided by clause 5.3 of Derivation Valid
(Restriction, Complex). Cases:
`project/content-models/pointless-groups/empty-group-ref-*`,
`project/content-models/pointless-groups/zero-count-all-all-base`,
`project/content-models/pointless-groups/mixed-empty-restriction-singleton-base`
and `project/content-models/pointless-groups/inline-empty-all-optional-sequence-base`.

**MapAndSum range.** A derived sequence declared with members whose members
are all pointless stays a group, as the declared-group reading above settles
by Xerces-J; read after reduction, it would itself be pointless and the
restriction would compare empty content. Once it is a group, clause 2 of
[MapAndSum](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#rcase-MapAndSum)
decides its range from the length of its {particles}: the maximum is
"unbounded if {max occurs} is unbounded", whatever that length. That range is
not the sequence's Effective Total Range (§3.8.6), so a sequence with
`maxOccurs="unbounded"` of two empty sequences has the range 0..unbounded,
which does not restrict an optional choice (`mapandsum-repseq-twoemptyseq`,
invalid), while the same sequence with `maxOccurs="2"` has the range 0..0
(`mapandsum-twoseq-twoemptyseq`, valid) and the unbounded one restricts an
unbounded choice (`mapandsum-repseq-twoemptyseq-repbase`, valid). Xerces-J
agrees on all three. .NET and libxml2 accept all three, as the reduced reading
would; xmlschema rejects all three, so its rejection does not come from
clause 2.

**Inherited ur-type wildcard.** NSSubset clause 3 waives the processing
strength "unless B is the content model wildcard of the ·ur-type
definition·". A type that extends xs:anyType without explicit content takes
xs:anyType's {content type} (§3.4.2 clause 3.2.1), and a mixed one with empty
explicit content holds xs:anyType's particle (clause 3.2.3), so whether a
restriction of such a type compares against the ur-type wildcard is doubtful.
The processor tie-break settles it by Xerces-J, which checks particle
restriction against every base except xs:anyType itself: only a restriction
whose {base type definition} is xs:anyType satisfies clause 5.1 of
[Derivation Valid (Restriction, Complex)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#derivation-ok-restriction),
and any other restriction compares the inherited wildcard as an ordinary lax
`##any` wildcard 0..unbounded. Attribute wildcards follow clause 4.3, whose text
names the immediate base. Cases: `project/content-models/particle-restriction/inherited-urtype-wildcard`
and the restrictions under `project/content-models/type-derivation/urtype-content/*`.
.NET and xmlschema accept a lax or strict wildcard restricting a mixed empty
extension and otherwise agree; libxml2 accepts every one of these
restrictions.

[Derivation Valid (Extension)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-ct-extends)
clause 1.4.3.2.2.1 has no exemption for xs:anyType: an unmixed extension of
xs:anyType that adds particles is invalid, and a mixed one is the sequence of
xs:anyType's particle and the added particles, which fails Unique Particle
Attribution against the lax `##any` wildcard. All four providers agree
(`project/content-models/type-derivation/urtype-content/anytype-extension-sequence-*`).

A mixed extension with empty explicit content has an ·effective content· of a
synthetic empty sequence (§3.4.2 complex content clause 2.1.4), which is not
empty, so its {content type} is the sequence of the base particle and that
sequence (clause 3.2.3), not the base {content type}. When the base particle is
an `all` group, the sequence violates
[All Group Limited](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-all-limited)
clause 1.2. Xerces-J and libxml2 reject it; .NET and xmlschema accept it
(`project/content-models/type-derivation/extension-content/mixed-empty-extension-all-base`).

The same clause 3.2.3 sequence is the {content type} of a mixed extension
that adds only attributes to a base that is not empty, xs:anyType included, so
a restriction of such a type compares against a 1..1 sequence of the base
particle and an empty sequence. Particle Valid (Restriction) clause 2.2 ignores
the empty sequence but decides pointlessness on the declared sequence, which
has two members (the declared pointless groups rule above), so the comparison
keeps the sequence: a repeated choice, even a copy of the base choice or a
choice reduced from a pointless derived sequence, may not restrict it
(Choice:Sequence is forbidden), a sequence with a range other than 1..1 may
not, and a sequence of a choice and an empty sequence may. Over xs:anyType,
`sequence(a, b)` cannot map both members into the one member that holds the
wildcard (Recurse), and the ur-type exemption of clause 5.1 does not apply
because the base is the extension. The element-only extension of the same base
takes the base {content type} (clause 3.2.1) and accepts every one of these
restrictions. The text decides these, and Xerces-J agrees on every case. .NET
and libxml2 accept every restriction; xmlschema rejects a restriction of an
element-only repeated choice by a narrower choice, which the text admits,
rejects the sequence of a choice and an empty sequence, and accepts every
invalid restriction except a narrower choice of the mixed extension. Cases:
`project/content-models/type-derivation/extension-content/mixed-attribute-extension/*`.

An `all` group with no members is empty explicit content (clause 2.1.2), so
in a mixed type its particle is that synthetic empty sequence, not an `all`
group: a mixed extension with an empty `all` extends a mixed sequence type,
and a mixed type whose content is an empty `all` can be extended by a
sequence. Xerces-J, .NET and libxml2 accept both; xmlschema rejects both as
extensions involving `xs:all`
(`project/content-models/type-derivation/extension-content/mixed-empty-all-extension`
and `project/content-models/type-derivation/extension-content/mixed-empty-all-base`).
A mixed type with no particle or an empty sequence likewise has the synthetic
empty sequence as its particle, not empty content, so a mixed extension that
adds an `all` group puts it in a sequence; a group reference is not empty
explicit content even when it names an empty `all` group (clause 2.1 lists only
the `all`, `sequence` and `choice` elements), so a type whose content is that
reference has the `all` group as its particle and an extension that adds a
sequence violates All Group Limited. The text decides these, and Xerces-J and
xmlschema reject them; .NET accepts all three and libxml2 accepts the group
reference. An extension whose explicit content is an empty sequence keeps the
`all` group of its base (clause 3.2.1), which xmlschema rejects as a sequence
extending `xs:all`. Cases:
`project/content-models/type-derivation/extension-content/all-extension/*`.

NameAndTypeOK clause 3.2.3 requires that "R's declaration's {identity-constraint
definitions} is a subset of B's declaration's {identity-constraint
definitions}, if any". The text decides it as written: a local declaration in a
restriction may not add an identity constraint, and "if any" does not waive the
subset when the base declaration has none, since the empty set has no nonempty
subset. [SOURCES.md](SOURCES.md#xsd-11-change-list-dispositions) keeps the 1.0
structural algorithm for G.1.5, and the 1.1
[G.1.5](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#changes) note
"The rules for complex type restriction now allow identity constraints on
local elements" records the 1.0 rule as a prohibition. The text decides, so
the processor tie-break is not applicable. Xerces-J 2.12.2, .NET 10.0.14 and
libxml2 2.9.13 never enforce clause 3.2.3: they accept a derived declaration
that adds a key or unique to a base with none, adds two, or replaces the
base's unique with a different unique or with a key, and enforce an added
unique at run time. xmlschema 4.3.2 rejects each such addition. Cases:
`project/structures-local-idc-addition` (invalid) and
`project/content-models/particle-restriction/local-idc-*` (an added key or
unique, or a base unique replaced by another unique or a key, is invalid; a
dropped constraint and a declaration shared through a global element or named
group are valid).

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- libxml2 checks no particle restriction. It accepts a reversed sequence, a
  widened element range, forbidden particle pairs, unmapped or reordered choice
  members, wildcard namespace, range and strength restrictions, group-to-wildcard
  aggregates and lost fixed values. Minimal reproduction: base `sequence(a, b)`
  restricted to `sequence(b, a)`, and base `a maxOccurs="2"` restricted to
  `a maxOccurs="3"`; the other three reject both. It also accepts duplicate or
  overlapping choice particles and wildcards, same-named declarations with
  distinct types, a named group without a model group and an element for a
  zero-count particle. Its acceptance is no evidence for any rule in this
  record.
- .NET does not treat a substitution-group member as competing with its head,
  accepts `##local` under `##other`, and admits an empty restriction only of an
  empty or mixed base, omitting clause 5.3.2.2's emptiable element-only base.
- xmlschema rejects a valid MapAndSum restriction, omits the MapAndSum clause 2
  range check, ignores extension steps in a restricted child's type
  (NameAndTypeOK clause 3.2.5) and the per-member namespace check, keeps
  pointless singleton groups in the comparison, admits an empty restriction of a
  non-emptiable base and a mixed complex-content extension of a simple-content
  base.
- .NET and xmlschema miss ambiguity reached through group references.
- Xerces-J gives the project result in every case listed except
  `project/structures-local-idc-addition`, the invalid
  `project/content-models/particle-restriction/local-idc-*` cases (above) and
  the required empty choices [I-042](#i-042--empty-choice) owns.

Cases: `project/content-models/contrasts-particle-*`,
`project/content-models/dispatch-all-sequence-forbidden`, `project/content-models/restriction-of-union-type/not-a-member`, `project/content-models/dispatch-choice-normalize-optional`, `project/content-models/dispatch-choice-normalize-repeated`, `project/content-models/dispatch-lax-missing-map`, `project/content-models/dispatch-lax-reverse`, `project/content-models/dispatch-mapandsum-count-three-minimum`, `project/content-models/dispatch-range-finite-unbounded`, `project/content-models/dispatch-sequence-required-gap`, `project/content-models/dispatch-sequence-reverse`, `project/content-models/dispatch-source-zero-elimination`, `project/content-models/dispatch-wrapper-all-required`, `project/content-models/dispatch-wrapper-choice-member-range`, `project/content-models/dispatch-wrapper-sequence-required`, `project/content-models/occurrence-boundaries/*`,
`project/content-models/oracle-minimum-*`,
`project/content-models/oracle-ordering-base-mapandsum-unmapped`,
`project/content-models/oracle-ordering-both-singleton-range-invalid`,
`project/content-models/oracle-ordering-derived-singleton-concrete-invalid`,
`project/content-models/particle-restriction/lax-recursive-choice-unmapped`,
`project/content-models/particle-restriction/lax-unbounded-branch-reverse`,
`project/content-models/particle-restriction/mapandsum-maximum-product-only`,
`project/content-models/particle-restriction/inherited-urtype-wildcard`,
`project/content-models/pointless-groups/empty-restriction-epsilon-base`,
`project/content-models/pointless-groups/empty-restriction-required-base`,
`project/content-models/pointless-groups/nonempty-restriction-epsilon-base`,
`project/content-models/pointless-groups/singleton-all-choice-required`,
`project/content-models/pointless-groups/singleton-all-excess-maximum`,
`project/content-models/pointless-groups/singleton-all-outer-optional`,
`project/content-models/pointless-groups/optional-singleton-all-occurrence`,
`project/content-models/pointless-groups/singleton-all-occurrence/*`,
`project/content-models/properties-all-wildcard-*`,
`project/content-models/properties-child-chain-er`,
`project/content-models/properties-child-simple-bridge-opponent`,
`project/content-models/properties-choice-wildcard-*`,
`project/content-models/properties-name-scope-*`,
`project/content-models/properties-wildcard-*`,
`project/content-models/substitution-normalize-blocked-concrete-head-member-invalid`,
`project/content-models/substitution-normalize-both-ranges-b-literal-member`,
`project/content-models/type-derivation/extension-content/mixed-empty-extension-all-base`,
`project/content-models/type-derivation/extension-content/mixed-empty-all-extension`,
`project/content-models/type-derivation/extension-content/mixed-empty-all-base`,
`project/content-models/type-derivation/extension-content/mixed-attribute-extension/*`,
`project/content-models/type-derivation/simple-base-mixed-extension-*`,
`project/content-models/type-derivation/urtype-content/*`,
`project/content-models/wildcard-restriction-*`,
`project/architecture-repeated-choice-duplicate-optional-upa`,
`project/architecture-repeated-equivalent-wildcards-upa`,
`project/architecture-substitution-head-member-upa`,
`project/builtin-hierarchy-complex-restriction-invalid`,
`project/namespace-repeating-sequence-wildcard-overlap-is-upa-compile-error`,
`project/namespace-restriction-wildcard-namespace-rejects-invalid-range`,
`project/namespace-substitution-group-upa-is-checked-after-substitutions`,
`project/structures-all-outer-widen`, `project/structures-edc-type-expanded-name`,
`project/structures-group-empty-separator`, `project/structures-group-missing-model`,
`project/structures-group-two-ref-choice`, `project/structures-local-fixed-default`,
`project/structures-local-fixed-lost`, `project/structures-mapandsum-*`,
`project/structures-retained-nested-sequence-order` and
`project/structures-sequence-all-injective`.

## I-029 — extension after restriction

**Status:** published XSD 1.0 rule; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

[Derivation Valid (Extension)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-ct-extends)
clause 1.5 requires that "it must in principle be possible to derive the
complex type definition in two steps, the first an extension and the second a
restriction (possibly vacuous), from that type definition among its ancestors
whose {base type definition} is the ·ur-type definition·". An extension of that
ancestor keeps each of its attribute uses (clause 1.2), and a restriction of the
extension must keep a use's type derived from the inherited type and its fixed
value
([Derivation Valid (Restriction, Complex)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#derivation-ok-restriction)
clauses 2.1.2 and 2.1.3). An attribute that an intermediate restriction
prohibited may therefore return through a later extension only with the
ancestor's type or a type derived from it and with the ancestor's fixed value.
A later extension that changes the fixed value, drops it or gives the attribute
an unrelated type fails clause 1.5. The intermediate restriction's own narrowing
is not part of the obligation.

The clause's 1.0 Note reads "This requirement ensures that nothing removed by a
restriction is subsequently added back by an extension". XSD 1.1 keeps the
clause
([cos-ct-extends](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cos-ct-extends)
clause 1.5) and qualifies the Note as this record reads it: "nothing removed by
a restriction is subsequently added back by an extension in an incompatible way
(for example, with a conflicting type assignment or value constraint)". The 1.1
Note is corroboration, not an adopted correction. Accepted W3C `msMeta/Attribute_w3c.xml` attZ007i and attZ007v
witness the admitted side: an attribute that a restriction prohibits returns
through a later extension with the ancestor's type and `use="required"`, and
the schema is valid.

Observed: Xerces-J 2.12.2, .NET 10.0.14 and libxml2 2.9.13 do not apply clause
1.5 and accept every reintroduction. xmlschema 4.3.2 checks the extension's new
use against the intermediate restriction and rejects valid reintroductions.
When the ancestor's use is fixed, xmlschema rejects the restriction that
prohibits it, reporting a different fixed value.

Cases: `project/content-models/type-derivation/prohibited-ancestor-fixed-changed`,
`project/content-models/type-derivation/prohibited-ancestor-fixed-equal`,
`project/content-models/type-derivation/prohibited-ancestor-fixed-lost`,
`project/content-models/type-derivation/prohibited-ancestor-restored-type`,
`project/content-models/type-derivation/prohibited-ancestor-unrelated-type`,
`project/content-models/type-derivation/prohibited-intermediate-narrowing-discarded`
and `project/content-models/type-derivation/prohibited-ancestor-readd-*` (an
attribute added back with a fixed value the ancestor lacks, another default, a
derived type, `use="required"` or an equal fixed value spelled differently is
valid; with a type not derived from the ancestor's type it is invalid).

## I-030 — value constraints compare values

**Status:** published XSD 1.0 rules, with one doubtful clause settled by the
[processor tie-break](#processor-tie-break).

[Attribute Use Correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#au-props-correct)
clause 2 requires a use's fixed value to "match that of the {attribute
declaration}'s {value constraint}", NameAndTypeOK clause 3.2.2 requires a
restricting element's fixed constraint "with the same value", and
[Attribute Locally Valid](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-attribute)
clause 4 requires an attribute to match its declaration's fixed value. These
compare datatype values under Part 2
[equality](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#equal):
decimal `1.0` equals `1`, QNames compare as expanded names whatever their
prefixes, `P1Y` equals `P12M` and differs from `P365D`
([Duration equality and order](#duration-equality-and-order)), and `INF` differs from `-INF`. Use-owned fixed values at
instance time follow [I-009](#i-009--fixed-attribute-use-values); element fixed
values follow [E1-56](corrected-reading.md#e1-56-applied-reading).
An element of mixed content has no simple value: cvc-elt clause 5.2.2.2.1
matches its initial value, the character children as written, against the
constraint, so white space is neither collapsed nor trimmed.

A value constraint on `<attribute ref>` belongs to the use (§3.2.2), and
[Attribute Default Value](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#sic-attrDefault)
takes the use's constraint over the declaration's, including an empty default or
fixed value. An element value constraint keeps the declared type's value when
`xsi:type` selects another type (cvc-elt clause 5.2.2.2.2; compare
[I-013](#i-013--qname-element-constraints-in-instance-scope)).

[Derivation Valid (Restriction, Complex)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#derivation-ok-restriction)
clause 2.1.3.2 asks for R's effective value constraint to be "fixed with the
same string as B's". A {value constraint} holds a value, so the string meant
(source literal or canonical form) is undefined and the reading is doubtful. The
tie-break settles it by Xerces-J, which compares values there as everywhere
else. .NET agrees. The same comparison applies inside the reconstruction of
[I-029](#i-029--extension-after-restriction).

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J compares values and gives the project result in every case listed.
- .NET equates `P1Y` and `P365D`, and supplies the declaration's default
  instead of an empty use default.
- When a referenced declaration has a default, .NET takes it as the use's
  value constraint and ignores a default or fixed written on the reference: it
  does not check
  that fixed value against the type or enforce it on instances, does not treat
  a base use fixed only by its reference as fixed under restriction or
  extension, supplies the declaration's default to an absent attribute in
  identity fields, and accepts an absent required attribute whose declaration
  has a default.
- xmlschema compares spellings, both between schema constraints and for a QName
  instance value against a declaration's fixed QName.
- xmlschema accepts a default on a reference to a fixed declaration, and
  resolves the prefix of a reference's fixed QName in the instance element's
  namespace scope instead of the reference's.
- xmlschema resolves the prefixes of an absent attribute's fixed QName list in
  the instance element's namespace scope, and accepts a fixed QName list with a
  prefix the schema does not bind.
- .NET gives an unprefixed item of a fixed QName list no namespace, whatever
  default namespace is in scope at its tag.
- .NET, xmlschema and libxml2 compare a string fixed value after the `xsi:type`
  token normalization.
- xmlschema trims the white space around the initial value of a mixed
  element before matching it against the fixed value: it accepts ` a  b` and
  `a  b ` for `fixed="a  b"`.
- libxml2 ignores `fixed` on an attribute reference at instance time (a
  reference with `fixed="b"` accepts `a="other"`, the equivalent local
  declaration rejects it), does not check a reference's fixed value against
  the type or against a fixed declaration, does not treat a use fixed only by
  its reference as fixed under restriction, ignores an empty fixed use and a
  mismatched fixed use, compares no fixed values between declarations, uses and restrictions,
  and compares element fixed values by spelling.

Cases: `project/attributes/conformance-global-fixed-qname`,
`project/attributes/continuation-independent-fixed-*`,
`project/attributes/continuation-independent-default-fixed-*`,
`project/attributes/continuation-matrix24-*-bf1-*`,
`project/attributes/continuation-use-fixed-*`,
`project/attributes/fixed-duration-value-space/reference-use-fixed`,
`project/attributes/fixed-value-space-attribute-reference/*`,
`project/attributes/fixed-value-space-attribute-restriction/*`,
`project/attributes/use-value-constraint/*`,
`project/content-models/fixed-value-space-element-restriction/*`,
`project/content-models/properties-fixed-value-controls`,
`project/content-models/properties-fixed-value-opponent`,
`project/elements/changed-type-constraint-actual-facets`,
`project/elements/changed-type-constraint-simple-content/fixed`,
`project/elements/fixed-mixed-content-lexical`,
`project/empty-attribute-reference-default`, `project/empty-attribute-reference-fixed`,
`project/fixed-constraint-actual-whitespace`,
`project/namespaces/deferred-qname-value-scope/fixed-list*` and
`project/prohibited-no-component-reference-fixed-mismatch-optional`.

## I-031 — identity-constraint tables and keyref resolution

**Status:** published XSD 1.0 rules; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

The [Identity-constraint Table](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#sic-key)
of an element holds a node table for each eligible constraint: its own
qualified rows (clause 2) and every entry of its children's tables (clause 1),
"provided no two entries have the same ·key-sequence· but distinct nodes".
"Potential conflicts are resolved by not including any conflicting entries
which would have owed their inclusion to clause 1", so a local row keeps its
key-sequence, conflicting child entries disappear, and unrelated entries of the
same children survive.
[Identity-constraint Satisfied](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
clause 4.3 treats that table as "logically prior" and asks for a node table only
"for each member of the ·qualified node set·": an element with no keyref rows
needs no binding, and an incomplete keyref row is not checked. Clause 4.2.3
forbids key fields assessed through a nillable declaration. A chameleon include
transforms a keyref `refer` like every other QName
([src-include](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-include)
clause 2.3).

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J keeps a key-sequence that two child entries contribute, so a keyref
  resolves to it, and loses the unrelated entries of a conflicting child.
- .NET never consults child tables: keyrefs fail against keys bound on
  descendants, and a keyref on an element without its own referenced constraint
  reports no key in scope even with no rows. It does consult the table of an
  ancestor, so it accepts a keyref value that only an ancestor's key holds.
  It does not apply the identity constraints of a chameleon-included document:
  it checks neither their keys nor their keyrefs, and reports a `refer` in the
  including document that names one as not declared. The same schema in its
  own namespace makes .NET reject.
- libxml2 counts a local and an inherited entry as two matches, so conflicting
  child entries defeat a local entry. When two conflicting descendant entries
  precede another child's equal entry, it keeps them and reports more than one
  match for a keyref; in the reverse order it accepts.
- xmlschema misses table conflicts, checks incomplete keyref rows and fails with
  `KeyError` on an element without a binding. It accepts a keyref value that
  matches no entry on an element with no complete row of its own whose table
  takes entries from a descendant.
- .NET, xmlschema and libxml2 do not apply clause 4.2.3. xmlschema also accepts
  the key when the selected nillable element is nilled.
- Xerces-J and xmlschema give an element whose repeated children each bind the
  referenced constraint the entries of its last child alone: its keyref
  resolves a row of the last child and misses a row of an earlier one, for a
  key and for a unique, where clause 1 takes the entries of every child.

Cases: `project/identity/joins-key-tables`, `project/identity/joins-unique-tables`,
`project/identity/closed-scope-rows/*`,
`project/identity/key-nillable-field-nilled`,
`project/identity/selector-self-recursive-local-key-keyref`,
`project/chameleon-defaults-and-identity`, `project/structures-field-cardinality-keyref`,
`project/structures-key-nillable-field-true`, `project/structures-recursive-key-tables-*`
`project/identity/chameleon-xpath-name-tests`,
`project/identity/keyref-refer-resolution/*`,
`project/identity/keyref-refer-key-under-zero-count-*` and, for xmlschema's checks of
incomplete keyref rows, `project/identity/joins-keyref-three-fields`.

## I-032 — identity XPath node-sets

**Status:** published XSD 1.0 rules; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

[Selector Value OK](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#c-selector-xpath)
and Fields Value OK require each expression to be "a valid XPath expression, as
defined in [XPath]", and
[Identity-constraint Satisfied](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint)
clause 1 evaluates the selector to "a node-set (as defined in [XPath])". In XPath
1.0 `.//.` abbreviates `self::node()/descendant-or-self::node()/self::node()`,
which selects the context element and every descendant, and a union is a
node-set in which each node occurs once. Clause 3 asks each field for "a
node-set with exactly one member", so one node reached through several union
branches is one member.

Observed: Xerces-J 2.12.2 evaluates selector `.//.` as the context element
alone, missing every descendant row, and counts a node reached through several
field branches as several matches. libxml2 2.9.13 omits the context element
from `.//.`. .NET 10.0.14 and xmlschema 4.3.2 follow the XPath meaning.
Xerces-J also accepts a field `@a|@b` that selects two attributes of one
element, whether or not either attribute has a fixed value, a field `@*`
that selects three, whether the instance writes them or their uses supply
defaults, and a field
`@a|c/@a` that selects an attribute of the element and an attribute of its
child, whether an attribute use or an attribute wildcard admits them, although
clause 3 asks for exactly one member; the other three reject it. For a field `./a/@x`
Xerces-J reports equal `x` attributes of `a` elements nested below the child
`a` as duplicates when the child itself has none, where the field selects no
node.

Cases: `project/identity/absent-attribute-value-field/several-values`,
`project/identity/attribute-field-of-two-constraints/*`,
`project/identity/fixed-value-field/declared-attribute`,
`project/identity/fixed-value-field/string-attribute`,
`project/identity/fixed-value-field/wildcard-attribute`,
`project/identity/attribute-field-child-step/explicit-self-step`,
`project/identity/field-union-nodes/overlap`,
`project/identity/selector-self-descendant-scopes` and
`project/identity/selector-self-descendant-union-single-selection`.

## I-033 — whitespace normalization

**Status:** published XSD 1.0 rules; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

The [normalized value](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#key-nv)
replaces and collapses only `#x20`, `#x9`, `#xA` and `#xD`, and element-only
content admits only XML white space
([Element Locally Valid (Complex Type)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-complex-type)
clause 2.3). NEL, LINE SEPARATOR and NO-BREAK SPACE therefore survive
normalization, stay inside one list item, are not stripped from an integer and
are character content in element-only content. A list's whiteSpace is collapse,
and its pattern applies to the collapsed literal.

The same normalized value governs attributes of schema documents, which are
assessed against the schema for schemas. Its `NCName`, `QName`, `anyURI`,
`boolean`, `nonNegativeInteger` and `allNNI` attributes and its NMTOKEN
enumerations (`form`, `use`, `processContents`, the `whiteSpace` facet value)
collapse, so ` e ` names the declaration `e`, ` +02 ` is the occurrence 2 and
` true ` is true, while a U+00A0 around a name or a number survives and makes
the value invalid.

An `xml:base` on an element of a schema document is such an attribute. The
schema for schemas admits it through the lax `##other` attribute wildcard of
`xs:openAttrs`, and imports the schema of the XML namespace, which declares
`base` as an `anyURI`. Its value is therefore collapsed before it is read as a
URI reference: `xml:base="  sub/&#x9;"` is the base `sub/`. Read uncollapsed,
it would be the valid reference `%20%20sub/%09` after XLink escaping, and
name another directory.

Clause 2.3 governs the element-only content of schema documents too. The
[Infoset](https://www.w3.org/TR/2004/REC-xml-infoset-20040204/#infoitem.character)
has "a character information item for each data character that appears in the
document, whether literally, as a character reference, or within a CDATA
section", so white space between the children of `xs:schema` is admitted in any
of the three spellings.

For a union, [whiteSpace](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#rf-whiteSpace)
"does not apply directly; however, the normalization behavior of ·union· types
is controlled by the value of whiteSpace on that one of the ·memberTypes·
against which the ·union· is successfully validated". Members are tried in order
([§2.5.1.3](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#union-datatypes)),
so the union's pattern sees the literal as the first validating member
normalizes it: a `token` member collapses it and a `string` member preserves it.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J collapses every union value before the union's pattern. Minimal
  reproduction: a union whose only member is `xs:string`, restricted by pattern
  `a  b` (two spaces), rejects `a  b` only in Xerces-J, and the same union with
  pattern `a b` accepts `a  b` only in Xerces-J.
- .NET rejects a list literal whose collapsed form matches the list pattern,
  applies a union's pattern before normalization and does not normalize a union
  value through its validating member.
- xmlschema splits and collapses at Unicode white space and treats U+00A0 as
  white space in integers and in element-only content.
- xmlschema and libxml2 preserve a `string` member's value, as the project does.
- libxml2 does not collapse the white space around a `long`, `int`, `short`,
  `byte` or `unsignedInt` value, used directly or through a restriction that
  carries no facet, a bound or `totalDigits`, and rejects the padded value. It
  collapses once the restriction carries a pattern or an enumeration, and for
  `integer`, `nonNegativeInteger` and `decimal`. Minimal reproduction:
  `<r> 99 </r>` against `xs:int` is invalid only in libxml2.

On schema-document attributes:

- Xerces-J accepts two global element declarations whose names differ only by
  surrounding spaces.
- .NET rejects a padded `maxOccurs`, a padded `whiteSpace` facet value and a
  padded import `namespace` that matches the imported targetNamespace only
  after collapse.
- xmlschema rejects a padded `maxOccurs` and `processContents`, keeps a padded
  type name uncollapsed so a reference to it does not resolve, accepts a padded
  duplicate attribute use, a padded `fixed="true"` facet restricted by a
  derived type, and a padded `xmlns` attribute name, and accepts a name and an
  occurrence padded with U+00A0.
- libxml2 rejects padded occurrence, QName, anyURI, boolean, token and
  `whiteSpace` values, keeps a padded type name uncollapsed, and accepts the
  padded duplicate declarations, the padded fixed facet and a padded `xmlns`
  attribute name.
- A padded `xml:base` is not measured. Of the four processors only libxml2
  applies `xml:base` to a schema document
  ([I-058](#i-058--uri-composition-is-rfc-2396-section-52-with-a-closed-list-of-repairs)),
  and no corpus case holds a padded one;
  `TestSchemaGraphXMLBaseAppliesAnyURIWhitespace` in `internal/schema` holds
  the collapse.

On schema-document content:

- .NET and libxml2 reject a schema document whose `xs:schema` holds, between
  its children, a space in a CDATA section and a space written as `&#32;`; .NET
  reports the CDATA space as text.

Cases: `project/datatypes/lists/conformance-whole-list-pattern-multiple-items`,
`project/datatypes/lists/xml10-whitespace-boundaries/*`,
`project/datatypes/unions/outer-pattern-member-order/*`,
`project/datatypes/whitespace/conformance-collapse-value-consumer`,
`project/datatypes/bounds/restrict-inclusive-within-builtin-range`,
`project/union-pattern-after-collapse-rejects`, `project/union-pattern-after-collapse-rejects-string-member`, `project/union-pattern-applies-after-normalization-newline`, `project/union-pattern-whitespace-normalization`, `project/union-whitespace-collapse-runtime`,
`project/integer-non-xml-whitespace`,
`project/structures-empty-and-element-only-character-items`,
`project/content-models/contrasts-mixed-priority-outer-absent-inner-absent`,
`project/schema-syntax/attribute-values/padded-*`,
`project/schema-syntax/attribute-values/nbsp-padded-*`,
`project/schema-syntax/facet-values/whitespace-padded-mode`,
`project/schema-syntax/xmlns-attribute-name/local-padded-name*` and
`project/xml/outer-nonliteral-whitespace/schema-literal-whitespace`.

## I-034 — regular expressions follow the XSD grammar over characters

**Status:** published XSD 1.0 grammar; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.
[I-011](#i-011--regex-metacharacter-grammar) owns the dash and brace questions.

A [regular expression](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#regexs)
matches the whole value, character by character, a supplementary character
being one character. Its own productions apply: `.` is `[^\n\r]` ([37a]); `\s`
is `[#x20\t\n\r]` and `\w` is `[#x0000-#x10FFFF]-[\p{P}\p{Z}\p{C}]` ([37]); `]`
is not a normal character ([10]) and `[` and `]` are not class characters
([22]); character class subtraction is part of the grammar ([16]); and a
quantified nullable atom matches the empty string ([4]). Only the listed
escapes exist: [24] `SingleCharEsc ::= '\' [nrt\|.?*+(){}#x2D#x5B#x5D#x5E]`
admits no `\q`, and no other escape production does. The category names of
[35] are `C` and `Cc`, `Cf`, `Co`, `Cn`, and the grammar notes that "the
properties mentioned above exclude the Cs property", so `\p{Cs}` is not a
category escape. Block names come from the printed table ([36]), whose note
says "The blocks mentioned above exclude the HighSurrogates, LowSurrogates and
HighPrivateUseSurrogates blocks", so `\p{IsHighSurrogates}`,
`\p{IsLowSurrogates}` and `\p{IsHighPrivateUseSurrogates}` name no block. The
accepted W3C tests `w3c/msMeta/Regex_w3c.xml/HighSurrogates`,
`w3c/msMeta/Regex_w3c.xml/reM77` and `w3c/msMeta/Regex_w3c.xml/reN75` expect
patterns using them to be valid; the note outranks them.

The printed table lists only blocks of the Basic Multilingual Plane. The
project also admits the nine supplementary blocks Unicode 3.1 added: `OldItalic`, `Gothic`, `Deseret`,
`ByzantineMusicalSymbols`, `MusicalSymbols`,
`MathematicalAlphanumericSymbols`, `CJKUnifiedIdeographsExtensionB`,
`CJKCompatibilityIdeographsSupplement` and `Tags`. This extends the table
rather than reading it: the W3C tests `w3c/msMeta/Regex_w3c.xml/reM89` to
`reM97` and `reN89` to `reN97` expect them, Xerces-J and xmlschema admit
them, and no note excludes them, unlike the surrogate blocks. Rejecting them
was rejected: it would fail schemas that those processors and the W3C suite
accept, for no gain in what a pattern can express. .NET rejects them as
unknown properties; libxml2 admits any block name, so its acceptance is no
evidence.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J admits `\q`; Xerces-J, .NET and xmlschema admit `\p{Cs}`. Both
  contradict the productions quoted above.
- .NET translates a pattern to `^(...)$`, whose `$` also matches before a final
  newline (pattern `a` admits `a` followed by LF only in .NET). It matches UTF-16
  code units, so `.` and `[^a]` reject a supplementary character and a
  supplementary range is rejected as reversed. Its `.` matches CR, its `\s` is
  Unicode, and it admits `[a]]` and `[a[b]]`.
- xmlschema uses Python `\s` and `\w`.
- .NET, xmlschema and libxml2 admit the surrogate block names; Xerces-J
  rejects them as unknown properties.
- libxml2 reads a single character followed by `-[` as a range start, so it
  rejects subtraction from a group that ends with a single character
  (`[a-z-[aeiou]]` works). It rejects empty repetitions of a nullable atom and
  admits unknown block names.

Cases: `project/datatypes/regex/conformance-escape-01-atom`, `project/datatypes/regex/conformance-escape-01-class`, `project/datatypes/regex/conformance-grammar-dot`, `project/datatypes/regex/conformance-grammar-negated-class`, `project/datatypes/regex/conformance-grammar-range-supplementary`, `project/datatypes/regex/conformance-invalid-extra-class-close`, `project/datatypes/regex/conformance-invalid-raw-nested-class`, `project/datatypes/regex/conformance-invalid-surrogate-block-*`, `project/datatypes/regex/conformance-invalid-surrogate-category`, `project/datatypes/regex/conformance-invalid-unknown-block`, `project/datatypes/regex/conformance-invalid-unknown-escape`, `project/datatypes/regex/conformance-counted-repeat-nullable-minimum`, `project/datatypes/regex/conformance-repeat-closed-nullable`, `project/datatypes/regex/conformance-repeat-exact-nullable`, `project/datatypes/regex/conformance-repeat-open-nullable`, `project/datatypes/regex/conformance-shorthand-nonspace`, `project/datatypes/regex/conformance-shorthand-nonword`, `project/datatypes/regex/conformance-shorthand-space`, `project/datatypes/regex/conformance-shorthand-word`, `project/datatypes/regex/conformance-subtraction-empty-result`, `project/datatypes/regex/conformance-subtraction-empty-result-star`, `project/datatypes/regex/conformance-subtraction-negative-subtrahend` and `project/datatypes/regex/conformance-subtraction-nested`.

## I-035 — length facets measure by primitive

**Status:** published XSD 1.0 rule; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

[Length Valid](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#cvc-length-valid)
and its minLength and maxLength siblings measure a string or anyURI value "in
characters" (clause 1.1), which §4.3.1.1 defines as "characters as defined in
[XML 1.0 (Second Edition)]": one `Char` per code point, so a supplementary
character counts once. Clause 1.3 makes any value facet-valid for QName and
NOTATION.

Observed: Xerces-J 2.12.2 and .NET 10.0.14 count UTF-16 code units, so a
supplementary character counts twice (Xerces-J reports length 3 for `😀a`).
.NET also measures QName and NOTATION values by their lexical length.
xmlschema 4.3.2 and libxml2 2.9.13 count characters.

Cases: `project/datatypes/length/conformance-string-supplementary-*`,
`project/datatypes/length/conformance-qname-vacuous-*` and
`project/datatypes/length/conformance-notation-vacuous-*`.

## I-036 — builtin lexical and value spaces

**Status:** published XSD 1.0 Datatypes text with no interpretive question.

Each builtin's lexical grammar decides admission.
[Timezones](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#dateTime-timezones)
have an hour magnitude of at most 14, minutes 0 at 14, minutes at most 59, and
only uppercase `Z`.
[dateTime](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#dateTime-lexical-representation)
and the g* types admit years of more than four digits and hour 24 with zero
minutes and seconds, and so does
[time](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#time),
whose value [I-045](#i-045--a-time-value-is-its-timezone-normalized-time-of-day) and [I-047](#i-047--hour-24-is-midnight) own.
[base64Binary](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#base64Binary)
restricts the symbol before padding to the B04 and B16 sets.
[hexBinary](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#hexBinary),
[decimal](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#decimal)
and [integer](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#integer)
admit no interior space and only ASCII digits, and
[nonNegativeInteger](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#nonNegativeInteger)
admits `-0`, also in `minOccurs` and `maxOccurs`.
[float](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#float)
and [double](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#double)
need exponent digits, spell the specials exactly `INF`, `-INF` and `NaN`, and
have one zero, so `0` equals `-0` in fixed values and identity constraints.
Decimal values compare by value, so `1` matches fixed `01.0`.
[anyURI](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#anyURI)
admits a space, since its lexical space is defined after the escaping
procedure. [NMTOKENS](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#NMTOKENS)
has `minLength` 1. The value space of
[ENTITY](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#ENTITY)
holds only names declared as unparsed entities, so in a document that declares
none every ENTITY value is invalid, while a list type without a length facet
still admits an empty list of them. The
[ENTITY member selection](#entity-member-selection) boundary owns ENTITY
assessment beyond this.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- .NET admits out-of-range and lowercase timezones, `Infinity`, `nan`, spaced
  hexBinary and noncanonical base64 final symbols, and rejects years above 9999,
  hour 24 and an anyURI with a space. Minimal reproduction: `gYear` `2001+14:30`
  and `2001z` are valid and `dateTime` `2001-02-03T24:00:00Z` and
  `10000-01-01T00:00:00Z` invalid only in .NET. It also rejects the `time`
  values `24:00:00Z`, `24:00:00.000Z` and `24:00:00.000`.
- xmlschema accepts a nonempty `ENTITY` value, also through a restriction or a
  list, in a document that declares no unparsed entity.
- libxml2 admits `1E+`, `1E` and empty NMTOKENS, rejects `-0` in occurrence
  attributes, keeps `0` and `-0` distinct, and rejects a decimal that differs
  from its fixed value only in spelling.
- xmlschema admits `1 2` as a decimal and Arabic-Indic digits as an integer.
- Xerces-J, .NET and libxml2 reject a 30-digit year in `date`, `gYear` and
  `gYearMonth`, and xmlschema fails with `OverflowError` (year overflow). The
  [dateTime lexical representation](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#dateTime-lexical-representation)
  admits a "four-or-more digit optionally negative-signed numeral", and
  Appendix D.3.3 allows "more than four digits". The
  [§3.2.6](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#duration)
  note, to which §3.2.7 refers, lets minimally conforming processors "set an
  application-defined limit on the maximum number of digits", which "must be
  clearly documented"; the library sets no year-digit limit beyond its token
  limits in [resource limits](../RESOURCE_LIMITS.md) and admits the years, so
  the text decides and the processor tie-break is not reached.
- Xerces-J gives the project result in every case listed except the wide years
  of `project/temporal-year-boundaries`.

Cases: `project/datatypes/lexical/conformance-*`,
`project/datatypes/whitespace/conformance-collapse-before-digits`,
`project/datatypes/temporal/conformance-time-lexical`, `project/time-midnight-fraction`,
`project/corrections-derived-entity-components`,
`project/datatypes/temporal/conformance-*-zone`,
`project/datatypes/temporal/conformance-datetime-lexical`,
`project/datatypes/temporal/conformance-gyear-lexical`,
`project/any-uri-allows-spaces`, `project/runtime-any-uri-allows-space`,
`project/architecture-fixed-decimal-canonical-value`,
`project/runtime-decimal-negative-canonical-fixed`,
`project/float-fixed-zero-value-space`, `project/identity-float-double-zero-value-space`,
`project/negative-zero-max-occurrence`, `project/negative-zero-occurrence` and
the `wide-date`, `wide-year` and `wide-month` phases of
`project/temporal-year-boundaries`.

## I-037 — enumeration compares values

**Status:** published XSD 1.0 rules; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

[Enumeration valid](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#cvc-enumeration-valid)
asks whether the value is one of the enumerated values, and equality is
identity (§2.2.1 and the note under
[float](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#float)).
A list value is the whole ordered sequence of item values
([list datatypes](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#list-datatypes)),
so `01.0 +2` equals `1 2`, `a b a` equals itself and `a` does not equal `a b`.
NaN equals itself, and a float literal denotes the nearest float value
(`0.100000001` and `0.1` are the same float). NOTATION and QName values are
expanded names: schema literals resolve in schema scope and instance values in
instance scope, including the default namespace for an unprefixed NOTATION
value. The schema scope of a literal is the in-scope namespaces of the element
that carries it
([QName Interpretation](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-qname)):
the prefix bindings and the default namespace in force at its `xs:enumeration`
start tag. A prefix bound only by a child or a sibling of that tag is not in
scope, and the literal is then not a QName.

An enumeration literal on a union, like an instance value, has the value of the
first member type that validates it: "During validation, an element or
attribute's value is validated against the ·memberTypes· in the order in which
they appear in the definition until a match is found"
([§2.5.1.3](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#union-datatypes)).
A QName member that rejects the literal, for an unbound prefix or by its
pattern, yields to the next member. Values of two primitive types are never
equal (§2.2.1: value spaces not related by restriction or union have no equal
values), so the anyURI value `x` is not the string value `x`.

A restriction's enumeration literals are values of its base
([enumeration valid restriction](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#enumeration-valid-restriction)),
so a value equal to one of them satisfies every enumeration the base
inherited: the nearest enumeration of a restriction chain decides.

A timezoned temporal value is its normalized instant, so
`2000-01-01T13:00:00+01:00` equals `2000-01-01T12:00:00Z`. A value without a
timezone lies on the other timeline of
[§3.2.7.4](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#dateTime-order)
and never equals a timezoned one (`2000-01-01` is not `2000-01-01Z`). A dateTime
hour 24 is the first instant of the next day
([lexical representation](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#dateTime-lexical-representation)),
so `2000-12-31T24:00:00Z` equals `2001-01-01T00:00:00Z`. For `time`
[I-045](#i-045--a-time-value-is-its-timezone-normalized-time-of-day) and [I-047](#i-047--hour-24-is-midnight) govern.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- .NET does not compare list enumerations as whole list values. Minimal
  reproduction: enumeration `{a b, c d}` over a string list admits `a` and `c`
  and rejects `a b` and ` a b `. Under a decimal list restricted to `6.0` it
  admits `6 6`. It does not equate NaN with NaN, rejects
  hour 24 and equates `P1Y` with `P365D`.
- .NET and xmlschema equate an untimezoned value with the timezoned value of
  the same clock (enumeration `2000-01-01Z` admits `2000-01-01` in both).
- xmlschema does not round float literals to float precision before comparing
  and compares NOTATION enumerations without resolving prefixes. It equates an
  anyURI value with a string literal of the same characters: a union of a
  one-character string and anyURI, enumerated `x`, admits ` x`, which only the
  anyURI member validates.
- libxml2 ignores the default namespace for an unprefixed NOTATION value, keeps
  a dateTime hour 24 distinct from the next day's midnight and does not
  normalize a zoned `time` for equality.
- .NET gives an unprefixed QName literal no namespace, whatever default
  namespace is in scope at its tag. A QName `fixed` value `x` validated under
  `xsi:type` against the enumeration `x` therefore passes in an instance with no
  default namespace and fails in one whose default namespace is the one in
  scope at the literal.
- libxml2 rejects an instance value with an unbound prefix under an enumerated
  union of a QName restriction and `xs:string`, reporting the prefix, although
  the QName member's pattern rejects the value and the string member validates
  it.
- xmlschema resolves every QName literal with the namespace declarations of the
  `xs:schema` element, ignoring those of the elements between, and accepts a
  literal whose prefix is not bound.
- libxml2 gives a QName literal under `xmlns=""` the empty namespace name and
  equates it only with an instance value that is itself under `xmlns=""`.
  Minimal reproduction: `<xs:enumeration value="d" xmlns=""/>` in a schema
  whose default namespace is its target namespace rejects `d` in an instance
  with no default namespace and accepts it once the instance element carries
  `xmlns=""`.
- Xerces-J gives the project result in every case listed.

Cases: `project/datatypes/enumeration/derivation-chain-decimal-list`,
`project/datatypes/enumeration/derivation-chain-string-anyuri-union`,
`project/datatypes/enumeration/large-group-decimal-list-value-space`,
`project/datatypes/enumeration/large-group-duration-value-space`,
`project/datatypes/enumeration/large-group-float-zero-nan`,
`project/datatypes/enumeration/large-group-list-literals`,
`project/datatypes/enumeration/large-group-temporal-union-members`,
`project/datatypes/enumeration/large-group-temporal-zones`,
`project/datatypes/lists/conformance-multiplicity-and-order-enumeration`,
`project/datatypes/notation/constraint-instance-scope`,
`project/datatypes/notation/envelopes-namespace-enumeration-consumers`,
`project/datatypes/qname/constraint-unprefixed-instance-default-namespace`,
`project/datatypes/temporal/midnight-year-rollover`,
`project/datatypes/unions/qname-enumeration-fallback-member`,
`project/namespaces/deferred-qname-value-scope/enumeration` and
`project/namespaces/deferred-qname-value-scope/prefix-declared-by-*`.

## I-038 — restriction steps read the base's effective facets

**Status:** published XSD 1.0 rules, with one garbled clause repaired by the
selected [minExclusive correction](SOURCES.md#selected-corrections) and one
doubtful clause settled by the [processor tie-break](#processor-tie-break).

Each `*-valid-restriction` constraint compares a facet of a derivation step with
the facets in {facets} of its {base type definition}, which include every facet
inherited from earlier steps. The comparisons are a derived bound against the
inherited opposite bound
([maxInclusive](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#maxInclusive-valid-restriction)
clause 4,
[maxExclusive](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#maxExclusive-valid-restriction)
clauses 3 and 4,
[minInclusive](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#minInclusive-valid-restriction)
clause 4,
[minExclusive](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#minExclusive-valid-restriction)
clause 2 as repaired below); a derived `length` against the inherited `length`
([length valid restriction](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#length-valid-restriction));
`length` with a `minLength` or `maxLength` that an earlier length-free step
supplies, and the inequalities between them
([length and minLength or maxLength](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#length-minLength-maxLength));
and `whiteSpace` against a base `collapse`
([whiteSpace valid restriction](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#whiteSpace-valid-restriction)
clause 1). maxExclusive clause 3 makes it an error when "minInclusive is among
the members of {facets} of {base type definition} and {value} is less than or
equal to the {value} of the parent minInclusive", so a derived `maxExclusive`
10 under an inherited `minInclusive` 10 is rejected although 10 is in the base
value space.

Its mirror, minExclusive clause 2, reads "{value} is greater the {value} of the
parent maxInclusive", with the relation's operator garbled. Every other 1.0
clause comparing a derived bound with an opposite parent bound where either is
exclusive makes equality an error, and the later
[minExclusive valid restriction](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#minExclusive-valid-restriction)
clause 3 reads "greater than or equal to the {value} of that maxInclusive". The
library adopts that clause as a
[selected correction](SOURCES.md#selected-corrections), so a derived
`minExclusive` 10 under an inherited `maxInclusive` 10 is rejected, directly or
through a facet-only middle step, and the processor tie-break is not reached.
Equal inclusive opposite bounds remain allowed.

The facet {fixed} rule
([maxLength](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#maxLength-fixed)
and its siblings) says that if {fixed} is true, "types for which the current
type is the {base type definition} cannot specify a value … other than
{value}". Read literally it binds only the immediate restriction, so a middle
step restating the value with `fixed="false"` would release every later step,
while the `length` example states the purpose transitively ("types derived from
productCode … cannot change the length"). The reading is doubtful, and the
tie-break settles it by Xerces-J, which rejects (`FixedFacetValue`): once a facet
is fixed, no later restriction in the chain may specify another value, whatever
`fixed` a restating step spells. No W3C test restates a fixed facet with
`fixed="false"`.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- .NET skips the inherited-bound and inherited-length comparisons.
- Xerces-J skips maxExclusive clause 3 and the repaired minExclusive clause 2
  when the literal is in the base value space
  (`project/datatypes/bounds/continuation-b23-equal`,
  `project/datatypes/bounds/continuation-b26-equal`), the b26 shape also
  through a facet-only middle step, while it rejects the same pairs within one
  step. The clause and the correction decide against it.
- libxml2 rejects the b23 shape and accepts the b26 shape.
- xmlschema skips the `length`, `minLength` and `maxLength` coexistence rule.
- libxml2 admits `whiteSpace` replace under a builtin non-string type and under
  a list type, and `preserve` in a simple-content restriction of a base whose
  content type is `xs:token`.
- .NET, xmlschema and libxml2 apply the immediate-base reading of {fixed}.

Cases: `project/datatypes/bounds/continuation-b20-equal`,
`project/datatypes/bounds/continuation-b23-equal`,
`project/datatypes/bounds/continuation-b24-equal`,
`project/datatypes/bounds/continuation-b26-equal`,
`project/datatypes/bounds/continuation-b31-equal`,
`project/datatypes/bounds/inherited-opposing-exclusive-equality`,
`project/datatypes/bounds/opposite-bound-equal/*` (each derived bound equal to an
inherited opposite bound: invalid when either bound is exclusive, valid for two
inclusive bounds, also through a facet-only middle step),
`project/datatypes/facets/conformance-inherit-length-less`,
`project/datatypes/length/continuation-both-maximum-numeric-false`, `project/datatypes/length/continuation-both-minimum-numeric-false`, `project/datatypes/length/continuation-fixed-length-equal-false-middle-change`, `project/datatypes/length/continuation-fixed-maxlength-equal-false-middle-change`, `project/datatypes/length/continuation-fixed-minlength-equal-false-middle-change`, `project/datatypes/length/continuation-inherit-length-empty-middle-less`, `project/datatypes/length/continuation-maximum-changed-in-length-step`, `project/datatypes/length/continuation-maximum-numeric-false`, `project/datatypes/length/continuation-minimum-changed-in-length-step`, `project/datatypes/length/continuation-minimum-numeric-false`,
`project/datatypes/whitespace/conformance-nonstring-*-replace`,
`project/datatypes/whitespace/list-restriction-replace` and
`project/datatypes/whitespace/simple-content-restriction-loosens-collapse`.

## I-039 — schema-document syntax

**Status:** published XSD 1.0 schema documents with no interpretive question;
the text decides, so the [processor tie-break](#processor-tie-break) is not
reached.

The normative [schema for datatype definitions](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#schema)
and [schema for schemas](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#normative-schemaSchema)
decide these shapes:

- `enumeration` and `pattern` are `noFixedFacet`s, which prohibit `fixed`
  whatever its value.
- `localSimpleType` declares `<xs:attribute name="final" use="prohibited"/>`,
  and a local complex type has no `block` or `final` attribute, so even an empty
  value is an error.
- `simpleType/@final` is a `simpleDerivationSet` (`#all` or a list of `list`,
  `union` and `restriction`).
- The restriction content model puts an inline `simpleType` before the facets.
- Notation `public` is `xs:public` (a token) and `system` is `xs:anyURI`, so a
  whitespace-only value that collapses to the empty string is admitted.
- `schema/@id` is an `xs:ID`, checked after whitespace collapse.
- `minOccurs` and `maxOccurs` are `xs:nonNegativeInteger`, so `+01` is admitted.
- A facet's `fixed` is an `xs:boolean`.
- A top-level `xs:group` holds one `all`, `choice` or `sequence`, and an
  `xs:notation` carries `public` or `system`: under
  [Notation Declaration Correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#n-props-correct)
  each identifier is "Optional if" the other "is present".
- `xs:schema` has no `defaultAttributes` or `xpathDefaultNamespace` attribute,
  and the XSD 1.0 built-in type definitions include no `xs:anyAtomicType`, so a
  reference to it fails `src-resolve`.

[Single Facet Value](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#src-single-facet-value)
forbids repeating a facet other than `pattern` and `enumeration` in one step,
even with an equal value.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J and .NET admit `final=""` on a local simpleType, which the
  `localSimpleType` declaration decides against.
- .NET and libxml2 admit `fixed` on enumeration and pattern.
- .NET admits `final="extension"`, an inline simpleType after a facet and an
  empty `block` or `final` on a local complexType, validates `schema/@id` before
  collapsing it, and rejects the whitespace-only notation identifiers as invalid
  URIs.
- libxml2 admits duplicate facets, a facet `fixed` that is not a boolean, the
  XSD 1.1 `defaultAttributes` and `xpathDefaultNamespace` attributes, a
  top-level `xs:group` with no model group and an `xs:notation` with neither
  `public` nor `system`, and rejects a `+` sign in `minOccurs`, as in `+01`
  and ` +02 `.
- xmlschema resolves `xs:anyAtomicType` in an XSD 1.0 schema.

Cases: `project/datatypes/facets/conformance-*-prohibited-fixed-*`,
`project/datatypes/facets/conformance-duplicate-*`,
`project/datatypes/construction/conformance-inline-after-facet`,
`project/datatypes/construction/conformance-inline-final-empty`,
`project/datatypes/construction/continuation-local-simpletype-final-empty-forbidden`,
`project/datatypes/construction/continuation-simple-final-invalid-local-extension`,
`project/datatypes/notation/envelopes-identifier-public-space-only`,
`project/datatypes/notation/envelopes-identifier-system-space-only`,
`project/content-models/continuation-local-complextype-block-empty-forbidden`,
`project/content-models/continuation-local-complextype-final-empty-forbidden`,
`project/content-models/dispatch-source-default-and-alias`,
`project/composition/conformance-schema-header-id-collapsed`,
`project/schema-syntax/xsd11-vocabulary/*`,
`project/schema-syntax/required-children/group-missing-model-group`,
`project/schema-syntax/required-children/notation-missing-public-and-system`,
`project/schema-syntax/attribute-values/facet-fixed-not-boolean*`,
`project/schema-syntax/attribute-values/simple-type-final-extension`,
`project/schema-syntax/occurrence-values/value-equal-spellings-equal` and
`project/schema-syntax/facet-repetition/simple-content-maxlength-twice`.

## I-040 — direct NOTATION use

**Status:** published XSD 1.0 text over accepted W3C expectations; the text
decides, so the [processor tie-break](#processor-tie-break) is not reached.

The [NOTATION constraint](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#enumeration-required-notation)
says "It is an ·error· for NOTATION to be used directly in a schema. Only
datatypes that are ·derived· from NOTATION by specifying a value for
·enumeration· can be used in a schema." A reference to `xs:NOTATION` as an
element or attribute type, as a list `itemType` or as a union member uses
NOTATION in a schema without that derivation. A restriction of NOTATION
without an enumeration facet (facet-free or pattern-only) is not derived by
specifying an enumeration, so its use is also an error.

The accepted W3C tests `msMeta/SimpleType_w3c.xml` stE056 through stE065 expect a
schema with `xs:NOTATION` as a union member to be valid. Explicit text outranks
them, and the corpus expects those schemas invalid with the W3C result kept as
`oracle` metadata.
[XSD 1.1 §3.3.19](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#enumeration-required-notation)
narrows the error to validating a literal directly against NOTATION, which would
admit the list and union constructors; that is a later-version change, not a
published 1.0 erratum, and is not adopted.

Observed: Xerces-J 2.12.2 and .NET 10.0.14 reject a facet-free or pattern-only
restriction and a raw element type but accept NOTATION as a list item or union
member. xmlschema 4.3.2 and libxml2 2.9.13 accept all five shapes. So Xerces-J,
.NET, xmlschema and libxml2 accept stE056 through stE065 and
`w3c/msMeta/Particles_w3c.xml/particlesZ007`, whose union `no` has
`xs:NOTATION` as a member.

Cases: `w3c/msMeta/SimpleType_w3c.xml/stE056`, `w3c/msMeta/SimpleType_w3c.xml/stE057`, `w3c/msMeta/SimpleType_w3c.xml/stE058`, `w3c/msMeta/SimpleType_w3c.xml/stE059`, `w3c/msMeta/SimpleType_w3c.xml/stE060`, `w3c/msMeta/SimpleType_w3c.xml/stE061`, `w3c/msMeta/SimpleType_w3c.xml/stE062`, `w3c/msMeta/SimpleType_w3c.xml/stE063`, `w3c/msMeta/SimpleType_w3c.xml/stE064`, `w3c/msMeta/SimpleType_w3c.xml/stE065`,
`w3c/msMeta/Particles_w3c.xml/particlesZ007`,
`project/datatypes/notation/envelopes-constructor-alias-no-enum`, `project/datatypes/notation/envelopes-constructor-list-raw-item`, `project/datatypes/notation/envelopes-constructor-pattern-no-enum`, `project/datatypes/notation/envelopes-constructor-raw-element` and `project/datatypes/notation/envelopes-constructor-union-raw-member`.

## I-041 — empty target namespace

**Status:** doubtful published XSD 1.0 text decided by an accepted W3C
expectation, which outranks processor behaviour.

[§3.15.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-schema)
states: "Since the empty string is not a legal namespace name, supplying an empty
string for targetNamespace is incoherent, and is not the same as not specifying
it at all." No constraint names the consequence, and the schema for schemas
admits `""` as anyURI, so the text alone is doubtful. Accepted W3C
`msMeta/Schema_w3c.xml` schZ014_b, an otherwise empty schema with
`targetNamespace=""`, expects invalid (accepted 2006-07-16). That expectation decides
the question. `targetNamespace` is an anyURI, whose whitespace is collapse, so
`targetNamespace="   "` is the same case.

Observed: Xerces-J 2.12.2 warns `EmptyTargetNamespace` and accepts, libxml2
2.9.13 accepts, and .NET 10.0.14 and xmlschema 4.3.2 reject.

Its sibling schZ014_a, an `<xsd:import namespace=""/>` in a schema without
targetNamespace, expects invalid under the same acceptance and decides the
empty import namespace in [CMP-Q001](#remaining-source-integration-boundaries):
Xerces-J and libxml2 accept that document, .NET and xmlschema reject it
(`project/namespace-schema-import-namespace-cannot-be-empty`). The same rule
rejects `namespace=""` and `namespace="   "` in a schema with a
targetNamespace, and `namespace=""` with a schemaLocation whose no-namespace
element the importer references; an import without a `namespace` attribute in
a schema with a targetNamespace imports no-namespace components and is valid
(`project/namespaces/import-namespace-empty/*`). Xerces-J, libxml2 and
xmlschema accept the empty and whitespace imports in a schema with a
targetNamespace, and .NET rejects them. xmlschema also rejects the located
import without a `namespace` attribute, resolving the reference `ref="n"`
under `xmlns=""` in the importer's default namespace.

Cases: `project/composition/conformance-schema-header-target-empty`,
`project/composition/conformance-schema-header-target-whitespace` and
`project/namespace-schema-target-namespace-cannot-be-empty`.

## I-042 — empty choice

**Status:** published XSD 1.0 rule, confirmed by an accepted W3C expectation;
the [processor tie-break](#processor-tie-break) is not reached.

[Element Sequence Valid](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-model-group)
clause 2 requires "a particle among the {particles} such that the sequence is
·valid· with respect to that particle", and the paragraph after it states that
"no sequence can be ·valid· with respect to such a group whose {compositor} is
choice". A required empty choice therefore rejects every sequence, including the
empty one. Accepted W3C `saxonMeta/Complex.testSet` complex022 ("Empty choice
should accept no instances", accepted 2015-06-02, no version restriction) expects
both instances invalid. An empty choice with `minOccurs="0"` remains satisfiable
by absence.

A required empty choice is not empty content: §3.4.2 complex content clause
2.1.3 treats a choice with no members as empty only with `minOccurs="0"`. An
extension of a type whose content is a required empty choice therefore has the
sequence of that choice and the added particles (clause 3.2.3) as its {content
type}, and admits no instance.

Observed: Xerces-J 2.12.2, .NET 10.0.14 and xmlschema 4.3.2 accept empty content
and a child for a required empty choice, and accept the added particles in an
extension of it. libxml2 2.9.13 rejects all of them.

Under Particle Valid (Restriction) clause 2.2 a required empty choice, and a
required choice whose members all match nothing, is therefore not an ignorable
empty group except inside a choice, where it adds nothing
([I-028](#i-028--content-model-checks)). A sequence keeps it, so a
restriction compares it like any other member: dropping it from a base
sequence admits content the base does not, and keeping it in a derived
sequence the base lacks leaves it unmapped. When its particle is 1..1,
Xerces-J's `gatherChildren` ignores it as empty everywhere and accepts both
restrictions, and so do .NET, xmlschema and libxml2. A choice of two required empty choices matches nothing in the same
way: all four accept a base sequence that holds it being restricted without
it, Xerces-J, .NET and libxml2 accept a derived sequence that adds it while
xmlschema rejects that, and execution rejects every instance of a sequence
that must hold it, which Xerces-J, .NET and xmlschema accept. A required choice
whose only member is such a sequence of two required empty choices also
matches nothing, and all four accept a base sequence that holds it being
restricted without it (`base-seq-a-choice-seqofemptychoices`); with an empty
sequence beside that member the choice matches the empty sequence, and the
restriction is valid (`base-seq-a-choice-seqofemptychoices-emptyseq`). A
required empty choice with `maxOccurs="unbounded"` still matches nothing, so a
derived sequence that adds it maps to no base particle
(`derived-seq-a-reqrepemptychoice-b`), as Xerces-J agrees; .NET, xmlschema and
libxml2 accept it. Inside a choice it adds
nothing, so a choice of `a` and a required empty choice restricts a choice of
`a` and `b`, as all four agree.

As the particle of a {content type}, reached through a reference to a group
whose model group is a required empty choice, it is not pointless (clause
2.2.1 needs `minOccurs="0"`), so RecurseLax compares a choice with no members
with the base choice: no member needs a mapping, and the range 1..1 restricts
a required choice of `a` and `b`, which is valid although the base is not
emptiable (`project/content-models/pointless-groups/empty-choice-ref-required-choice-base`).
The text decides it. Xerces-J rejects it as an empty particle against a base
that is not emptiable (`cos-particle-restrict.a`), and .NET as empty content
of a base that is not emptiable; xmlschema and libxml2 accept it.

Cases: `project/content-models/nested-empty-choice-required`,
`project/content-models/pointless-groups/empty-choice-ref-required-choice-base`,
`project/content-models/type-derivation/extension-content/required-empty-choice-base`,
`project/content-models/nested-choice-of-empty-choices-required`,
`project/content-models/pointless-groups/declared/base-seq-emptychoice1-elt`,
`project/content-models/pointless-groups/declared/derived-seq-a-emptychoice1-b`,
`project/content-models/pointless-groups/declared/base-seq-choiceofemptychoices`,
`project/content-models/pointless-groups/declared/base-seq-a-choice-seqofemptychoices`,
`project/content-models/pointless-groups/declared/derived-seq-a-reqrepemptychoice-b`,
`project/content-models/pointless-groups/declared/derived-seq-a-choiceofemptychoices-b`,
`project/content-models/pointless-groups/declared/derived-cho-ab-emptychoice1`,
`project/content-models/counted-required-empty-choice-after-element`, where
Xerces-J, .NET and xmlschema accept `a` alone,
`project/content-models/counted-required-empty-choice-branch`, where Xerces-J
and xmlschema accept empty content,
and `project/content-models/pointless-groups/declared/base-seq-choice-emptychoice-elt`.
In the last, a base choice of a required empty choice and `b` matches only
`b`, so a restriction that leaves it out is invalid; Xerces-J, xmlschema and
libxml2 accept it and .NET rejects it.

## I-043 — libxml2 continues after well-formedness errors

**Status:** provider behaviour under published
[XML 1.0](https://www.w3.org/TR/2008/REC-xml-20081126/) and
[Namespaces in XML 1.0](https://www.w3.org/TR/2009/REC-xml-names-20091208/)
constraints; no reading is in doubt.

Element and attribute names must match `QName`, prefixes must be declared, `xml`
keeps its namespace and `xmlns` is not bound
([§3](https://www.w3.org/TR/2009/REC-xml-names-20091208/#xmlReserved)),
expanded attribute names are unique
([Attributes Unique](https://www.w3.org/TR/2009/REC-xml-names-20091208/#nsc-AttrsUnique)),
a prefixed namespace declaration is well formed, and no processing-instruction
target contains a colon. `<!DOCTYPE` needs the white space that
[production 28](https://www.w3.org/TR/2008/REC-xml-20081126/#NT-doctypedecl)
requires. A document that breaks one of these is not namespace-well-formed and
is rejected as XML input, in an instance or in a schema document, annotation
payloads included.

Observed: libxml2 2.9.13 (`xmllint`) reports each namespace constraint as a recoverable
error or `namespace error`, validates the document and exits 0, so the adapter
(`tools/oracles/libxml2/oracle.sh`) records valid with the diagnostic as a
warning. It accepts a `<!DOCTYPE` without the required white space and reports
nothing (`project/schema-unknown-markup`, `invalid-doctype-prefix` of
`project/streaming-unknown-markup`). Xerces-J 2.12.2, .NET 10.0.14 and
xmlschema 4.3.2 reject.

Cases: `project/namespaces/exact-uri-identity/attributes`,
`project/schema-syntax/envelopes-annotation-duplicate-expanded-attribute`,
`project/schema-syntax/envelopes-annotation-reserved-namespace-binding`,
`project/schema-syntax/envelopes-annotation-unbound-payload-prefix`,
`project/xml/pi-target-colon-in-schema`, `project/xml/pi-target-ncname`,
`project/xml/qname-admission-ascii-name-classes`,
`project/xml/qname-admission-colon-forms`, `project/xml/qname-admission-non-ascii`,
`project/schema-unknown-markup`, `project/streaming-duplicate-attributes`,
`project/streaming-namespace-declarations` and `project/streaming-unknown-markup`.

## I-044 — other Structures rules some providers do not enforce

**Status:** published XSD 1.0 rules with no interpretive question; Xerces-J
2.12.2 gives the project result in every case listed.

| Rule | Provider behaviour | Cases |
| --- | --- | --- |
| [src-resolve](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-resolve) clause 4.2: the referencing document imports the namespace itself | .NET 10.0.14 only warns | `project/namespace-qname-references-require-direct-import-invalid` |
| [Wildcard mapping](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-openness): `namespace=""` is "a set whose members are namespace names corresponding to the space-delimited substrings of the string", here no members, so it matches nothing and overlaps no particle | .NET 10.0.14 treats it as `##any`; xmlschema 4.3.2 matches nothing at instance time but finds it overlapping `##any` for Unique Particle Attribution | `project/attributes/conformance-namespace-empty`, `project/content-models/wildcard-overlap/empty-finite-any-disjoint` |
| [§3.6.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-attributeGroup): an attribute group's {attribute uses} is "the union of the set of attribute uses" of its children and referenced groups, so one use reached through several references is one member and [ag-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#ag-props-correct) clause 2 ("two distinct members") does not apply | .NET 10.0.14 and libxml2 2.9.13 report a duplicate attribute use | `project/attributes/conformance-group-shared-use-diamond` |
| [Derivation Valid (Restriction, Complex)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#derivation-ok-restriction) clause 4.3: the strength check applies "unless the {base type definition} is the ·ur-type definition·", so a direct restriction of `xs:anyType` may use a `skip` attribute wildcard | xmlschema 4.3.2 applies the check against `xs:anyType` | `project/attributes/continuation-wildcard-anytype6-skip-one`, `project/attributes/continuation-wildcard-anytype6-skip-two` |
| [Attribute Wildcard Intersection](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-aw-intersect) clauses 5 and 6, [src-attribute_group](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-attribute_group) clause 2, and the local wildcard's {process contents} for a complete wildcard (§3.6.2) | xmlschema 4.3.2 keeps not(absent) when intersecting it with not(urn:a), accepts an inexpressible intersection and applies strict to a lax complete wildcard | `project/attributes/conformance-group-negation-absent-reversed`, `project/attributes/conformance-group-negation-named`, `project/attributes/conformance-group-wildcard-local-lax` |
| [Complex type mapping §3.4.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-type): complexContent `mixed` overrides complexType `mixed`, and the facets of a simple-content restriction of a mixed base restrict its content type, also beside an inline simpleType | libxml2 2.9.13 uses complexType `mixed` and does not apply those facets; xmlschema 4.3.2 accepts U+00A0 as white space in element-only content | `project/content-models/contrasts-mixed-priority-outer-true-inner-false`, `project/content-models/contrasts-mixed-nested-simple-integer`, `project/simplecontent-restriction-mixed-emptiable-base` |
| [e-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#e-props-correct) clause 2 against an inherited type; cvc-elt clause 5.1.2 with a substitution member as governing declaration | xmlschema 4.3.2 skips a default's check against an inherited type and does not supply a substitution member's own default to identity fields | `project/content-models/substitution-boundaries/inherited-type-invalid-default`, `project/content-models/substitution-member-constraints/default` |
| [cvc-elt](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-elt) clause 5.1: a value constraint applies when "the item has neither element nor character [children]"; comments, processing instructions and an empty CDATA section supply no character, so the default applies | libxml2 2.9.13 treats an empty CDATA section as content | `project/elements/default-ignored-markup` |
| [Particle Correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#p-props-correct) clause 2.1: {min occurs} is not greater than {max occurs}, and an absent `minOccurs` maps to 1 | .NET 10.0.14 accepts `maxOccurs="0"` without `minOccurs` on an element or a sequence | `project/schema-syntax/occurrence-values/max-zero-default-min`, `project/schema-syntax/occurrence-values/sequence-max-zero-default-min` |
| [cvc-identity-constraint](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint) clause 4.2.1: for a key "every member of the ·target node set· is also a member of the ·qualified node set·", in every scope, including a selector `.` on a recursive element | xmlschema 4.3.2 accepts a missing key field on an outer or middle element whose descendant repeats the key | `project/identity/selector-self-key-recursive-scopes` |
| [cvc-identity-constraint](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-identity-constraint) clauses 1, 4.1 and 4.3: the selector is evaluated "with the element information item as the context node" for each element of the declaration, and in that scope no two members of a `unique` "have ·key-sequences· whose members are pairwise equal" and each keyref member needs an equal entry, also when the declaration is recursive | xmlschema 4.3.2 accepts, on a recursive element, equal `.//row` rows that lie in two child elements of the same declaration, and a keyref row that matches no key on an element whose children are elements of the same declaration | `project/identity/recursive-descendant-unique-scopes`, `project/identity/selector-self-recursive-local-key-keyref` |
| [Element Sequence Locally Valid (Particle)](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-particle) clause 3: a repeated group is valid when "there is a ·partition· of the sequence into *n* sub-sequences" that are each valid, whichever partition that is | .NET 10.0.14 rejects a run of 400 `a` elements and 20 pairs of `a` and `b` in a sequence repeated up to 20 times of `a` and `b`, each repeated 0 to 20 times; libxml2 2.9.13 rejects the run of 400 | `project/content-models/nested-counts/optional-content` |

## I-045 — a time value is its timezone-normalized time of day

**Status:** the W3C text and tests leave what a `time` value is doubtful; the
[processor tie-break](#processor-tie-break) settles it by Xerces-J.

A `time` value is its timezone-normalized time of day. The day a timezone offset
moves a time to is not part of the value: `00:30:00+14:00` is `10:30:00Z`,
`23:00:00-02:00` is `01:00:00Z`, and `23:00:00-01:00` is `00:00:00Z`. One order
and one equality relate two `time` values wherever the specification relates
them: an instance value against a bound
(`project/datatypes/bounds/instance-maxInclusive-time-next-day-bound`,
`project/datatypes/bounds/instance-maxExclusive-time-next-day-bound`,
`project/datatypes/bounds/instance-minInclusive-time-previous-day-bound`,
`project/datatypes/bounds/instance-minExclusive-time-previous-day-bound`,
`project/datatypes/bounds/instance-maxInclusive-time-previous-day-bound`,
`project/datatypes/bounds/instance-maxExclusive-time-previous-day-bound`,
`project/datatypes/bounds/instance-minInclusive-time-next-day-bound`,
`project/datatypes/bounds/instance-minExclusive-time-next-day-bound`),
enumeration (`project/datatypes/bounds/enumeration-time-equal-across-day`,
`project/time-facet-comparison-ignores-date-shift`), element and attribute fixed
values (`project/datatypes/temporal/time-element-fixed-equal-across-day`,
`project/datatypes/temporal/time-attribute-fixed-equal-across-day`), identity
constraints (`project/datatypes/temporal/time-unique-equal-across-day`), a value
constraint applied under an `xsi:type` that bounds the time
(`project/datatypes/temporal/time-default-under-xsi-type-bound`,
`project/datatypes/temporal/time-fixed-under-xsi-type-bound`), base value-space
membership of a bound, enumeration or default literal (§4.3.7–§4.3.10;
`project/datatypes/bounds/restrict-maxExclusive-time-earlier-day-later-clock`,
`project/datatypes/bounds/restrict-maxInclusive-time-earlier-day-later-clock`,
`project/datatypes/bounds/restrict-minInclusive-time-later-day-earlier-clock`,
`project/datatypes/bounds/restrict-minExclusive-time-later-day-earlier-clock`,
`project/datatypes/bounds/enumeration-time-under-next-day-max`,
`project/datatypes/bounds/default-time-under-next-day-max` invalid,
`project/datatypes/bounds/enumeration-time-over-previous-day-max`,
`project/datatypes/bounds/default-time-at-next-day-max` valid), with the base's
other facets still applying to the literal
(`project/datatypes/bounds/restrict-maxInclusive-time-earlier-day-base-pattern`,
`project/datatypes/bounds/restrict-maxInclusive-time-earlier-day-outside-base-pattern`),
the equality that admits an exclusive restatement ([Bounds](#bounds)), the
equality that keeps a fixed base bound
(`project/datatypes/bounds/fixed-maxExclusive-time-earlier-day-same-clock`,
`project/datatypes/bounds/fixed-maxInclusive-time-earlier-day-same-clock`,
`project/datatypes/bounds/fixed-minExclusive-time-later-day-same-clock`,
`project/datatypes/bounds/fixed-minInclusive-time-later-day-same-clock`,
`project/datatypes/bounds/fixed-maxExclusive-time-same-day-other-offset`,
`project/datatypes/bounds/fixed-minInclusive-time-same-day-other-offset` valid),
the opposite-side clauses of the `*-valid-restriction` constraints
(`project/datatypes/bounds/opposite-maxInclusive-time-earlier-day-later-clock`,
`project/datatypes/bounds/opposite-minInclusive-time-later-day-earlier-clock`
valid,
`project/datatypes/bounds/opposite-maxInclusive-time-later-day-earlier-clock`,
`project/datatypes/bounds/opposite-minInclusive-time-earlier-day-later-clock`
invalid), and `minInclusive <= maxInclusive` and `minExclusive <= maxExclusive`
(`project/datatypes/bounds/same-step-minInclusive-maxInclusive-time-earlier-day-later-clock`,
`project/datatypes/bounds/same-step-minExclusive-maxExclusive-time-earlier-day-later-clock`
valid,
`project/datatypes/bounds/same-step-minInclusive-maxInclusive-time-later-day-earlier-clock`,
`project/datatypes/bounds/same-step-minExclusive-maxExclusive-time-later-day-earlier-clock`
invalid). Xerces-J gives the project's result in every one of these cases. .NET
and xmlschema order and equate times on the day the offset moves them to, and
libxml2 carries a negative-offset time into the next day but wraps a
positive-offset time within its day, so neither reading explains its results. In
these cases libxml2 orders `23:00:00-02:00` and `22:00:00-03:00` after each `Z`
time from `01:00:00Z` to `12:00:00Z` that they are compared with: it accepts
such a time as an instance value, an enumeration or default literal, or a bound
below a maximum `23:00:00-02:00`, and rejects it as an instance value or a
maximum against a minimum `22:00:00-03:00` or `23:00:00-02:00`. libxml2 rejects
`23:00:00-01:00` against a maximum `23:59:59Z` and an enumerated `00:00:00Z`,
and rejects a default or fixed `23:00:00-02:00` under an `xsi:type` maximum
`02:00:00Z` but accepts it under a minimum `02:00:00Z`. libxml2 rejects
`01:00:00Z` against a fixed value or fixed base bound `23:00:00-02:00`, also
under `xsi:type`, rejects `20:30:00-14:00` against an enumerated `10:30:00Z`,
and accepts `23:00:00-02:00` with `01:00:00Z` and `01:00:00Z` with
`03:00:00+02:00` as distinct `xs:unique` values. libxml2 rejects
`21:00:00-04:00` against an element `fixed="23:00:00-02:00"` but accepts it
against the same attribute fixed value, and under a fixed base bound rejects a
derived `maxExclusive` `22:00:00-03:00` under `23:00:00-02:00` as not less than
it and a derived `minExclusive` `23:00:00Z` over `01:00:00+02:00` as not greater
than it. .NET accepts a derived `maxInclusive` `00:30:00Z` that the base pattern
`\d\d:00:00Z` does not match, and accepts the text `01:30:00Z` under an
`xsi:type` against a fixed `23:00:00-02:00`. No W3C instance test distinguishes
the readings: the zoned msMeta instances (time_maxExclusive001_1155 through
time_minInclusive006_1163) do not cross midnight after normalization, and the
NIST time bounds are unzoned.

## I-046 — times with and without a timezone

A time with a timezone and one without are ordered by the §3.2.7.4 partial
order, in which a time without a timezone may be that clock time at any offset
from `-14:00` to `+14:00` and an indeterminate comparison satisfies no bound.
They are never equal. The comparison places both times on one arbitrary date
(§3.2.8), a time with a timezone at its normalized time of day, and the
fourteen-hour interval around a time without one does not wrap past midnight:
`00:00:00` is before `23:00:00Z`, and `23:00:00` is after `00:00:00Z`. Xerces-J
agrees; .NET, xmlschema and libxml2 order the pair without the indeterminacy
(`project/datatypes/bounds/instance-maxInclusive-time-next-day-bound`,
`project/datatypes/bounds/instance-maxInclusive-time-unzoned-bound`,
`project/datatypes/bounds/instance-minInclusive-time-unzoned-bound`,
`project/datatypes/bounds/instance-maxInclusive-time-unzoned-bound-determinate`,
`project/datatypes/bounds/fixed-minInclusive-time-midnight-next-day`).

## I-047 — hour 24 is midnight

[Time midnight](#time-midnight) records the R-127 background.

`24:00:00` is midnight, the value of `00:00:00`; no separate value ends the day.
The W3C text decides this, so the processor tie-break does not apply. §3.2.8.2
states that “the canonical representation for midnight is 00:00:00”, and §2.3.1
requires a “one-to-one mapping between literals in the canonical lexical
representation and values”, so `24:00:00` cannot denote a value that `00:00:00`
does not. Structures applies an element value constraint through “the canonical
lexical representation of the {value constraint} value” (Element Locally Valid
(Element) 5.1.1 and 5.1.2), so a separate end-of-day value needs either a
canonical representation that §3.2.8.2 excludes or a `fixed="24:00:00"` that
rejects `24:00:00`. XSD 1.1 Datatypes §3.3.8.2 states the reading outright, “The
lexical mapping maps '00:00:00' and '24:00:00' to the same value, namely
midnight”, and XPath Functions and Operators 3.1 `op:time-equal` gives
`xs:time("24:00:00+01:00") eq xs:time("00:00:00+01:00")` as true, the two being
“two different lexical representations of the same value”. The hour 24 is
therefore normalized like every other time: `24:00:00Z`, `24:00:00+00:00` and
`24:00:00-00:00` are `00:00:00Z`, `24:00:00-01:00` is `01:00:00Z`, and
`24:00:00+01:00` is `23:00:00Z`. The canonical representation is `00:00:00`,
with `Z` when the time has a timezone. The same order and equality apply to it
in every relation: bounds
(`project/datatypes/bounds/instance-maxInclusive-time-midnight`,
`project/datatypes/bounds/instance-maxInclusive-time-leap-second`,
`project/datatypes/bounds/instance-minInclusive-time-midnight`,
`project/datatypes/bounds/instance-maxInclusive-time-midnight-utc`,
`project/datatypes/bounds/instance-minInclusive-time-midnight-utc`,
`project/datatypes/bounds/instance-maxExclusive-time-midnight-bound`,
`project/datatypes/bounds/same-step-minInclusive-maxInclusive-time-hour-24-upper`),
enumeration (`project/datatypes/temporal/time-enumeration-midnight`,
`project/datatypes/temporal/time-enumeration-end-of-day`,
`project/datatypes/temporal/time-enumeration-start-of-day-utc`,
`project/datatypes/temporal/time-enumeration-hour-24-offset`), fixed and default
values (`project/datatypes/temporal/time-element-fixed-midnight`,
`project/datatypes/temporal/time-element-fixed-end-of-day`,
`project/datatypes/temporal/time-attribute-fixed-midnight`,
`project/datatypes/temporal/time-attribute-fixed-end-of-day`,
`project/datatypes/temporal/time-default-end-of-day-under-xsi-type-bound`,
`project/datatypes/temporal/time-fixed-end-of-day-under-xsi-type-bound`),
identity constraints (`project/datatypes/temporal/time-unique-midnight`), and
the equality that keeps a fixed base bound
(`project/datatypes/bounds/fixed-minInclusive-time-midnight-next-day`,
`project/datatypes/bounds/fixed-maxInclusive-time-midnight-zero-offset`).
Xerces-J differs: it keeps `24:00:00` without a timezone or with `Z` distinct
from and after `00:00:00`, maps `24:00:00+00:00` and `24:00:00-00:00` to
`00:00:00Z`, and applies a value constraint through the canonical `00:00:00`, so
its `fixed="24:00:00"` accepts `00:00:00` and rejects `24:00:00`. libxml2 keeps
`24:00:00` distinct from and after `00:00:00` with or without a zero offset, and
places the hour 24 with a non-zero offset after every time of the day. xmlschema
maps `24:00:00` to `00:00:00`, and .NET rejects the lexical form.

## I-048 — the seconds field never admits 60

The seconds field never admits 60, in `time`, in `dateTime` and in every other
place their clock appears: an instance value, a value constraint and a facet
literal. [Appendix
D.3.3](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#isoformats)
is the doubtful text: it says “A value of 60 or more is allowed only in the case
of leap seconds” and counts a leap second used with an inappropriate month and
day as added to the following minute. Accepted W3C
`msMeta/DataTypes_w3c.xml/time016_2024` decides it: it rejects the instance
`13:20:60`, which that sentence would carry into the next minute, and no
accepted W3C test admits a second 60, so the processor tie-break does not apply.
XSD 1.1 agrees: it states that “Leap-seconds are not permitted”, limits the
seconds to `[0-5] digit`, and lists that the treatment of leap seconds “is no
longer ·implementation-defined·”. Cases: instance values
(`project/datatypes/temporal/second-60`,
`project/datatypes/bounds/instance-maxInclusive-time-leap-second`), value
constraints
(`project/attribute-fixed-time-leap-second-offset-equivalent-lexical`,
`project/attribute-fixed-time-leap-second-offset-equivalent-utc`,
`project/element-fixed-time-leap-second-offset-equivalent-lexical`,
`project/element-fixed-time-leap-second-offset-equivalent-utc`) and facet
literals (`project/datatypes/bounds/restrict-maxInclusive-time-second-60`,
`project/datatypes/bounds/restrict-maxInclusive-dateTime-second-60`). Xerces-J,
.NET, xmlschema and libxml2 reject the second 60 in each.

## I-049 — same-side restriction clauses order time bounds by un-wrapped time

**Status:** decided by W3C `msMeta/DataTypes_w3c.xml/time_maxInclusive007_119`
and §3.2.8.

W3C `msMeta/DataTypes_w3c.xml/time_maxInclusive007_119` (base maxInclusive
`12:00:00-10:00`, derived `12:00:00-14:00`, invalid) is valid by time of day,
`02:00:00Z` against `22:00:00Z`, and Xerces-J accepts it. The clauses of the
`*-valid-restriction` constraints that forbid a derived bound from loosening the
base bound of its own side therefore order the two bounds by un-wrapped
normalized time, in which a bound keeps the day that its timezone offset or its
hour 24 moves it to: §3.2.8 states that “the order relation on time values is
the Order relation on dateTime (§3.2.7.4) using an arbitrary date”. A derived
bound inside the base by value is rejected when its day loosens the base
(`project/datatypes/bounds/restrict-maxInclusive-time-later-day-earlier-clock`,
`project/datatypes/bounds/restrict-minInclusive-time-earlier-day-later-clock`),
also when it has the value of the base bound
(`project/datatypes/bounds/fixed-maxExclusive-time-later-day-same-clock`,
`project/datatypes/bounds/fixed-maxInclusive-time-later-day-same-clock`,
`project/datatypes/bounds/fixed-minExclusive-time-earlier-day-same-clock`,
`project/datatypes/bounds/fixed-minInclusive-time-earlier-day-same-clock`, and
the restatements under [Bounds](#bounds)); Xerces-J accepts every one. libxml2
accepts a derived `maxInclusive` `22:00:00Z` under a base `00:00:00+01:00` and a
derived `minInclusive` `01:00:00+02:00` under a fixed base `23:00:00Z`. A bound
`24:00:00Z` lies one day after `00:00:00Z` in these clauses only: a derived
upper bound `24:00:00Z` loosens a base `00:00:00Z` and a derived lower bound
`00:00:00Z` loosens a base `24:00:00Z`
(`project/datatypes/bounds/restrict-maxInclusive-time-hour-24-later-day`,
`project/datatypes/bounds/restrict-minInclusive-time-hour-24-earlier-day`
invalid), while a derived upper bound `00:00:00Z` does not loosen a base
`24:00:00Z`
(`project/datatypes/bounds/restrict-maxInclusive-time-hour-24-earlier-day`
valid). Xerces-J and libxml2 give those three results because they order
`24:00:00Z` after `00:00:00Z` in every relation; xmlschema accepts all three
schemas. .NET rejects all three, because it rejects the lexical form `24:00:00`
([I-047](#i-047--hour-24-is-midnight)). No other relation reads that day: no W3C
test requires it elsewhere, and Xerces-J, apart from its distinct `24:00:00`,
orders every other relation by time of day. The explicit next-day mapping of
`dateTime` in §3.2.7.1 remains determined.

## I-050 — Unique Particle Attribution applies to the content models of complex types

**Status:** decided by accepted W3C `msMeta/Additional_w3c.xml/addB194`;
[Unique Particle Attribution](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-nonambig)
speaks of "a content model" and does not settle a named model group that no
content model contains.

§3.8.6 lists Unique Particle Attribution among the constraints on model group
components, but the constraint itself is stated over "a content model": the
particles it compares are those met "during ·validation· of an element
information item sequence", which only the {content type} of a complex type
governs. A named model group definition whose group no complex type's content
model reaches is never used to validate anything. W3C `addB194` expects valid a
schema whose unreferenced group `THDMVV` holds overlapping `##other` wildcards,
so its valid verdict requires skipping `THDMVV`, and Xerces-J 2.12.2, .NET
10.0.14, xmlschema 4.3.2 and libxml2 2.9.13 all accept it. The library checks
Unique Particle Attribution, directly and in the automaton, only on the root
content model of each complex type and the models it reaches through
particles. A group reference with `minOccurs` and `maxOccurs` 0
"corresponds to no component at all"
([§3.7.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-namedModelGroup)),
so it brings no group into the content model. Nor does a reference inside a
sequence or choice whose `minOccurs` and `maxOccurs` are 0, which equally
"corresponds to no component at all"
([§3.8.2](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#declare-contentModel)).
A reference with any other occurrence range brings its group in, and so does
the content model of a base type, which is itself a complex type. An anonymous complex type declared
inside an unreferenced group is still a complex type, and its content model is
checked. The library refuses the original `addB194` schema for its size, a
resource limit recorded under
[Observation / product / modality](#observation-product-modality);
`project/content-models/upa-scope/addB194-occurrences-collapsed` is that schema
with every `maxOccurs` above 1 set to 1, and the library and all four
processors accept it with `THDMVV` unchanged.

[Element Declarations Consistent](#i-026--element-declarations-consistent-counts-declarations)
differs: its text applies to the {particles} of every model group, so a named
group whose declarations conflict is invalid unreferenced. Unique Particle
Attribution has no such wording, and the accepted W3C expectation settles its
scope.

Rejected: checking every model group. It rejects `addB194`, which the W3C
expects valid and every measured processor accepts.

Fixtures, each in `project/content-models/upa-scope/`: `unreferenced-group`,
`addB194-occurrences-collapsed`,
`unreferenced-group-ambiguous-by-repetition`,
`group-referenced-by-unreferenced-group`,
`group-referenced-with-zero-occurrence` and
`group-referenced-in-zero-occurrence-sequence` are valid;
`group-referenced-by-named-type`, `group-referenced-by-anonymous-type`,
`group-referenced-through-nested-group`,
`group-ambiguous-by-repetition-referenced-by-type`,
`anonymous-type-in-unreferenced-group`,
`group-referenced-by-anonymous-type-in-unreferenced-group`,
`group-referenced-with-min-occurs-zero`,
`group-referenced-with-max-occurs-two`,
`group-reached-through-extension-base` and
`group-reached-through-restriction-base` are invalid. Xerces-J, .NET, xmlschema
and libxml2 give the project result on eleven cases; on each of the other five
one processor differs. .NET accepts
`project/content-models/upa-scope/anonymous-type-in-unreferenced-group` and
`project/content-models/upa-scope/group-referenced-by-anonymous-type-in-unreferenced-group`:
it does not check a complex type declared inside a group that no type uses.
xmlschema rejects
`project/content-models/upa-scope/group-referenced-with-zero-occurrence` and
`project/content-models/upa-scope/group-referenced-in-zero-occurrence-sequence`:
it keeps the group of a zero-count reference, and the groups referenced inside
a zero-count sequence, in the content model. libxml2
accepts `project/content-models/upa-scope/group-ambiguous-by-repetition-referenced-by-type`:
it does not find the ambiguity between a repeated element and the same element
after the repeated choice that holds it.

## I-051 — a bare empty authority is an anyURI

**Status:** decided by the user on 2026-11-24 by the specification text, the
first rank of the [processor tie-break](#processor-tie-break). Accepted W3C
`msMeta/DataTypes_w3c.xml/anyURI_b006_1356` ranks below it, and the corpus
corrects its expectation.

An anyURI literal may be only an empty authority, `//` or `scheme://`, as it
may be an empty authority followed by a path, query or fragment (`///`,
`//?q`, `//#f`). The
[anyURI](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#anyURI)
lexical space is the strings that become "legal URIs according to [RFC 2396],
as amended by [RFC 2732]" after XLink escaping. The RFC 2396 grammar derives
`//` as a `net_path` whose authority is an empty `server`
(`net_path = "//" authority [ abs_path ]`, `authority = server | reg_name`,
`server = [ [ userinfo "@" ] hostport ]`), and RFC 3986 admits the same empty
authority. `uriref.Check` and `uriref.Parse` therefore accept the same
references, and an `xml:base` of `//` or `//#f` under the base
`http://example.test/schemas/` resolves to `http://`.

anyURI_b006 lists `//` among the enumeration values of an anyURI restriction
and expects the schema invalid for XSD 1.0. Every other value in it is a URI
reference after XLink escaping, so that verdict rests on `//`.
[Bug 4048](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4048) queried the
test, named `//` without a reason from the grammar, called the RFC
terminology vague, and kept `invalid` in 2008. XSD 1.1 expects the same
schema valid. A rule that rejects `//` while accepting `//#f`, `//?q` and
`///` follows no production, since a query or fragment only extends a
reference the grammar already derived. The corpus records the original
expectation under `oracle.w3c` and expects the schema valid.

Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13 accept `//`
and `foo://`: each finds every instance of
`project/datatypes/uri/empty-authority` valid and compiles
`project/composition/xml-base-empty-authority/bare-under-uri-base`. On
`w3c/msMeta/DataTypes_w3c.xml/anyURI_b006_1356`, Xerces-J, xmlschema and
libxml2 compile the schema; .NET rejects it for the enumeration value `\\\`,
which XLink escaping makes a valid reference, as it rejects an anyURI with a
space ([I-036](#i-036--builtin-lexical-and-value-spaces)).

Cases: `project/datatypes/uri/empty-authority` (instances `bare-relative`,
`bare-relative-with-whitespace`, `bare-absolute`, `relative-with-fragment`,
`relative-with-empty-fragment`, `relative-with-query`,
`relative-with-empty-query`, `relative-with-path`, `absolute-with-fragment`,
`absolute-with-empty-query` and `absolute-with-path`, all valid),
`project/composition/xml-base-empty-authority/*` (all valid, including a root
`xml:base` of `//`) and `w3c/msMeta/DataTypes_w3c.xml/anyURI_b006_1356`
(schema valid). An include or import whose `schemaLocation` is `//` names a
reference the built-in backend cannot load, so the schema compiles without
it, and a custom resolver receives `//`
(`TestBareEmptyAuthoritySchemaLocationIsAnUnavailableReference`). The corpus
cannot express that case: resolved against a file base, `//` names
`file:///`, outside every corpus root, so .NET and xmlschema report it
blocked, Xerces-J skips it and validates, and libxml2 rejects the schema as
including itself.

## I-052 — Unique Particle Attribution compares particles a required empty choice cuts off

**Status:** for particles that follow a required empty choice, decided by the
[processor tie-break](#processor-tie-break): the specification text supports
two readings, no adopted correction or accepted W3C test decides it, and the
processors disagree, so Xerces-J's result applies, except where it follows
from the epsilon reading of a required empty choice that
[I-042](#i-042--empty-choice) rejects. That exception is
`group-ref-empty-choice-in-two-branches-before-overlap`, where the epsilon
reading lets the `c` after one reference compete with the `c` after the
other, and the schema is valid. For particles on either side of a required
empty choice, both readings agree, so the text decides.

For Unique Particle Attribution, a choice without branches is an element
declaration that no item matches. It matches no sequence of items
([I-042](#i-042--empty-choice)), and it overlaps no particle, itself and the
empty choice of another reference to the same group included, but the
particles before and after it are adjacent to it as they would be to an
element particle with the same occurrence range, so every other particle
pair is compared as it would be with that element in its place.

In
`<xs:sequence><xs:choice/><xs:element name="c" minOccurs="0"/><xs:element name="c"/></xs:sequence>`
no item ever reaches the two `c` particles, yet they overlap, and the first has
`minOccurs` below `maxOccurs`. The schema is invalid, as it is with an element
`d` in place of the choice. The library does not first remove the particles
that no item reaches: the direct check compares sequence members whatever
precedes them, and the content-model automaton gives each position of a
choice without branches a transition of its own on a term no name or
wildcard matches, so determinization and its row checks reach the states
after it. Validation never takes that transition.

[Unique Particle Attribution](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cos-nonambig)
asks that "during ·validation· of an element information item sequence" the
particle "with which to attempt to ·validate· each item" be uniquely
determined. Read for attempts alone, it never meets particles that no item
reaches, and the schema would be valid. The constraint's note says its concise
expression "is difficult" and defers to the non-normative
[Appendix H](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#non-ambig).
Appendix H states the constraint on the content model's structure: two
overlapping particles violate it when they "may validate adjacent information
items", that is, when they are "separated by at most epsilon transitions". The
two `c` particles are separated by one epsilon transition, wherever the
sequence sits.

Particles on either side of a required empty choice, as in
`<xs:sequence><xs:element name="c" minOccurs="0"/><xs:choice/><xs:element name="c"/></xs:sequence>`,
never compete, as they would not with a required element between them. No
item passes the choice, so no attempt meets both, and the choice transcribes
to no epsilon transition. The schema is valid under both readings.

An empty choice that may occur zero times adds only the empty sequence.
Removing it leaves the language unchanged and every comparison unchanged: a
path through it maps to one without it that reaches the same positions with
the same counts, and a path without it is already one with it occurring zero
times. Direct compilation and the automaton omit it.

A required empty choice keeps its count only under a repeated group. Without
one, every count of it lands on the same position, which overlaps no
particle, and the positions that follow its last repetition are the same
whatever the count, so it compares like one occurrence. Under a repeated
group its repetitions may be one or several repetitions of that group, which
leave the group's counter at different values, as in the counted case below.
So the direct table gives a required empty choice in a sequence of elements
and wildcards one row without a counter, publishes only the rows before it,
which are all any item reaches, and in a choice of such particles makes it a
branch no item takes; the automaton gives it one occurrence unless a group
around it repeats. A content model with no particle left but empty choices
is empty content when it may occur zero times, and otherwise one choice
without branches.

The rule holds for occurrence ranges too. In
`<xs:sequence><xs:choice minOccurs="2" maxOccurs="2"><xs:choice minOccurs="3" maxOccurs="unbounded"/><xs:element name="d"/></xs:choice><xs:element name="d" minOccurs="0"/></xs:sequence>`
six repetitions of the empty choice may be one or two repetitions of the
outer choice, so after them `d` may be the outer choice's second branch or
the optional `d`. The schema is invalid, as its element twin with
`<xs:element name="c" minOccurs="3" maxOccurs="unbounded"/>` in place of the
empty choice is.

Observed: Xerces-J 2.12.2, .NET 10.0.14 and xmlschema 4.3.2 reject every case
below that has an overlap, except the counted shape and its twin, including
the one with the empty choice between the particles. These three accept empty
content for a required empty choice (I-042), so they treat it as an epsilon
transition, and their verdict on `required-empty-choice-between-overlap`
follows from that reading, which I-042 rejects. libxml2 2.9.13 accepts the
cases in which the overlap follows a required empty choice. It also accepts
`zero-occurrence-before-overlap`, where an element particle with `minOccurs`
and `maxOccurs` 0 corresponds to no component and leaves the overlap at the
start of the sequence, so its acceptance is no evidence of a reachability
rule. All four reject the overlap when it precedes the required empty choice,
when an optional empty choice precedes it, and when it starts the sequence.
All four accept a single element after a required empty choice. On the
counted shape, Xerces-J and xmlschema reject the empty choice and .NET and
libxml2 accept it, with local elements and with references to a global one;
only Xerces-J rejects the element twin. Xerces-J, .NET and xmlschema reject
two references to one group whose choice has no branches, each in a branch
before an element `c`, as they reject the same branches with an inline empty
choice, by their epsilon reading; libxml2 accepts both. All four accept the
two references as branches of one choice before `c`.

Rejected: removing the particles that no item reaches before checking. It
follows the attempt reading, which no processor applies, and every direct and
automaton check would need to know which particles of each nested group the
content model reaches.

Rejected: a position for the empty choice without a transition, which reaches
the states after it in the source automaton but not in determinization. The
counted shape then compiles while its element twin is rejected, so the rule
would depend on how the automaton is built.

Rejected: one transition for the empty choices of every reference to one
group. It merges the states after them, so the `c` particles after two
references compete, though no item reaches either, and the verdict would
depend on whether the empty choice is written inline or in a named group.

Cases, `project/content-models/upa-unreachable/*`:
`required-empty-choice-before-overlap`, `nested-empty-choice-before-overlap`,
`group-ref-empty-choice-before-overlap` and
`repeated-empty-choice-before-overlap` are invalid, and libxml2 differs on
each. So are `required-empty-choice-before-twice-repeated-choice-overlap`,
`required-empty-choice-before-repeated-choice-overlap` and
`required-empty-choice-before-counted-range-overlap`, whose overlap only the
automaton compares, and libxml2 differs on each, and
`counted-required-empty-choice-before-overlap`, where libxml2 differs.
`counted-empty-choice-before-optional-overlap` and
`counted-empty-choice-before-optional-global-overlap` are invalid, and .NET
and libxml2 differ; the element twin `counted-element-before-optional-overlap`
is invalid, and .NET, xmlschema and libxml2 differ.
`group-ref-empty-choice-in-two-branches-before-overlap` is valid, and
Xerces-J, .NET and xmlschema differ; `group-ref-empty-choice-twice-in-choice`
is valid.
`required-empty-choice-between-overlap` is valid, and Xerces-J, .NET and
xmlschema differ. The controls `required-empty-choice-after-overlap`,
`optional-empty-choice-before-overlap`, `zero-occurrence-before-overlap`
(libxml2 differs) and `reachable-overlap` are invalid, and
`required-empty-choice-before-element` is valid.

## I-053 — a reference the built-in backend cannot represent is an unavailable hint

**Status:** decided by the specification text, the first rank of the
[processor tie-break](#processor-tie-break).

A `schemaLocation` or `xml:base` that is a valid anyURI after XLink escaping,
but names no document the built-in backend can identify, makes the referenced
document unavailable, and the schema compiles without it. The
[import](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-import)
and include `schemaLocation` is only a hint, so a location that names no
reachable document is not a schema error. `http://h:abc/x.xsd` and
`http://a%41b/x.xsd` are not rejected by the anyURI lexical space, which
`uriref` implements, so the built-in backend adds no URI error class of its
own. A custom resolver still receives the raw reference.

Xerces-J 2.12.2 and xmlschema 4.3.2 report these references as blocked
acquisitions, as the oracle image has no network. .NET 10.0.14 rejects
`http://h:abc/x.xsd` and `http://a%41b/x.xsd` as invalid URIs, and libxml2
2.9.13 rejects `http://h:abc/x.xsd` as not a valid value of the `anyURI`
type.

A location beside a local file is such a reference when its path, once its
dot segments are removed
([I-058](#i-058--uri-composition-is-rfc-2396-section-52-with-a-closed-list-of-repairs)),
keeps an escaped `/` or NUL: `a%2Fb.xsd` is one segment and not the path
`a/b.xsd`. [RFC 2396 §3.3](https://www.rfc-editor.org/rfc/rfc2396#section-3.3)
says "Within a path segment, the characters "/", ";", "=", and "?" are
reserved", and [§2.2](https://www.rfc-editor.org/rfc/rfc2396#section-2.2)
that "a character is reserved if the semantics of the URI changes if the
character is replaced with its escaped US-ASCII encoding". Xerces-J 2.12.2,
.NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13 decode the escape and load
`a/b.xsd`. In `project/composition/include-location-escaped-separator-kept`
that file declares the element of the including document again, so each of
them rejects the schema. Loading a document for a hint is latitude the hint
gives, as leaving it unavailable is, so their result is not a reading of the
text and the [processor tie-break](#processor-tie-break) is not reached.

An `xml:base` gives a location its path, so the escaped `/` may be the
base's: under `xml:base="x%2Fy/"` the location `b.xsd` is `x%2Fy/b.xsd`.
In `project/composition/include-xml-base-escaped-separator-kept` libxml2
2.9.13, the one of the four that applies an `xml:base` to a schema document,
decodes the escape, loads `x/y/b.xsd`, which declares the element of the
including document again, and rejects the schema; the adapters of the other
three report `b.xsd` blocked.

Cases: `project/composition/import-location-invalid-port`,
`project/composition/import-location-escaped-host`,
`project/composition/import-xml-base-invalid-port`,
`project/composition/include-location-escaped-separator-kept` and
`project/composition/include-xml-base-escaped-separator-kept` (schemas
valid).

## I-054 — category escapes use Unicode 17.0.0, and `\d` and `\w` keep the characters the W3C suite pins

**Status:** decided by the W3C test suite for the characters it tests, and by
the [processor tie-break](#processor-tie-break) for the rest.

The [character class escapes](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#charcter-classes)
require the character properties of the Unicode database current when the
recommendation was published and encourage those of any later version. Two
versions are in use, and each escape has one:

- A category escape (`\p{...}`, `\P{...}`) uses the general categories of
  Unicode 17.0.0. They are checked-in data, so the Go toolchain that builds
  the library does not change them. Every character has one two-letter
  category, and a one-letter class is the union of its categories.
- `\d` is the `Nd` set of Unicode 3.1, not `\p{Nd}`. The W3C cases `reS38`,
  `reT17`, `reT38` and `reZ004v` require `\d` to match U+1369 to U+1371,
  which Unicode 17.0.0 classes as `No`. `reS51` and `reT51` require it to
  reject U+0BE6, which Unicode 3.1 leaves unassigned and Unicode 17.0.0
  classes as `Nd`. A later digit the suite does not test, such as U+07C0, is
  rejected like U+0BE6, as Xerces-J rejects it.
- `\w` is every XML character outside the Unicode 17.0.0 classes `P`, `Z`
  and `C`, except U+023F. `reU6` requires `\w` to reject U+023F, which
  Unicode 3.1 leaves unassigned and Unicode 17.0.0 classes as `Ll`. No other
  later character is excluded: `\w` matches U+0BE6 and U+07C0, as Xerces-J
  does.

So `\d` and `\p{Nd}` differ, and `\w` and `[^\p{P}\p{Z}\p{C}]` differ at
U+023F. Using Unicode 3.1 for every escape would remove both differences, but
`\p{L}` and `\w` would then reject every character assigned since 2001,
which Xerces-J, .NET and xmlschema accept.

Xerces-J 2.12.2 agrees except that its `\w` matches U+023F. .NET 10.0.14
agrees except that its `\w` rejects U+0BE6 and U+07C0. xmlschema 4.3.2
evaluates `\d` as `\p{Nd}`, so it rejects U+1369 and accepts U+0BE6 and
U+07C0, and its `\w` matches U+023F. libxml2 2.9.13 has older category data:
`\p{Nd}` matches U+1369 and rejects U+0BE6 and U+07C0, `\p{No}` rejects
U+1369, `\p{N}` rejects U+0BE6 and U+07C0, `\p{L}` and `\p{Ll}` reject
U+023F, and `\w` matches U+023F.

Case: `project/datatypes/regex/category-partition`.

## I-055 — a value constraint under `xsi:type` is validated in its canonical form

**Status:** published XSD 1.0 rule; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

[cvc-elt](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-elt)
clause 5.1.1 requires, when `xsi:type` selects the actual type, that "the
canonical lexical representation of the {value constraint} value must be a valid
default for the ·actual type definition·", and clause 5.1.2 validates the
element "with the canonical lexical representation of the {value constraint}
value used as its ·normalized value·".
The changes of [E1-56](corrected-reading.md#e1-56-applied-reading) are to
§3.2.5, §3.3.1 and §3.3.5, so both clauses stand as published. For a type that has a
canonical representation the actual type therefore checks that form and not the
schema spelling: an `xs:int` `default="01"` is `1`, which an `xsi:type` with
pattern `1` accepts and one with pattern `01` rejects. The same holds for
`fixed`, for boolean `1` (`true`) and decimal `+01.00` (`1.0`), and for a
declared complex type with simple content under a restriction of it. For a
union the form is that of the member that validates the spelling: ` true ` under
a union of a QName restriction and `xs:boolean` is `true`. A QName has no
canonical representation and follows
[I-013](#i-013--qname-element-constraints-in-instance-scope); the constraint's
validity against the declared type at schema time is [DCS-Q001](#dcs-q001)'s.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:
Xerces-J gives the project result in every case. .NET, xmlschema and libxml2
validate the schema spelling, so they reject each constraint whose canonical
form alone matches the pattern and accept each whose spelling alone matches.
.NET also rejects the padded union default, applying the pattern `true` before
the member's normalization
([I-033](#i-033--whitespace-normalization)); xmlschema and libxml2 accept it.

Cases: `project/elements/changed-type-constraint-canonical-form/*`,
`project/elements/changed-type-constraint-simple-content/*` and
`project/elements/changed-type-constraint-accepted-union-member`.

## I-056 — only comments, processing instructions and white space follow the root element

**Status:** published XML 1.0 grammar; the text decides, so the
[processor tie-break](#processor-tie-break) is not reached.

[Production 1](https://www.w3.org/TR/2008/REC-xml-20081126/#NT-document) is
`document ::= prolog element Misc*`, and
[production 27](https://www.w3.org/TR/2008/REC-xml-20081126/#NT-Misc) is
`Misc ::= Comment | PI | S`, where `S` is literal white space. A second
element, a CDATA section, a character reference and a document type
declaration after the root element match none of them, even when the CDATA
section is empty or the reference names a white space character, so a schema
document that ends with one is not well-formed and is rejected as XML input.

Observed: .NET 10.0.14 accepts a schema document whose `xs:schema` element is
followed by a second `xs:schema` element, by an empty or blank CDATA section, or
by `&#32;`, `&#x20;` or `&#9;`, or by `<!DOCTYPE xs:schema>`, and reports
nothing; its instance reader rejects the same `<!DOCTYPE` after an instance's
root element. Xerces-J 2.12.2, xmlschema 4.3.2 and libxml2 2.9.13 reject each.

Cases: `project/xml/schema-second-root`,
`project/xml/outer-nonliteral-whitespace/schema-after-*` and
`project/xml/doctype-position/schema-after-root`.

## I-057 — a declaration of a built-in type's name leaves the built-in in force

**Status:** XSD 1.0 text read with its normative schema for schemas; where the
text is silent, the [processor tie-break](#processor-tie-break) decides.

[§3.4.7](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#ur-type-itself)
says "There is a complex type definition nearly equivalent to the ·ur-type
definition· present in every schema by definition", and
[§3.14.7](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#simple-ur-type-itself)
that the built-in primitive datatypes "are present by definition in every
schema" and the built-in derived datatypes likewise, "with properties as
specified in [XML Schemas: Datatypes] and as represented in XML in Schema for
Schemas (normative) (§A)". That
[schema for schemas](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#normative-schemaSchema)
is a schema document whose target namespace is the XML Schema namespace, and it
declares `<xs:complexType name="anyType" mixed="true">` with the annotation "Not
the real urType, but as close an approximation as we can get in the XML
representation". A type declaration that names a built-in is therefore a
representation of a component the schema already holds, not a second component.
[sch-props-correct](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#sch-props-correct)
clause 2, "must not contain two or more schema components with the same {name}
and {target namespace}", is not breached by it, and the built-in keeps the
properties the specification gives it
([I-006](#i-006--xsdxsi-schema-references)). A reading that rejects the
declaration rejects the normative schema for schemas.

The text does not say what a declaration that differs from the built-in does.
Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- All four accept a schema document that declares `anyType` or `string`, as a
  complex or as a simple type, except that .NET reports a circular reference for
  a simple type `string` that restricts `xs:string`, and xmlschema fails with an
  internal error on a complex type named `string`.
- Xerces-J, xmlschema and libxml2 resolve every reference to the built-in: an
  element of type `xs:anyType` admits element children beside an empty
  declaration of `anyType`, and one of type `xs:string` admits `ab` beside a
  declaration of `string` that restricts `xs:decimal`. .NET agrees for
  `anyType` and lets the simple type declaration replace `string`, so it
  rejects `ab`.
- Xerces-J and .NET still apply
  [src-resolve](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#src-resolve)
  to the declaration and reject a base it cannot resolve; xmlschema and libxml2
  accept it.
- All four reject two declarations of one built-in name; Xerces-J cites
  sch-props-correct clause 2.

The library follows Xerces-J: the declaration is compiled and checked as a type
definition that nothing references, the built-in keeps the name, and a second
declaration of the name is a duplicate.

Cases: `project/composition/builtin-type-redeclaration/*`.

## I-058 — URI composition is RFC 2396 section 5.2 with a closed list of repairs

**Status:** referenced-standard exception, of the kind
[I-020](#i-020--xml-name-characters-follow-the-fifth-edition) is for XML
names. The
[referenced-standard boundaries](SOURCES.md#referenced-standard-boundaries)
pin RFC 2396 for URI references. Composing a reference with a base departs
from the steps of
[RFC 2396 §5.2](https://www.rfc-editor.org/rfc/rfc2396#section-5.2) in the
five repairs listed here and in nothing else.

`internal/uriref.Resolve` composes each `xml:base` value with the base in
scope, and each `schemaLocation` with the base that results, both after
white space is collapsed ([I-033](#i-033--whitespace-normalization)). Each repair is
the rule of [RFC 3986](https://www.rfc-editor.org/rfc/rfc3986), whose
[Appendix D.2](https://www.rfc-editor.org/rfc/rfc3986#appendix-D.2) says its
algorithm was rewritten to "fix the following issues" of RFC 2396:

1. **A reference with an empty path keeps the base path.** A reference that
   has a query and no scheme, authority or path keeps the whole base path and
   takes its own query: `?y` against `http://a/b/c/d;p?q` is
   `http://a/b/c/d;p?y`. RFC 2396 step 6 merges it as a relative path, and
   its Appendix C.1 gives `http://a/b/c/?y`. RFC 3986 §5.2.2 sets
   `T.path = Base.path`, §5.4.1 gives `"?y" = "http://a/b/c/d;p?y"`, and D.2
   lists: "Restored the behavior of [RFC1808] where, if the reference contains
   an empty path and a defined query component, the target URI inherits the
   base URI's path component." The base path is whatever follows the scheme
   and authority, so the repair needs no hierarchy: `?new` against
   `urn:root?old` is `urn:root?new`, and `xml:base="?y"` in a schema with
   the local name `schemas/root.xsd` gives a custom resolver the base
   `schemas/root.xsd?y`.
2. **A slash joins a relative path to an authority whose path is empty.** `g`
   against `http://a` is `http://a/g`. RFC 2396 step 6a copies nothing from
   an empty base path, so steps 6b and 7 give `http://ag`, another authority.
   RFC 3986 §5.2.3 returns "a string consisting of "/" concatenated with the
   reference's path", and D.2 lists: "[RFC2396] section 5.2, step 6a, failed
   to account for a base URI with no path."
3. **A path without an authority does not begin with two slashes.** `y`
   against `file:/.//x` is `file:/.//y`. RFC 2396 step 6c removes the `./`
   and step 7 gives `file://y`, which reads `y` as an authority. The repair
   writes `/.` before such a path. RFC 3986 §3.3: "When authority is not
   present, the path cannot begin with two slash characters ("//")."
4. **A relative path does not read as a scheme or an authority.** `0` against
   `x/../a:/` is `./a:/0`, and against `.///` it is `.///0`. RFC 2396 steps
   6c to 6f leave `a:/0`, which reads `a` as a scheme, and `//0`, which
   reads `0` as an authority. The repair writes `./` before such a path.
   RFC 3986 §4.2: "A path segment that contains a colon character (e.g.,
   "this:that") cannot be used as the first segment of a relative-path
   reference, as it would be mistaken for a scheme name. Such a segment must
   be preceded by a dot-segment (e.g., "./this:that") to make a relative-path
   reference." The case arises only against a base that is itself relative,
   which RFC 2396 §5.1 does not provide for: a source name may be a relative
   reference, and the same steps compose with it.
5. **A reference without a path or a query names the base in scope.** An
   `xml:base` that is empty or only a fragment leaves the base as it is, and
   an empty `schemaLocation` names the document at that base: under
   `xml:base="sub/types.xsd"`, `<xs:include schemaLocation=""/>` includes
   `sub/types.xsd`. RFC 2396 step 2 calls such a reference "a reference to
   the current document", which is the including document whatever
   `xml:base` is in scope. RFC 3986 §5.2.2 resolves it as it does any
   reference, to the base without its fragment; D.2 lists: "The
   determination is now based on comparison to the base URI after
   transforming a reference to absolute form, rather than on the format of
   the reference itself."
   [XML Base Second Edition §4.4](https://www.w3.org/TR/2009/REC-xmlbase-20090128/#same-document)
   says that `xml:base=""` "does not reset the base URI to that of the
   containing document".

D.2 has no entry for repairs 3 and 4. They keep a composed reference parsing
into the scheme and authority that steps 3 and 4 of RFC 2396 §5.2 say it
inherits from the base, which the RFC 2396 grammar already requires: a
`net_path` begins `//`, and a `rel_segment` holds no colon.

**What is not adopted.** RFC 3986 is not the composition algorithm, and
nothing else of it is taken:

- Dot segments are removed as RFC 2396 removes them. Excess `..` segments
  stay, so `../../../g` is `http://a/../g` where RFC 3986 gives
  `http://a/g`, and the path of an absolute-path, network-path or
  scheme-bearing reference is not normalised, so `/./g` is `http://a/./g`.
  Both are the RFC 2396 Appendix C.2 results.
- A reference that repeats the scheme of its base stays absolute: `http:g`
  is `http:g`, the result both RFCs give a validating parser, not the
  backwards-compatible `http://a/b/c/g`.
- The grammar of a reference stays RFC 2396 as amended by RFC 2732
  ([I-051](#i-051--a-bare-empty-authority-is-an-anyuri)).
- [XML Base erratum E04](https://www.w3.org/2001/06/xmlbase-errata) is a
  proposal of 2006, not an approved erratum. Repair 5 agrees with its
  clarification of `xml:base=""` and `xml:base="#frag"`; its switch of the
  reference definition to RFC 3986 and its redescription of the attribute
  value are not adopted, and neither is XML Base Second Edition (2009), which
  made them.

**Opaque bases.** A base such as `urn:root` has no hierarchy. Repairs 1 and
5 apply to it, since neither reads one. A reference with a non-empty relative
path cannot be composed with it:
[RFC 2396 §5](https://www.rfc-editor.org/rfc/rfc2396#section-5) says
"documents can only make use of relative URI when their base URI fits within
the `<hier_part>` syntax". A custom resolver then receives an empty base, and
the built-in backend finds the location unavailable
([I-053](#i-053--a-reference-the-built-in-backend-cannot-represent-is-an-unavailable-hint)).
A network-path or absolute-path reference composes by steps 4, 5 and 7, which
read no base path: `//example.test/a` against `urn:root` is
`urn://example.test/a`.

**Local files.** Beside a source named by a local path the built-in backend
composes a reference as it does beside the file URI of that path, so a
location names one file however the including document was named. Step 6
reads the reference as it is spelled, in which a segment may be empty or hold
an escape: step 6e removes every `<segment>/../` whose `<segment>` "is a
complete path segment not equal to ".."". `a//../b.xsd` is therefore `a/b.xsd`, and `a%2Fb/../b.xsd` and `%00/../b.xsd` are `b.xsd`,
a path that keeps no escaped `/` or NUL and names a file
([I-053](#i-053--a-reference-the-built-in-backend-cannot-represent-is-an-unavailable-hint)
covers a path that keeps one). An escape of `.` spells a dot segment, as
RFC 2396 §2.3 has it: "Unreserved characters can be escaped without changing
the semantics of the URI". The dot segments a reference spells are removed
first, as step 6 reads it, and then the ones its escapes spell, by the same
steps: `a/%2e%2e/../b.xsd` is `a/b.xsd`, `a//%2e%2e/b.xsd` is
`a/b.xsd` as `a//../b.xsd` is, and `absent/%2e%2e/b.xsd` is `b.xsd`
whether or not a directory named `absent` exists. An `xml:base` beside such a source leaves the
base it leaves beside the file URI, whatever it holds: step 6a copies "all
but the last segment of the base URI's path component", so a query of the
base is not copied and the escapes of its path stay for step 6e to read. Under
`xml:base="d/a//../?q"` the location `b.xsd` is therefore `d/a/b.xsd`,
and under `xml:base="x%2Fy/"` the location `../b.xsd` is `b.xsd`. An
empty segment that the base keeps is a segment like any other, which a parent
segment of the location removes: under `xml:base="d/a//?q"` step 6a copies
`d/a//`, and the location `../b.xsd` is `d/a/b.xsd`.

**Why these repairs.** Walking the
[processor tie-break](#processor-tie-break):

- The specification text does not decide. Structures says nothing on how a
  `schemaLocation` is resolved: it does not mention RFC 2396, a base URI or
  `xml:base`.
  [XML Base 2001 §3](https://www.w3.org/TR/2001/REC-xmlbase-20010627/#syntax)
  reads an `xml:base` value "as a URI Reference as defined in RFC 2396", and
  RFC 2396 §5.2 presents its steps as "an example algorithm". Applied as
  written they give `http://ag` (repair 2) and `file://y` (repair 3), so the
  steps are not the rule as they stand, and the text does not say which other
  results are defects.
- No adopted correction covers it, and no accepted W3C test-suite expectation
  turns on it: no `schemaLocation` in the suite holds a query, and no schema
  document of the suite carries an `xml:base`.
- The measured processors disagree on repair 1, so Xerces-J decides it, and
  .NET and libxml2 agree with it. Xerces-J also applies repair 2. On repair 5
  only libxml2 has a result, as the others do not apply `xml:base` to a schema
  document; libxml2 alone is weak evidence.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- **A query-only `schemaLocation`.** `main.xsd` holds
  `<xs:include schemaLocation="?v=2"/>` and
  `<xs:element name="root" type="T"/>`; beside it a file named
  `main.xsd?v=2` defines `T` with the enumeration value `keeps-path`, and a
  file named `?v=2` defines it with `drops-segment`. .NET keeps the base
  path: it reads `main.xsd` again and reports "The global element 'root' has
  already been declared". libxml2 keeps the base path: it loads the file named
  `main.xsd?v=2` and accepts `<root>keeps-path</root>`. xmlschema joins a
  location onto the directory of the including document, loads the file named
  `?v=2` and accepts `<root>drops-segment</root>`. The Xerces-J adapter
  reports the reference blocked, because its closure check resolves the
  location with `java.net.URL`, which names the directory. Measured by a
  diagnostic probe without that check, Xerces-J keeps the base path: it reads
  `main.xsd` again under the name `main.xsd?v=2` and reports
  sch-props-correct.2 for `root`.
- **Xerces-J `XMLEntityManager.expandSystemId`**, the function that resolves
  a location, by the same probe: `?y` against `http://a/b/c/d;p?q` is
  `http://a/b/c/d;p?y`, `?y` against `http://a` is `http://a?y`, `?new`
  against `urn:root?old` is `urn:root?new`, and `g` against `http://a` is
  `http://a/g`. It keeps `http://a/../g` and `http://a/./g` as RFC 2396
  Appendix C.2 gives them. It does not apply repair 3 (`file://y`), and it
  composes a relative path with an opaque base (`child` against `urn:root`
  is `urn:child`).
- **`xml:base` on a schema document.** Xerces-J, .NET and xmlschema do not
  apply it: with `xml:base="sub/"` on the `schema` element or on the
  `include`, each resolves `schemaLocation="types.xsd"` beside the including
  document. libxml2 applies it, keeps the base path under a query-only
  `xml:base` (with `xml:base="?v=2"` in scope an empty `schemaLocation`
  loads the file named `main.xsd?v=2`), and behaves as repair 5 says.

- **Dot segments of a relative location.** For `a%2Fb/../b.xsd` Xerces-J
  and .NET load `b.xsd`; libxml2 and xmlschema decode the escape before they
  remove the dot segments and look for `a/b.xsd`, which their adapters
  report blocked. For `%00/../b.xsd` Xerces-J, .NET and xmlschema load
  `b.xsd`; libxml2 rejects the schema with "I/O error : Is a directory". For
  `a//../b.xsd` Xerces-J and .NET load `a/b.xsd`; libxml2 and xmlschema
  drop the empty segment first and load the sibling `b.xsd`, so they accept
  a value only its type admits. Cases:
  `project/composition/include-location-escaped-separator-removed`,
  `project/composition/include-location-escaped-nul-removed` and
  `project/composition/include-location-empty-segment-parent`.
  `project/composition/include-xml-base-escaped-separator-removed` puts
  such a location under an `xml:base` that holds an escaped `/` its own
  parent segment removes; no processor measures it, as only libxml2 applies
  the `xml:base` and it decodes the escape first.
- **Escaped dot segments of a relative location.** All four load the sibling
  `b.xsd` for `sub/%2e%2e/%2E/b.xsd` beside a directory `sub`
  (`project/composition/include-location-escaped-dot-segments`). For
  `absent/%2e%2e/b.xsd`, beside no directory `absent`, .NET, libxml2 and
  xmlschema load `b.xsd`; Xerces-J reports that it could not find the
  document and rejects the schema
  (`project/composition/include-location-escaped-parent-segment-of-absent-directory`).
  For `a/%2e%2e/../b.xsd` Xerces-J and .NET load `a/b.xsd`; libxml2 and
  xmlschema decode the escape before they remove the dot segments and load
  the `b.xsd` above the including document
  (`project/composition/include-location-escaped-parent-segment-after-spelled`).
  For `a//%2e%2e/b.xsd` only .NET loads `a/b.xsd`; Xerces-J, libxml2 and
  xmlschema load the sibling `b.xsd`, so they accept a value only its type
  admits
  (`project/composition/include-location-escaped-parent-segment-after-empty`).
  The record does not follow the three there. libxml2 and xmlschema drop the
  empty segment, as they do for `a//../b.xsd`, where Xerces-J keeps it. The
  results of Xerces-J are those of a processor that removes the dot segments
  a location spells and leaves the ones its escapes spell to the file system,
  where they depend on which directories exist: no rule over the text of a
  location gives all three of them.
- **A location under an `xml:base` that is no local file.** The adapters of
  Xerces-J, .NET and xmlschema report each of these locations blocked, as
  none of the three applies the `xml:base`. libxml2 applies it and reads no
  query of the base into the location. For `b.xsd` under
  `xml:base="d/e/%2e%2e/?q"` it loads `d/b.xsd`
  (`project/composition/include-xml-base-query-escaped-parent-segment`). For
  `b.xsd` under `xml:base="d/a//../?q"` it drops the empty segment first
  and loads `d/b.xsd`, so it accepts a value only that type admits
  (`project/composition/include-xml-base-query-empty-segment-parent`). For
  `../b.xsd` under `xml:base="d/a//?q"` it drops the empty segment too and
  loads `d/b.xsd`, with the same result
  (`project/composition/include-xml-base-query-empty-segment-kept`). For
  `../b.xsd` under `xml:base="x%2Fy/"` it decodes the escape first and
  loads `x/b.xsd`, with the same result
  (`project/composition/include-xml-base-escaped-separator-left`).

The corpus holds repair 5 where its harness can:
`project/composition/xml-base-same-document/empty-base` and
`project/composition/xml-base-same-document/fragment-base`. The measurement
tool rejects the xmlschema row for an empty `schemaLocation`, whose message
spells the location `file://.`, so that half of repair 5 has no corpus case;
`TestQueryOnlyXMLBaseKeepsTheBasePathInTheGenericIdentity` in
`internal/schema` holds it. Repairs 1 to 4 have no corpus witness. Corpus
sources are files, and the built-in backend represents no local path with a
query, so a query-only location is an unavailable hint under either reading
of repair 1; repairs 2 to 4 need a base the file backend never produces. The
table tests of `internal/uriref` hold all five: one checks every example of
RFC 2396 Appendix C.1 and C.2 and names the one example a repair changes.

An accepted W3C test-suite expectation that pins `http://a/b/c/?y`, or a
measurement in which Xerces-J and .NET apply `xml:base` to a schema document
and merge a query-only value at the last slash, would return repair 1 to the
Appendix C.1 result.

## I-059 — a g* value is its timezone-normalized starting instant

**Status:** the W3C text leaves gMonthDay and gDay equality across a day
boundary doubtful; the [processor tie-break](#processor-tie-break) settles it
by .NET, because Xerces-J has no result on the question. For gMonth,
gYearMonth and gYear the specification text settles every measured case.

[§3.2.12](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#gMonthDay)
orders two gMonthDay values "in an arbitrary leap year" by "the order relation
on their starting instants", and defines no separate equality;
[§3.2.13](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#gDay)
says the same of gDay "in an arbitrary month". A timezone can move a starting
instant to another calendar day: `--01-02+14:00` and `--01-01-10:00` both
start at January 1, 10:00Z, as do `---02+14:00` and `---01-10:00`. Whether
they are one value, or two values neither of which precedes the other, is
doubtful. A timezone moves the starting instant of a gMonth, gYearMonth or
gYear too, `2001+14:00` to 2000-12-31T10:00Z, but no spelling of another
month or year starts at the same instant: offsets span 28 hours and the
shortest of these units is 28 days. Their values, months and years starting
at distinct instants, are distinct by
[§3.2.14](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#gMonth),
[§3.2.10](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#gYearMonth)
and [§3.2.11](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#gYear),
and [§4.2.1](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#equal)'s
"equality is identity" makes an identical spelling equal.

A gMonthDay, gDay, gMonth, gYearMonth or gYear value is its starting instant,
normalized to UTC, together with whether it has a timezone; gMonthDay, gDay
and gMonth place it in the year 2000, and gDay in January. The calendar unit
of the spelling is not part of the value, and a value with a timezone never
equals one without ([I-046](#i-046--times-with-and-without-a-timezone) for
`time`). Cases, each with an element fixed at a +14:00 spelling and one
fixed at a `Z` spelling:

- `project/datatypes/temporal/gmonthday-element-fixed-equal-across-day`:
  `--01-01-10:00` equals a fixed `--01-02+14:00`, and `--01-01-09:00`,
  `--01-02+13:00`, `--01-01Z`, `--01-01` and `--01-02` do not;
  `--01-02+00:00` equals a fixed `--01-02Z`.
- `project/datatypes/temporal/gday-element-fixed-equal-across-day`:
  `---01-10:00` equals a fixed `---02+14:00`, and `---01-09:00`,
  `---02+13:00`, `---01Z`, `---01` and `---02` do not; `---02+00:00`
  equals a fixed `---02Z`.
- `project/datatypes/temporal/gmonth-element-fixed-across-month`: none of
  `--01-10:00`, `--02+13:00`, `--01Z`, `--01` and `--02` equals a fixed
  `--02+14:00`; `--02+00:00` equals a fixed `--02Z`.
- `project/datatypes/temporal/gyearmonth-element-fixed-across-month`: none
  of `2001-01-10:00`, `2001-02+13:00`, `2001-01Z`, `2001-01` and
  `2001-02` equals a fixed `2001-02+14:00`; `2001-02+00:00` equals a fixed
  `2001-02Z`.
- `project/datatypes/temporal/gyear-element-fixed-across-year`: none of
  `2000-10:00`, `2001+13:00`, `2000Z`, `2000` and `2001` equals a fixed
  `2001+14:00`; `2001+00:00` equals a fixed `2001Z`.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:
.NET and xmlschema give the project result in every case. Xerces-J reports
each fixed +14:00 value in its normalized calendar unit with the time of day
dropped: `--01-02+14:00` as `--01-01Z`, `---02+14:00` as `---01Z`,
`--02+14:00` as `--01Z`, `2001-02+14:00` as `2001-01Z` and `2001+14:00`
as `2000Z`. So in every case it rejects the identical spelling, accepts the
`Z` spelling of the previous unit, ten hours earlier, and rejects the -10:00
spelling of the previous unit; with a zero offset it gives the project result.
Its verdicts follow neither reading of the doubtful equality, and rejecting
the identical spelling contradicts §4.2.1, so the tie-break takes .NET for
gMonthDay and gDay, and the specification text decides gMonth, gYearMonth and
gYear against it. libxml2 compares element fixed values by spelling
([I-030](#i-030--value-constraints-compare-values)), so it rejects
`--01-01-10:00` and `---01-10:00`, and the +00:00 spelling against a fixed
`Z` spelling in every case.

## I-060 — XML namespace attributes on schema documents

**Status:** the schema for schemas and the schema of the XML namespace decide
the attributes of XSD elements, so the
[processor tie-break](#processor-tie-break) is not reached there; it decides
the attributes of annotation payload, where the text leaves lax assessment
optional.

The [schema for schemas](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#normative-schemaSchema)
imports the schema of the XML namespace, which declares `xml:lang` as an
`xs:language` and `xml:space` as an `NCName` enumeration of `default` and
`preserve`. `xs:schema` and `xs:documentation` declare `xml:lang` by
reference. Every element admits the other attributes of the namespace through
a lax `##other` attribute wildcard (`xs:openAttrs`, and the wildcards of
`xs:appinfo` and `xs:documentation`), and a lax
[wildcard](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#Wildcards)
validates an attribute whose declaration it finds. So on every XSD element of
a schema document an `xml:lang` that is not a language, after whitespace
collapse, and an `xml:space` other than `default` or `preserve`, after
whitespace collapse, are schema errors (`schema.invalid_attribute`), as
`xml:base` is read as a collapsed `anyURI` everywhere
([I-033](#i-033--whitespace-normalization)). An empty `xml:lang` is not a
language: the dated schema of the XML namespace types it as `xs:language`
(see the [empty `xml:lang` qualification](#remaining-source-integration-boundaries)).
That schema declares no `xml:id`, so the wildcard skips `xml:id` as it
skips any undeclared attribute of the namespace.

The content of `xs:appinfo` and `xs:documentation` is admitted by a lax
element wildcard, and a payload element has no declaration. Its attributes are
assessed only if the element is
[laxly assessed](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#cvc-assess-elt)
against the ur-type, which the text permits ("may be laxly assessed") and does
not require. The tie-break follows Xerces-J, which does not assess payload
attributes, so an `xml:lang` or `xml:space` on a payload element is not
checked.

Observed with Xerces-J 2.12.2, .NET 10.0.14, xmlschema 4.3.2 and libxml2 2.9.13:

- Xerces-J checks `xml:lang` only where the schema for schemas declares it,
  on `xs:schema` and `xs:documentation`, rejecting an empty value on
  `xs:schema`, and checks no `xml:space`.
- .NET checks `xml:lang` only on `xs:documentation`. Its XML reader rejects an
  `xml:space` other than `default` or `preserve` on any element, payload
  included, and with `xml:space="preserve"` it rejects the white space between
  the children of element-only content as text.
- xmlschema checks both attributes on every element, payload included, accepts
  an empty `xml:lang` under the later schema of the XML namespace, and rejects
  an `xml:id` that is not an `NCName` under the `xml:id` declaration that
  schema adds.
- libxml2 checks `xml:lang` only on `xs:documentation`, and only warns about
  an invalid `xml:space`.

Cases: `project/schema-syntax/xml-namespace-attributes/*`.

## I-061 — an IPv6 literal ends in a group

**Status:** decided by the specification text, the first rank of the
[processor tie-break](#processor-tie-break).

The [anyURI](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#anyURI)
lexical space follows RFC 2396 as amended by
[RFC 2732](https://www.rfc-editor.org/rfc/rfc2732#section-3), whose
`IPv6reference` brackets an `IPv6address` "as defined in RFC 2373". The
[RFC 2373 Appendix B](https://www.rfc-editor.org/rfc/rfc2373#appendix-B)
grammar separates groups by single colons and ends every group sequence in a
group (`hexseq = hex4 *( ":" hex4)`), so a colon before the closing bracket,
or before the first group, is outside the address: `http://[1:2:3:4:5:6:7:8:]/`,
`http://[1::2:]/`, `http://[::1.2.3.4:]/` and `http://[:1::2]/` are not
anyURI literals, while `http://[1::2]/` and `http://[::1.2.3.4]/` are.

Xerces-J 2.12.2 and .NET 10.0.14 reject the four literals and accept the
controls. xmlschema 4.3.2 and libxml2 2.9.13 accept all of them: neither
checks the IPv6 literal of an anyURI authority.

Cases: `project/datatypes/uri/ipv6-group-separators` (instances
`eight-groups`, `groups-after-compression` and `embedded-ipv4` valid;
`colon-after-eight-groups`, `colon-after-groups-after-compression`,
`colon-after-embedded-ipv4` and `colon-before-groups-before-compression`
invalid).

## I-062 — an embedded IPv4 part is four octets of one to three digits

**Status:** decided by the specification text, the first rank of the
[processor tie-break](#processor-tie-break).

An `IPv6address` of an anyURI authority may end in an IPv4 part
([I-061](#i-061--an-ipv6-literal-ends-in-a-group) gives the route from the
anyURI lexical space to RFC 2373). Each of its four dot-separated parts is
one to three decimal digits whose value is at most 255, and a part may have
leading zeros: `http://[::255.1.1.1]/` and `http://[::001.01.1.1]/` are
anyURI literals, while `http://[::256.1.1.1]/`, `http://[::999.1.1.1]/`,
`http://[::1000.1.1.1]/` and `http://[::0001.1.1.1]/` are not.

[RFC 2373 §2.2](https://www.rfc-editor.org/rfc/rfc2373#section-2.2) defines
the form `x:x:x:x:x:x:d.d.d.d`, where "the 'd's are the decimal values of
the four low-order 8-bit pieces of the address (standard IPv4
representation)". An 8-bit piece has no decimal value above 255. The
[Appendix B](https://www.rfc-editor.org/rfc/rfc2373#appendix-B) grammar,
given "for reference purposes", writes each part as `1*3DIGIT`, which bounds
the digits but not the value; it does not widen the values §2.2 defines. Both
admit leading zeros: `001` is three digits whose decimal value is 1. The
dec-octet rule of RFC 3986, which forbids them, is not part of the anyURI
grammar ([I-058](#i-058--uri-composition-is-rfc-2396-section-52-with-a-closed-list-of-repairs)).

An unbracketed dotted host is outside this rule. RFC 2396 §3.2.2 writes its
`IPv4address` as `1*digit "." 1*digit "." 1*digit "." 1*digit`, and
`authority = server | reg_name` admits any string of digits and dots as a
`reg_name`, so `http://256.1.1.1/` and `http://1000.1.1.1/` are anyURI
literals.

Xerces-J 2.12.2 agrees on every instance. .NET 10.0.14 agrees except that
it rejects an embedded part with a leading zero (`01`, `001`). xmlschema
4.3.2 and libxml2 2.9.13 accept every instance: neither checks the IPv6
literal of an anyURI authority. All four accept the unbracketed hosts.

Cases: `project/datatypes/uri/ipv6-embedded-ipv4-octets` (instances
`octet-255`, `last-octet-255`, `octet-leading-zero`,
`octet-three-digits-leading-zeros`, `host-octet-256` and
`host-octet-four-digits` valid; `octet-256`, `last-octet-256`,
`octet-999`, `octet-four-digits` and `octet-four-digits-leading-zeros`
invalid).
