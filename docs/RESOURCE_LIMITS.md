# Resource limits

Defaults bound schema compilation and document validation: per-value limits
cap one value, and aggregate pattern-work limits cap a whole document or
compilation. Set only the limits
you need to change. Zero selects the default except where stated below. A
negative signed limit is an error of the option, reported as `schema.option`
by compilation and `validation.option` by validation before anything is read;
`schema.limit` and `validation.limit` mean a limit was reached.

XML source positions use Go `int` values. A single XML document can contain
at most `math.MaxInt - 1` bytes even when the configured byte limit is larger.
The next byte would risk overflowing a one-based line or column. Crossing this
bound reports a source position limit.

## Compilation

Use `CompileWithOptions` instead of `Compile`. This helper requires the
`github.com/jacoelho/xsd` import:

```go
func compileWithLimits(schema []byte) (*xsd.Engine, error) {
	return xsd.CompileWithOptions(
		xsd.CompileOptions{MaxSchemaSourceBytes: 8 << 20, MaxSchemaSources: 32},
		xsd.Bytes("schema.xsd", schema),
	)
}
```

| Option | Default | Meaning |
| --- | ---: | --- |
| `MaxSchemaDepth` | `256` | Max nested schema XML elements. |
| `MaxSchemaAttributes` | `256` | Max attributes on one schema XML element. |
| `MaxSchemaTokenBytes` | `4 MiB` | Max bytes the schema XML reader holds for one token (names, attribute values, text payload, construction scratch), measured lexically. The reader holds no comment text and, of a processing instruction, only its target name, so their length counts against `MaxSchemaSourceBytes` and not against this limit. It also bounds the attribute records of one start tag, at 176 bytes each: an element with more than 16 attributes and more than `MaxSchemaTokenBytes`/176 exceeds this limit, so a value below 45,056 bytes admits fewer attributes than the default `MaxSchemaAttributes`. It also scales literal evaluation work. |
| `MaxSchemaSourceBytes` | `64 MiB` | Max bytes read from each schema source. |
| `MaxSchemaSources` | `1024` | Max explicit source descriptors, and, separately, max distinct schema documents loaded (explicit and resolver-loaded together). An unavailable include/import target loads nothing and is not counted; the document that exceeds the count is opened and closed without being read. |
| `MaxSchemaTotalBytes` | `256 MiB` | Max aggregate bytes of schema sources presented to compilation. Each document is charged when first loaded. A file source is read once. Each distinct `xsd.Bytes` result is charged once regardless of presentation order or resolver context. Copies of one result share its charge, but each separate `xsd.Bytes` call is charged, so a resolver that calls it for every reference pays for every call. An opener source is reopened and charged on every reach. |
| `MaxSchemaReferences` | `16_384` | Max include/import references processed across the schema set. It also scales the reference text budget described below. |
| `MaxSchemaDependencySteps` | `1_000_000` | Max aggregate schema-graph expansion, target-context propagation, and component-dependency resolution work. Each particle appended to a content model, each attribute use and wildcard namespace admitted to a compiled set, each model record, each row, edge, `xs:all` term and name-index entry of a compiled content-model table, and each namespace that an attribute-wildcard intersection, union or restriction check looks up or merges costs one step; a compiled content model's record costs two. Comparing the fixed values of two attribute uses, where a restriction restates a use of its base or a use references a fixed declaration, costs one step for each 4 KiB of the shorter value's identity text, the measure of `MaxIdentityTupleBytes`, so a value under 4 KiB costs nothing; a use that restates the declaration its base references compares that value with itself and costs nothing whatever its length. Each time the compiler looks a namespace name up, to intern the name of a declaration, of a reference, of an identity XPath name test, of a wildcard namespace or of a namespace that a default, fixed or enumeration value names, or to check that the namespace of a reference is imported, costs one step for each 4 KiB of the namespace name, so a name under 4 KiB costs nothing: 20,000 references into a namespace with a 1 MiB name exceed the default. The walk that detaches the components no instance element reaches costs nothing: it reads each content model, attribute-use set and simple type at most once, and compilation already charged their particles under `MaxContentModelAnalysisSteps`, their uses under this limit and their base, list item and union members, so a group or attribute group that many types share is read once. The compiled tables are bounded per step below. A derived type's content model holds its base particle as one particle rather than a copy of the base particles. A derived type that declares no attribute, attribute group or attribute wildcard takes its base's attribute-use set and is charged nothing for it; a restriction of a base type with an attribute wildcard is the exception, because it does not inherit the wildcard. Any other derived type holds its own copy of the set and is charged for every use it inherits: a base type with 300 attributes extended by 4,000 types that each declare one attribute needs about 1.2 million steps and exceeds the default, and 4,000 extensions that declare none compile. An inherited use shares the value constraint of the use it copies, and nothing reads the text of a default or fixed value again for the copy, so the step is the whole cost of an inherited use whatever the length of its value or of its namespace name. An extension with nonempty effective content (Structures §3.4.2) compiles its own model. Analysis spends `MaxContentModelAnalysisSteps` and retained rows, edges and indexes spend `MaxSchemaDependencySteps`. For a base type with 300 optional elements of distinct names, 2,000 extensions that each add one new element exceed the default `MaxSchemaDependencySteps`. The same limit applies when each adds an empty `xs:choice`. An extension whose effective content is empty, such as one with no model group or an empty `xs:sequence` and not effectively mixed, reuses its base's content model, and 2,000 of them compile at the defaults. A union whose member type is a restriction of a union, with no facet on the way, takes the members of that union and costs one step for each restriction between the two. |
| `MaxSchemaTargetContexts` | `4_096` | Max distinct source/effective-target-namespace contexts, including primary and chameleon-derived contexts. |
| `MaxSchemaInstantiatedNodes` | `1_000_000` | Max aggregate schema node occurrences across effective target contexts. Every anonymous type definition is at least one node occurrence, so this limit also bounds the number of anonymous types. |
| `MaxSchemaNames` | `0` | Max interned schema names, including built-ins and each distinct namespace name of the QName and NOTATION values among the default, fixed and enumeration values. An anonymous type interns no name and is not counted. `0` means no explicit limit. The built-in components intern `56` names, so a positive value below `56` is rejected as `schema.option`. |
| `MaxFiniteOccurs` | `0` | Max accepted finite `maxOccurs`. `0` uses the runtime `uint32` cap. |
| `MaxContentModelStates` | `16_384` | Max DFA states per compiled content model. The content model of each complex type is compiled with its nested groups; a named model group that no complex type's content model reaches is not compiled and is not subject to this limit. It also caps the configurations of one DFA state, each a position of the model with its counter values: a state that would hold more configurations than this limit exceeds it, whatever the number of states. |
| `MaxContentModelAnalysisSteps` | `16_777_216` | Max content-model traversal, determinization, and ambiguity-analysis work. Comparing two wildcard namespace lists, for ambiguity or for a wildcard restriction, costs one step per namespace looked up. Comparing the fixed values of two element declarations, where a restriction replaces an element of its base, costs one step for each 4 KiB of the shorter value's identity text, the measure of `MaxIdentityTupleBytes`. |
| `MaxSubstitutionClosureEntries` | `1_000_000` | Max aggregate transitive substitution-group relationships. |
| `MaxSimpleUnionMemberEntries` | `1_000_000` | Max aggregate flattened members of simple union definitions. A restriction of a union shares the union's members and counts none, and a union that names several such restrictions as member types reads those members once. A schema holds a union's members in declared order for values, four bytes each, and the members of each distinct member set once more, ordered for the derivation check of an `xsi:type`, which then costs the logarithm of a union's members. To find the unions of one member set, compilation holds four more bytes for each member of each distinct set until it has placed the ordered lists. |
| `MaxSchemaPatternWork` | `536_870_912` | Max regular-expression matching work for one schema literal (enumeration, bound, fixed or default value), across all pattern facets, list items and union members. Same unit as `MaxInstancePatternWork`. Unsigned. |
| `MaxSchemaTotalPatternWork` | `8_589_934_592` | Max regular-expression matching work summed over every schema-literal evaluation of one compilation. Each facet literal and each fixed or default value is evaluated and charged once. Same unit. |
| `MaxSchemaPatternRetainedBytes` | `64 MiB` | Max estimated memory retained by compiled regular expressions, summed over the distinct pattern facets of one compilation. Identical pattern text is compiled and charged once. |
| `MaxSchemaPatternAnalysisSteps` | `268_435_456` | Max character-set and automaton-construction work spent compiling regular expressions, summed over the distinct pattern facets of one compilation. Identical pattern text is compiled and charged once. |

