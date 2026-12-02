# XSD 1.0 source authority

The baseline is the English **28 October 2004 Second Edition**, read with
approved Second Edition errata and the selected corrections below. Read the
published W3C pages; no source copies are bundled.

## Editions and approved corrections

| Source | Authority |
| --- | --- |
| [Primer](https://www.w3.org/TR/2004/REC-xmlschema-0-20041028/primer.html) | Explanatory throughout, including appendices. |
| [Structures](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html) and [Datatypes](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html) | Normative language definitions, subject to their explicitly non-normative labels. |
| [First Edition errata](https://www.w3.org/2001/05/xmlschema-errata.html) | Already incorporated into the final Second Edition, including corrections added after the March 2004 proposed edition. Do not apply twice. |
| [Second Edition errata](https://www.w3.org/2004/03/xmlschema-errata.html) | Revision 1.2, 19 August 2010, contains only E1-56 and no Part 0/Part 2 entries. Apply the [corrected reading](corrected-reading.md). |

The English published text is normative. Visible-change HTML compares 2001
with 2004 and does not incorporate E1-56.
[Bug 6836](https://www.w3.org/Bugs/Public/show_bug.cgi?id=6836)
records E1-56 approval with modifications on 9 July 2010 and publication on
19 August. Earlier proposals, issue closure and XSD 1.1 changes are not automatically
approved XSD 1.0 amendments. Deliberate library adoptions are listed below.

## Selected corrections

A later specification can clarify an XSD 1.0 defect without requiring XSD 1.1
support. Adopt such a correction individually when primary evidence establishes
its relevance to 1.0, its behavior fits the library's contracts, and opposing
corpus witnesses can distinguish the change. Record its scope here and in the
owning interpretation; do not import surrounding 1.1 features or infer authority
from validator agreement alone.

| Correction | Deliberately adopted behavior | Owner |
| --- | --- | --- |
| W3C [1890](https://www.w3.org/Bugs/Public/show_bug.cgi?id=1890), with [4363](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4363), both classified 1.0/1.1 | XSD/XSI namespace references need no import; component kind, existence and source authority still apply. | [I-006](INTERPRETATIONS.md#i-006--xsdxsi-schema-references) |
| W3C [4363](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4363), June 2007 resolution | XSI defaults/fixed values supply no absent attributes. Construction checks, physical intrinsic assessment and required presence remain independent. | [I-007](INTERPRETATIONS.md#i-007--xsi-attribute-uses-and-psvi-contributions) |
| W3C [4299](https://www.w3.org/Bugs/Public/show_bug.cgi?id=4299#c2), classified 1.0/1.1, March 2007 resolution | Physical `xsi:type` must resolve to a type even on an undeclared laxly assessed element. Skip remains unassessed; lookup uses compiled components only. | [I-014](INTERPRETATIONS.md#i-014--xsitype-under-element-wildcards) |
| W3C [1937](https://www.w3.org/Bugs/Public/show_bug.cgi?id=1937), 1.1-only resolution | Exclude skipped selector and field nodes from identity assessment; retain assessed-key completeness and lax/recovery distinctions. | [I-002](INTERPRETATIONS.md#i-002--fields-inside-a-skipped-subtree) |
| W3C [10236](https://www.w3.org/Bugs/Public/show_bug.cgi?id=10236) | Complex types with simple content supply typed identity fields. | [I-001](INTERPRETATIONS.md#i-001--complex-types-with-simple-content-as-identity-fields) |
| W3C [2219](https://www.w3.org/Bugs/Public/show_bug.cgi?id=2219) | Nilled simple/simple-content fields are selected nodes without tuple values; retain nillable-declaration key exclusion. | [I-003](INTERPRETATIONS.md#i-003--nilled-field-values) |
| W3C [R-240](https://www.w3.org/2001/05/xmlschema-rec-comments.html#pfiNSRecurseCheckCardinality) | Zero the wildcard minimum only for immediate-member comparisons; keep original aggregate constraints. | [I-004](INTERPRETATIONS.md#i-004--published-member-minimum-rule) |
| W3C [R-122](https://www.w3.org/2001/05/xmlschema-rec-comments.html#pfiSubGrpRestrict) | Waive generated substitution-choice order on either operand; keep explicit sibling boundaries. | [I-005](INTERPRETATIONS.md#i-005--implicit-substitution-choice-order) |
| Later [attribute-use validity](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cvc-au) | Compare ordinary fixed attributes by typed value after lexical/facet validation. | [I-009](INTERPRETATIONS.md#i-009--fixed-attribute-use-values) |
| Later [simple derivation](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cos-st-derived-ok), identified as a 1.0 error in §G.1.8 | Preserve effective restricted-union facets in nested construction and forbid member-type substitution that bypasses them. | [I-010](INTERPRETATIONS.md#i-010--restricted-unions-retain-their-constraints) |
| [F&O regex correction note](https://www.w3.org/TR/2017/REC-xpath-functions-31-20170321/#regex-syntax) | Treat braces/bar consistently as metacharacters, retaining XSD literal `^`/`$`. | [I-011](INTERPRETATIONS.md#i-011--regex-metacharacter-grammar) |
| Later Structures [§G.1.10](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#changes) | An absent optional attribute reference whose use has no local override uses its global declaration's effective constraint. Explicit empty overrides and required presence are separate controls; XSI still supplies no absent values, and added PSVI metadata has its own observation limits. Already implemented. | This row |
| Later [`src-resolve`](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#src-resolve) | Keyrefs resolve to key/unique components. Already implemented. | [IDS-Q001](INTERPRETATIONS.md#ids-q001) |
| Later [include semantics](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/structures.html#compound-schema), §4.2.3 | Includes naming one resolved location are one document; distinct locations are distinct documents even with identical bytes. | [I-019](INTERPRETATIONS.md#i-019--schema-document-identity-is-the-resolved-location) |
| Later [Element Declarations Consistent](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cos-element-consistent), with the 1.0 schema for schemas | EDC compares distinct element declarations; one declaration reached through several particles, groups, extensions or substitution heads counts once. Other 1.1 EDC clauses are not adopted. | [I-026](INTERPRETATIONS.md#i-026--element-declarations-consistent-counts-declarations) |
| Later [minExclusive](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#minExclusive-valid-restriction) clause 3 | Repair the garbled 1.0 [minExclusive valid restriction](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.html#minExclusive-valid-restriction) clause 2 ("is greater the") as "greater than or equal to": a derived `minExclusive` equal to the base `maxInclusive` is an error, as every other opposite-bound clause with an exclusive operand already says. | [I-038](INTERPRETATIONS.md#i-038--restriction-steps-read-the-bases-effective-facets) |
| Later [Simple Default Valid](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#cos-valid-simple-default) | A default or fixed value is valid when its lexical form is valid for the type and maps to its value, at element declarations, attribute declarations and attribute uses; no canonical-form check, which 1.0 cannot apply to types without a canonical representation. | [DCS-Q001](INTERPRETATIONS.md#dcs-q001) |
| Later [list identity](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#identity), Datatypes §2.2.1, with the list rule of [§2.2.2](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#equality) | Identity-constraint equality of lists: two lists are equal when they have the same length and their items are pairwise equal, so there is one empty list whatever the item types. The §2.2.2 identification of a one-item list with an atomic value is not adopted. | [I-017](INTERPRETATIONS.md#i-017--list-identity-and-equality) |
| Later [double value space](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#double) | Corrected binary64 integer-exponent limits. Already implemented. | [Floating-point scope](#floating-point-source-versions) |

These are explicit library corrections to the pinned baseline, separately
from published Second Edition errata. Several use final 2012 text; R-122/R-240
select bounded historical repairs rather than the surrounding 1.1 algorithms.
Each adoption needs a source-backed rule, a bounded implementation and an
opposing witness; validator agreement alone supplies none of those. None
selects declarations by namespace URL or enables HTTP loading, implicit
XML/XLink declarations or other XSD 1.1 features. Explicit source closure,
builtin component authority, source limits and instance-hint nonloading remain
binding.

## XSD 1.1 change-list dispositions

The families of the final
[Structures](https://www.w3.org/TR/2012/REC-xmlschema11-1-20120405/#changes) and
[Datatypes](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/datatypes.html#changes)
change lists are screening categories, not a blanket adoption of their
contents. Editorial clarifications may confirm existing behavior; new language
facilities and deliberate semantic changes need independent authorization and
implementation. An unobservable PSVI property is not proven by an
instance-validity result.

| Change-list family | Disposition |
| --- | --- |
| Structures G.1.1 dependencies | Keep XML 1.0. No automatic XPath tokenization, Unicode, URI or referenced-edition upgrade, except name characters, which follow the XML 1.0 Fifth Edition ([I-020](INTERPRETATIONS.md#i-020--xml-name-characters-follow-the-fifth-edition)). |
| G.1.2 schema versions | Exclude conditional inclusion and version-selection facilities. |
| G.1.3 content models | Exclude relaxed UPA, expanded all groups and new wildcard facilities. |
| G.1.4 assertions | Exclude assertions and XPath expression facilities. |
| G.1.5 complex derivation | Keep the 1.0 structural algorithm; select only bounded R-122/R-240 repairs. Identity constraints added to local elements in a restriction remain errors ([I-028](INTERPRETATIONS.md#i-028--content-model-checks)). |
| G.1.6 complex types | No blanket mixed-content or consistency-rule relaxation; Element Declarations Consistent counts distinct declarations per [I-026](INTERPRETATIONS.md#i-026--element-declarations-consistent-counts-declarations). |
| G.1.7 ID-related types | Select recursive ID/IDREF carriage from [10662](https://www.w3.org/Bugs/Public/show_bug.cgi?id=10662) ([I-016](INTERPRETATIONS.md#i-016--recursive-id-ness)) at schema and run time; retain the 1.0 ID default, single-ID-attribute and DTD boundaries. IDREF rules on attribute default values follow accepted W3C `idZ012`: an attribute supplied by a default or fixed value binds its IDREF values ([I-016](INTERPRETATIONS.md#i-016--recursive-id-ness)). Full ENTITY adoption is excluded ([ENTITY member selection](INTERPRETATIONS.md#datatype-and-observation-qualifications)). |
| G.1.8 simple types | Select union integrity and typed constraints; exclude new primitive/universal types and assertions. |
| G.1.9 elements | No type alternatives, abstract-type or other blanket element-policy adoption. |
| G.1.10 attributes | Select effective constraint fallback and existing XSI corrections; exclude inheritable attributes. |
| G.1.11 component model | No requirement to expose new component/property APIs. |
| G.1.12 assessment | Select skip identity processing and physical `xsi:type` resolution (4299); no broader declaration/type fallback policy. |
| G.1.13 PSVI | Preserve existing observation limits; add no PSVI export surface. |
| G.1.14 conformance | No XSD 1.1 conformance claim or automatic error-classification replacement. |
| G.1.15 composition | Retain selected import exception; select §4.2.3 include document identity; exclude override and dynamic network acquisition. |
| G.1.16 miscellaneous | Require individual evidence; no general adoption. |
| G.1.17 clarifications | Select simple-content identity fields and the individually recorded corrections. |
| Datatypes I.1 facets/types | Keep applicable clarifications separate from new assertions/types. |
| I.2 numeric | Correct binary64 bounds ([floating-point scope](#floating-point-source-versions)); retain unsigned signed aliases and existing 1.0 NaN equality, which the 1.1 NaN regression fix [9196](https://www.w3.org/Bugs/Public/show_bug.cgi?id=9196) does not replace. Exclude `+INF` and changed value models. |
| I.3 temporal | Do not import year zero, timezone-retention or changed temporal ordering. Existing lexical/arithmetic qualifications remain in the interpretation records. |
| I.4 other | Select union/regex repairs; preserve NOTATION checks. No new datatypes or automatic dependency upgrade. |

## Appendix scope

| Part | Publication labels |
| --- | --- |
| Primer | All appendices are non-normative. |
| Structures | A Schema for Schemas; B References; C Outcome Tabulations; D Required Information Set Items and Properties are explicitly normative. E–J are explicitly non-normative. |
| Datatypes | A Schema for Datatype Definitions is explicitly normative; B DTD, G Glossary and I Acknowledgements are explicitly non-normative. C Datatypes and Facets, D ISO 8601 Formats, E Duration Arithmetic and F Regular Expressions have no non-normative label. H separates normative and non-normative references. |

Structures §§3.14.1–3.14.2 are non-normative; Part 2 owns simple-type definitions
and their XML representation. Structures §1.3 gives Appendix A and Schema
Representation Constraints precedence over conflicting representation
illustrations. Appendix A syntax is normative; its documentation prose is not.
Notes and examples do not acquire normative force from their surrounding section.

Dated appendix bodies and independently distributed schemas differ. The
[dated Part 2 appendix](https://www.w3.org/TR/2004/REC-xmlschema-2-20041028/datatypes.xsd.txt)
identifies revision 1.4 (29 May 2004), while the undated
[XMLSchema.xsd](https://www.w3.org/2001/XMLSchema.xsd) incorporates revision
1.3 (23 January 2004). The `.xsd.txt` bodies contain display wrappers; executable
extraction is a transformation. The undated [xml.xsd](https://www.w3.org/2001/xml.xsd)
was changed in 2009; it does not establish the declaration selected by a 2004
import. Undated URLs cannot silently replace dated authority.

### Attribute declarations in other vocabularies

Structures [§3.2.7](https://www.w3.org/TR/2004/REC-xmlschema-1-20041028/structures.html#no-xsi)
defines the four XSI built-in attribute declarations. XML's predefined prefix
does not define an XSD component set or select a version of `xml.xsd`. XLink
attribute declarations likewise come from the supplied schema, rather than the
namespace URI or XSD's reference to XLink 1.0 URI escaping.

For imported XML/XLink attributes, use the supplied declaration and the ordinary
Structures attribute, import and QName-resolution rules. A custom declaration
can expose precedence defects without importing an entire vocabulary schema.
Such a project fixture is not a copy of W3C `xml.xsd` or `xlink.xsd` and must
identify its own purpose and source clauses. XML language/space semantics and
schema-document syntax remain separate from XSD declaration selection. In
particular, accepting an arbitrary `xml:lang` string is not an independent
XML-conformance oracle.

The 2009 `xml.xsd` permits empty `xml:lang`; this does not determine
which XML declaration a 2004 schema used. Tests must supply the declaration whose
behavior they require. Missing imports do not authorize HTTP retrieval under
this library's explicit-source contract; see
[supplying the XML and XLink schemas](../../README.md#supply-the-xml-and-xlink-schemas).

## Referenced-standard boundaries

| Dependency | Edition and caveat |
| --- | --- |
| XML | Structures cites [XML 1.0 Second Edition, 6 October 2000](https://www.w3.org/TR/2000/REC-xml-20001006/). Datatypes labels Second Edition but links the [14 August draft](https://www.w3.org/TR/2000/WD-xml-2e-20000814/); preserve the discrepancy. Exception: name characters follow the [Fifth Edition](https://www.w3.org/TR/2008/REC-xml-20081126/) ([I-020](INTERPRETATIONS.md#i-020--xml-name-characters-follow-the-fifth-edition)). |
| Namespaces, Infoset, XPath | [Namespaces 1999](https://www.w3.org/TR/1999/REC-xml-names-19990114/), [Infoset 16 March 2001 draft](https://www.w3.org/TR/2001/WD-xml-infoset-20010316/) and [XPath 1.0](https://www.w3.org/TR/1999/REC-xpath-19991116/), with XSD's restricted selector/field syntax. Later editions and full XPath are not implied. |
| URI references | [RFC 2396](https://www.rfc-editor.org/rfc/rfc2396), [RFC 2732](https://www.rfc-editor.org/rfc/rfc2732), [XLink 1.0 §5.4 escaping](https://www.w3.org/TR/2001/REC-xlink-20010627/#link-locators) and [XML Base 2001](https://www.w3.org/TR/2001/REC-xmlbase-20010627/). No automatic RFC 3986 replacement, absolutization, URI normalization or network-equivalence oracle. Exception: composing a reference with a base applies five RFC 3986 repairs ([I-058](INTERPRETATIONS.md#i-058--uri-composition-is-rfc-2396-section-52-with-a-closed-list-of-repairs)). |
| Language and binary | [RFC 3066, January 2001](https://www.rfc-editor.org/rfc/rfc3066) is invoked by language despite its bibliography's printed 1995 date; [RFC 1766](https://www.rfc-editor.org/rfc/rfc1766) also remains listed. XSD owns its lexical pattern and string equality; no modern registry policy follows. [RFC 2045](https://www.rfc-editor.org/rfc/rfc2045) does not override XSD's tighter base64 grammar. |
| Unicode | [UCD 3.1.0](https://www.unicode.org/Public/3.1-Update/UnicodeCharacterDatabase-3.1.0.html), subject to publication-time support and encouraged future support. State the dataset/version before scoring changed assignments or later blocks; XML name rules are a separate boundary. Category escapes use Unicode 17.0.0 and `\d` the Unicode 3.1 `Nd` set ([I-054](INTERPRETATIONS.md#i-054--category-escapes-use-unicode-1700-and-d-and-w-keep-the-characters-the-w3c-suite-pins)). |
| Background | [Requirements 1999 Note](https://www.w3.org/TR/1999/NOTE-xml-schema-req-19990215) and [XPointer January 2001 draft](https://www.w3.org/TR/2001/WD-xptr-20010108/) do not add unadopted features or arbitrary XPointer evaluation. ISO 8601 is non-normative bibliography; XSD's explicit lexical rules and deviations govern. |

The [XML 1.1 interoperability Note](https://www.w3.org/TR/2005/NOTE-xml11schema10-20050511/),
[Unicode block-name Note](https://www.w3.org/TR/2011/NOTE-xsd-unicode-blocknames-20110609/)
and [precisionDecimal Note](https://www.w3.org/TR/2011/NOTE-xsd-precisionDecimal-20110609/)
are not additional XSD 1.0 errata. They do not change this library's XML 1.0
contract, silently update its regex baseline or add a built-in precisionDecimal.

### Floating-point source versions

The [IEEE 754-1985 technical text](https://ieeemilestones.ethw.org/File:Ieee754-1985.pdf)
declares reformatting and spelling/punctuation corrections; it is not an
original-publication facsimile. The [8 October 2002 interpretation](https://standards.ieee.org/wp-content/uploads/import/documents/interpretations/754-1985_interp.pdf)
concerns division by zero and is not an XSD amendment. Oregon's
[CIS-TR-90-01](https://scholarsbank.uoregon.edu/bitstreams/ba79372c-1283-483a-9915-24e45d1417dd/download)
(5 June 1990) is an author-corrected Clinger report, not the identical ACM
proceedings artifact: its final notes add a positive-error premise to Corollary
3, change Theorem 5's precision premise from four to five and clarify destination
arithmetic. Section 8 leaves bounded overflow/underflow policy to the number system.

Datatypes §3.2.5 prints double integer-exponent limits **−1075…970**; IEEE's
precision 53 and Emin −1022/Emax 1023 yield **−1074…971**. The library
explicitly adopts those corrected extrema, as in the later
[double value space](https://www.w3.org/TR/2012/REC-xmlschema11-2-20120405/#double),
without adopting a blanket overflow policy or new lexical forms; corpus cases
retain that source qualification. This does not settle every
overflow threshold. IEEE nearest rounding with default
non-trapping overflow has a conditional float threshold `2^128−2^103`; that
condition does not establish an unqualified XSD infinity-mapping oracle.
Ordinary source-supported midpoint rounding remains distinct. Decimal requires
at least 18 digits; distinguish documented precision/resource refusals from
lexical/value-space invalidity. Do not derive decimal or temporal precision
expectations from host floating-point rounding.

### Indirect IPv6 syntax dependency

RFC 2732 delegates address syntax to [RFC 2373](https://www.rfc-editor.org/rfc/rfc2373).
Its §2.2 mixed-address example `::13.1.68.3` conflicts with Appendix B's
optional-colon ABNF; the unbounded hexadecimal sequence also fails to encode
the eight-piece limit alone. [Erratum 455](https://www.rfc-editor.org/errata/eid455)
is verified and fixes only a bibliography number.
[Erratum 456](https://www.rfc-editor.org/errata/eid456), proposing grammar repair,
is rejected. Preserve the disagreement; obsolescence does not substitute
RFC 3513/4291 or turn the rejected proposal into an approved patch.

## Use of these notes

[Interpretations](INTERPRETATIONS.md) distinguish published rules, WG intent,
XSD 1.1 changes and unresolved source integration. Processor output and corpus
expectations cannot settle those boundaries. PSVI/component-output limitations
are observation limits, and product exclusions are separate from source conflicts.
These notes are independent implementation commentary under the accompanying
[attribution](NOTICE.md), not a patched W3C publication or a second expectation registry.