These limits apply to explicit sources and resolver-loaded includes/imports.
Finite `minOccurs` and `maxOccurs` values cannot exceed `4294967295`.
`MaxFiniteOccurs` can lower the finite `maxOccurs` cap;
`maxOccurs="unbounded"` is unaffected.

Composing references is charged to a reference text budget of
`MaxSchemaTotalBytes` plus 4,096 bytes for each reference
`MaxSchemaReferences` allows, 320 MiB at the defaults; exceeding it reports
`schema.limit` naming both options, located at the element whose `xml:base`
or `schemaLocation` was being composed. The loader composes the `xml:base` of
a `schema` element with the name of the source once for each resolver context
that reads the document, the `xml:base` of an include or import with that
result, and the `schemaLocation` with the base then in scope. Before each
composition it charges the bytes of the value and the bytes of the base the
value is applied to. Each counts in both of its spellings: the one a custom
resolver receives, and the one the built-in backends compose, in which XLink
escaping writes three bytes for each byte it encodes. The built-in spelling of
a base counts when the built-in backends compose the value with that base.
They compose a value that has a scheme with no base, and compose nothing with
a base they cannot represent, so neither counts it. A base beside a local
path that an `xml:base` gave a query, or an escaped `/` or NUL its normal
form keeps, is a base they represent, though it is the document of no value,
so it counts. A reference without a `schemaLocation`
composes and charges nothing, and neither does the `xml:base` of a document
that holds no reference with one. The first term of the budget covers the
values, which are source text; the second covers source names, which are not.
A name that a custom resolver returns is the caller's and is not charged.

A composition does work linear in its charge, however its text divides into
path segments, and allocates at most five bytes for each byte charged and 256
bytes more, the base or identity it returns included: it writes each of the
two spellings at most four times, and the Go allocator rounds each of those
requests up by at most a quarter. Resolving a `schemaLocation` hands a custom
resolver its spelling as it is and composes only the built-in one, so it
allocates at most five bytes for each byte charged for the built-in spelling,
however short the resolver spelling of the base is. Each way a composition is
resolved writes a spelling at most this often:

| Composition | Resolver spelling | Built-in spelling |
| --- | ---: | ---: |
| `xml:base` beside a local path | 4 | 3, and 4 where it leaves no local file |
| `xml:base` beside a URI | 2 | 4 |
| `xml:base` with a scheme | 0 | 2 |
| `schemaLocation` beside a local path | 0 | 3 |
| `schemaLocation` beside a URI | 0 | 4 |
| `schemaLocation` with a scheme | 0 | 2 |
| Empty `schemaLocation`, which names the base | 0 | 3 |

The local path a custom resolver receives is joined to its directory, written
in the buffer the path cleaner removes its dot segments in, copied from that
buffer, and copied once more with what follows the cleaned path: the
separator of a directory, the `./` of a relative path that would read as a
URI, or a query. The cleaner copies a path only to change it, so a value in
its normal form under a clean directory is written by the join alone.
The value the built-in backends compose beside a local path is put in normal
form in a buffer that is allocated only above 4 KiB of escaped text, and
written once behind its directory, with that `./`. The path cleaner reads
the directory alone, which it copies twice when the directory is not clean,
as only the directory of a source name can be: a composed path is clean, and
its `./` is not given to the cleaner, which would copy the path to remove
it. A parent segment of the value climbs the cleaned directory without a
write. A base that is no local file is written once with its rest, after the
parent segments that remain above a relative directory were joined to that
directory. A URI is composed in a buffer and copied, then canonicalized in a
buffer and copied, and a value with a scheme is only canonicalized. A
composed path is its own key, so resolving a `schemaLocation` writes nothing
after the path, and an empty one writes only the key of a source name that
is not canonical: the cleaner copies it twice, and the `./` is written with
the third.
`TestACompositionWritesEachSpellingAsOftenAsPublished` in `internal/source`
holds the counts of the table, and the smaller counts of the cheaper
compositions beside it, for a text of 1 MiB. A row of it asserts the bytes
that its two counts weigh together, so a count is held by itself where one
spelling alone is long. The two spellings of a base differ in length where
the path cleaner and the URI normal form remove different segments: of
`a/%2e%2e/` the cleaner keeps all and the normal form nothing, and of
`x//../` the cleaner keeps nothing and the normal form `x/`. The test
holds by itself the resolver count of every row of the table: under a base
of which the built-in backends keep nothing, and for a value with a scheme
beside a long source name, which they do not compose it with. Under a base
of which the resolver keeps nothing it holds by itself the built-in count
beside a composed directory, one write, and beside the rest of a base, two.
No base is long for the built-in backends alone where they write most: a
local source name that is not clean is one text in both spellings, and
their spelling of a URI is longer than the resolver's only by its escapes.
So the three and four built-in writes beside such a name, and the four
beside a URI, are held as what the bytes of a row leave above a resolver
count that another row holds by itself.
`TestAnEnumeratedCompositionAllocatesInProportionToItsCharge` holds the bound
of five bytes, for both spellings of an `xml:base` and for the built-in
spelling of a `schemaLocation`, for source names and values built from the
parts that reach each of those writes, as local, file URI and other URI
names, for in-memory and file sources. The source name, the `xml:base` and
the value composed under it are each filled to between 1,100 bytes and
256 KiB, alone and together.
`FuzzACompositionAllocatesInProportionToItsCharge` holds the same bound for
the compositions `make fuzz-smoke` makes from a sample of those.
A composed base is transient,
except the one of each document and resolver context, which the document's
queued references share. The loader keeps the identity a reference resolved
to until compilation ends when no document was supplied for it, so those
identities are bounded by the budget too. A 310 KB document whose `schema`
element has an `xml:base` of 256 KiB and which holds 1,200 includes stops at
its 639th include under the defaults, having composed 320 MiB: with a local
path as the base it allocated about 170 MiB, nearly all of it identities still
held, and with an `http` URL about 330 MiB, with at most about 220 MiB of heap
in use, whether the 256 KiB are one path segment or 262,144 empty ones.
With a base of `http://h/` followed by 256 KiB of `^/`, which XLink escaping
doubles, it stopped at its 426th include after allocating about 440 MiB, with
at most about 280 MiB of heap in use. These are one-off measurements with
Go 1.27.4 on darwin/arm64; no test pins them.
`TestRootXMLBaseIsComposedOncePerDocument` and
`TestComposedReferenceTextIsCharged` in `internal/schema` hold the sharing
and the charge.

One bound on schema structure is fixed and is not an option: a chain of
component dependencies holds at most 1,024 components. A simple type depends
on its base, list item and union member types; an element or attribute
declaration on its simple type; a complex type on its base type, on the model
groups and element declarations of its content and on its attribute
declarations and attribute groups; a model group on the groups and element
declarations it holds; and an attribute group on the attribute declarations
and attribute groups it names. A component declared inline counts like a named
one. An element declaration does not depend on its complex type, so recursive
content is not a chain. A longer chain reports `schema.limit` with the message
`schema component dependency depth exceeds the fixed limit of 1024`, located
at the reference that extends the chain past the bound, or at the component
that declares the next one inline, whatever the names and the order of the
declarations.

`MaxContentModelAnalysisSteps` also bounds the heap that compiling a content
model to its automaton uses, because each step admits a bounded amount of
automaton state. A model group referenced many times is not copied: each
position followed by the first positions of a referenced group shares that
group's set, each distinct follow set is built when a state first reaches it,
and a state waiting for its row keeps only a compact key. A sequence or choice
joins the counters of its members once, charging each member the counters it
adds. A sequence compiled
directly to a table shares one run of edges among the rows that take them.
Overlap analysis compares each group's start particles once per group, and a
group that holds no element, wildcard or choice without branches gets no
position however many paths reach it; a choice without branches gets one
position per path, so shared groups nested around one grow with the paths.

The limit also bounds the heap of the Element Declarations Consistent check,
which collects the element declarations of each content model once, as a list
in particle order and a name index. Every list entry and index entry follows
the step that pays for it: a model's particles, and one merge of each distinct
nested list collected before the model, are charged before its list and a new
index are sized from them; the merge of any other nested list is charged the
length of that list before the model's list grows for it; and a substitution
member is charged before it is added. A model that references one group many
times is charged every merge and holds the group's declarations once. A list
entry is 12 bytes; a list has room for at most two entries per step charged
to its model and the Go allocator rounds a list up by at most about 1.25, so
a list takes at most 30 bytes per step. An index entry is a map entry with an 8-byte key and a
4-byte value. These figures are derived from the code, not measured. The
lists are kept until the check ends, and one index per nesting depth of the
models. A 188 KB schema in which one type references a group of 4,200 elements
once and another references it 4,200 times stops at
`MaxContentModelAnalysisSteps` having allocated about 8 MiB in all, as it does
without the first type; `TestCompileAllocationFollowsAnalysisStepsAndSourceBytes`
in `internal/schema` holds a schema's allocation to its steps and source
bytes, and `TestCompileHoldsACollectedDeclarationListOncePerReferencingModel`
holds a model that references two collected groups in turn to its source
bytes.

In the shapes measured, the dominant term of that heap is the edges of the
determinized automaton's rows. An edge is 32 bytes on every supported platform,
and determinization charges at least three steps for each edge before it
allocates the edge, so those edges request at most 32/3, about 10.7, bytes per
analysis step. Each row's edges are one allocation, which the Go allocator
rounds up by at most about 1.249 (1025 edges: 32,800 bytes rounded to 40,960),
so the edges take at most about 13.3 allocated bytes per step: under 214 MiB
when one content model exhausts the default budget of 16,777,216 steps. This
figure is derived, not measured; the derivation is in the Go doc of `deterministicRow`
in `internal/schema/content_model_dfa.go`. It also covers the key of each
new automaton state, 8 bytes per configuration, because determinization
charges at least three steps per configuration before allocating it. A new
counter vector of width w costs at least w + 3 steps before it is interned and
holds its values, a copy of them as a map key and a map entry, at most about
17 bytes per step, as the Go doc of `dfaCounterVectors` derives. Each state
also holds a map entry and a slot of the state list. The state limit bounds
the rows of a direct table. Its edges are bounded by the particles visited
during admission and by the remaining schema dependency budget. Each
alternative of a repeated choice can add an edge to the same row.

All of these figures count live heap: the allocator's rounded size of every
object construction still references, including the spare capacity of its
slices and maps. Row edges and keys are allocated at their final size, so for
them live and allocated bytes are the same. Garbage that slice and map growth
leaves for the collector is not counted, so between collections the process
heap can exceed the figures. Counter vectors and row edges with keys take at
most about 31 live bytes per step, under 500 MiB at the default budget. The
counter-vector and per-state terms are not derived: they are one-off
measurements with Go 1.27.3 on darwin/arm64, made by a probe outside the
repository that interned vectors and filled a state index and read
`runtime.MemStats.HeapAlloc` after two collections. A new vector held at most
67 bytes at width 1 over 1,024 to 1,048,576 vectors and fewer bytes per step
at widths up to 64, and fewer than 1,024 vectors held under 600 KiB in all.
A state's map entry and list slot held at most about 100 bytes, about 1.6 MiB
at the default 16,384 states. Another toolchain's map and allocator can change
them.

The figure bounds one content model. `MaxSchemaDependencySteps` bounds the
compiled tables summed over the content models, which a compiled schema keeps
for validation. Compilation keeps only the published form of each complex
type's root model, and charges each record of every model it compiles one step
before allocating it, including the nested models it compiles on their own and
keeps no table for, whose rows their Unique Particle Attribution check
reads: a row, an edge, an `xs:all` term and an entry of a name index. The
rows and edges that determinization or a directly compiled sequence builds
and no item reaches stay charged after compilation removes them. The rows of a sequence compiled directly to a table are windows of one run of
edges, and its rows that take at least eight edges share one name
index of the run, so a sequence of optional elements holds one edge and about
one index entry per element, not one per element and row. When the run has
no wildcards and its names are distinct, share one namespace and span at most
twice as many name IDs as there are names, the index is a dense array of run
positions with one entry per slot and two metadata entries. A run row whose
window holds a name twice has no index and dispatches by linear scan. Rows
outside a run own their edges and name indexes. An index is built before compilation knows that it
can be installed, so an index that is not installed is transient and never
charged. A compiled model's own record costs two steps, because publication
holds a second copy. On 64-bit platforms a row is 48 bytes, an edge
12 bytes, an `xs:all` term 8 bytes, and a model record 64 bytes. A
name-index entry is a map entry of at most 34.3 bytes, measured over
indexes of 8 to 20,000 entries, or a 4-byte position in a slice. An index
descriptor takes 48 allocated bytes and serves at least eight charged
edges, either one row's or the shared run's. This adds at most six bytes
per edge. Linear rows have no descriptor. After allowing for allocator
rounding of the backing arrays by a factor of about 1.25, the model
record bounds the table cost at about 80 bytes per step, under 77 MiB at the
default budget of 1,000,000 steps. Steps the schema spends on other records
lower the figure. An attribute use is such a record. On 64-bit platforms each
use of a compiled set holds a 24-byte record in a slice that the allocator
rounds up by at most 1.25, an entry of the set's index, a map entry of at most
(12 + 1) × 16/7, about 30 bytes, and at most two 4-byte slots: one in the
list of required uses, or one in each of the two lists of uses whose default
or fixed value validation can observe, so
an inherited attribute use retains at most 70 bytes per step. The 96-byte
record of a default or fixed value is not part of that: a use, the declaration
it references and every copy a derived type inherits share one, so source
nodes bound those records and steps do not. A set's own 72-byte record and
the first eight slots of its index belong to the complex type that holds the
set. `TestInheritedAttributeUseRetention` in `internal/schema` holds 1,000
restrictions of a base type with 449 attributes to the figure; they retain 55
to 65 bytes for each inherited use.

`BenchmarkCompileRetainedContentModels/reachable_20000` in `internal/schema`
measures the whole compiled schema after garbage collection. With 20,000
global elements each declaring a sequence of one optional child, the schema
retains about 8.8 MiB on darwin/arm64 (Go 1.27.4).

A repeated choice whose branches each consume
at most one element compiles directly to one row, with one edge per
consuming alternative. Its occurrence bounds change only the counter limits.
A choice of 120 distinct elements with `maxOccurs="16000"` needs 120 edges
and a single dispatch index. For a repeated sequence of required unit
particles the number of rows is the number of positions in the body.
Only the entry row counts repeats. Direct compilation decides that it
applies before it builds a row, so a sequence or choice that automaton
construction compiles is charged for the automaton's table alone. While a
model compiles, the heap also holds that model's construction state, which
`MaxContentModelAnalysisSteps` bounds as above, and its transient name indexes, so the peak is the retained tables
plus one model's construction. The tables are built over published element
IDs, so publication copies none of them. Name indexing keeps no copy of
substitution members: each time an indexed edge or `xs:all` term names a
substitution head, it
reads the head's effective members from the substitution table, one
`MaxContentModelAnalysisSteps` step for each, and none of its abstract or
blocked members. The dense dispatch indexes that publication adds to rows of
at least 16 edges that own their index have their own fixed 4 MiB cap.

The following models reach the default `MaxContentModelAnalysisSteps`
limit. Approximate heap peaks include keys, counter vectors, follow sets and
scratch, sampled every millisecond on darwin/arm64. Raising the limit permits
more work and memory.

| Content model | Peak heap | Total allocated |
| --- | ---: | ---: |
| Choice of 256 elements doubled by 10 to 12 nested group references | 5 MiB | 9.7 MiB |
| 1,060 optional elements in a sequence with `maxOccurs="2"` | 15 MiB | 16.3 MiB |
| One required and 1,720 optional elements in an unbounded sequence | 28 MiB | 29.8 MiB |
| One required element and 1,900 optional wildcards with distinct namespaces in an unbounded sequence | 34 MiB | 35.5 MiB |

A direct sequence of 2,800 optional elements with distinct names compiles
at the defaults with about 3 MiB of peak heap and 4.1 MiB allocated. The
compiler proves the names disjoint and charges each edge of the shared run
once during row construction. Overlapping names, substitution groups and
wildcards can still require pairwise checks.

Source rows of the general automaton share one array of position and
prefix references, 16 bytes per entry on 64-bit platforms, allocated after state admission. The first edge
that reaches a follow set pays for the whole set. Later references pay for
up to 32 steps each. In a sequence of optional particles each position is
followed by every later one, so the least limit grows quadratically with
width. For an unbounded sequence of one required and 800 optional elements,
compilation succeeds with a sampled peak of 22–26 MiB and 33.4 MiB allocated
in total. At 900 optional elements it stops at the default limit.

A compiled schema also retains a fixed record for each published component
and the text of its names and value constraints. `MaxSchemaInstantiatedNodes`
bounds the records through the source nodes they come from, and
`MaxSchemaTotalBytes` bounds the text; no option charges them by size. On
64-bit platforms an element declaration holds an 8-byte name, a 40-byte record
and, when it has a default or fixed value, a 104-byte value-constraint record,
each in a slice allocated to its exact length. A global declaration adds an
entry of 12 bytes to a map keyed by expanded name, and a distinct local name
an entry of 24 bytes to a map keyed by string plus a 16-byte string header. A
Go map that has just grown fills 7 of every 16 slots and keeps a control
byte per slot, so its entries take at most (12 + 1) × 16/7, about 30 bytes,
and (24 + 1) × 16/7, about 57 bytes. A global element declaration with a
value constraint and a distinct name therefore retains at most about
8 + 40 + 104 + 30 + 57 + 16 = 255 bytes plus its name. 999,000 of them, one
node each at the default node limit, with names of up to seven bytes, are
bounded at about 250 MiB and measured at about 246 MiB. Text is retained
about once, at about 1.02 bytes per name or value byte, and a name that many
components use is interned once; an anonymous type has no name. A default or
fixed value of QName or NOTATION items holds the namespace names of its
schema document's declarations and no copy of them, so 100 such values in one
60 KB namespace retain that name once
(`TestValueConstraintsOfNamesShareTheirNamespaceName` in `internal/schema`). The figures below and in the next paragraph
are measured approximations, taken with Go 1.27.3 on darwin/arm64 under the
default options; no test pins them:

| Component | Source nodes | Retained |
| --- | ---: | ---: |
| Global element declaration | 1 | about 123 bytes |
| Global element declaration with a default | 1 | about 259 bytes |
| Global attribute declaration | 1 | about 187 bytes |
| Named simple type restricting `xs:string` | 2 | about 366 bytes |
| Local element with an anonymous complex type holding one element | 4 | about 631 bytes |
| Key with its selector and field | 3 | about 470 bytes |
| Enumeration of a restriction of `xs:string` with 100,000 seven-byte values | 1 | about 42 bytes |
| Enumeration of a restriction of `xs:int` with 100,000 seven-digit values | 1 | about 58 bytes |
| Enumeration of a restriction of `xs:QName` with 100,000 eight-byte values in a five-byte namespace | 1 | about 60 bytes |
| Element with `minOccurs="0"` and `maxOccurs="0"` and a simple type | 1 | none |
| The same element with an anonymous simple type restricting `xs:string` by `xs:maxLength` | 4 | none |
| The same element with an anonymous simple type restricting `xs:string` by a pattern and two enumerations | 6 | none |
| The same element with an anonymous list type whose item restricts `xs:int` | 6 | none |
| The same element with an anonymous complex type holding one attribute of an anonymous simple type restricting `xs:string` by `xs:maxLength` | 6 | about 345 bytes |
| The same element with an anonymous complex type holding one element | 4 | about 46 bytes |
| The same element with an anonymous complex type and a key | 7 | about 128 bytes |
| Prohibited local attribute with a distinct name | 1 | about 67 bytes |
| The same attribute with an anonymous simple type restricting `xs:string` by `xs:maxLength` | 4 | about 67 bytes |

In these shapes a node retains at most about 260 bytes plus its text, so
the records stay under about 250 MiB at the default node limit and the text
adds at most about `MaxSchemaTotalBytes`. Four sources of 249,000 global
elements with defaults and 200-byte names, about 255 MB together, compile at
the defaults and retain about 444 MiB. Compiling them reaches about 1.5 GB of
live heap, so the compilation peak, not the retained schema, is the larger
memory term. An element with `minOccurs` and `maxOccurs` 0 is no declaration
(Structures §3.3.2) and retains nothing. The complex types and identity
constraints that no instance element reaches are detached: those of such an
element, those nested inside its type, and those under a zero-count
compositor, except those reached through a named group that a live type also
references. A detached complex type keeps its ID and derivation record but no
content model or attribute uses, and a detached identity constraint keeps its
name but no evaluation program or dispatch branch. An element declaration no
instance element reaches is not published and retains nothing in the element
table, though its local name stays in the name table, about 61 bytes plus
its text for each distinct name. The inline simple type of a zero-count
element or of a prohibited attribute, with the types nested in it, retains
nothing but the names it interned, except that when it is the first
reference to a missing type, the missing-type placeholder it created stays,
about 250 bytes, for later references to reuse. Any other simple type no instance element
reaches, such as an attribute type inside a detached complex type, keeps its
ID, its derivation record and its value-program slot, about 250 bytes with
slice growth, but no facets, patterns or enumerations, so it retains the
same whatever facets it has. Both are still compiled and
checked first, so their patterns and facet literals charge the pattern,
storage, type-count and work limits as a reached type's do.

Simple-type facets are charged to a value storage budget of twice
`MaxSchemaTotalBytes` plus 1,024 bytes for each node
`MaxSchemaInstantiatedNodes` allows; exceeding it reports `schema.limit`
naming both options. A type slot is charged 512 bytes. A union is charged 4
bytes for each member; a restriction of a union shares the union's members and
is charged for none. An enumeration literal
is charged 96 bytes, the longer of its lexical and canonical text, and its
equality key; the key of a string, anyURI or base64Binary literal is its
canonical text, charged once more, and any other key is an encoding of the
value of about the size of its canonical text. The text and the key of a
literal name the namespace of a QName or NOTATION by a number, so a schema
holds each distinct namespace name of its enumeration literals once. That name
is charged 64 bytes and its length, once. A bound is charged 464 bytes
and twice its text. A pattern facet is charged what the type that declares it
holds, 32 bytes for its group of alternatives and 8 bytes for each pattern on
64-bit platforms; the compiled pattern's own bytes are charged to
`MaxSchemaPatternRetainedBytes`, once for each distinct pattern text. A
compiled schema keeps the key and the canonical text of an enumeration
literal and an index entry when its type declares eight or more. While a list
literal is admitted it allocates its canonical text, a canonical string for
each item and its key, at most about 40 bytes for each byte of its text. A
literal that holds QName or NOTATION values allocates a namespace name only
when no earlier literal had it.
`TestListEnumerationValueAllocatesInProportionToItsText` in `internal/value`
holds a list literal and a list value under an enumeration to these figures,
and `TestEnumerationHoldsEachNamespaceNameOnce` holds 100 literals in one
60 KB namespace, QNames and lists of them, to one charge and one copy of the
name.

A restriction that declares a pattern retains only the group it declares, the
alternatives of that step. Each group names the group before it, so every type
derived from a base shares the base's groups, and the patterns of a
restriction chain cost storage linear in its depth. A value is still matched against every group of its type, a
base's before those a restriction adds. A
restriction that declares an enumeration retains only its own literals, each
of which is a value of its base. A restriction that declares a bound retains
only that bound: a type holds the nearest declared bound of each kind,
inclusive and exclusive, on each side of its range, so the bounds of a
restriction chain cost storage linear in its depth. Completing a restriction
compares each bound it declares with at most five others, and a restriction
that declares no bound compares none. A value is ordered against one bound a
side, whatever the depth of its type.

Each pattern is compiled under fixed structural bounds that are not options:
source 1 MiB, 100,000 AST nodes, 100,000 NFA states (a counted repeat is
charged as if its body were written out once per iteration, even when it
compiles to a counter), 1,000,000 retained character ranges, 4,194,304
set-construction steps, and nesting depth
1,024. The state bound applies only to a pattern that compiles to an NFA: a
run-length matcher keeps one atom per repeat, whatever its count.
Exceeding one reports `schema.limit`. These bound one compiled machine, not the
length of the values it matches. `MaxSchemaPatternRetainedBytes` and
`MaxSchemaPatternAnalysisSteps` are the aggregates over a compilation.

A pattern other than a literal is first built as a table: one row per state of
its deterministic automaton and one column per class of characters its sets do
not tell apart. Three more fixed bounds apply to that attempt: 8,192 unrolled
states of the machine it starts from, 8,192 table entries, and 131,072
construction steps. A pattern over one of them is not an error; it compiles to
a run-length matcher or an NFA instead. So does a pattern whose sets tell apart
more than 256 classes of characters or divide the non-ASCII characters into
more than 65,536 runs of one class, and one whose construction meets two
automaton states with the same 64-bit hash.

Building the character sets of a pattern is counted in set-construction steps.
A multi-character escape such as `\D`, `\W` or `\p{L}` is built once for the
pattern, while `\d`, `\s`, `\w`, `\i`, `\c` and the dot name fixed sets and spend
nothing, and a character class unites its terms, keeps the XML characters of
the result, and complements or subtracts as the class says. An intersection, a
subtraction and a complement spend one step per character range of their two
operands. A union of K terms spends each range of those terms once per level
of its merge, which is one more than the number of bits of K. A class spends
one step per term, and an escape it names again is not merged again: it spends
one step per distinct escape the class already names. `[a-z]` spends 7 steps,
`\D` 26, `[\s\S]` 39, `\p{L}` 689, `[\p{L}\p{N} ]` 4,121 and `[\w\W]` 5,900.
A pattern over the bound cannot fall back to another matcher, so it reports
`schema.limit`. Sets the compiled pattern keeps do not reach the bound: about
1,280 classes `[\p{L}\p{N} ]` or 1,450 classes `[^\p{L}]` in one pattern exceed
the retained character-range bound first. The step bound stops a pattern that builds sets
only to merge or subtract them away, such as more than about 830 classes
`[\w\W]` or one class of more than about 210,000 single characters.

The steps a pattern's sets and its table attempt spend, whether the table is
kept or abandoned, are charged to `MaxSchemaPatternAnalysisSteps`, and a
compilation whose distinct patterns spend more reports `schema.limit`. A
pattern without a multi-character escape or a character class builds no set,
and a literal and a pattern over the unrolled-state bound attempt no table;
`abc` spends nothing. The fixed bounds limit one pattern to 4,194,304 steps
for its sets and 131,072 for its table, but the number of distinct patterns is
limited only by the schema's size, so without the aggregate a schema of short
patterns that each defeat the table would compile in time proportional to
their count. The steps are charged after a pattern compiles, so a compilation
overruns the option by at most the steps of one pattern.

Measured on one machine, a table step takes 1 to 13 ns. An abandoned attempt
costs at most about 0.75 ms and allocates about 1.6 MB, released when it ends;
compiling an NFA at the 100,000-state bound, `(a|b)*a(a|b){33000}`, costs
about 6 ms and 28 MB. The depth of a pattern's groups does not multiply these
costs: an alternation of 2,400 branches inside 1,000 nested optional groups
allocates 2.1 MB to compile, against 1.8 MB inside 10. The
default admits 2,048 patterns that each spend the table bound, such as
`(a?){1,2000}`; they compile in about 1.4 s. The costliest shape measured per
table step, `[a-c]{8190}`, spends 32,911 steps in 0.4 ms, so about 8,150 of
them fit and compile in about 3.5 s. The default admits 62 patterns that each
spend both fixed bounds. Lower the option to tighten that bound for schemas
from untrusted sources. Ordinary patterns spend far less: the median pattern
of the W3C and project corpora spends about 370 steps, the median for sets
alone is about 20, and none spends more than 6,833 on its sets; the largest total of one
compilation there is 131,095 (one abandoned pattern), and 3,000
Unicode-category patterns `[\p{L}\p{N} ]{1,n}` with n from 1 to 3,000 spend
about 145.9 million, 12.4 million of them on sets and just over half the
default.

The retained-bytes estimate of one pattern is 256 bytes of fixed overhead plus
the source length. A table pattern adds 224 bytes, 2 bytes per table entry and
per alphabet page, and 4 bytes per alphabet run (a maximal run of non-ASCII
characters of one class); it retains no character ranges. A literal pattern
adds its text and retains no character ranges either. Any other pattern
adds 8 bytes per character range (each distinct range array counted once, by
capacity), plus, for a run-length pattern, 48 bytes per atom and 16 bytes per
atom for ASCII membership when any of its sets is not
a single range, or, for an NFA pattern, 48 bytes per state plus 8 bytes per
closure bitset word when it has at most 64 states; larger NFAs retain no
bitsets. A pattern whose counted repeats compile to counters adds 64 bytes for
counter tables, 12 bytes per counter and 12 bytes per state of a machine with
counters.
Every retained array is charged by capacity, not length, and is built at its
length, so the estimate carries no append slack.

A table can retain more than the matcher it stands in for. `[A-Z]{2}` retains
508 bytes as a table and 320 as a run-length matcher, and a bounded repeat
grows with its bound: `[a-z]{1,2048}` retains about 8.7 KB and
`[a-z]{1,4094}`, whose table reaches the entry bound, about 16.9 KB, where the
run-length matcher retains 325 bytes for either. A table can also retain far
less: `([A-Za-z0-9]|[\+\?/\-:\(\)\., ]){1,2048}` retains about 12.8 KB as a
table and about 394 KB as an NFA. A pattern set near the
`MaxSchemaPatternRetainedBytes` default that compiled with run-length matchers
can therefore fail with `schema.limit`. The default is a byte target, not a
multiple of the per-pattern caps: 64 MiB admits about 5 patterns at the
per-pattern NFA caps (about 13 MB each), about 3,900 tables at the entry
bound, and about 7,600 Unicode-category patterns of the `[\p{L}\p{N} ]` class
(about 8.8 KB each). `MaxSchemaPatternAnalysisSteps` does not bind before it
for these: a table at the entry bound spends about 57,000 steps and
`[\p{L}\p{N} ]{1,70}` about 28,600, so its default admits about 4,600 and
9,400 of them. The largest aggregate observed across the W3C and project
corpora under default options is about 42 KB, so the default leaves large
headroom.

## Validation

Use `ValidateWithOptions` for one call, or pass the same options to `NewSession`.
This helper requires `io` and `github.com/jacoelho/xsd`:

```go
func validateWithLimits(engine *xsd.Engine, doc io.Reader) error {
	return engine.ValidateWithOptions(doc, xsd.ValidateOptions{
		MaxErrors:        1,
		MaxInstanceBytes: 8 << 20,
	})
}
```

| Option | Default | Meaning |
| --- | ---: | --- |
| `MaxErrors` | `100` | Max collected recoverable validation errors. Once reached, validation stops semantic assessment but continues reading XML until a fatal error or the document end; a later fatal error takes precedence. |
| `MaxIdentityScopes` | `10_000` | Max active identity-constraint scopes. A scope is one open element whose declaration has identity constraints, so at most `MaxInstanceDepth` are active at a time: this limit binds only when it is lower than the depth a document reaches, and the default binds only when `MaxInstanceDepth` is raised above 10,000. |
| `MaxIdentityEntries` | `100_000` | Independent max for stored ID, IDREF, key, unique, and keyref entries, pending identity-selector matches, and pending identity-field values. A value above 2,147,483,647 means 2,147,483,647. |
| `MaxIdentityTupleBytes` | `4 KiB` | Max identity text bytes of one ID or IDREF value or one key/unique/keyref tuple: the sum of each field's identity text length plus one byte between fields. The identity text of a value is its canonical text, except that a QName or NOTATION in a namespace counts as `{namespace}local` and a list of them counts each distinct namespace name once. This measures values, not stored bytes; stored keys can include type tags and field lengths. |
| `MaxInstanceDepth` | `256` | Max nested XML elements. |
| `MaxInstanceAttributes` | `4_096` | Max attributes on one XML element. `MaxInstanceTokenBytes` bounds them too, at 23,831 with its default, so a higher value here needs a higher token limit. |
| `MaxInstanceTextBytes` | `4 MiB` | Max retained character data bytes. |
| `MaxInstanceTokenBytes` | `4 MiB` | Max parser-owned bytes for one XML token, including retained payload and active construction scratch. It also bounds the attribute records of one start tag, at 176 bytes each: an element with more than 16 attributes and more than `MaxInstanceTokenBytes`/176 exceeds this limit, whatever `MaxInstanceAttributes` allows. The decoded attribute values of one start tag are bounded at 4 GiB as well, which only a limit above 4 GiB can reach. |
| `MaxInstanceBytes` | `64 MiB` | Max aggregate raw XML bytes read, including a UTF-8 BOM and XML declaration. |
| `MaxInstanceValueWork` | `4_194_502_132_335` | Max cumulative lexical work per simple-value evaluation. Independent of schema compilation limits. |
| `MaxInstancePatternWork` | `536_870_912` | Max regular-expression matching work per simple value, across all pattern facets, list items and union members. |
| `MaxInstanceTotalPatternWork` | `8_589_934_592` | Max regular-expression matching work summed over all values of one document. |

Each diagnostic path is at most 4096 bytes and each name in it at most 128
bytes before escaping, so retained diagnostic text is bounded by `MaxErrors`.

An element start reads the attributes the element carries, the required uses
of its type, and those default and fixed attribute values of its type that
something can observe. A value that carries an ID or IDREF is always read. Any
other value is read only when some field path of the schema can select the
attribute's name, and only on an element that an attribute field path can
reach from an element that an identity constraint selected and that awaits
its fields: the selected element itself for a path such as `@a`, its
children for `c/@a`, every element below it for `.//@a`. Reach is by depth
and joins the attribute field paths of every constraint, whichever
constraint selected the waiting element. A field path that ends in `@*` or
`@p:*` reads two values of an element and no more: a field that selects a
second attribute is in error, so a third changes nothing, and a type with
5,000 defaults costs an element two of them. An element so reached costs
the defaults of its type that a field path names, and two more for `*` and
for each namespace a `p:*` test names; no limit charges that product. A
default or fixed value nothing can observe costs an element nothing, however
many its type declares.

That product is inherent in identity constraints. Every field of a
constraint is evaluated for each element the constraint selects: the element
holds a slot for each field until it ends, and each field takes the node
its path selects, which for an attribute is there whether the document
writes it or the type supplies its default or fixed value. Identity work is
therefore the number of
selected elements times the number of fields of their constraints, and no
option charges it. Each factor has its own bound. A field is an `xs:field`
of the schema, so `MaxSchemaSourceBytes` and `MaxSchemaTotalBytes` bound
the fields, and the slots of one selected element count against
`MaxIdentityEntries`, which a constraint with more fields than the limit
exceeds at the first element it selects. A selected element is an element of
the document, so `MaxInstanceBytes` bounds the elements. A unique
constraint with 4,000 fields `@d0` to `@d3999`, a 326 KB schema whose type
gives each of those attributes a default, takes 160 million values from the
40,000 elements it selects in a 589 KB document, which is tens of seconds;
over a type that declares none of the attributes the same constraint costs
the slots alone, well under a second.

Identity constraints add work to the nodes they concern, and no node costs a
pass over the pending selector matches. An element start costs the selector
branches that end in its name, each matched once against the element path,
and one pending match for each open scope whose selector selects the element:
at most `MaxInstanceDepth` scopes for each constraint. An attribute or an
element value costs the field paths that end in its name, each matched once
against the element path, or, when few pending matches can take the value,
the paths of their constraints instead: at most eight path matches for each
path that ends in the name, however many of those paths one constraint
lists. Then it costs the pending matches that capture it. An element end
finishes the matches that selected that element. A value that many pending
matches capture costs each of them once for each form of name test (a name,
`p:*`, `*` or `.`) by which a field selects it, however many paths the
field lists under one form: at most `MaxIdentityEntries` for each; a second
node captured into one field of one match is an identity diagnostic. A schema whose field paths start with `.//` below
a selector that starts with `.//` on an element that nests in itself is the
case that reaches that product, and `MaxIdentityEntries` is its bound.

`MaxIdentityEntries` counts the identity entries stored at one time. IDs and
IDREFs stay to the end of the document. The rows of a key, unique or keyref
stay while the element that declares the constraint is open. When that element
ends, its keyref rows are released, and its key and unique rows are released
unless an open ancestor declares a keyref that refers to their constraint and
can still resolve against them; those rows stay until that ancestor ends. A
document that repeats a scoped constraint under many elements is therefore
bounded by its largest scope, not by its length, unless a keyref of an
ancestor reads the constraint.

Each value-evaluation visit charges its lexical byte length plus one. List items,
union attempts, and a raw-byte attempt followed by typed fallback share the
containing value's budget. Each new value starts a fresh budget. URI items in
`xsi:schemaLocation` hints are separate typed evaluations. The work limit also
applies to schema defaults or fixed values that require revalidation; already
validated defaults keep their existing path. Zero selects the default; positive
values set a finite work ceiling. Pattern matching is charged to its own budget,
described below, not to this one.

Enumeration membership is not charged against this budget. A list value keeps
no record of its items. When its type, or a union that selects it, declares an
enumeration, and the value has no more items than the longest list literal of
that enumeration, the value holds one equality key while it is evaluated: a
buffer of the length of its text plus eight bytes an item, at most about five
times the text. The equality key of a QName or NOTATION, in a list or alone,
holds the number the schema's enumeration literals give its namespace and not
the name, so membership copies no namespace name.

A QName or NOTATION value copies no namespace name. It holds the name its
namespace declaration gave, and a list holds each distinct name of its items
once and writes the items by number. Validating such a value, with or without
an enumeration, and comparing it with a fixed value therefore allocate in
proportion to its text, at most about 16 bytes a byte, whatever the length of
its namespace names; `TestValueOfNamesCopiesNoNamespaceName` in
`internal/value` holds a QName and lists of 1,000 items in one and in two
64 KiB namespaces to that figure. A list with a namespace for each item
allocates for each of them, and admitting a list as an enumeration literal
copies each distinct name once
(`TestListOfNamesAllocatesEachNamespaceOnce`). An identity constraint key
holds each distinct namespace name of its value once, and
`MaxIdentityTupleBytes` counts it once: a list counts an item whose
namespace an earlier item has by its local name alone. A diagnostic that
quotes a value writes every name as `{namespace}local` and builds about
1 KB of it at most, however long the value and its namespace names
(`TestFixedValueDiagnosticReadsABoundedPartOfAListOfNames` in
`internal/validate`).

The time to validate a QName or NOTATION value does not grow with the length
of its namespace names either. A namespace is found among the enumeration
literals, the notations, the types an `xsi:type` can name and the earlier
items of a list by a number, not by its name. The reader reads a namespace
name when it is declared, once more when a value first names a namespace the
schema does not, and once when that declaration goes out of scope.
`TestNameValueWorkDoesNotGrowWithNamespaceLength` in `internal/validate`
holds 200,000 such values in 512 KiB namespaces to one and a half times the
time they take in 256-byte ones plus the time of one of them in the 512 KiB
ones. A session allocates about 400 bytes the first time a value
names a namespace the schema does not, and an entry for each such namespace
in scope. It allocates the same the first time a start tag has two
attributes of one local name under different prefixes, or more than 16
attributes of which one has a prefix, and an entry for each namespace such
attributes name. Comparing a value with a default or fixed value of names still
reads the namespace names of that constraint, which the schema sets.

The time to resolve the name of an element or of an attribute does not grow
with the length of its namespace name either. The reader finds the schema's
number for a namespace when it is declared, and every name under that
declaration carries the number; the `xml` namespace, which nothing declares,
is looked up by name. A field path that ends in `p:*` finds its candidates
by that number, and a wildcard admits or refuses a name by it.
`TestAttributeNameWorkDoesNotGrowWithNamespaceLength` and
`TestWildcardWorkDoesNotGrowWithNamespaceLength` in `internal/validate`
hold 100,000 elements, and 100,000 with two attributes, in 512 KiB
namespaces to one and a half times the time they take in 256-byte ones plus
the time of one of them in the 512 KiB ones. A local name of more than
256 bytes, which the reader keeps no number for, is looked up by its own
text and its namespace still by number
(`TestWorkForANameTheReaderDoesNotCacheDoesNotGrowWithNamespaceLength`). Finding two attributes with one
expanded name compares local names and tells their namespaces apart by the
declarations that bind their prefixes, reading a namespace name once for a
declaration and not for each attribute; the same test holds start tags of
two attributes of one local name in two namespaces and of 17 attributes.
A diagnostic that lists the children an element admits orders them by the
rank of their namespaces, which the schema holds, and reads a namespace name
only to write it
(`TestExpectedContentWorkDoesNotGrowWithNamespaceLength`).
Keeping the path of an ID, an IDREF or an identity tuple for a later
diagnostic reads no namespace name either: a path segment written with its
namespace finds it by the number of its declaration
(`TestRetainedPathWorkDoesNotGrowWithNamespaceLength`). A session's reader
holds eight bytes for each namespace declaration in scope below the root
element once such an element, one the schema does not know in a namespace,
is in a namespace declared there, and the session holds 16 bytes for each
open element down to the deepest such one.

The time to compile a default, fixed or enumeration value of QName or
NOTATION items does not grow with the length of its namespace names for each
item. The schema parser reads a namespace name when it is declared, and the
compiler once more, to intern it, when a value first names that declaration;
every item then names its namespace by the interned number. A declaration
that a nested declaration of its prefix shadows, or that `xmlns=""`
undeclares, is read no more for coming back into scope.
`TestCompilingNameLiteralsDoesNotReadTheirNamespaceNameForEachLiteral` in
`internal/schema` holds the compile time of 80,000 enumeration literals and
of a default value that lists 80,000 names, in a 2 MiB namespace, to at most
one and a half times the time of compiling them in a 16-byte one plus one of
them in the 2 MiB one: in one namespace, under a prefix or a default namespace that
every second literal declares again or undeclares, and under declarations
below the root element. While it is
parsed, a schema
document holds eight bytes for each namespace binding in scope below its root
element once a default, fixed or enumeration value names one, and nothing for
the declarations of the root element.

Planning a schema set reads a namespace name once for each document that
spells it as its targetNamespace and once for each import that names it:
the target namespaces a targetless document is included in, the check of
each include and import in each of them, and every lookup of a node of such
a document compare numbers
(`TestCompilingAChameleonDocumentDoesNotReadTheNamespacesItIsIncludedIn`).

### Session retention

A `Session` keeps its buffers between documents, and an `Engine` keeps at most
one idle session that does the same. When a document ends, a session releases
every buffer larger than 1 MiB, every slice longer than 4,096 elements and
every map of more than 4,096 entries. Summed over the fields of a session at
the default limits, what can stay is about 11 MiB of buffers, slices and maps;
about 16 MiB of active-scope lists, reached only when a schema declares at
least 4,096 identity constraints and documents nest each of them to
`MaxInstanceDepth`; and the pattern storage described below, at most about
11 MB. That is under 40 MiB for one session and under 40 MiB for the idle
session of one engine. These are sums of capacities.
`TestIdleSessionRetainsAtMostThePublishedBytes` in `internal/validate` holds
one session to the per-session figure after documents that grow every capped
structure past its cap and up to it; that session retains about 7 MB, and
about 21 MB with every active-scope list filled to the default depth. A
session that has validated the 10 KB document of
`BenchmarkSessionOwnershipRetained` holds about 20 KB.

### Pattern matching cost

Each value has one per-value pattern budget (`MaxInstancePatternWork`, or
`MaxSchemaPatternWork` for schema literals). It is shared by every pattern
group, list item and union attempt of that value, and a new value starts a
fresh budget. It caps one value. A second, aggregate budget caps the sum over
every value of one document (`MaxInstanceTotalPatternWork`) or of one
compilation (`MaxSchemaTotalPatternWork`); a new document or compilation starts
a fresh total. A match costs:

- one unit per input byte, charged before the input is decoded;
- literal patterns: nothing further, so input bytes only;
- table patterns: one unit per character stepped over, which is every
  character of the value, or those up to the first after which no continuation
  can match. Work is therefore at most twice the input bytes. Example:
  `[a-z]+` on 1000 `a` costs 2000, and on `ab1` followed by 997 `a` costs
  1000 + 3 = 1003;
- run-length patterns (concatenations of repeated character sets that are not
  built as a table, such as `[a-z]{1,5000}`): `4 * (runes + 1) + 1`
  per atom, literal atoms and exact-count atoms included. Example:
  `x[a-z]{1,5000}` on `x` followed by 1000 `a` costs
  1001 + 2 * (4 * 1002 + 1) = 9019;
- NFA patterns: one unit per set-state test and per split, jump or counter
  step followed during epsilon closure, and two per closure step in a machine
  with counters, whose steps take longer, so work is at most
  72 * (runes + 1) * tracked states. A tracked state is a compiled state, or,
  inside a counted repeat, a compiled state and an iteration count; a machine
  has at most three times as many tracked states as its unrolled form has
  states. Only a repeat whose maximum, or minimum when unbounded, is at least
  2 can compile to a counter, and a repeat inside a counted body never does.
  Such a repeat compiles to a counter when that gives a smaller machine,
  except when the unrolled machine has at most 64 states, or when its body
  matches one non-zero length and either its count is exact or it always
  starts at the same input position, as in `(ab){70}` or
  `[a-z]{2}(a|b){1,512}`. A counted repeat tracks every count below its
  minimum but only the smallest count at or above it, so `(a|aa){1,512}`,
  `(a?){1,512}` and `([a-z]+){1,512}` cost work proportional to the runes,
  while `(a|aa){400,512}` can track up to 400 counts per state.

An instance value of a union type is tried against the members in order on the
document's bytes, for as long as each member has a check on that text. When a
later member needs the typed evaluator, that evaluator starts again from the
first member. A pattern of an earlier member is then matched twice, and both
matches are charged.

Matching an NFA pattern needs working storage sized by the pattern, not by the
value: 4 bytes per tracked state, 8 bytes per state of a machine with counters,
and three thread lists of up to 8 bytes per tracked state. A session keeps that
storage between documents, and an `Engine` keeps it in its idle session, so
later documents do not allocate it again. The fixed state bound caps it at
about 11 MB for one session, whatever the number of patterns: the storage is
shared and sized by the largest pattern matched. Measured,
`(a|b)*a(a|b){33000}` (99,007 states) keeps 1.5 MB and `(a|b){1,20000}`
(80,000 states) 0.3 MB. Table and literal patterns need no scratch.
A run-length pattern also needs none when it has one atom or all its counts
are exact. Other run-length patterns use stack storage for up to 128 input
bytes. For larger inputs they keep a rune buffer (4 bytes per character)
and two rows (2 bytes per character plus 2 bytes). Growing the buffers can allocate extra capacity.
A session releases each buffer above its 4,096-character capacity limit when
the document ends. Schema compilation keeps the same
storage for the literals it evaluates and releases it when compilation ends.

Exhaustion reports `validation.limit` naming `MaxInstancePatternWork` (or
`schema.limit` naming `MaxSchemaPatternWork`). When the remaining aggregate
budget is strictly smaller than the remaining per-value budget, the diagnostic
names `MaxInstanceTotalPatternWork` (or `MaxSchemaTotalPatternWork`); on a tie
it names the per-value option. A value up to `MaxInstanceTextBytes` matches
`[a-z]+` within the default.

The aggregate default is derived, not chosen: the per-value default times the
number of maximum-size text values a maximum-size document can hold,
`2^29 * (64 MiB / 4 MiB) = 2^33`. A maximum-size document made entirely of
maximum-size values of the shape the per-value default admits therefore stays
admitted. At the measured worst case of about 1.4 s per value, the total bounds
pattern CPU for one document at about 23 s. The schema default is the
per-literal default times 16, the same ratio.

Measured under default options on one machine (macOS, serialized), 4 MiB of
text:

| Pattern | Work | Time |
| --- | ---: | ---: |
| `[a-z]+` (table) | 8,388,608 | 6 ms |
| `(a\|b)*c` (table, non-matching) | 8,388,608 | 6 ms |
| `[a-z]{1,9000}[a-z]*` (run-length) | 37,748,746 | 30 ms |
| `(a\|b)*a(a\|b){12}` (NFA of at most 64 states, non-matching) | 138,411,903 | 202 ms |
| `(a\|aa){1,300}(a{1,100}){1,300}b` (counted repeats, non-matching) | 42,226,290 | 93 ms |
| `(a\|b)*a(a\|b){24000}` (72,007 states, non-matching) | exceeds the default | about 1.4 s until `MaxInstancePatternWork` is reached |

At `1 << 30` the last case takes 2.8 s before reaching the per-value limit, so
the per-value default is `1 << 29`, the largest power of two that keeps one
value under 1.5 s while admitting the common cases with a wide margin.

Reaching `MaxErrors` stops semantic assessment, but XML is still read until the
end or a fatal error. A later fatal error takes precedence.
