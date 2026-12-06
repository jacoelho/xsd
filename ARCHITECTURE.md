# Architecture

This is the canonical architecture contract for contributors. It describes the
current target state and the rejected alternatives whose constraints still
apply, not migration history.

The public import path is `github.com/jacoelho/xsd`. Root package files should
stay small and should not accumulate compiler, runtime, source-resolution, XML
streaming, formatting, or diagnostics implementation.

## System Model

The system has two execution planes joined by one immutable semantic kernel:

```text
explicit schema sources
        |
        v
source acquisition -> schema compilation -> sealed schema
                                              |
                                              v
                                    immutable schema.Schema
                                              |
        +-------------------------------------+
        |
        v
instance XML -> document-local validation -> structured diagnostics
```

The schema plane performs I/O, closes the source graph, compiles XSD semantics,
and commits exactly once by publishing a `schema.Schema`. The document plane
streams one XML document, reads that schema, owns all mutable assessment state,
and discards document state before returning. Neither plane reaches through the
other: validation never mutates or reconstructs schema semantics.

The published schema is the system's narrow waist. The schema-producing side
turns external syntax into validated canonical facts; the document-consuming
side applies those facts without knowing how they were derived. This shape
permits one expensive compile followed by many isolated validations and makes
concurrency a property of immutable sharing rather than coordination.

The package graph follows capability ownership:

| Module | Authoritative responsibility |
| --- | --- |
| `internal/source` | Bounded acquisition, source identity, explicit reference resolution, and cleanup |
| `internal/xmlstream` | XML 1.0 tokenization, namespace admission, and borrowed data |
| `internal/schema` | Typed schema sources, closed source graph, component compilation, private construction state, and immutable schema reads |
| `internal/value` | XSD lexical admission, values, type derivation, facets, typed equality, and value scratch |
| `internal/xsdregex` | XSD regular-expression syntax, bounded compilation, and matching |
| `internal/diagnostictext` | Bounded, escaped diagnostic excerpts; no validation policy or message templates |
| `internal/validate` | Document assessment, recovery, identity state, and reusable sessions |
| `internal/format` | Repository-internal formatting and its input/output limits |
| `internal/lex`, `internal/vocab`, `internal/uriref`, `xsderrors` | Shared lexical facts, vocabulary, URI-reference semantics, and structured errors |
| `internal/valuebench` | Value-program benchmarks over the `internal/value` and `internal/xsdregex` interfaces, in a package of their own so that they compile only against the interface other packages consume; test files only |
| `internal/limitsdoc` | The option-table grammar of `docs/RESOURCE_LIMITS.md`: `Defaults` reads the default of each option under a level-two heading, from a file system rooted at the module directory; imported only by the tests of other packages |
| `internal/timeratio` | The verdict of a timing test: `WithinControls` holds the time of a workload to one and a half times the time its control workloads take together, and takes neither a duration nor a ratio; imported only by the tests of other packages |
| `internal/corpus` | Conformance corpus file layout and grammar for tests and tools: inventory shards, observation rows and profile; read through `fs.FS` by `LoadInventory` and `LoadObservations` and formatted by `FormatRows` and `FormatProfile`; imported by no library package |
| `internal/schema/internal/compilework` | Test-only command that compiles one schema with `schema.Compile` and reports the least analysis and dependency limits under which compilation ends other than at that limit, and whether it compiles or is rejected; built with coverage counters by every `internal/schema` test that measures a compilation through `measureCompileWork`. No package imports it, and the module-wide guards read it as test code: it is no library file, and its use of an internal export is a test use |
| Root `xsd` | Sources, options, engines, and sessions delegated to their owners |
| CLI, WASM, browser, and local web adapters | Wire translation, product composition, and process lifecycle |

Schema compilation never depends on document validation. Validation reads the
published schema and value program. Value semantics do not depend on schema
source syntax, XML streams, or document assessment. The source package performs
library file I/O; the library does not perform network I/O.

Each module must be deep: callers learn one small interface while the module
owns the correlated state, sequencing, limits, and failure behavior behind it.
A new seam is justified only by a present variation or ownership break. A
pass-through seam that merely renames data or forwards calls must be deleted.

## Control Surfaces And State Machines

The system has no hidden operational control plane. Callers control admitted
work through explicit sources and finite options; modules expose results and
structured errors rather than mutable internal state or log-dependent outcomes.

| Control surface | Controls | Does not control |
| --- | --- | --- |
| `SchemaSource` and `Resolver` | Exact schema bytes, repeatability, identity, and explicit resolution | Network discovery or instance-directed loading |
| `CompileOptions` | Source, graph, name, dependency, content-model, substitution, and union work | Cancellation of caller-owned blocking I/O |
| `ValidateOptions` | Errors, identity state, depth, attributes, text, tokens, input bytes, and per-value work | Schema mutation or dynamic schema loading |
| `Engine` | Safe concurrent schema reuse and the bounded idle sessions its `SessionPool` holds | Shared active document state |
| Reusable `Session` | One owner's bounded scratch reuse | Overlapping calls or cross-session coordination |
| `xsderrors` | Stable category, code, cause, and source/document location | Policy inferred from message strings or logs |
| Browser worker generation | Cancellation, timeout, latest-request ownership, and stale-result suppression | Library-level asynchronous execution |

The principal state machines are deliberately linear or owner-local:

| Owner | States and only legal progress | Failure/cleanup invariant |
| --- | --- | --- |
| Compiler | normalize -> load closed graph -> plan/index -> compile/finalize -> seal | No engine before publication; failed sealing does not consume the build |
| Engine session pool | normalize -> checkout or allocate -> validate -> reset -> retain or drop | At most the idle sessions `SessionPool` holds, each within the session retention policy; concurrent calls never wait; a panic drops the checked-out session, because resetting and publishing it would put a defer on every pooled call, and the next call allocates a session instead; a zero or nil `Engine` fails with `validation.session` after normalization |
| Validation session | idle -> guarded document -> semantic or syntax-only processing -> reset -> idle | Overlap, and a zero or nil `Session`, fail with `validation.session` before input; every exit, a panic of the caller's reader included, resets the session before releasing the guard. The reset rebuilds document state from literals, so the session validates the next document whatever ended the last one |
| Element start | reader frame admitted -> parent content advanced, start assessed -> on the XML stack -> identity and attributes assessed | A failure ends the document and nothing is restored: the session is reset before it validates again. Semantic stop keeps the element on the XML stack to finish parsing |
| Schema source input | reading -> ended or failed -> finished (Finish or Discard) | One phase field; the frozen result is the only post-finish read; close failures join the read failure. The schema loader opens a source only in `acquireSource`, which ends the input on every exit, a panic of the source's reader or closer included, so an opened source is closed exactly once |
| XML stream | reset -> borrowed token -> advance/invalidate -> EOF/error -> detach | Borrowed bytes never survive advance; only token-boundary EOF is success. A document error from `Reader.Next`, `Reader.Start` or `Reader.MatchEnd` ends the input through one transition: the failed reader answers `Reader.ErrorPos` and `Reader.DiagnosticPos`, holds no token and no namespace binding, and rejects every further token transition as misuse until `Reader.Reset` or `Reader.Detach` |
| Namespace frame | admitted by `Reader.Start` -> matched end -> popped | The opaque top-frame capability is the sole pop authority; a consumer that rejects an element ends the document instead of removing its frame |
| Schema publication | mutable build -> validate -> consume/seal | Validation preserves build data; work stays charged; successful consumption is the only commit |
| Browser client | idle -> loading -> ready -> running -> ready; running -> loading on request timeout; cancel -> loading; loading/ready/running -> failed -> loading on start or validate; any -> disposed | One discriminated state owns the worker, timer, active request, and readiness promise; leaving a state releases them and invalidates the worker generation; the limit catalog survives respawn and failure |

## Authority And Navigation

Use the narrowest authoritative source that answers the question:

1. Explicit requirements, XSD 1.0, XML 1.0, and exported behavior are binding.
   XSD 1.0 means the 28 October 2004 Second Edition with its approved errata
   and the corrections `docs/spec/SOURCES.md` adopts. XML 1.0 means the edition
   XSD 1.0 cites, except that name characters follow the Fifth Edition
   (26 November 2008) everywhere, including `xs:Name`, `xs:NCName` and the
   regex `\i` and `\c` classes; the Fifth Edition rule that reads any `1.x`
   version as 1.0 is not adopted. `docs/spec/SOURCES.md` owns each boundary.
2. This file owns cross-module architecture: module ownership, boundaries,
   contracts, data flow, state transitions, lifecycle, resource policy, and
   rejected alternatives.
3. Code, Go doc comments, and tests own package-local mechanisms and prove the
   current implementation. A conflict with this file is architecture drift to
   resolve, not a second design.
4. `README.md` owns public usage. `docs/spec` records specification source
   authority, adopted corrections, and interpretation decisions; it bundles no
   specification copies. `tests/README.md` owns corpus and test-harness
   operation.
5. Plans describe proposed work and may not redefine current architecture.

For a change, start at the public or package interface named in the routing
table below, trace the single execution path to its state owner, then inspect
all callers, readers, writers, failure exits, limits, tests, and relevant history. Read
only the detailed module and flow sections reached by that route.

| Change concerns | Start at | Authoritative owner | Required adjacent inspection |
| --- | --- | --- | --- |
| Public compile, validation, source, option, or session behavior | root `compile.go`, `session.go`, `source.go` | root `xsd` interface; delegated policy remains internal | Public examples/tests, `xsderrors`, option normalization, affected capability |
| Diagnostic category, code, aggregation, location, or presentation | `xsderrors/codes.go`, `xsderrors/errors.go` | `xsderrors` | Every constructor caller and public diagnostic tests |
| Source opening, closing, resolution, identity, URI composition, or byte accounting | `internal/source`, `internal/uriref` | `internal/source` for acquisition; `internal/uriref` for valid references | Compiler graph loading, source tests, import-graph enforcement |
| XML syntax, positions, buffering, borrowed data, or declaration policy | `internal/xmlstream` | `internal/xmlstream` | Compile, validate, format consumers; stream boundary tests; parser fuzz/benchmarks |
| XML name, character, or whitespace classes; whitespace normalization, list fields, or QName splitting | `internal/lex` | `internal/lex` | Stream name scanning (`internal/xmlstream`), value lexical admission (`internal/value`), regex name escapes and character admission (`internal/xsdregex`), schema, validate, and format callers; name-class and datatype corpus; `internal/lex` benchmarks |
| Namespace admission or lookup | `internal/xmlstream` | `internal/xmlstream` | Stream lifetimes, compile/validate/format callers, namespace churn benchmarks |
| Schema syntax, graph planning, component semantics, or compilation budgets | `internal/schema` | `internal/schema` | `schemaBuild`, conformance corpus, publication, focused compile benchmarks |
| Published components, complex derivation, wildcards, substitution, or content algorithms | `internal/schema` | `internal/schema` | Both compile and validate callers, publication corruption/alias tests, schema/validation benchmarks |
| Simple-type derivation, lexical admission, facets, or value equality | `internal/value` | `internal/value` | Schema literal admission, instance validation, datatype corpus, value and `internal/validate` benchmarks |
| Element/attribute/content/XSI/identity behavior, recovery, or reusable-session state | `internal/validate` | `internal/validate` | Schema reads, public validation tests, corpus, race tests, affected allocation benchmarks |
| Formatting | `internal/format` | `internal/format` | Shared stream/namespace contracts, WASM adapter, writer failure tests, round-trip fuzz target |
| WASM, worker, page, or local-server lifecycle | `cmd/wasmxsd`, `web/js`, `cmd/xsdweb` | The narrowest listed adapter | Tagged response tests, worker generation/timeout tests, browser integration |
| A finite limit or retained allocation | Declaring option/constant, then allocating symbol | The module that first admits or retains the work | Below/at/above-limit tests, rollback/reset, opposing-shape allocation and retention evidence |

## Public Packages

- `github.com/jacoelho/xsd` is the facade package. It owns the exported
  compile, validate, session, option, and schema-source API, and adapts public
  options, source wrappers, resolvers, and sessions to internal types. The
  adapter normalizes nil resolver forms before they reach `internal/source`.
- `github.com/jacoelho/xsd/xsderrors` owns public diagnostics: structured
  immutable errors, aggregates, the category/code catalog, location decoration,
  the `Flatten` presentation projection, and the conservative
  `IsConclusiveValidation` and `IsUnsupported` classifiers. The three
  traversals are separate; their rules are in godoc.

Root `xsd` MUST NOT expose root-level diagnostics or formatting types/functions,
or name or alias an `xsderrors` or internal type in an exported declaration;
those belong to `xsderrors` and `internal/format`. A new root export is a
deliberate edit of the allowlist in `tests/phase_boundary_test.go`.

## Internal Packages

Internal packages MUST NOT import root `xsd`. Value and lexical packages MUST
remain below schema and validation packages.

### `internal/source`

`internal/source` owns schema source primitives (bytes, opener, file), bounded
acquisition, consulting the custom resolver and its miss rule, built-in
local/generic fallback, resolution context, and source identity (`Key`). It
owns no XSD vocabulary or graph policy.

- Local paths are slash-separated on every supported target, so no code
  converts between `/` and an OS separator; `forbidigo` rejects the
  `filepath` and `os` separator APIs module-wide. OS paths and `io/fs` paths
  share the separator but not the rooting or cleanliness rules: an `io/fs`
  path is unrooted and clean, which an OS path need not be.
- `Source.OpenInput` is the only opening path and `Source.ResolveFrom` the only
  reference-resolution path. `internal/schema` has one source-loading path that
  must not bypass or duplicate either.
- Content identity is `ReadResult` byte count plus SHA-256, compared by
  `internal/schema` across reopenings: a collision-resistance assumption, not
  exact equality. `Source.SharesContent` is the one proof of equal content
  that reads nothing: two in-memory sources over the same bytes, which a
  source and a copy of it are and non-empty sources built by separate
  `Bytes` calls never are.
- Resolver spelling and built-in fallback capability are tracked separately
  (`ReferenceBase`); a valid reference a backend cannot represent is an
  unavailable optional hint, not an error. A custom resolver is consulted for
  every admitted reference: when an `xml:base` cannot be composed with the
  base in scope, its base spelling is empty and the call is still made
  (`TestResolverIsConsultedWhenXMLBaseCannotBeComposed`). The built-in
  fallback has two outcomes for an admitted reference, an identity or
  unavailable (the empty string), and never rejects; `uriIdentity` states
  which authorities it represents. `ReferenceBase.WithXMLBase` fails
  only when `uriref` breaks its `Resolve` contract, an `internal.invariant`.
- A composition costs time and memory linear in the bytes of the base and the
  reference, whatever path segments those bytes spell, so this module composes
  only on request and keeps no base, and neither it nor `uriref` lists the
  segments of a path: each writes its result once, into the buffer it removes
  the dot segments in (`removeURLDotSegments`, `appendMergedPath`). A
  reference beside a local file is put in normal form in such a buffer, which
  is on the stack up to 4 KiB of escaped text, and written once behind its
  directory (`normalLocalReference`, `localReferenceAbove`). The path
  cleaner of the standard library cleans that directory alone, and
  `directoryAbove` climbs the cleaned directory by its separators, so a
  parent segment costs no write; a reference spelled in its normal form
  beside a file without a directory is read as spelled and copies nothing.
  The local path a custom resolver receives is joined as one string that the
  cleaner copies only when it changes it (`localReferenceUnder`). What
  follows a cleaned path, the separator of a directory, a query or the rest
  of a base, is written with it in one write (`localPathText`). A canonical
  local path is canonicalized again without a write
  (`canonicalLocalName`): the cleaner is given a path without the `./`
  that keeps it a local name, which it would copy the path to remove, and
  the result is the text of the argument wherever the argument spells it.
  So the key of a composed target is that target, the directory of a
  composed base is read as it is (`directoryAbove`), and a join writes the
  `./` its path needs in its own write (`joinedLocalPath`).
  `ReferenceBase.CompositionBytes` is the size of a base and a reference in
  the resolver spelling and again in the built-in one, as XLink escaping
  lengthens it, which the schema loader charges to its reference text budget
  before it calls `WithXMLBase` or `ResolveFrom`. Which base the built-in
  backends compose a reference with is one decision (`builtinBase`) that the
  composition and its charge both read, so a base is never read uncharged
  (`TestCompositionBytesCountBothSpellingsOfTheBaseAndTheReference`). The
  bytes a composition may allocate for each byte charged are published in
  [Compilation](docs/RESOURCE_LIMITS.md#compilation), with the writes of
  each spelling that each way of resolving a composition makes
  (`TestACompositionWritesEachSpellingAsOftenAsPublished` holds each
  resolver count by itself, in a row whose text is long in that spelling
  alone, and a built-in count by itself only beside a composed directory and
  beside the rest of a base: the others are what the bytes of a row leave
  above its resolver count, as the row of the test in
  [Tests And Enforcement](#tests-and-enforcement) says;
  `TestAnEnumeratedCompositionAllocatesInProportionToItsCharge` holds the
  bound for the compositions generated from the parts of a source name and a
  value that reach each way a composition is resolved, and
  `FuzzACompositionAllocatesInProportionToItsCharge` for the compositions
  the fuzzer makes from a sample of them). `ResolveFrom` hands
  the custom resolver the base and the location as they are and composes only
  the built-in spelling of the location, which is the key of the document it
  names and is not canonicalized again (`TestABuiltinTargetIsItsOwnKey`;
  `FuzzResolveFromAdmittedReferences` holds it, and that a key is its own
  key, for the names and references it generates). What it allocates is
  therefore bounded by the built-in part of the charge alone, which is how
  both measure it: the resolver spelling of a base can be a few
  bytes beside a built-in spelling of any length, where the path cleaner
  and the URI normal form remove different segments.
- `Source.ResolveFrom` marks a failure of the custom resolver by its origin
  (`ResolverFailure`): the error the resolver returned, or its answer of a
  source without a name. The schema loader reports a marked failure as
  `schema.read` at the reference with the resolver's error as cause, whatever
  that error's chain holds, and returns any other failure of resolution as it
  is, so a resolver that surfaces an earlier xsd diagnostic, an
  `internal.invariant` included, is never taken for a defect of this module
  (`TestResolverFailureCarryingAnInternalDiagnosticIsAReadFailure`).
- An `Input` knows its byte bound, not which option set it: crossing the
  bound sets `ReadResult.LimitExceeded`, and `ReadResult.Err` holds only what
  the source's opener, reader and closer returned, or why the source gave no
  reader, with no diagnostic code. The schema loader, which
  derives the bound from `MaxSchemaSourceBytes` and the remaining
  `MaxSchemaTotalBytes`, names and locates the limit, gives a read failure
  its one `schema.read` code, and joins the source's errors to it.
- `Key` and the built-in fallback give a URI one identity spelling
  (`uriIdentity`): its XLink-escaped spelling in the normal form of RFC 3986
  section 6.2.2, which this module writes from the components `uriref`
  parsed. A source named `urn:doc:é` is therefore the document a
  `schemaLocation="urn:doc:é"` resolves to
  (`TestAReferenceSpelledAsASourceNameResolvesToItsKey`), and source names
  that differ only by that escaping, such as `urn:a b` and `urn:a%20b`, are
  one identity, under which different content is a `schema.reference` error.
  Only the ASCII letters of a host change case, user information is
  normalized like a path, and a source name that is not a URI reference is
  its own key. The built-in backends represent no authority whose port is not
  decimal digits, or whose host holds a colon outside an IP literal or an
  escaped ASCII character
  ([I-053](docs/spec/INTERPRETATIONS.md#i-053--a-reference-the-built-in-backend-cannot-represent-is-an-unavailable-hint)).
- A file URI names a local file when its normal form has no host or the host
  `localhost`, no query or fragment, and no escaped `/` or NUL in its path.
  Its identity is then that file's path, which `uriIdentity` decodes from the
  normal form. The normal form decides it and the spelling never does, so
  `file:///d/x%2Fy/../b.xsd` is `/d/b.xsd`, the file an include of it opens
  (`TestAFileURINamesALocalFileByItsNormalForm`,
  `TestIncludeOpensTheLocalFileItsNormalFormNames`).
- A reference without a scheme beside a local file is a file URI reference
  and names what it names beside the file URI of that file
  (`normalLocalReference`): with an authority or an absolute path it is
  the file URI it spells, and a relative path is the path `uriref` composes
  in the normal form `uriIdentity` gives it, so the dot segments it spells
  are removed before the ones its escapes spell, and a parent segment removes
  an empty segment or one that holds an escaped `/`. Only the directory of
  the file stays a local path, which a parent segment that leaves the
  reference climbs as the path cleaner of the standard library does.
  `decodedLocalPath` is the one place that refuses a path for an escaped
  `/` or NUL, and it reads only a normal form
  (`TestAReferenceBesideALocalFileNamesAFileByItsNormalForm`;
  `FuzzResolveFromAdmittedReferences` compares each reference it generates
  beside a path and beside the file URI of that path).
- An `xml:base` beside a local file leaves the base it leaves beside the
  file URI of that file: one normal form (`normalLocalReference`) gives a
  location its document (`resolveLocalDocument`) and an `xml:base` its
  base (`resolveLocalBase`). A base that is a local file is its path. A
  base that holds a query, or whose normal form keeps an escaped `/` or NUL,
  is no local file and stays what the URI is (`fallbackBase`): the local
  directory its path reaches and the path under it, escaped and in normal
  form with its empty segments. It is the document of no reference, and a
  reference with a path composes with it through the same normal form, so
  `b.xsd` under `a//../?q` is `a/b.xsd`, `../b.xsd` under `a//?q` is
  `a/b.xsd` and `../b.xsd` under `x%2Fy/` is `b.xsd`. The spelling a custom resolver receives (`resolverBase`)
  decides no built-in target. An `xml:base` whose authority names another
  host, or has no path, leaves the built-in backends no base beside a local
  file (`TestAReferenceBesideALocalFileNamesWhatItNamesBesideTheFileURI`
  and `FuzzResolveFromAdmittedReferences` compare each reference under
  `xml:base` values beside a path and beside the file URI of that path;
  `TestIncludeUnderAnXMLBaseThatIsNoLocalFileOpensTheFileItNamesBesideTheFileURI`).

### `internal/uriref`

`internal/uriref` owns XSD 1.0 URI-reference validity after XLink escaping,
fragment syntax, and raw-preserving RFC 2396 composition. `Resolve` composes by
RFC 2396 section 5.2 with the five repairs of
[I-058](docs/spec/INTERPRETATIONS.md#i-058--uri-composition-is-rfc-2396-section-52-with-a-closed-list-of-repairs);
one changes an RFC 2396 Appendix C result, a reference with an empty path
keeping the base path. `Reference.Raw` is the
datatype value (`internal/value`) and custom-resolver spelling;
`AppendEscaped` writes the spelling `internal/source` canonicalizes for source
identity (`Key`) and for the built-in fallback, so the characters XLink
escaping encodes decide which source names are one identity
(`TestKeyOfANameEqualsKeyOfItsPercentEncodedSpelling`). Local source names and
Unix paths never enter `Reference`; a scheme-bearing source name is parsed as
a URI base and for its key. `HasScheme` is the one reading of the scheme
grammar: `internal/source` classifies a source name as local or URI with it.
`IndexDotSegment` is the one reading of a dot segment, which composition and
identity each remove by their own rule.

`Check`, which admits anyURI literals for `internal/value` and
`internal/schema`, accepts exactly the references `Parse` accepts, including
a bare empty authority
([I-051](docs/spec/INTERPRETATIONS.md#i-051--a-bare-empty-authority-is-an-anyuri)).
Every `Reference` that `WithoutFragment` or `Resolve` returns is one `Parse`
accepts; `Resolve` fails only with `ErrOpaqueBase`, for a non-empty relative
path against an opaque base (enforced by
`FuzzResolveAdmittedFailsOnlyOpaqueBase`).

### `internal/schema`

`internal/schema` owns schema syntax and diagnostics, graph loading and
planning, chameleon contexts, component compilation, and immutable publication.
It parses `internal/source` inputs through `internal/xmlstream` into a closed
graph before compiling; planning performs no I/O. `internal/value` owns builtin
IDs, effective facets, literal evaluation and constructor-use IDs;
schema owns facet admission, final constraints and schema-use policy.
`workBudgetKind` lists the work of the three compilation budgets.
`MaxSchemaDependencySteps` bounds loading, planning, registration and
resolution, and the records compiled components retain: content-model
particles and models, compiled content-model tables, attribute-use sets and
wildcard namespaces. It also bounds how often the compiler reads a long
namespace name: `nameInterner` charges each lookup of a namespace name,
for the name of a declaration, a reference, an identity XPath name test, a
wildcard namespace or a namespace a literal names, one step for each 4 KiB
of the name, and `compiler.referenceQName` charges its import check the
same. `MaxContentModelAnalysisSteps` bounds the content-model work of the
whole compilation, and through the work spent on one model the
heap its automaton construction uses. `MaxSchemaPatternAnalysisSteps` bounds
the steps `internal/xsdregex` spends building character sets and tables for
the distinct pattern texts of the whole compilation. [RESOURCE_LIMITS.md](docs/RESOURCE_LIMITS.md)
gives the bound per step. The admission comment above `appendWildcard`,
`appendModelParticles` and `contentModelCompiler` state what is charged when a
record is retained. Spent work is never refunded, and the builtin components
spend none of the caller's `MaxSchemaDependencySteps`, so every
dependency-limit failure has a schema document to locate it.

A chain of component dependencies holds at most 1,024 components
(`maxComponentDependencyDepth`), a fixed bound on the stack of compilation,
restriction normalization and the walks along value dependencies.
`componentScope` owns the count and its one diagnostic
(`errComponentDependencyDepth`). A dependency that compiles inside a
component's scope opens its own scope; one that compiled earlier extends the
scope by the dependency depth recorded when it compiled. A chain therefore
counts the same components whichever of them compiled first, and a schema is
admitted or rejected whatever the names and the order of its declarations. An
element declaration only reserves its complex type, so that reference is no
dependency and recursive content is not a chain. The value builder gets the
same bound as `BuilderOptions.MaxDepth`, and `schemaValueError` reports its
`ErrDepthLimit` with the same diagnostic.

`RuntimeName` is constructed only by `Schema.ResolveName` (from an instance
name) and `Schema.ResolveSymbols` (from the same name and the symbols the
reader read with it, returning what `ResolveName` would without the lookups),
and it renders every
attribute and element diagnostic name through `Quoted`, as one expanded
name. The zero value is the absent name. A `RuntimeName` holds the ID of its
namespace whenever the name table interns that namespace, whether or not the
schema knows the local name, so an identity name test and a wildcard
(`WildcardView.Allows`) find and compare a namespace by ID and read no
namespace name. A namespace the schema does not intern has an ID no
namespace takes: it is in no wildcard's list and is not the one `##other`
excludes.

Content-model checks follow
[I-026](docs/spec/INTERPRETATIONS.md#i-026--element-declarations-consistent-counts-declarations),
[I-028](docs/spec/INTERPRETATIONS.md#i-028--content-model-checks),
[I-042](docs/spec/INTERPRETATIONS.md#i-042--empty-choice),
[I-050](docs/spec/INTERPRETATIONS.md#i-050--unique-particle-attribution-applies-to-the-content-models-of-complex-types)
and
[I-052](docs/spec/INTERPRETATIONS.md#i-052--unique-particle-attribution-compares-particles-a-required-empty-choice-cuts-off);
the doc comments of `contentModelNode` (lowering), `validateContentRestriction`
(restriction), `checkContentModelUPA` (Unique Particle Attribution) and
`compileContentModels` (automaton construction) own the mechanisms.

Publication keeps a content model, attribute uses or evaluation program only
for what an instance can reach. An instance names only
global components (root, `xsi:type`, wildcard, substitution member), so a
complex type or identity constraint no walk from them reaches is detached. A
detached complex type keeps its ID and derivation record, and a detached
identity constraint its ID, for keyref `refer` and diagnostics, but neither
keeps a content model, attribute uses or evaluation program. An unreached simple type
keeps its ID, derivation record and value-program slot, and validating it
reports `value.ErrMetadata`. Unreached element declarations are not published,
and every published holder names elements only by published IDs, so
validation sees only published element IDs. Unique Particle Attribution,
restriction and automaton construction still cover unreached components, so
reachability changes no verdict. `detachUnreachableComponents` and
`publishedElements` own the decision.

Every diagnostic about schema document content carries the document path, line
and column. Two other kinds carry less: a failure to obtain an explicit
document (it cannot be opened or read, or exceeds `MaxSchemaSourceBytes`)
carries its path only, and a failure about the source set (no sources, more
than `MaxSchemaSources`, a source without a name) carries none; a referenced
document that cannot be obtained is located at its reference. A failure is
located at the innermost component being compiled, not at the referring site;
a charge made at a reference before that component is entered keeps the
reference location. A content-model violation inside a referenced group is
located at the first model in compilation order whose check reaches it (see
Rejected Alternatives). A definition cycle of complex types, simple types,
model groups or attribute groups is a property of the definition
(ct-props-correct.3, st-props-correct.2, mg-props-correct.2,
ag-props-correct.3), so it is located at the top-level definition the cycle
re-entered and names it, never at the base or group reference that closed the
cycle: `schemaComponentCycleError` and `schemaComponentRecursionError` take
that definition and own the location. A `schema.limit` failure raised after loading and
outside every component is set-wide: target-context planning locates it at
the document being added or whose references it is walking, and the rest at
the first explicit root document by name. Loading locates its dependency
charge at the reference being resolved, its reference text charge at the
element whose `xml:base` or `schemaLocation` it composes, and a
`MaxSchemaReferences` failure at the document whose references exceed it. The loader's two requests own load
locations: `schemaReferenceRequest.locate` places a failure to resolve a
reference at that reference, and `schemaSourceRequest.locate` places a
failure to obtain or admit a source (open, read, close, `MaxSchemaSources`,
either byte limit, differing content) at the reference that reached it, or at
its name when it is explicit. `componentScope` locates the failures inside a
component and `locateSetWideLimit` the set-wide ones.
Publication consumes the build only on success; `*schema.Schema` exposes only
immutable derived reads.

Schema-document diagnostics have an order. A violation has one decision point,
and a compilation reports the violation whose decision point comes first. Two
tiers hold the decision points, and one criterion assigns every rule to one of
them.

A rule of any kind (Schema Representation Constraint, schema for schemas, or
Schema Component Constraint) is parse tier when every input it reads is on the
tag or in earlier content of the same document. A Schema Component Constraint
is parse tier only when, in addition, every value of the constrained property
that can violate it is written by one tag and never produced by resolution,
derivation or the including context; a value the processor synthesizes as a
constant (the 1..1 particle of an extension, a builtin component) cannot
violate it. Occurrence bounds, attribute declaration names and selector and
field paths qualify. All Group Limited through a group reference does not, and
neither does the XMLSchema-instance target namespace of an attribute
declaration, whose chameleon form takes the namespace of the including
document. A rule is classified once: when any form of it needs resolution or
set-wide context, the whole rule is compile tier, unless the specification
states the forms as separate constraints, as it does for the occurrence ranges
the schema for schemas gives `xs:all` and its elements and All Group Limited.

The parse tier decides while a document is read, at a start tag (`admitStart`)
or an end tag (`completeTypedNode`). Its violations are reported in document
order of their decision points and, at one decision point, in this stage order.
At a start tag:

1. the root element is `xs:schema`;
2. unsupported vocabulary (`rejectUnsupportedVocabulary`): an XSD 1.1 element
   or attribute, or `xs:redefine`;
3. character data earlier in the parent;
4. the parent's content admits the child: no foreign element, the annotation
   rules, then the parent's child order (`childOrderState.accept`), which also
   rejects a facet the restriction already holds (src-single-facet-value;
   `xs:pattern` and `xs:enumeration` may repeat) and an inclusive bound
   beside the exclusive bound of its side (the constraints minInclusive and
   minExclusive, maxInclusive and maxExclusive);
5. the element's own attributes in the order written. For each attribute:
   that the element may have it in this placement (`schemaElementAttributeAllowed`,
   `misplacedSchemaAttributeError`), then its value: the name syntax of `name`
   and `id`, an `id` the document already declares, the lexical form
   (`admitLexicalAttributeValue`); for `minOccurs` and `maxOccurs` the
   lexical form and then the range the schema for schemas gives `xs:all` and
   an element directly in it, whatever the count's magnitude
   (`occurrenceAdmission`); for the `value` of a size facet, `xs:whiteSpace`
   and `xs:pattern` its integer and uint32 cap, its mode, and its regular
   expression with the `MaxSchemaPatternAnalysisSteps` and
   `MaxSchemaPatternRetainedBytes` charges
   (`admitFacetValue`); for the `fixed` of a facet its boolean form and for
   `use` its mode (`admitParsedAttributeValue`); for `xpath` the path grammar and the
   prefix bindings of its name tests, branch by branch from the left
   (`admitIdentityXPath`); the lexical form and prefix binding of a QName; and
   anyURI syntax;
6. the attributes the placement requires (`checkRequiredSchemaAttributes`),
   then the attributes that exclude each other
   (`checkValueConstraintAttributes`): `default` with `fixed`, and `default`
   with a `use` other than optional; then `minOccurs` not greater than
   `maxOccurs`, each written or by default, compared exactly whatever their
   magnitude, and then `minOccurs` against uint32 and a finite `maxOccurs`
   against uint32 and `MaxFiniteOccurs` (`occurrenceAdmission`), except on
   a model group reference, whose `xs:all` range, relation and caps compile
   in that order once the group it names resolves (`completeReference`);
   then an
   attribute declaration named `xmlns` whose `use` is not prohibited
   (`checkAttributeDeclarationName`).

At an end tag:

7. character data in the element;
8. the children the element requires (`childOrderState.rejectMissingChild`).

Malformed XML and the parse limits are reported where the reader meets them, in
the same document order. Documents are read one at a time, explicit sources in
name order and then referenced documents as the loader reaches them, so the
parse-tier violations of one document precede those of the next, and a loading
failure is reported when the loader reaches its reference.

The compile tier decides after every document of the set is read, so a
compile-tier violation is reported only when no document has a parse-tier
violation. A reference violation (src-include 2.1, src-import) is compile
tier: it loses to a parse-tier violation in any document of the set, whether
the referrer declares a targetNamespace, is chameleon or is an explicit root. Each compile-tier rule has a reason the criterion names: reference
resolution and import authorization (resolution); duplicate components and
attribute uses (set-wide uniqueness); cycles, derivation and `final`
(resolution); whether the base type admits a facet, a facet's value against
the base type, and a value constraint against its type (type-dependent value);
All Group Limited through a group reference (resolution); the content model
rules: Unique Particle Attribution, Element Declarations Consistent and
restriction (content-model analysis); and the XMLSchema-instance target
namespace of an attribute declaration (chameleon namespace).

Identity-constraint names are one schema-wide symbol space per target
namespace (Structures §3.11.1). Every constraint of every document context is
declared by expanded name, rejecting a duplicate name, before any component
compiles (`declareAllIdentityConstraints`), so a keyref `refer` resolves
against every name, whichever component holds the keyref or the referenced
constraint. Every component name takes its name ID in compilation order.
`MaxSchemaNames` does not count anonymous types, which intern no name;
`MaxSchemaInstantiatedNodes` bounds them, since each takes at least one source
node occurrence of its own. `newCompiler` seeds the built-in components under
no name cap, then `nameTable.limitNames` rejects a positive `MaxSchemaNames`
below the names they interned as `schema.option` before any source is opened,
and otherwise caps the rest of compilation, so a `schema.limit` breach of the
name table always happens while a schema document is compiled.

Each rule has one owner: one function, called at the tag that decides it,
whose product the tag's typed source record stores and compilation reads.
Compilation reads as admitted resolved QNames, occurrences, `use` modes, a
facet's size, whiteSpace mode, compiled pattern and fixed flag, booleans,
forms, block and final sets, the schema defaults, a wildcard's namespace
syntax and processContents mode, and the `schemaLocation` and `xml:base`
references. No attribute value is parsed a second time, and white space is
collapsed once, where the schema reader builds the attribute
(`normalizeSchemaAttribute`), so `uriref` receives `xml:base` and every
anyURI attribute collapsed. `admitXMLAttribute` alone checks `xml:base`,
`xml:lang` and `xml:space` on every XSD element
([I-060](docs/spec/INTERPRETATIONS.md#i-060--xml-namespace-attributes-on-schema-documents)). `##targetNamespace`
stays symbolic in an admitted wildcard, because a chameleon document compiles
once per target namespace it adopts. A compiled wildcard holds its namespace
constraint in one of three forms (Structures §3.10.1): any, the negation of
one namespace, or a sorted set in which the empty ID is the absent namespace.
`##local`, `##targetNamespace` and a literal list that denote one set compile
to the same record, so every set operation
compare sets, never spellings
(`TestSpellingsOfOneWildcardNamespaceSetBehaveAlike`). Each distinct pattern text is compiled once, at the
first facet that names it in document load order, and charged against
`MaxSchemaPatternAnalysisSteps` and `MaxSchemaPatternRetainedBytes` before it
is kept, so a breach of either is reported at that facet's start tag. A selector or field path is parsed once, at its start
tag: prefixes resolve against that tag's namespace scope, and an unprefixed
name test has no namespace whatever the including target namespace. Path
names are interned when the identity constraint compiles, so a
`MaxSchemaNames` breach on a path name is a compile diagnostic at the selector
or field, after every syntax diagnostic. A `default`, `fixed` or enumeration
`value` holds QNames only if its type says so, which is known when the type
compiles and the tag's namespace scope is gone; the tag copies the default
namespace and the binding of each prefix those values spell
(`valueNamespaces`), and compilation resolves the values from that copy.
The copy holds, with each binding, the number the document's reader gives the
namespace declaration (`valueBinding`, `Reader.NamespaceDeclaration`), so
the parser tells declarations apart without reading a namespace name,
whatever the number of tags and values under one and however often a nested
declaration shadows it.

`internal/schema`, `internal/value` and `internal/validate` export only
identifiers consumed outside their package: for schema the published read
surface plus `Compile` and `Options`. Types in exported signatures
stay exported; everything else is unexported; external test packages reach
internals only through aliases in `export_test.go`. Comparison of an instance value with a
fixed value, for attributes and elements, is owned by `internal/validate`
(`fixedValueEqual`, value space, identity required). Comparison of a derived
fixed constraint with its base is owned by `internal/schema`
(`fixedValueConstraintEqual`: value space when both are typed, their strings
otherwise).

Contracts `internal/validate` relies on:

- `Schema.ElementStart` and `Schema.TypeStart`: one read starts an element.
  `ElementStart` returns a declaration and fills a `TypeStart` with the start
  of its declared type; `TypeStart` fills the start of an effective type under
  a declaration, for `xsi:type`, or under none. Each is computed on the call
  from the element, type, content-model and attribute-use rows into a record
  the session owns, so nothing is retained per declaration and a declared or
  `xsi:type` start copies no start record. `AnyTypeStart` is read once at
  publication, so a start that falls back to `anyType` cannot fail.
- `TypeStart.Frame` (`ElementFrameRead`): effective-type text policy, simple
  content and initial content state; the declaration, not the `xsi:type`, owns
  default/fixed. `ElementTextContent.ValueConstraint` is the one read of that
  constraint: it returns an `ElementValueConstraint` (value, fixed or
  default, and the declared type that validated it) exactly when the
  declaration has one, because the frame points at the record
  `elementReadTable` publishes, so no frame can claim a constraint the schema
  does not hold. A complex-type start always carries a content model: a
  published complex type without one starts no frame, and validation reports
  the failed start as an internal invariant. A simple-type start carries none.
- `TypeStart.EmptyAttributesComplete` owns the rule that an element with no
  attributes needs no attribute validation: its type requires no attribute
  and supplies no default or fixed value validation can observe.
- `AttributeUseSetRead.AbsentValueSlots` owns which default and fixed values
  an element start reads for the attributes the element omits: those
  validation can observe. The ID and IDREF tables observe a value that carries
  document identity. An identity-constraint field observes any other value,
  when a field path of the schema can select the attribute's name and a
  selected node awaits its fields at a base depth from which an attribute
  field path of the schema reaches the element; the session passes that last
  fact as the argument, from `identityEvaluation.awaitsAttributeFields`,
  which reads the base-depth window of attribute field dispatch. A field
  path that names the attribute observes its value. A path that ends in `*`
  or `p:*` observes two values of an element and no more, because a field
  that selects a second node is in error whatever it selects after it
  (cvc-identity-constraint clause 3): `attributeFieldObservers` counts the
  uses that give every element of the type a value, written or absent, and
  lists a use that only such tests select while fewer than two of the uses
  before it are selected by every one of those tests. It reads the dispatch
  index, which holds a `p:*` test under the ID of its namespace, and no
  name, so a use costs the same whatever the length of its namespace name.
  Publication lists a slot only for an observer, so an element start visits
  neither a required use nor a value nothing reads.
- `Schema.LookupTypeDerivation` answers the derivation check of an `xsi:type` from
  the published index and takes no caller state, so a session holds none. A
  complex or restriction step is an interval comparison. A union base is one
  binary search over the members a derivation can pass through from it, which
  publication orders by pre-order number and prunes to disjoint intervals
  (`unionMemberLists`); no query reads a member list. The lists are a second
  copy of the members, since the value program keeps them in the order a
  value is tried against them; unions of one member set share one list, and
  a restriction without facets has the list of the union it restricts. A
  member that is itself a union without facets is reported as an internal invariant: the
  compiler replaces it by its members (`appendFlattenedUnionMember`).
- `Schema.NextContent` is the whole child step: it selects the child's
  assessment and, when a particle accepts the child, advances the parent's
  `ContentState` and marks its `xs:all` term in the caller's `ContentScratch`
  in the same call. A child no particle accepts leaves both as they were,
  which `ExpectedContent` and the lax recovery of that child read.
- `Schema.CompleteContent` decides an element end from the `ContentState`
  alone, in work that does not depend on the content model: a DFA state is
  its row and occurrence count, and an `xs:all` state counts the terms that
  accepted a child and the required ones among them, which the step adds as
  it marks a term. The term marks are read by the step, which refuses a term
  twice, and by `ExpectedContent` on the failure path.
- `AttributeUseSetRead`: ordered required slots, the absent-value slots of
  the bullet above, and `HasIDUse`; XSI value constraints are omitted ([I-007](docs/spec/INTERPRETATIONS.md#i-007--xsi-attribute-uses-and-psvi-contributions)).
  `LookupDeclaredUse` answers a name with the slot of its use and a
  `DeclaredAttributeUse`: the type, whether it is unavailable, its
  `value.InputRequirements`, and the value it fixes, if any
  (`DeclaredAttributeUse.FixedValue`), read from the use's one constraint
  pointer, so a use cannot be fixed without a value. Publication packs those
  type facts into the padding of the use record, so an attribute occurrence
  looks up no type and the schema retains nothing more. The rest of a use is
  read by slot (`UseAt`). A
  derived type holds a record for every use it inherits, so the record holds
  what an occurrence reads and a pointer to the value constraint, of which
  the schema keeps one read for all the uses that share it; a use's name is
  formatted on failure from the diagnostic names (`DiagnosticName`).
- Value constraints carry an owner-typed cache, application text and a
  namespace projection; under a changed `xsi:type`, validate revalidates the
  text locally.
- Identity dispatch programs are the identity read surface; validate owns only
  active scopes and scratch.

Caller-visible policy: XSD/XSI references need no import ([I-006](docs/spec/INTERPRETATIONS.md#i-006--xsdxsi-schema-references));
XML/XLink declarations come only from supplied sources; XSI attribute
declarations are intrinsic; an unresolved `type`, `itemType` or `memberTypes`
loads and fails assessment of the items that use it, an unresolved
`substitutionGroup` loads and leaves the member without an affiliation, so a
member without its own type validates as `anyType`, and other unresolved
references are rejected
([I-023](docs/spec/INTERPRETATIONS.md#i-023--unresolved-references)).

### `internal/value`

`internal/value` owns simple-type semantics as one immutable program: lexical
normalization, primitive values, lists, unions, facets, canonical text, typed
equality, and ID/IDREF projections. Schema declarations keep only component
metadata and value-program type IDs. No other package parses simple values,
evaluates facets, or defines value equality. `internal/validate` evaluates an
XSI attribute through the simple type its intrinsic declaration carries; it
splits a schema-location hint into items itself, because each item is a
separate evaluation with its own work budget and diagnostic, and composes the
list's identity key and identity text length from the item values with
`ListIdentity`, the one owner of list identity composition, which list
evaluation uses too. Fixed-grammar boolean syntax in
schema documents and `xsi:nil` is parsed with `ParseBooleanValue`; only
`minOccurs`/`maxOccurs` and facet integer arguments are parsed by their syntax
owner, `internal/schema`, because no value-owned parser exists for them.

- **Construction.** The schema compiler drives `Builder` (`Reserve`,
  `Complete`, `SealKeeping`) and supplies its construction limits.
  `Complete` takes a restriction of a base, a list of an item or a union of
  members, each with its facets; a restriction gets its variety, primitive,
  builtin kind, item, members and whitespace from the base, and a facet is
  declared exactly when its field holds one, so the compiler cannot state
  structure or presence that disagrees with the builder's. `Complete`
  returns `ErrMetadata` for a list item that is a list or a union with a
  list member, which the compiler rejects first as a schema error.
  `SealKeeping` keeps every type's ID but drops the definition of each type
  the compiler did not reach, after checking that no kept type's base, list
  item or union member is dropped. Evaluation and diagnostics read those
  references, and evaluation the type it evaluates once a lookup admitted it,
  with `recordedTypeDef`, which has no miss; a lookup of a caller's ID reports
  its miss as `ErrMetadata` or a false `ok`. `Complete` looks up type IDs
  in one step, `admitCoreDependencies`, which returns an `admittedSpec`: the
  definitions of the base, the list item and the first union member of the
  completed type, and what it takes from its constituents. The later steps
  (`definition`, `compileFacets`, `readsBorrowedText`) take that value and
  no type ID, so none has a miss to answer, and
  `internal/value/type_lookup_miss_guard_test.go` rejects a type lookup on a
  path from `Complete` outside admission. The base, item and member references
  between committed types form no cycle, so `internal/schema` walks them without a cycle guard:
  `Complete` commits a type only after the types it names, and `Truncate`
  refuses to remove a type that a remaining type names. `Complete` also
  bounds the dependency depth of a type (`BuilderOptions.MaxDepth`,
  `ErrDepthLimit`), so evaluation, which nests along the committed type
  graph, checks no depth of its own. A facet literal
  reaches `Complete` only as the value the builder admitted against the
  restriction base, so `FacetSpec` holds no text and only a restriction can
  declare a bound or an enumeration. `Builder.AdmitEnumeration` admits a value
  of the base, every facet of the base included; enumeration and
  value-constraint literals (`Builder.Validate`) and instance values have the
  same value semantics. `Builder.AdmitBound` admits base value-space
  membership, or, for a `minExclusive` or `maxExclusive` equal to the base's
  effective same facet, only the base's patterns and other bounds; the base's
  non-bound facets are checked before its bounds. `Complete` accepts a literal
  only from its own builder, for the base it restricts and, for a bound, the
  facet that holds it (`ErrMetadata` otherwise), and a `Truncate` invalidates
  the literals admitted against user types before it. `Complete` therefore
  evaluates no text and runs no caller code. The compiler admits a literal
  while reading the facet, so the diagnostic names the literal; the
  valid-restriction clauses against inherited bounds and the
  lower-versus-upper and fixed-facet checks belong to `Builder.Complete`'s
  restriction derivation, located at the simple type. The lower-versus-upper
  check covers the pairs that hold a bound the step declares, because the base
  proved the others when it completed; a step that declares no bound compares
  none.
  `Builder` charges every retained allocation of a completed type against
  `MaxStorageBytes` (`ErrStorageLimit`); `internal/schema` derives that budget
  from `MaxSchemaTotalBytes` and `MaxSchemaInstantiatedNodes`. A type holds
  the last pattern group a value must match, and each group names the group
  before it (`patternGroup`). A restriction declares at most one group
  (`FacetSpec.Patterns`) and retains only that one, every type derived from a
  base shares the base's groups, and
  the patterns of a restriction chain cost storage linear in its depth. A
  value is matched against every group, a base's before those a restriction
  adds, so the group that first fails or exhausts the pattern budget does not
  depend on how the groups are stored. A restriction of a union shares the
  union's member IDs, which no type writes once it is committed, and reads
  its base in place of them: the identity it carries and its need of a QName
  resolver are the base's, and `Truncate`, `SealKeeping` and the compiler's
  reachability walk reach the members through the union that declares them
  (`typeDef.declaredMembers`). The compiler's derivation record names the
  same member IDs (`ConstructorUses.Members`), so a restriction of a union
  costs no work and no allocation that grows with the union, and
  `MaxSimpleUnionMemberEntries` counts the members of union definitions
  alone. A union that names such restrictions as member types reads the list
  they share once (`appendFlattenedUnionMember`): for each member type that
  is a union without facets it finds the union that declares the list
  (`unionMemberListOwner`), one step of `MaxSchemaDependencySteps` for each
  restriction between the two, and reads the list for the first member type
  that leads to that union only. A type keeps
  on each side of its
  range the nearest declared bound of each kind, inclusive and exclusive
  (`sideBounds`), each the record of the step that declared it, so the bounds
  of a restriction chain cost storage linear in its depth. A value is ordered
  against one bound a side, the nearest declared. `Builder.AdmitBound` admits
  a bound literal as a value of its base, or as a restatement of the base's
  exclusive bound of its facet, and the order is transitive, so a value within
  the nearest bound is within every bound declared before it. That holds for
  `xs:time` too, whose literals are admitted by value although its
  same-side restriction clause orders them by un-wrapped time. The earlier
  bound of the other kind is kept for restriction derivation, where a fixed
  facet and a restated exclusive bound name a bound by its kind. A type
  checks only the
  enumeration of the nearest step that declares one, and its diagnostic lists
  that step's literals: every literal of a step is a value of its base, so a
  value equal to one satisfies each enumeration the base inherits. A sealed
  program keeps of an enumeration literal its equality key and its canonical
  text, not the
  evaluation record: membership compares keys, by lookup in a group of eight
  or more literals, and diagnostics list the text. A list value builds its
  key as its items are accepted and keeps no record of them, and only while an
  enumeration can accept it: a list of more items than every list literal of
  the enumerations that apply builds none
  ([RESOURCE_LIMITS.md](docs/RESOURCE_LIMITS.md), Validation). The charge for a literal is
  96 bytes, its text and its key; the charge for a bound is its compiled
  record and twice its text; the charge for a pattern facet is the references
  the type holds, a group header and a pointer for each pattern, and never the
  pattern's own bytes, which `internal/schema` charges to
  `MaxSchemaPatternRetainedBytes`.
  One order and one equality relate two values of a primitive wherever they
  are related: an instance value against a bound, enumeration, fixed values
  and identity constraints, and a literal in restriction derivation. The order
  never separates equal values, and two values it ranks equal are equal,
  except durations equal only in order (Duration equality and order in
  `docs/spec/INTERPRETATIONS.md`); `atomicValue` names the owner of each
  primitive's order, equality and enumeration key. An `xs:time` value is its
  timezone-normalized time of day, so `24:00:00` is `00:00:00` (I-045 and
  I-047 in `docs/spec/INTERPRETATIONS.md`), except that the same-side
  restriction clause orders `xs:time` bounds by un-wrapped time
  (`compareDerivationBounds`). Restriction derivation returns the effective facet
  program, and the compiler does not reconstruct that merge.
  `allowedFacetMask` is the only facet-applicability rule for schema
  admission, value construction, and diagnostics; `Builder.FacetAllowed`
  answers it for a completed base type, so the schema compiler carries
  neither the variety nor the primitive of a restriction base to ask.
  Each facet rule has one user-facing decider. `internal/schema` decides
  every rule it can read from the facet's source before it calls the
  builder: a facet the base does not admit (`validateFacetSource` through
  `Builder.FacetAllowed`), a `fixed` on `xs:pattern` or `xs:enumeration`
  (`facetAttributeAllowed`), a `totalDigits` of zero
  (`parseSizeFacetValue`) and both bounds of one side
  (`childOrderState.acceptFacet`). `Complete` and `AdmitBound` treat a
  breach of one of those as `ErrMetadata`
  (`schemaDecidedFacetViolation`), not as a second schema diagnostic.
  `internal/value` decides the rules that need a value, an inherited facet or
  the base: the facet validation rules, the valid-restriction clauses, the
  relations among the facets of one effective program, and `{fixed}`; each
  is one `facetError`. A helper that can observe a state admission excludes
  returns an error and reports that state as `ErrMetadata` (`compareAtomic`,
  `equalAtomic`, `facetDiagnostic`); it answers with a bool or an empty
  result only where admission makes that state unreachable, or where the
  same observation is an input failure, as a value of another primitive is
  for the enumeration of a union.
- **Inputs.** Every entry (`Program.Validate`, `Program.ValidateBytes`,
  `Builder.Validate`, `Builder.AdmitEnumeration`, `Builder.AdmitBound`) takes
  UTF-8 XML 1.0 character data that `internal/xmlstream` read: instance values
  from the instance reader, facet literals and value constraints from the
  schema reader. `internal/xmlstream` owns XML character admission;
  `internal/value` checks no XML character. `Validate` and `ValidateBytes`
  share value semantics and work accounting; a projection of `Validate` may
  retain its string. `ValidateBytes` charges a visit only when it scans the
  borrowed bytes, so a value it leaves to the typed evaluator unscanned costs
  the work `Validate` charges. `ValidateBytes` decides a value from the borrowed bytes when
  its type's lexical space and every facet the type carries have a check on
  text (`prepareRawValuePlan`), and from a copy through the typed evaluator
  otherwise. Each date, time and g* lexical space has one scanner over
  `string` or `[]byte` (`scanDate`, `scanDateTime`, `scanTime`, and `scanGValue`
  with one for each g* type) that returns its fields by value: the borrowed check
  (`validateTemporalLexical`) discards them and the typed parser builds its
  value from them, so the two paths admit one lexical space.
- **Work bounds.** Instance validation supplies `MaxInstanceValueWork` for each
  value. Its default is `defaultMaxInstanceValueWork` in `internal/validate`,
  listed in `docs/RESOURCE_LIMITS.md`, and it does not depend on compilation
  options. The sealed program keeps no caller limits or work counters.
  `ErrLimit` failures keep their schema or instance diagnostic category at the
  calling boundary. `internal/schema` translates every value failure through
  one function, `schemaValueError`: `ErrMetadata` is an internal invariant,
  then limits are `schema.limit`, then `compileRuleError` decides the rest.
  `compileRuleError` is also the one translation of a rule check's failure:
  a build defect
  (`buildDefectError` or `ErrMetadata`) is an internal invariant with the failure as
  its cause, an existing diagnostic passes through, and any other failure keeps
  its reason under the caller's code. Content restriction
  (`contentRestrictionCompileError`) narrows the last case: only a
  `contentRestrictionMismatchError` is a violation, because the check tries
  another particle mapping only on a mismatch, so any other plain failure is
  an internal invariant. A check that only corrupt build state
  can fail (an out-of-range ID, an unknown kind, a cyclic or broken derivation
  walk, a DFA counter outside its vector, a missing typed semantic source)
  returns a build defect or an internal invariant, never a plain error or a
  "not derived" answer. Compilation is the only decider of every schema rule:
  Particle Valid (Restriction), Element Declarations Consistent, Unique
  Particle Attribution, attribute-use extension and restriction, and
  attribute-wildcard derivation are each decided once, where the component is
  compiled, and publication trusts those decisions within one compilation.
  The publication audit checks only that the records the published program is
  projected from are well formed (ID domains, record shapes, owner bindings,
  the content-model graph, and value-constraint shape), so it translates every
  callee failure through `auditError`: only a
  `schema.limit` diagnostic or an internal invariant passes, and any other
  failure, including a schema diagnostic, is an internal invariant with the
  failure as its cause. The content-model table is valid by construction at
  its writers and proved whole by that audit alone: a rule decider reads the
  table without proving it and reports only what its own lookup or dispatch
  meets (a missing record, an unknown kind, an `xs:all` where All Group Limited
  forbids one) as a build defect or an internal invariant. The compile and publication entries are total: any failure that
  reaches them without a diagnostic in its chain, whether an untranslated
  defect or a plain error, becomes an internal invariant with the failure as its
  cause (`untypedFailure`), so compilation returns only typed errors. Whitespace loosening is rejected only by the
  value Builder's derivation check.
- **Pattern work.** Pattern matching draws on two accounts.
  `EvaluationLimits.PatternWork` is the per-value budget, supplied by
  `MaxInstancePatternWork` at instance time and `MaxSchemaPatternWork` for
  compiler literals. One per-value budget is shared by every pattern group,
  list item and union attempt of a top-level evaluation; each bound,
  enumeration, fixed or default literal is its own top-level evaluation. It
  bounds one value, not a document. `EvaluationLimits.PatternTotal` points to a caller-owned
  `value.PatternAccount` that sums pattern work over many evaluations. The
  validate session owns the per-document account (limit
  `MaxInstanceTotalPatternWork`) and resets it at every `session.validate`
  entry, including after a document that failed mid-stream. `value.Builder`
  owns the per-compilation account, configured by `internal/schema` through
  `BuilderOptions.MaxTotalPatternWork` (`MaxSchemaTotalPatternWork`). Every
  compile-time evaluation through `Builder.Validate`,
  `Builder.AdmitEnumeration` or `Builder.AdmitBound` charges it. There is no
  uncharged evaluation path, so `MaxSchemaTotalPatternWork` bounds all
  compile-time pattern matching. The builder also owns the matcher storage
  (`value.Scratch`) of those evaluations, created when it commits the first
  type that declares a pattern, sized by the largest pattern matched and
  discarded with the builder, so a literal allocates none of its own. A
  facet literal and a value constraint are each evaluated and charged once.
  Publication audits the shape of element and attribute value constraints
  (owner type, untyped mixed text) and never re-evaluates
  them or reads their text once per use. The
  account is passed by pointer from its owner at each call and never
  snapshotted, so the XSI identity path receives `EvaluationLimits` built from
  the live session, not from `identityEvaluation.limits`. Each match runs with
  the smaller of the two remainders and a limit failure charges the granted
  work to both. Exhausting the per-value budget returns `ErrPatternLimit`;
  exhausting the account returns `ErrPatternTotalLimit` only when its
  remainder was strictly smaller, so ties name the per-value option. Both wrap
  `ErrLimit`, so each plane names the option its caller can raise. Defaults are
  finite and owned by their planes (`internal/validate`, `internal/schema`);
  the instance total default is the per-value default times
  `MaxInstanceBytes / MaxInstanceTextBytes`. `Program.Validate*` rejects a zero
  `EvaluationLimits` field, a nil `PatternTotal` or a zero account limit, and
  `BuilderOptions.MaxPatternWork` and `MaxTotalPatternWork` have no default;
  each is `ErrMetadata`.
- **Input requirements.** Callers read one scalar `InputRequirements`
  projection for QName context, document identity, raw-text comparison
  eligibility (`UnconstrainedString`, `LexicalCanonical`), and whether
  `ValidateBytes` reads the type's values from borrowed bytes
  (`BorrowedText`). They never read facet metadata. Builder-only `TypeView`s, `ConstructorUses` (a list's item or a union's members, borrowed) and `UnionHasFacets` give the
  compiler component metadata. Value owns the structure of every simple type
  (base, list item, union members, variety, primitive, builtin kind,
  whitespace); the compiler's declaration record (`simpleType`) holds none of
  it, so every compiler read of a completed type's structure goes through
  them. Only the type being compiled is read from its construction input.
- **Document identity.** The value program's ID/IDREF carriers are the only
  type-level ID-ness predicate
  ([I-016](docs/spec/INTERPRETATIONS.md#i-016--recursive-id-ness)). Schema
  value-constraint and attribute-use checks, wildcard counting, identity
  activation, and instance ID accounting read it through `InputRequirements`.
  Each validated `Value` carries its own ID/IDREF projections, recorded even
  when no identity constraint asked for a value. Static metadata cannot
  replace them.
- **QName resolution.** `ExpandedName` is the `QNameResolver` result. A
  QName or NOTATION atom keeps its two names (`atomName`) and, beside them,
  the namespace ID its resolver returned (`atomicValue.namespaceID`), which
  enumeration lookup and the list builder compare; a published `Value` keeps
  no ID. Compilation and document
  assessment supply resolvers under that one contract. Value revalidates the
  local name and owns the NOTATION declaration check. The namespace name is
  the resolver's: every one a resolver returns was decoded by an
  `xmlstream.Reader`, which rejects a namespace declaration that is not UTF-8,
  so value does not validate it. A `Value` holds the namespace names its
  resolver returned and copies none: a QName or NOTATION atom keeps its
  namespace and local name apart, and a list writes each such item by the
  number of its namespace among the distinct ones it links
  (`valueNamespace`, `listNamespaces`). Only `Value.DiagnosticText` and
  `Value.IdentityKey` write a namespace name, when called. A value that
  holds a namespace name has no canonical text: `Value.CanonicalText` is
  empty for it, since no text free of a namespace context stands for the
  value, and nothing compares or applies such a value as text. A diagnostic
  reads `DiagnosticText`, which writes every name `{namespace}local` and
  builds no more than `diagnostictext.Quote` shows.
  A resolver may identify the namespace it returns
  (`ExpandedName.NamespaceID`): equal non-zero IDs name one namespace and
  different ones different namespaces. Enumeration lookup, the numbering of a
  list and the NOTATION and `xsi:type` lookups then compare IDs, so the work
  for a value does not grow with the length of its namespace names. A
  session's resolver (`session.lookupNamespace`) returns the symbol the
  reader keeps on the binding when the name table interns the namespace, and
  otherwise `Schema.ScopedNamespaceID` of the number the reader gives the
  name among those in scope (`Reader.ScopedNamespace`). The compiler's
  resolver (`literalNames`) returns the symbol too: it interns the namespace
  the first time a default, fixed or enumeration value names a namespace
  declaration of its document, once for each declaration, and the name counts
  toward `MaxSchemaNames`. The reader of the document says which declaration
  binds a prefix (`Reader.NamespaceDeclaration`), so a declaration that a
  nested one shadows is interned once, however often it comes back into scope. Compiling a value of names therefore reads no
  namespace name for an item, and the IDs of a schema's literals are those a
  session returns. A resolver identifies no namespace for the `xml` prefix in
  an instance, which no reader binding supplies; value then finds that
  namespace by its name, in `listNamespaces.rest` and
  `namespaceTable.numbers`.
- **Equality.** Equality uses the value space (`Value.Equal`, `IdentityKey`).
  Text projections never define equality, and duration has no canonical form.
  Fixed-value checks (validate-owned) and schema value-constraint identity checks
  compare typed constraints with `Value.Equal` only; canonical text is compared only when a
  constraint has no value type.
  A list numbers the distinct namespace names of its QName and NOTATION items
  in order of first occurrence. Equal lists number alike, so equal identity
  text and equal names in order agree with item-by-item equality, and an
  identity key holds each distinct name once.
- **Enumeration namespaces.** A program numbers the distinct namespace names
  of the QName and NOTATION values among its enumeration literals
  (`namespaceTable`). `Builder.AdmitEnumeration` is the only writer and
  charges each name to the storage budget once, when it interns it. An
  enumeration key and the text a literal retains for diagnostics name a
  namespace by that number, so the program holds each name once and a value
  under an enumeration copies none: a value whose namespace has no number
  equals no literal. The numbers never reach `Value`; identity and canonical
  text are independent of the program.
  `Builder.AdmitEnumeration` requires the resolver to identify every
  namespace of a literal and fails with `ErrMetadata` otherwise, so every
  name in the table has an ID, the table finds a name it holds by that ID
  when it interns a literal, and a value whose resolver identified its
  namespace is found among the literals by ID. The compiler's IDs are name
  table symbols, so the names count toward `MaxSchemaNames`.
  A retained `Value` stays valid after its scratch is reused or reset.
- **Patterns.** Pattern syntax, the fixed compile bounds and the match work
  unit belong to `internal/xsdregex`; the match work unit is defined on
  `xsdregex.MatchOptions` and restated for callers in `docs/RESOURCE_LIMITS.md`;
  work is a function of pattern and input only. Value owns pattern grouping (alternatives
  within one restriction step, and every inherited step applies) and the
  per-value pattern budget described under **Pattern work**. The aggregate
  `MaxSchemaPatternAnalysisSteps` and `MaxSchemaPatternRetainedBytes` budgets
  and the per-compilation pattern cache keyed by pattern text belong to
  `internal/schema` (`schemaPatterns`), which admits each pattern at its
  facet's start tag in document load order; identical text is compiled and
  charged once.

### `internal/xsdregex`

`internal/xsdregex` owns XSD 1.0 whole-input pattern semantics, from syntax
through bounded compilation and matching. It does not translate patterns into a
host regexp dialect. XML input admission belongs to `internal/xmlstream`, so
match callers must pass valid UTF-8 XML text. Compilation uses fixed
xsdregex-owned structural bounds (constants, not options; numbers in
[RESOURCE_LIMITS.md](docs/RESOURCE_LIMITS.md)), because the NFA expands or
counts repeats and precomputes closures. The schema plane reports a
compile-bound failure as `schema.limit`. The state bound charges a counted
repeat as if unrolled, whether or not it compiles to a counter; the
`compileLimits` doc comment owns how that bounds every match-time state set.
It never limits input length.
Set algebra is metered where it runs: the union, intersection, subtraction and
complement of `ranges.go` each take a step budget and spend the ranges they
read before reading them, so a parse cannot call one uncharged. The
constructors that take no budget, and the unlimited budget, build only the
package's fixed sets, and only the charged union and subtraction name the
kernels that do their work (`mergeRangeSets`, `subtractRange`), which take
none; `TestSetWorkAlwaysHasABudget` fails a function
that uses one or creates a budget without being listed there. A character
class holds each escape set it names once, however often the class names it. A pattern over the fixed set-step
bound is a limit failure, because its sets, unlike a table, cannot be left
unbuilt.
A pattern has one matcher, chosen at compile time from the pattern text alone.
For a pattern other than a literal, Compile first builds the deterministic
automaton as a table under three further fixed bounds (unrolled states, table
entries and construction steps). A pattern over one of them, or whose table
the `compileDFA` doc comment says is abandoned for another cause, is not an
error and compiles to the run-length matcher or an NFA, which accept the same
language. A table match reads each character once, needs no scratch, and costs
at most twice the input bytes in work.
Per-pattern bounds do not bound a compilation, whose distinct pattern texts
only the schema's size limits. `Pattern.AnalysisSteps` reports the steps spent
building the pattern's sets and on its table attempt, kept or abandoned, and
`internal/schema` sums them over
distinct pattern texts against `MaxSchemaPatternAnalysisSteps`.
Per-pattern bounds do not bound aggregate memory either. `Pattern.RetainedBytes` is
the admitted measure: an estimate covering the table and its alphabet, or
instructions or run-length atoms with their ASCII membership bits and the closure
bitsets of the mode that retains them, the source and the character ranges, weighted by byte constants that tests keep at
least `unsafe.Sizeof` of what they estimate. Every retained slice is charged by
capacity and built at its length (`TestRetainedSlicesCarryNoAppendSlack`),
and every retained derived structure must have a term there; a test
parses the package and fails on a slice field the estimate does not name. The
`runnerMode` doc comment owns which runner a `Pattern` uses, and the `Pattern`
doc comment owns which tables each mode retains.
Ranges are charged once per backing array, by capacity; the over-count for
subslices is deliberate. `internal/schema` sums the estimate over distinct pattern
texts. Matching takes only a work budget (`MatchOptions.MaxWork`)
whose unit definition lives in the `MatchOptions` doc comment and reports the
work it used. `internal/value` charges that work to its per-value pattern
budget and maps exhaustion to `ErrPatternLimit`. Transition validity is
established once, at compile: `checkTransitions` confirms that the start and
every transition of a finished machine name one of its states and that every
state has a known kind, and the closure walks, the DFA builder and the runners
index states without checks of their own. A match therefore fails only with a
limit error, and `IsInternal` reports only compile failures. Compiled patterns are
immutable and safe to share. Scratch is owned by the caller, and every match
and value evaluation requires one: `Scratch.Reset`
releases the storage sized by an input above the caller's rune bound and keeps
the storage sized by a pattern, which the state bound caps
([RESOURCE_LIMITS.md](docs/RESOURCE_LIMITS.md), Pattern matching cost). No
process-wide cache keeps patterns. The block catalog leaves out the XSD 1.0
surrogate block names, including in complemented escapes. Corpus expectations
follow that rule, and upstream disagreements are recorded as provenance in the
authoritative test inventory under `tests/manifest`. General categories are
checked-in data (`generalCategories`, of Unicode `categoryUnicodeVersion`),
so the toolchain that builds the library does not decide which characters a
category escape matches; `TestCategoryTablesAreGenerated` regenerates them.
`\d` (`decimalDigits`) and `\w` (`wordEscape`) are separate sets, and
[I-054](docs/spec/INTERPRETATIONS.md#i-054--category-escapes-use-unicode-1700-and-d-and-w-keep-the-characters-the-w3c-suite-pins)
owns why.

### `internal/validate`

`internal/validate` owns instance validation: limits and option normalization,
XML reader preflight and parser error classification, recovery, document
structure, element selection and start/end decisions, attributes, content,
simple-content assessment, XSI handling (schema-location hint checking belongs to attribute
assessment), and the
document-local identity evaluator (IDs, IDREFs, key/unique/keyref). Session,
pool, and element-start lifecycles are the **Engine session pool**,
**Validation session**, and **Element start** rows of the state-machine table.

Cross-module contracts:

- It reads only the sealed `*schema.Schema`; immutable schema tables never hold
  validation work buffers, so one schema serves concurrent sessions.
- `internal/schema` publishes identity constraint programs, a dispatch index
  of selector branches (without self branches) and of field paths under the
  name test each ends in, element or attribute, a `prefix:*` test under the
  ID of its namespace, `SelectsSelf`, and
  `AttributeFieldBaseDepths` for
  every constraint a reachable element declaration owns; a detached constraint keeps
  its ID for keyref `refer` and diagnostics but has no program or branch;
  validate owns all matching state, scopes, and tables, and enables identity
  evaluation only when some reachable element declaration owns a constraint.
  `IdentityPathProgramRead.BaseDepths` is the one reading of the depth rule
  of selector and field paths: validate hands it a path and the element path
  and receives the base depths the path matches from. A selector branch, and
  a field path that field dispatch follows, is matched once for a node; the
  join by selection matches a field path once for each pending selection of
  its constraint, within the bound the next bullet gives.
- No node pays for every pending selection. Field dispatch
  (`appendFieldMatches`) joins the field paths a node's name selects, the
  candidates of a name test, with the pending selections inside the
  base-depth window from the side that reads fewer candidates. It joins by
  selection while reading the candidates of each selection's constraint
  stays within `selectionProbeFactor` candidates for each path:
  `joinsFieldsBySelection` prices that side as the selections times
  `IdentityFieldDispatchReads.WidestConstraintRun`, the most candidates one
  constraint has under the name test, which `internal/schema` publishes.
  Otherwise it joins by path, through the chain that
  `identityConstraintActivity` keeps of each constraint's pending
  selections, which reaches the matching ones in the steps of the path plus
  the matches. `internal/schema` publishes the candidates of one field in the
  order of their steps, so each matches from base depths at or below those of
  the one before, and `unwalkedFieldDepths` walks a selection that several
  paths of a field match from once. A selector branch reads the open scopes
  of its constraint the same way. Selections finish from the end of the list, so field slots are
  released from the last selection. `docs/RESOURCE_LIMITS.md` publishes the
  resulting cost of an element start, a value and an element end.
- `identityEvaluation.assessValue` owns taking an assessed attribute or element
  value into identity state, for every admission path; its doc comment owns the
  step order and which diagnostic a fixed-value violation leaves.
- `internal/schema` strips XSI attribute-use defaults and fixed values, so the
  four intrinsic XSI attributes use dedicated assessment only.
- Schema-location hints never participate in component selection. On assessed
  elements each hint item is evaluated during attribute assessment against the
  item type of the hint's declared type (xsi:schemaLocation is a list of anyURI
  of any length; no pair-count rule), charged to `MaxInstanceValueWork` like
  any other value. Identity capture reads the key of an XSI attribute from the
  same evaluator (`xsiEvaluation`), so a hint is diagnosed exactly when it has
  no key. Skip-processed content is not checked; no hint state is retained. An assessed
  element whose start fails fatally before attribute assessment gets no hint
  diagnostic. Missing roots, types, and
  wildcard declarations are ordinary assessment errors against the compiled
  component set; which unresolved schema references load as missing components
  is [I-023](docs/spec/INTERPRETATIONS.md#i-023--unresolved-references).
- A failed selection never contains its subtree: after its diagnostic, the
  element is assessed laxly (cvc-assess-elt), as Xerces does, using its global
  declaration when one exists, otherwise anyType; an unavailable type drops the
  declaration (Structures §5.3). Descendant diagnostics therefore follow the
  selection error.
- `valueUse` (`value_request.go`) owns the request for every instance value:
  the projections the session reads from the result, how a fixed value
  compares with it, and whether the value program reads the borrowed bytes or
  an owned spelling from the reader's cache. Attribute uses,
  wildcard-admitted declared attributes and element text take their request
  from it, and the two attribute paths share one assessment
  (`session.assessAttributeValue`).
- QName and NOTATION spellings use the `internal/xmlstream` reader's bounded
  string cache, but resolve against the current namespace frame each time.
- A session attaches its schema to its reader as the reader's `NameSymbols`
  once, when it is created (`initializeSession`), and resolves the name of
  each element start and of each attribute of one through
  `Schema.ResolveSymbols` with the symbols the reader returns
  (`session.start`, `session.validateAttribute`,
  `session.validateSimpleTypeAttributes`), so resolving a name reads neither
  its namespace name nor its local name. `ResolveSymbols` looks up only the
  part the reader holds no symbol for: the local name of a spelling longer
  than the reader caches, and the `xml` namespace. It keeps the namespace
  symbol of a name whose local name has none, so no name under a namespace
  declaration costs a read of the namespace name. A session validates
  against one schema for life, so the reader's symbols never outlive it. The
  XSI attribute an identity field reads is looked up in the name table
  (`Schema.ResolveName`), by a namespace name that is a constant. The QName value of
  `xsi:type` and a NOTATION value are looked up by the namespace ID their
  resolver returned (`Schema.LookupValueName`).
- Session validation and `CheckXMLWellFormed` start the reader through one
  limit projection (`validationLimits.readerConfig`, `resetInstanceReader`), so both
  enforce and report the same instance syntax limits. `session.setLimits` is
  the only writer of session and identity limits, for fresh and pooled
  sessions alike. `normalizeOptions` is the only producer of `validationLimits`: the
  helper that defaults a signed option also rejects a negative one, so every
  limit is positive and no consumer reads zero or a negative value as
  unlimited. A rejected option is `validation.option`, as a rejected compile
  option is `schema.option` from `normalizeOptions` of `internal/schema`; `validation.limit`
  and `schema.limit` report only a limit that was reached.
- Instance diagnostics are located by their owner. A site attaches a location
  only when it holds one the session cannot derive: stored identity
  locations, reader-positioned stream errors, and parent-content diagnostics
  (located on the parent at the child's position). Pre-commit start
  assessment returns unlocated errors that `locatePendingStart` locates on the
  admitted start (`Reader.StartLocation`). It receives the selected mode from
  `recoverElementStartAssessment` and, through `failPendingStart`, from
  `session.start`, so a start renders one path segment before and after it
  joins the XML stack. The exception is a fatal failure before selection: it renders
  the lexical segment and ends the document.
  `validateTokens` locates every remaining unlocated diagnostic on the
  current element, document-end diagnostics use the reader position, and
  diagnostics are located before they are joined. The error limit ends
  semantic assessment in one place: `session.recover` returns the stop, each
  assessment step returns it unchanged, and `validateTokens` ends it there
  (`finishValidation` for the IDREF check at the end of the document);
  `failPendingStart` only commits the pending element first. Every validation or
  unsupported diagnostic produced while reading a document therefore carries a
  path and line; the corpus harness and the validation fuzz target assert it.
  `FuzzValidateNeverPanics` also fails on a result leaf that is not a
  diagnostic or is an internal one, so a broken sequencing protocol of this
  module (one identity value target at a time, a reject or an assessment after
  every prepared target, the semantic stop translated before it leaves) fails
  a seed instead of reaching a caller.
  A nil reader and option errors have no document position by design.
  `MaxIdentityEntries` bounds stored entries, pending selector matches, and
  pending field slots independently, as `ValidateOptions` documents. The
  stored entries are the facts held at one time: the IDs and IDREFs of the
  document and the key, unique and keyref rows of its frames. Only a keyref
  of a scope that is still open resolves against the keys of a closed one, so
  `identityState.closeScope` hands the table of a constraint to the frame of
  the parent element only while an open scope declares a keyref that refers
  to it, a count `registerIdentityScope` keeps for each constraint, and
  returns every other row, and the scope's keyref rows, to the entry count.
  `identityState` alone writes that count, and `reserveEntry` is the one
  admission against the limit: an ID or IDREF value reserves its entry when
  it is staged, and a list that fails releases what it staged.
  No option charges the work of field evaluation, which is the selected
  elements times the fields of their constraints: `startSelection` reserves
  a slot for every field of the constraint, and each field takes its value
  from the attribute or element its path selects, a default or fixed value
  included. `docs/RESOURCE_LIMITS.md` states the product and the option that
  bounds each factor.
  `MaxIdentityTupleBytes` is checked once, by `checkIdentityTextBytes`, on
  the identity text length each field takes from `Value.IdentityTextBytes`:
  the length of the canonical text, or, for a value that holds a namespace
  name and so has none, of its names written `{namespace}local`, a list
  counting each distinct namespace name once. The stored key encoding does
  not enter the measure.

### `internal/format`

`internal/format` owns repository-internal XML formatting and its finite
input, token, node, depth, and output bounds. A failure is a plain error whose
text is the whole report: it has no kind and no input position. It consumes
`internal/xmlstream`, imports no `xsderrors`, is called by `cmd/wasmxsd`, and
exposes no root-package API. Success means the complete document was written.

### `internal/xmlstream`

`internal/xmlstream` owns XML 1.0 tokenization, declaration and prolog policy,
line-ending normalization and positions, namespace admission,
duplicate-attribute detection, and document topology. Schema parsing,
instance validation, and formatting share one `Reader` contract:

- `Reader.Next` returns one reader-owned, borrowed, read-only token; start and
  end admission consume that current token, never caller copies. Borrowed bytes
  are invalid after the next advance, `Reset`, or `Detach`; retained values must
  be materialized through the reader's caches. A consumer reads an element's
  expanded name from `Reader.Start`, or from `Reader.StartLocation` when it
  locates a failure; the lexical name in the start token is unexported.
- The reader owns rejection of DTDs and forbidden outside-root data and reports
  neutral failure classes through predicates (`LimitOf`,
  `UnsupportedFeatureOf`, `DocumentFailureOf`, `IsInputFailure`,
  `IsMisuse`). `DocumentFailure` is the closed set of document-structure
  failures (no root, a second root, unclosed elements, data outside the
  root); schema and validate, the consumers that produce diagnostics, word
  every member in one exhaustive switch, and format returns the reader's
  text. The
  reader's error type is unexported, so a consumer classifies a failure
  only through these predicates; it stores no class beside its cause except
  the misuse marker.
- The parser rejects a DOCTYPE declaration in the prolog as
  `UnsupportedDTD` at the declaration's `<`, so `TokenKind` holds only the
  kinds consumers receive and every consumer switch over it is exhaustive with
  no lint suppression. The document region decides what may follow `<!`
  (XML 1.0 [1], [22], [43]): only the prolog reaches the DTD rejection, so a
  `<!DOCTYPE` in content or after the root element is not well-formed and
  fails as invalid markup at the `D`, like any other unknown declaration
  there, never as an unsupported feature.
- The reader owns the closed unsupported-feature classification
  (`UnsupportedFeatureOf`: DTD, non-UTF-8 encoding, XML version, undeclared
  entity reference); schema and instance consumers map every feature in one
  exhaustive switch and own only the message text, so a new feature fails the
  `exhaustive` lint in each consumer instead of degrading to a syntax error.
  Format returns the reader's text.
- The reader owns the closed limit classification (`Limit`, `LimitOf`:
  input bytes, token bytes, attributes, depth); there is no separate
  depth kind. The reader bounds the attribute records of one start tag by
  the token limit whether or not a consumer sets `Limits.MaxAttrs`:
  `attributeBound` derives one bound when the reader is reset, and a start
  tag past it reports the limit that set it, `LimitAttrs` for the
  consumer's count and `LimitTokenBytes` otherwise, so a consumer that
  sets no attribute limit, as `internal/format` does, still holds bounded
  records. Negative limits are configuration
  misuse (`IsMisuse`), checked once when the reader is reset, not
  exceeded limits or document syntax. Schema, instance, and format consumers map every `Limit` to
  their own option name in one exhaustive switch (`schemaReaderLimitError`,
  `readerLimitOption`, `formatReaderLimitErr`) and report
  `<option>=<n> exceeded`, so a new limit fails the `exhaustive` lint in each
  consumer instead of degrading to a syntax error. Each consumer has one
  reader-error mapping: validate `streamError`, schema `schemaStreamError`,
  format `readerError`. Each tests `IsMisuse` first: a reader lifecycle or
  configuration misuse is a defect of the calling code, and the public API
  rejects it earlier (session misuse, option normalisation). Schema and
  validate report it as `internal.invariant`; format, which produces no
  diagnostic, wraps it in a plain error. A limit and an unsupported feature never classify
  the same error, so their order in a mapping decides nothing. Consumers do not re-check
  limits already handed to the reader.
- The reader owns document topology. It rejects a second root, an end tag
  with no open element and a duplicate expanded attribute name before a
  consumer acts on the token, so consumers keep no check of their own and
  hold one frame for each open reader frame. `Reader.Complete` answers only
  after `Next` has returned `io.EOF`, which ends the input; a call before
  that is misuse (`TestCompleteBeforeEndOfInputIsMisuse`). It
  reports `DocumentNoRoot` or `DocumentUnclosedElements` at the reader position, and
  schema and validate render it from `ErrorPos` in their single mapping, so
  they locate a rootless or unclosed document identically. Format reports no
  position.
- The reader owns diagnostic positions: `Reader.ErrorPos` locates a reader
  error and `Reader.DiagnosticPos` a failure without a token, both with line
  and column at least 1. The reader's current position and its error's
  position are unexported, so schema and validate consumers locate a
  reader failure only through these two methods, inside their one reader-error
  mapping. Token positions (`Token.Line`, `Token.Column`) are exported and
  read directly to locate token diagnostics. Forbidden character content is
  located at its first offending character. Instance and schema text in
  element-only content is located at `Reader.ContentPos`: the first character
  that is not XML whitespace after decoding, at its source bytes (the `&` of a
  reference, inside a CDATA section past its whitespace). Outside the root a
  reference is forbidden even when it decodes to whitespace, so the reader
  classifies and locates that failure by the first source byte that is not
  literal whitespace. A diagnostic about the token as a whole (empty or nilled
  content, where whitespace is forbidden too, and the schema text limit) keeps
  the token position.
- The reader owns the exclusive input-failure classification
  (`IsInputFailure`): a failure of the caller's `io.Reader` (read error,
  a count outside the buffer it was given, no progress, nil reader) rather
  than of the document. It is false whenever
  `LimitOf` or `UnsupportedFeatureOf` classifies the error, so a limit error
  joined with a read error stays a limit and precedence is owned here, not by
  consumer branch order. Every reader classifier (`LimitOf`,
  `UnsupportedFeatureOf`, `IsMisuse`) and `Reader.ErrorPos` consider only
  failures the reader built, never anything inside what the caller's
  `io.Reader` returned, so a reader that surfaces an earlier xsd diagnostic is
  reported as an input failure at this document's position.
  `internal/validate` maps it to `validation.read`. `internal/schema` and
  `internal/format` do not: `source.Input` owns schema read failures
  (`schema.read`), and format reads in-memory text.
  End of input is `io.EOF` itself, decided once in `byteStream.readUnderlying`;
  every other reader error, including one that wraps or joins `io.EOF`, is an
  input failure, the same rule `source.Input` applies to schema sources. `IsEOF`
  is the only end-of-input predicate. `readUnderlying` holds the only `Read`
  call and checks the count there: one below zero or above the buffer fails
  the read and names the count, joined with the error returned beside it, so
  a reader that breaks the `io.Reader` contract never moves the window past
  its buffer.
- The reader sizes its first input window from the unread length its input
  states through `Len() int`, up to the 64 KiB window, and refills in place a
  consumed window that holds the rest. An input that states no length, or a
  negative one, starts at 4 KiB and doubles. A stated length decides only
  window size and read count, never what is delivered
  (`TestByteStreamDeliversInputWhateverLengthTheReaderStates`). Three inputs
  state one: a caller's instance reader that has `Len`, such as
  `*bytes.Reader` or `*strings.Reader`; the formatter's `*strings.Reader`;
  and `source.Input` for an in-memory schema source
  (`TestBytesInputStatesItsUnreadLength`). A file or opener schema source
  states a negative length.
- A character-data token keeps its lexical origin (literal text, references,
  CDATA) inside `internal/xmlstream`, which publishes one fact of it:
  `Token.IsCDATA`. Format uses it to keep CDATA whitespace; compile and
  validate treat every origin as character data.
- Attribute values are read only through `Reader.AttrValue`, which returns an
  owned string while the attribute's token is current. A value skipped by
  `Config.SkipOrdinaryAttrValues` fails as misuse (`IsMisuse`) instead of
  reading as empty, so each consumer reports it through its one reader-error
  mapping.
  `Reader.AttrRawValue` is a borrowed, current-token-only view guarded by
  `tests/stream_boundary_test.go`. An `Attr` holds its raw value as two
  32-bit offsets into the tokenizer's value buffer, so the decoded attribute
  values of one start tag are bounded at 4 GiB whatever the token limit.
- Every reader checks the syntax and characters of comments and processing
  instructions and holds none of their text, so the token limit counts only
  what the reader holds of them: the target of a processing instruction.
  `MaxInputBytes`, or the source limits of a schema, bound their length.
  One switch, `Config.EmitCommentPI`, decides whether the reader returns a
  token for each: formatting sets it, validation and schema parsing do not.
  The token carries its kind, position and source span and no payload; the
  formatter renders it from the span.
- A byte is judged by the reader's state in the grammar and in the document,
  and the reader fails at the first byte no state admits, consuming it so the
  failure is positioned at it. Grammar states include a name's position (its
  first byte, the byte after its colon, a second colon), each state of a
  reference (`&#`, its digits, `&#x`, an entity name), each pseudo-attribute
  of the XML declaration in its order and the class of its value, a
  processing instruction target, which is an NCName, a tag after its name, an
  attribute value, and the keyword of a markup declaration or CDATA section.
  A partial closing delimiter is a state of its own: in the XML declaration a
  `?` is admitted only as the start of `?>`, outside a quoted value. The
  document region adds its own states: before and after the root element,
  character data admits only whitespace, a reference fails at its `&`, a
  CDATA section at its `[`, and an end tag at its `/`; after the root, `<` admits only `?` or `!`, so
  a second root fails at its name's first byte. A missing closing delimiter
  never makes the reader read on into the document and report a limit far
  from the defect. The failure first in byte order wins: the token limit
  applies to the bytes before the rejected byte, so a valid name prefix
  longer than the limit fails on the limit. A name's non-ASCII characters are
  judged when the name ends, and a declaration's version or encoding at its
  closing quote, so a limit or read failure before that wins over them.
  Comments, CDATA sections, processing instruction content, and character
  data inside the root hold any XML character up to their delimiter and end
  early only at a byte that is no XML character. End-tag name identity and
  namespace bindings are judged on complete tokens by `Reader.MatchEnd` and
  `Reader.Start`.
- The XML declaration has one judge: the grammar state machine `Reader.Next`
  reads it with (`xmlDeclScan`). `Reader.Reset` only discards a UTF-8 byte
  order mark and rejects a UTF-16 one, and never reads the declaration, so an
  unsupported version or encoding is reported by `Reader.Next` at its closing
  quote whatever the declaration's length, and schema and instance consumers
  locate it there alike.
- `Reader.ScopedNamespace` numbers, on request, the namespace names of the
  bindings in scope: bindings with equal names share a number, which holds
  while one of them is in scope and is then free for another name. The reader
  reads a binding's name when the binding is first asked for and when it is
  popped, so numbering costs in proportion to the declarations of a document
  and not to the values that use them. The numbers live in one record the
  stack allocates on the first request (`scopedNamespaces`), bounded by the
  bindings in scope; a reader nobody asks, as when a schema is parsed, holds
  none unless admission needs one. Admission tells the namespaces of the
  attributes of one start tag apart by their bindings and, for two bindings,
  by these numbers (`stack.sameNamespace`): it compares local names and no
  namespace name, pairwise up to 16 attributes and through a set keyed by
  local name and number for a wider tag (`wideAttribute`). It asks for a
  number only when two attributes of one local name have different prefixes,
  or a tag wider than 16 has a prefixed attribute.
- `Reader.NamespaceDeclaration` numbers, on request, the namespace
  declarations of a document: a declaration keeps one number while it is in
  scope and no other declaration of the document gets it. The `xml` prefix
  has number 1 and no namespace has number 0. The declarations of the root
  element count up from 2 in document order and hold nothing: none goes out
  of scope, so its position is its number. Those below the root element
  follow in the order they are first asked for. Numbering reads no namespace
  name. The numbers of the declarations below the root element live in one
  record the stack allocates on the first request for one
  (`declarationNumbers`), eight bytes for each such binding in scope; a
  reader nobody asks holds none. A schema's reader is asked for the
  declarations its deferred values name, and a session's for the declaration
  of each element whose path segment is written with its namespace
  (`Reader.StartNamespaceDeclaration`). The
  numbers of a closed element are dropped at the next request and not at its
  end tag, which therefore does no work for them.
- A consumer can attach `NameSymbols` to a reader (`Reader.SetNameSymbols`).
  The reader then asks for a symbol once for each name spelling its cache
  owns and once for each namespace binding, keeps it beside the spelling or
  the binding, and returns the symbols of the admitted element
  (`Reader.StartSymbols`) and of each of its attributes
  (`Attr.Symbols`), so the consumer resolves a repeated name without
  looking it up. Symbols are opaque to the reader, which knows no schema. A
  zero symbol means the reader holds none: nothing is attached, its cache
  does not own the local spelling, the element or attribute is in the xml
  namespace, the attribute is a namespace declaration, or no start is
  admitted (`Reader.StartSymbols` answers while `Reader.StartLocation`
  does). An attribute carries its local symbol from the read of its name and
  its namespace symbol from admission, which resolves its prefix: the symbol
  of the binding, or that of no namespace for an unprefixed name, whatever
  default namespace is in scope. So `Attr.Symbols` looks nothing up
  and is meaningful only for an attribute of the admitted element, and the
  consumer resolves an attribute in a namespace without reading the
  namespace name. The attribute record stays 64 bytes with both symbols: a
  value the tokenizer skipped is marked by its bounds in the value buffer
  (`skippedAttrValue`) and not by a flag. The
  consumer resolves a name without symbols itself. Attaching stops an
  active input and drops the cached spellings, so no cached spelling or
  live binding predates the symbols. Only validation sessions attach
  symbols; schema parsing, `CheckXMLWellFormed`, and formatting read
  without them and pay for the shared name path. Against the tree without
  symbols, `BenchmarkLargePaymentsValidation` is 6.2% faster and
  `BenchmarkLargeStreamingValidation` 5.4%, with compiles and allocations
  unchanged. A reader with nothing attached reads names 1.5 to 2.7% slower
  on seven of the ten `BenchmarkParserNameVocabulary` and
  `BenchmarkParserEndTagNames` rows, where inert layout changes moved the
  same rows by up to 0.9%. Small documents are slower: a one-element
  document with `xsi:type` by 0.5 to 2.3% across the sixteen
  `BenchmarkSessionValidateChangedTypeConstraint` and
  `BenchmarkSessionValidateChangedTypeQualifiedConstraint` rows, five of
  them resolved from noise, and a first session by 1.1 and 1.2% on two of
  the five `BenchmarkIdentityDispatchFirstUse` rows, neither resolved
  from noise. A reader whose cache owns its 512 spellings retains about
  8 KiB more with symbols attached.
- A namespace binding is readable only while its element is open
  (`Reader.Lookup`), in time independent of the number of declarations in
  scope; the reader keeps no binding of a closed element. A consumer that
  needs one later copies it while the start tag is current.
- Relative namespace names are an admitted extension and keep their spelling.

## Data Flow

Compilation flow:

1. Public callers provide `xsd.SchemaSource` values.
2. Root `xsd` converts them to immutable or repeatable `internal/source.Source`
   values.
3. `internal/schema` loads a closed source graph, then plans, indexes, and
   compiles it. Document-local XSD admission, including URI-reference syntax,
   precedes resolving a document's references, so malformed references fail
   before resolver invocation; loading follows every include/import edge, so
   read, parse and source-limit failures of a document behind an invalid edge
   are reported by the tier rules ahead of the edge's compile-tier
   `schema.reference`. The facade converts its explicit source descriptors and
   `schema.Compile` bounds their count before any is opened;
   the loader's loaded-document table is the only document-count ledger: a
   document counts once, when it is parsed and registered, so an explicit file
   that is also imported counts once and an unavailable target never counts (the
   document that exceeds the count is opened, closed unread and rejected). It composes
   the base of a document, the source name with the `xml:base` of its `schema`
   element, once for each resolver context that reads the document, and the
   document's queued references share it; the `xml:base` and `schemaLocation`
   of a reference are composed when that reference is resolved. Each
   composition is charged, before it runs, to the reference text budget of
   [Compilation](docs/RESOURCE_LIMITS.md#compilation), so no composed text
   exists that the budget has not admitted. The loader accounts every source byte and read or close
   failure through `internal/source`, and parses through `internal/xmlstream`
   under XML namespace and resource limits. Content presented under a loaded
   identity is acquired through the same path as a first load, so it is
   charged to `MaxSchemaTotalBytes` and compared, unless it is proven to be
   the content already charged. There are two proofs: a File source whose
   file was already read for the document (`Source.ContentFixedByName`), and
   an in-memory source that shares its bytes with a source of the document
   (`Source.SharesContent`). An opener source is therefore reopened and
   charged on every reach, and so is an in-memory source that a resolver
   builds per call. Differing content is
   an error. Every explicit source is read before a reference is followed.

   Planning is the one decision point for src-include and src-import: each
   edge is checked once per target-context view against its effective target
   namespace
   ([I-021](docs/spec/INTERPRETATIONS.md#i-021--chameleon-reference-checks-use-the-effective-target-namespace)).
   Planning identifies a namespace name by the first document, in plan
   order, that declares it as its targetNamespace (`sourceNamespace`), reads
   each targetNamespace and each import's namespace once to find that
   document (`numberSourceNamespaces`), and compares the results: the target
   contexts of a document, the check of each edge in each view and the key
   of a node in a view (`schemaNodeKey`, by the number of the view) read no
   namespace name.
   Schema document identity is the resolved source key (I-019): one key
   reached through several edges is one document, while distinct keys are
   distinct documents even with identical bytes, so callers that want copies
   treated as one document canonicalize them in their resolver. Compilation
   populates one compiler-owned build.
4. Private schema publication seals and consumes that one build.
5. Root `xsd.Engine` stores a shared `validate.SessionPool` owning that sealed
   validation schema.

Validation flow:

1. Public callers validate through `Engine.Validate`, `ValidateWithOptions`, or
   a reusable `Session`.
2. Root `xsd` adapts public validation options.
3. Root `xsd` delegates construction and validation to `SessionPool.NewSession`
   and `SessionPool.Validate`; the pool owns schema and scratch lifecycle.
4. `internal/validate` reads immutable schema facts through methods on the
   sealed `*schema.Schema` and applies instance-validation policy; schema table
   execution and metadata checks stay in `internal/schema`.

Compilation and validation are synchronous. Resource limits bound admitted input
and retained work, but the library does not own deadline or interruption policy.
Callers that require interruption of a blocked resolver, opener, file operation,
or arbitrary `io.Reader` MUST provide I/O that they can close or otherwise
unblock.

Formatting flow:

1. The WASM adapter passes its bounded XML string to `internal/format`.
   The formatter accepts this immutable supplied input directly; it does not
   acquire or buffer a reader's complete contents.
2. One `internal/xmlstream` reader validates the complete input and records
   bounded source spans and layout decisions; malformed input writes nothing.
   A reader failure is returned with the reader's text; a reader limit names
   its option first.
3. Rendering replays those spans from the caller's immutable string and never
   reports malformed input. Output failures are owned by `maxBytesWriter`: it
   returns the writer's error, `io.ErrShortWrite` (joined with that error when
   there is one) for an incomplete or invalid count, or the output limit, which
   it words with the option and the value it enforces. A tape rendering cannot
   replay, a span or an event, is reported by `tapeDefect`. Writer failures
   may leave partial output; the WASM adapter discards its output builder on
   any error and copies the failure text into its format response.
4. Formatting does not belong in the root public `xsd` package.

Diagnostics flow:

1. Internal packages return source-aware structured errors using public
   `xsderrors` types; schema diagnostics identify the originating schema through
   `xsderrors.Error.Path()`. Instance paths are rendered on demand by the
   `xmlDocument` path owner in `internal/validate` through
   `internal/diagnostictext`: each name is cut at 128 bytes and escaped in the
   same dialect as quoted values, and a path over 4096 bytes keeps whole
   leading and trailing segments around `/...`. The document caches one
   unelided rendered prefix of the open-element path, at most 4096 bytes, so
   diagnostics under one ancestor chain share a rendering; elided paths are
   rendered per diagnostic. Retained diagnostic text stays bounded by
   `MaxErrors`. The path an ID, an IDREF or an identity tuple keeps for a
   later diagnostic is stored once for each open element
   (`documentPathStore`). For an open element whose segment is written
   with its namespace, that of an assessed element the schema does not know,
   the store holds the number of the namespace's declaration
   (`Reader.StartNamespaceDeclaration`) and that of the child whose segment
   was stored last (`expandedSegment`), 16 bytes for each element down to
   the deepest such one. It finds a namespace of a path and compares one
   with a sibling's by those numbers, so keeping a path reads no namespace
   name, and a stored path holds names only.
2. Public callers inspect `xsderrors.Error`, `xsderrors.Errors`,
   `xsderrors.Category`, and `xsderrors.Code`. A diagnostic and an aggregate
   are both returned as pointers, so both compare and hash by identity. One
   exhaustive code switch owns each code's category and validity disposition.
   A diagnostic is built from its code alone (`xsderrors.New`): no caller
   states a category, so a code cannot be paired with a category it does not
   belong to, and `Code.Category` reads the category. Both constructors take a
   message and a cause and keep both, also when `New` turns a code the
   catalog does not list into an internal invariant, so an internal failure
   passes its error as the cause rather than its text.
   Aggregate construction owns its input, accessors do not expose mutable
   storage, and `xsderrors.Flatten` is the sole top-level presentation
   projection.

   `internal/value/errors.go` owns value-validation error identities and
   failure text, and `internal/value/diagnostics.go` their diagnostic
   formatting. Evaluators return cheap failure
   identities, and diagnostics are enriched only after the complete value has
   failed, because a rejected union member can be part of a successful path.
   Enrichment never replays QName/NOTATION resolvers or resets evaluation work.

   `internal/validate/errors.go` owns document-assessment messages and the
   shared translation of value failures: metadata, limit and unsupported
   failures take precedence over ordinary assessment errors, in that order.
   Ordinary value and XSI callers supply their own assessment code and work
   limit; URI failures keep their URI-specific message without a value-error
   suffix. Content expectations come from `internal/schema`'s bounded read-only
   projection of the current compiled state (`Schema.ExpectedContent`), so the
   diagnostic layer never reimplements content matching. Published schema
   diagnostic names are cold immutable projections copied and charged during
   publication; they do not enlarge frame, session, or hot component-read
   state. Identity errors name constraints and one-based fields, and deferred
   keyrefs name their retained target constraint; they never add source IDs or original tuple lexemes
   to document state, and opaque identity keys are never presented as values.

   Name order is computed once by its owner and never by interned name ID.
   Expanded-name order, namespace URI then local name by text, has one
   definition (`compareExpandedName`, which takes the order of the two
   namespaces: the text order of their names, or their ranks in that order
   where no name may be read): the substitution table keeps each head's members in
   that order beside its name-ID lookup order, with the rank of every head
   and member in it while the schema compiles, so placing a head among its
   members compares ranks (`substitutionTable.namedBefore`); it orders the
   members by the rank of their namespaces (`nameTable.namespaceRanks`) and
   reads no namespace name for a member. A published wildcard keeps
   its namespaces in the namespace-key order. A check that stops
   at its first failure visits substitution-group members in that order
   (Element Declarations Consistent, the generated choice of a restriction,
   the Unique Particle Attribution name), so the failure reported and the work
   spent before it do not depend on name IDs. The expected-child projection
   inspects at most 256 alternatives: the edges of the DFA state or the
   all-group terms in compiled model order, and the substitution members of
   each element particle in expanded-name order, stopping a head's members at
   the first that sorts after eight kept element names. It displays at most
   eight inspected alternatives: wildcards, then element names, each kind in
   its diagnostic order (`compareContentExpectation`), element names in
   expanded-name order, each listed once however many particles render it. Wildcards take at most four of the eight
   while element names remain to show, and at least four while wildcards
   remain, so neither kind hides the other. A wildcard shows its first eight
   namespaces. A published schema holds the rank of each namespace name in
   the namespace-key order (`publishedNamespace`), computed once when the
   names are published, and the projection and a published wildcard order
   namespaces by rank: an alternative holds its namespaces by ID, so
   ordering the alternatives of a diagnostic reads no namespace name, and
   `Schema.WildcardDescription` reads the names it writes. The text therefore never
   depends on interning order, and it does not depend on the order of
   declarations unless the 256-alternative limit cuts across the edges of one
   state, whose compiled order follows element declaration IDs.

   `internal/diagnostictext` owns bounded quoting for all these owners.
   Diagnostics never retain borrowed input. `xsderrors` defines absent
   diagnostics and wrapper preservation in its package documentation. Unsupported DTD diagnostics retain the positioned
   stream cause as their sole message source.
3. `xsderrors.WithLocation` is the only path/line/column decorator. Root `xsd`
   does not duplicate diagnostic types or codes. The catalog lists only what
   compile and validation can return: every code is named by production code
   behind the facade, and `internal/format`, which the facade does not import,
   reports its failures as plain errors.
4. Missing document roots and forbidden outside-root character data use
   `CodeValidationXML`; a failing or nil caller reader uses the inconclusive
   `CodeValidationRead`. `CodeValidationRoot` and `CodeValidationText` describe
   schema assessment failures. Fatal XML, limit, or operational errors take
   precedence over earlier recoverable diagnostics; adapters preserve the
   diagnostics returned by the core without reconstructing discarded history.
   A diagnostic is recoverable exactly when
   `xsderrors.IsConclusiveValidation` holds: the collected diagnostics form
   the `invalid` result, so nothing inconclusive may be collected. The
   adapters classify with the same predicate: the browser response status
   `invalid` and exit status 1 of `cmd/xmllint`, which exits 3 for a
   document that was not assessed. `xsderrors`
   owns the per-code disposition in one exhaustive switch; validate adds only
   the identity exclusion from element-assessment failure.

Browser flow:

1. `cmd/wasmxsd` owns the JavaScript-facing tagged response contract and the
   generated limit catalog. Validation responses are exactly one of `valid`,
   `invalid`, or `error`; formatting responses are `ok` or `error`.
   `valid` has neither error field. `invalid` carries a nonempty `errors` array
   and means conclusive schema violations after successful compilation and XML
   admission. `error` requires a nonempty summary and may carry a nonempty
   diagnostic array: compilation, malformed XML, unsupported features, resource
   limits, invalid options, session failures, and unknown failures prevent
   assessment. Fatal failures dominate mixed aggregates. Reaching `MaxErrors`
   alone remains invalid; a later fatal parser failure is an error. Compilation
   failures retain the bounded well-formedness check and XML-first diagnostic
   ordering. The page displays structured diagnostics for either unsuccessful
   branch and formats only valid documents. A valid document that cannot be
   reformatted keeps its text: the flow in `web/js/validation-flow.js` returns
   the format failure text beside the valid verdict, and the page shows it
   under the valid result.
2. `web/js/xsd-worker.js` wires the worker; `web/js/xsd-runtime.js` owns the
   Go WASM runtime lifecycle. Any settlement of the Go program's `run` is
   fatal; startup failure and run settlement together post at most one
   `fatal` message, so a runtime exit restarts the worker instead of failing
   every later request. WASM
   functions and limits never enter the window global scope. One runtime-owned Go
   `validationAdapter`, captured by its JavaScript callback, retains one
   successfully compiled engine and its exact XSD text. Compilation uses the
   fixed `schema.xsd` source identity, default compile options, and no resolver;
   those fixed inputs plus exact text define the key. Type and byte admission
   precede cache access. A changed admitted key evicts before compilation, which
   publishes only on success; failed compilation leaves the cache empty.
   Instance failures preserve the cached engine. Worker termination releases the
   runtime and cache together. There is no process-wide cache, negative caching,
   synchronization, or retained key history.
3. `ValidationWorkerClient` owns worker lifecycle, a single active request, one
   latest pending request, cancellation, initialization and execution timeout
   termination, restart, and immutable state snapshots. The page renders those
   snapshots and keeps no readiness state of its own: input stays editable once
   any worker has announced the build's limit catalog, Validate respawns a
   failed worker, and a worker that never loaded offers Retry without clearing
   input. The page ignores results whose input epoch is no longer current. The page owns editor/file
   generations so an older asynchronous file read cannot replace newer text,
   and applies UTF-8 byte and rendered-line bounds before syntax highlighting or
   gutter construction. `web/js/xml-highlight.js` owns highlighting: one
   forward scan in time linear in the text, so the byte bound also bounds the
   time the page's thread spends in it.
4. `cmd/xsdweb` owns the site: its catalog names the built files that are the
   page, `index.html`, the Go runtime support file, the WASM module and the
   five runtime modules of `web/js`. It serves exactly that catalog from the
   asset directory (`web/` by default), confined to that directory, on
   loopback by default and under `/xsd/`, the path of the hosted page. The
   browser suite therefore loads the page as it is hosted, and a page module
   that names a root-absolute URL fails it. With `-publish` the command writes
   the catalog to a new directory instead, which the Pages workflow uploads. It
   does not compile or validate schemas.

## Change Protocol

Every architectural or behavioral change is one dependency-complete packet:

- **Contract:** the observable requirement and its oracle.
- **Owner:** the one module and state owner responsible for the decision.
- **Invariant:** what must always hold before and after the change.
- **Path:** entrypoint, canonical representation, commit or acknowledgement
  point, failure exits, and cleanup.
- **Bounds:** time, temporary memory, retained memory, recursion, I/O, and
  concurrency implications at the admitting owner.
- **Proof:** focused behavior tests, affected seam tests including opposing and
  adversarial input shapes, and measurements for a changed hot path or retention
  shape.
- **Writeback:** the authoritative document, executable invariant, or local
  intent comment that prevents rediscovery.

Keep facts, inferences, and proposals distinct. Inspectable repository facts
need no prose cache. Expensive derived evidence may be recorded only with the
exact revision, command, environment, and status. A proposal stays in its plan
until implemented; the implementing change updates this file and its
enforcement and deletes the superseded plan text.

Every packet follows these design rules:

- Keep one canonical representation and one execution path. Replace a path
  atomically and delete superseded code instead of adding shims, feature flags,
  deprecated paths, or parallel state models, unless an external migration
  contract requires them.
- Make illegal states unrepresentable where practical. Validate and normalize
  external data once at entry; enforce invariants at construction and
  transition.
- Keep domain decisions deterministic and side-effect-free where practical.
  Isolate I/O, clocks, randomness, concurrency, storage, transport, and vendor
  formats at their owning edge. Presentation and transport translate or render;
  they own no domain policy.
- Keep dependencies explicit and acyclic and pass them directly. Add a narrow,
  consumer-owned interface only at a present substitution seam; use concrete
  types otherwise. Avoid globals, registries, hidden initialization, callbacks,
  service locators, and cross-module reach-through. Library code uses no
  reflection; prefer structural guarantees.
- Choose the smallest design satisfying current constraints. An abstraction
  must delete more complexity than it adds. Prefer small syntax duplication to
  false coupling; centralize duplicated policy and invariants.
- Explicit no-op arms on closed enums are required by `exhaustive`
  (`default-signifies-exhaustive: false`) in every package; a non-empty
  unknown-kind default returns a build defect or an internal invariant, as a
  check that only corrupt build state can fail does (`internal/schema`). An
  empty default in a switch is a no-op, and
  `tests/empty_switch_default_test.go` rejects one.
- A branch that answers a failed lookup or classification (`!ok` from a
  two-value call, map index or type assertion) with success tolerates a state.
  When admission or compile order excludes that state, the branch reports an
  internal invariant instead; a tolerated miss names the contract that permits
  it in the list of `internal/schema/lookup_miss_guard_external_test.go`.
  The guard covers only that shape. `internal/value` reads a type the program
  recorded through `recordedTypeDef`, which has no miss, and
  `internal/value/type_lookup_miss_guard_test.go` rejects any read of a type
  lookup's miss flag but one that reports the miss. A sentinel comparison (`id == NoWildcard`)
  or a flag that answers a question (`!overlap`, `!derived`) usually encodes an
  absence or an answer the schema allows, and syntax cannot tell it from an
  excluded state, so review judges those: the branch names the contract or
  admission step that permits the state, or it reports an internal invariant.
  Extending the guard to sentinel comparisons and returned flags was rejected:
  nearly every hit would be a justified allowlist entry, so the list would
  reject nothing.
- An `internal/schema` read of an ID that publication produced is total:
  the publication audit proves every published ID in range, so a validation
  read indexes its table, and a violated proof panics through the bounds
  check. A cold diagnostic read (`DiagnosticName`, `DiagnosticElementName`,
  `DiagnosticIdentityName`, `DiagnosticTypeName`, `ExpectedContent`)
  returns an internal invariant for an unpublished ID instead, since it runs
  once per reported error. `DiagnosticTypeName` reports an anonymous type as
  a value (`TypeDiagnosticName.Anonymous`), not as a miss. A read whose miss
  the instance decides is named `Lookup*` and returns `(T, bool)`, and the
  miss is an answer, never an invariant. Returning `(T, ok)` from every read
  was rejected: each validate call site decided alone what a miss of a
  published ID meant, and several discarded it into success.
- A function is a finding when its body is one return or expression statement
  that calls one function with exactly its own parameters in order and adds
  no conversion, location or error translation; how many callers a function
  has is never a finding. A method that satisfies an interface, and a function
  whose name carries a specification rule that its target computes only under
  an invariant of the arguments, are not findings; the guard lists each such
  function with its rule.
- A parameter is a defect when every production (non-test) direct call site
  passes the same value: the same package-level object, the same constant
  value, or a call to the same niladic function. Tests that pass other values
  do not justify it. Exception: a test needs another value to reach a state or
  bound that production can reach but can't practically build; the guard's
  allowlist records each exception with that reason
  (`tests/constant_parameters_test.go`).
- Use one term per concept. Name modules for owned capabilities, not vague
  roles such as `manager`, `core`, `common`, `engine`, or `utils`.
- Within a package, files are named for the capability or component they
  own, never for a processing tier (parse, compile, audit, read) alone. A
  name that pairs a stage with the one component it handles
  (`compile_elements.go`, `identity_read.go`) names that component's step
  and is not a tier name; a file that groups several components by their
  shared stage is. Every
  function in a file serves that file's capability; a helper serving several
  capabilities lives with the concept it operates on. A review finding on file
  layout is a file whose declarations serve two capabilities under this axis,
  or a file named for something it does not hold. Helper placement within a
  capability and declaration order within a file are not findings. Test files
  are named for the behavior or contract they exercise, not mirrored from
  source files; a test file named for its package or a generic component that
  holds several unrelated behaviors, or named for something it does not test,
  is a finding. A test file named for an exported type and holding the tests of
  that type's contract, such as `internal/xsdregex/pattern_test.go` for
  `Pattern`, is named for the contract it exercises.
- Bound work, retained memory, queues, batches, recursion, retries,
  concurrency, and I/O at the admitting owner. Caches and projections remain
  reproducible from an explicit source and have bounded retention.
- Make ordering, acknowledgement, retry, cancellation, timeout, and
  partial-failure semantics explicit wherever asynchronous behavior exists.
- Prefer explicit control flow and actionable contextual errors. Never depend
  on logs to reconstruct a failure or collapse errors into ambiguous booleans.
- Prefer returning replacement pointers over double-pointer output parameters;
  explain exceptions at the declaration.

Test through the changed module's interface. Internal white-box tests are
appropriate for representations whose lifetime or corruption states cannot be
reached through a wider interface, but they supplement rather than replace
seam-level behavior. When a defect exposes split ownership, an invalid state,
duplicated policy, or unsafe sequencing, repair the model that permits the
defect class and delete the obsolete path.

An agent should be able to finish a packet without loading the repository-wide
history. The packet is complete only when a future agent can recover the current
contract from this file and the owner's doc comments, find the owner through
the routing table, reproduce the
proof from tests or commands, and see no competing current representation.

## Tests And Enforcement

Architecture is enforced by behavior rather than convention. Tests verify
observable contracts at the owning interface with implementation-independent
expectations and deterministic fakes. They exercise invariants, boundaries,
failure, rollback, reuse, concurrency, and resource limits. Delete
change-detector tests that mirror the implementation or assert their own setup.

| Enforcement owner | Contract enforced |
| --- | --- |
| `tests/phase_import_graph_test.go` | One import allowlist with a row for every package of the module (the facade, `xsderrors`, and the internal, command, tool and test packages), compared with every build the module supports: the host's, js/wasm and linux/386, one list in `tests/module_builds_test.go`. A row holds the project packages the package's non-test files import, which its tests may import too, and apart from them the ones only its tests import (`internal/schema` tests validate through `internal/validate`, and `internal/validate` tests read schemas through `internal/source`): a project import of a non-test file outside its package's row, a project import of a test file, internal or external, outside the row and its test imports, a row entry no build imports, a package without a row, a row without a package, and a non-test file in a package whose row marks it test-only (`internal/valuebench`, `tests`) each fail. Also transitive dependency direction, context-free and reflection-free library code, and the public package surface. Source I/O ownership: no library file imports a network package, none outside `internal/source` imports a file I/O package, and every function and method of `internal/source` that the production code of another library package names in any of those builds is in that package's row of a second list (the facade and `internal/schema` have rows), whose entries that no build names fail too. Each build of a package is type-checked as a whole, from the files the go command lists for it, and failed by a type error; a library file that none of the builds compiles fails, since no check would read the names it uses. A command under `internal` that only tests build and run, which the test lists (`internal/schema/internal/compilework`), is not library code |
| `tests/phase_boundary_test.go` | The facade names one callable of `internal/schema`, `schema.Compile`, and calls it once; `Engine.ValidateWithOptions` and `Engine.NewSession` reach validation through `validate.SessionPool`, and a session has no two-phase initializer; of the facade's files only `compile.go` imports `internal/schema`; the facade exports exactly the names and methods, promoted methods included, of its documented API, an allowlist the test owns, and no exported declaration reaches an `xsderrors` or internal type through its signature, exported or promoted fields, alias target or declared type, with fixture declarations such as `type Diagnostic = xsderrors.Error` and a method promoted from an embedded unexported type proving the rule fails |
| `tests/facade_diagnostic_names_test.go` | The `validation.session` diagnostics of a zero or nil `Engine` and of a zero or nil `Session` mention no exported Go name outside the documented root API, read from the allowlist of `tests/phase_boundary_test.go`, so a renamed facade export cannot leave stale advice in them. An option name has one spelling behind the facade: in the root package and every project package it depends on, a string literal that spells a `Max...` name fails unless it is the whole value of the constant `option` + name, the name is a field of the public option struct its package normalizes (`internal/schema` for `CompileOptions`, `internal/validate` for `ValidateOptions`), and every field of both structs has the `Max` prefix the rule reads. A renamed option is forced through both structs by the conversion and then fails here until its constant follows, so no diagnostic names an option that does not exist |
| `internal/schema/schema_diagnostic_text_external_test.go` | Schema diagnostics quote schema text through `internal/diagnostictext`: an allowlist lint over the message operands of the `xsderrors.New` calls of `internal/schema`, except a call whose code is a constant the catalog files under another category; a code parameter is read at the function's callers (known gaps are listed in its doc comment); the hostile-value table in `internal/schema/schema_diagnostic_bound_external_test.go` is the contract proof |
| `internal/value/facet_rule_ownership_test.go` | A facet rule has one user-facing decider. Every `facetError` the package declares has a row naming the Datatypes rule `internal/value` decides, and a declared error without a row or a row without a declared error fails, so a facet rejection cannot be added to `internal/value` without naming its rule. Each rule `internal/schema` decides before it calls the builder has a row naming the schema function that decides it, which must exist, and a violating `Complete` or `AdmitBound` must return `ErrMetadata` |
| `internal/value/borrowed_contract_test.go` | `ValidateBytes` and `Validate` decide a value alike and report one diagnostic and one error class (`ErrFacet`, `ErrMetadata`, `ErrLimit`), for every builtin and the `xs:NMTOKENS` list restricted by each of its facets, each pair of them, a bound derived within an inherited one, and an enumeration derived within an inherited one, over a grid of lexical forms and their whitespace-padded variants. `ValidateBytes` copies a value only for a reason the test names (a lexical space without a text scanner, a facet compared in the value space, whitespace that normalization changes inside the value), and charges a value it does not copy once; a named reason that no longer causes a copy fails as stale. The union of each builtin with `xs:string` copies a value only for the builtin's reason or for whitespace in the value, and a lexical form a union member rejects costs neither entry an allocation. `InputRequirements.BorrowedText` is false exactly for a type every value of which has such a reason |
| `internal/validate/wildcard_declared_attribute_test.go` | A global attribute admitted by an attribute wildcard is assessed like the same attribute referenced by an attribute use: equal allocations for a valid value, equal diagnostics for a fixed value and an unavailable type, and, as a field of two identity constraints, the same identity diagnostics for distinct, equal, invalid and fixed-violating values and for a field that selects two nodes. A declared attribute of a type without a text scanner allocates like an `xs:string` one |
| `internal/validate/attribute_presence_external_test.go` and `internal/validate/attribute_presence_test.go` | Recording which attributes an element carries costs nothing that grows with the type's width. Through `SessionPool.Validate`, `TestAttributePresenceAllocatesNothingPerElement` requires a document of 2,000 elements of a type with 5,000 attribute uses to allocate as often as one of 1,000, with one required use and with none; `TestRequiredAttributePresenceIsReadForEachElement` requires a missing required attribute to be reported at 64, 65 and 5,000 uses whatever the element or the document before carried. `TestAttributePresenceForgetsEverySlotWhenItsGenerationWraps` covers the wrap of `attributePresence`, which no document reaches |
| `internal/validate/fuzz_test.go` | `FuzzValidateNeverPanics`: over a schema with key, unique and keyref constraints (self, descendant, attribute, wildcard-attribute and `xsi:type` fields), substitution, `xsi:type`, `xsi:nil`, default and fixed values, an all group, the three wildcard modes, ID and IDREFS, every result of a reused session and of the pool, at the default error limit and at each limit from 1 to 7, is made only of diagnostics, none internal, each validation or unsupported one located, and the two routes agree |
| `internal/format/fuzz_test.go` | `FuzzFormatRoundTrip`, through `XML`, for a document placed anywhere across the reader's input window: the formatter fails exactly when a reader fails, with the reader's text and no output; its output reads to the same element names, attribute names and values, comments, processing instructions and character data as the input, apart from whitespace outside the root and whitespace with a line break that is outside every CDATA section and every element that says `xml:space="preserve"`; and formatting the output returns it unchanged. It is the proof that rendering reads every source span analysis accepted |
| `internal/validate/identity_field_join_work_test.go`, `internal/validate/identity_dispatch_test.go` and `internal/schema/identity_field_order_external_test.go` | Field dispatch counted in candidates, not time: with up to 435 selections of each constraint pending below a chain of up to 30 elements, `joinsFieldsBySelection` chooses a join by selection only where it reads at most eight candidates for each field path under the name of the node, for one constraint of 100 paths, three of 30, forty of one, and one of 60 beside twenty of one, and where every selection reads the widest run it chooses that join whenever it is within that bound; both joins return the same matches at every depth of a chain of 40 elements that declare five constraints, one with four overlapping paths in a field; and the candidates of a name test are published by constraint, field and steps with the widest run of one constraint |
| `internal/validate/identity_work_external_test.go` and `internal/validate/identity_pending_scan_test.go` | Elements and attributes that no selection captures, below 250 open elements that hold up to 93,375 selections pending, validate within the controls (`timeratio.WithinControls`) of the chain alone and the same leaves below two elements, and so do elements named by a hundred field paths of one constraint below 40 open elements, where 780 pending selections are fewer than eight for each path; one value that 31,125 pending selections capture through a field of 10,000 paths validates within the control of the same document under a field of one path, so a selection that several paths of a field match from is walked once; no function of `internal/validate` outside the listed ones ranges over the pending selections or field slots, or loops to their length; and only methods of `identityState` write the stored-entry count |
| `internal/xmlstream/delimited_construct_end_test.go` | `TestReaderFailsAtTheFirstByteNoCompletionFollows`: every proper prefix of a set of well-formed seed documents, which together reach every construct the reader reads, is extended by every ASCII byte; where no completion follows the extension, alone or after one or two filler bytes, the reader fails there with a syntax error under a 1024-byte token limit and 4,096 filler bytes, not a limit. A completion is a closer and a resume point of the seed that the reader accepts as a whole document, so the guard holds the byte-level failure point to the reader's own document verdict, whose conformance the corpus owns; a completion missing from the closers fails the guard. It does not cover non-ASCII bytes, a byte the reader rejects although a completion follows it, or end-tag name identity and namespace bindings, which `Reader.MatchEnd` and `Reader.Start` judge on complete tokens. A new construct needs a seed that reaches it |
| `internal/xmlstream/xml_prefix_comparison_external_test.go` | The xml prefix resolves to the XML namespace without a binding in one place: `stack.resolvePrefix` gives it its own binding head, and the non-test files of the package compare a prefix with `xml`, by `==`, `!=` or a switch case on `vocab.XMLPrefix` or the literal, only in `resolvePrefix`, `validateNamespaceBinding` (the constraint on declaring it) and `IsLexicalXMLSpaceName` (a lexical attribute name before admission); an allowed declaration that no longer compares fails too. It does not see a comparison through a variable that holds the prefix spelling |

| `internal/validate/session_retention_test.go` | A session that has validated documents growing every structure the reset policy caps past its cap and up to it retains at most the per-session bytes `docs/RESOURCE_LIMITS.md` publishes |
| `internal/validate/session_pool_test.go` | The engine session pool retains a session after overlapping validations of any width; a validation without overlap reuses it and allocates nothing, and an overlap of two allocates; a sequential call after a burst allocates nothing; a panicking validation leaves the pool without its session; a session from `NewSession` whose reader panics is reset and released, and then accepts a document that repeats the ID and key of the interrupted one; a session from `NewSession` never becomes idle in the pool; a document from a `*strings.Reader` or `*bytes.Reader` larger than the first input window of a reader that states no length arrives in one read |
| `internal/schema/declared_attribute_use_external_test.go` | The type facts a declared attribute use publishes equal what the value program and `Schema.SimpleTypeUnavailable` report for its type, and only a `fixed` use returns a `FixedValue` |
| `internal/schema/xml_character_admission_external_test.go` | A character that XML 1.0 forbids, literal or by character reference, in a schema facet literal or value constraint, or in an instance XSI attribute, declared attribute or element text, is an XML diagnostic of the reader. `internal/value` checks no XML character and relies on it |
| `internal/value/value_laws_contract_test.go` | For every primitive, one order and one equality: equality decides identity keys and enumeration membership, the bound facets agree on one order that never separates equal values and separates unequal ones outside the declared duration exception, and canonical text denotes its value; checked on declared pairs and on a generated grid of lexical forms |
| `internal/value/lexical_scanner_test.go` | The borrowed-text check and the typed parser of `xs:date`, `xs:dateTime`, `xs:time`, the five g* types and `xs:duration` accept the same texts and reject the others with one error, over every text of up to six characters from an alphabet that spells each lexical space and over seeded random edits of valid and boundary forms |
| `internal/value/primitive_kind_domain_test.go` | Every function of `internal/value` that takes a `primitiveKind` and returns an error fails with `ErrMetadata` for each of the 256 values of the type outside its domain, and for none inside it; `compareAtomic` and `equalAtomic` do so for each pair of kinds, inside their domain only for one kind; and `facetDiagnostic` fails with `ErrMetadata` for each facet failure of a type that lacks the facet, and for none of a type that holds it |
| `internal/schema/schema_diagnostic_order_external_test.go` with the catalogue in `internal/schema/schema_diagnostic_catalogue_external_test.go` | The schema-document diagnostics order of `internal/schema`: a catalogue of single violations, each declaring its tier and stage from the contract and never from compiler output, and every ordered pair of them (as consecutive components, inside one component, on one start tag in both attribute orders, and across two documents) reports the violation that tier, decision point, stage and attribute order select. A rule decided later than the contract says is listed by name in `knownSchemaDiagnosticOrderGaps`, and a listed gap that holds fails as stale |
| `tests/harness_test.go` (`checkDiagnosticLocations`) | Every compile diagnostic of a corpus case, and every validation or unsupported diagnostic of an instance run, carries a path and a line; a compile pass that reports outside a component scope fails the corpus |
| `tests/oracle_observations_test.go` with `tests/oracle-backlog.txt` | Every measured corpus case, a project case or a W3C case whose effective expectation overrides the W3C one (`corpus.Case.Measured`), has exactly the observation rows `corpus.Case.CheckCoverage` requires, the measured-row rule of the `tests/README.md` Corpus Contract, and no row names another case. Every row whose validity differs from the project expectation has a `differences` entry citing an interpretation record or anchored row that lists the case and names the provider; only cases listed in the backlog are exempt, and a listed case that is unknown or has every difference owned fails as stale |
| `tools/oracles/measure/image_test.go` (`TestProfileNamesTheImageInputsOfThisTree`) | The image digest in `tests/oracles/profile.json` is the digest of the files git tracks under `tools/oracles` outside the measurement command, so the checked-in rows were measured with the image the tree builds, and an edit to an image input fails until every case is measured again |
| `internal/value/list_retention_test.go` | A list value under an enumeration and a list literal being admitted allocate at most the bytes for each byte of their text that `docs/RESOURCE_LIMITS.md` publishes, for a list of integers and for the item with the longest key for its text; a list value equals a list literal exactly when their items are equal in order, and a list of more items than every literal is still validated item by item |
| `internal/xmlstream/namespace_name_test.go`, `internal/value/qualified_value_test.go` | The reader rejects a namespace declaration whose value is not UTF-8 and reports the names it accepts as UTF-8; value accepts the namespace name its resolver returns without validating it |
| `internal/value/enumeration_namespaces_test.go` | 100 enumeration literals in one 60 KB namespace, QNames and lists of them, compile under a storage limit that charges the namespace name once and allocate about one copy of it; a name in a namespace no literal has is rejected; the diagnostic lists each literal's diagnostic text |
| `internal/value/list_names_test.go` | A list of QName items allocates at most the bytes for each byte of its text and of its distinct namespace names that `docs/RESOURCE_LIMITS.md` publishes, when admitted as a literal and when validated under an enumeration, with canonical text and with an identity, in one long namespace and in a namespace for each item; its diagnostic text writes every name in full and its identity text bytes count a namespace once; over every list of up to three names drawn from four namespaces, two lists are equal, share an identity key, share diagnostic text and satisfy each other's enumeration exactly when their items are equal in order, whichever prefix spells a namespace |
| `internal/value/value_names_test.go`, `internal/schema/value_constraint_names_test.go` | A QName, a list in one 64 KiB namespace and a list in two allocate in proportion to their text alone with canonical text and an identity, and compare equal without allocating; values that differ in a namespace name, in the order of two, or in being a list differ in identity key and are unequal; a QName in a namespace and a list with one have no canonical text and show every name `{namespace}local` in diagnostic text; each of 100 default or fixed values of names in 60 KB namespaces, on attributes, elements and lists, adds at most 8 KiB to what compiling the schema allocates |
| `internal/validate/name_namespace_work_external_test.go` | Validating 200,000 enumerated QNames, in the first and in a second namespace of the enumeration, NOTATION values, `xsi:type` names, or items of one list of QNames in two namespaces the schema does not name with 512 KiB namespace names is held within two control validations (`timeratio.WithinControls`), which together do the work the validation is allowed: one value under the 512 KiB names, which reads their declarations, and the 200,000 under 256-byte names, which a diagnostic quotes as much of; so does validating 100,000 elements with two attributes in the namespace, declared or admitted by a wildcard of any namespace, with and without a selected element awaiting a field of nine `p:*` tests on other namespaces, and 100,000 elements or attributes that a wildcard of the target namespace, of other namespaces or of two namespaces admits, where the two names differ in their last byte. `TestWorkForANameTheReaderDoesNotCacheDoesNotGrowWithNamespaceLength` holds the same for 50,000 elements and 50,000 attributes whose local name is 257 bytes, longer than the reader keeps a symbol for, declared and admitted by a lax wildcard. `TestAttributeNameWorkDoesNotGrowWithNamespaceLength` also holds rows whose two attributes have one local name in two namespaces, or under two prefixes of one namespace, and 10,000 rows of 17 attributes, which the reader does not compare pairwise, in one namespace and alternating between two. `internal/xmlstream/attribute_duplicate_test.go` holds which attributes of one start tag have one expanded name, with 16 or fewer attributes and with more. `TestRetainedPathWorkDoesNotGrowWithNamespaceLength` holds 50,000 IDs on elements the schema does not know, as siblings that alternate between two namespaces or between two prefixes of one, and inside an element of another namespace. `TestExpectedContentWorkDoesNotGrowWithNamespaceLength` holds 400 diagnostics that each list what a choice of 255 elements in two 1 MiB namespaces admits |
| `internal/schema/literal_namespace_names_external_test.go`, `internal/schema/value_namespace_identity_test.go`, `internal/schema/value_declaration_scope_test.go` | A QName enumeration, default or fixed value in a namespace the schema names nowhere else needs one more name under `MaxSchemaNames` and fails with `schema.limit` at the line of the value without it; in an enumeration of 2,000 QNames alternating two 4 KiB namespaces, one in a single namespace, a default list in two and an enumeration literal list in three, the compiler's resolver identifies the namespace of every name by its name-table symbol, leaving value no namespace name to read; under a prefix or a default namespace that every second of 400 values declares again or undeclares, on the value's tag or an ancestor, the resolver gives each value the namespace its own tag has in scope |
| `internal/validate/name_namespace_external_test.go`, `internal/value/namespace_id_test.go`, `internal/xmlstream/namespace_scoped_test.go` | Enumerated QNames, NOTATION values, `xsi:type` names, fixed lists and unique lists of QNames are accepted, rejected and found equal by namespace name, whichever prefix spells them, in namespaces the schema names, in ones it does not, in the xml namespace and under prefixes declared again; a resolver that identifies namespaces yields the values, diagnostic text and identity keys of one that does not, and admitting an enumeration literal fails when its resolver leaves a namespace unidentified; the reader gives bindings in scope one number exactly when their namespace names are equal and none to a prefix no binding supplies |
| `internal/validate/fixed_names_diagnostic_external_test.go` | A fixed-value mismatch on a QName or a list of QNames, element or attribute, quotes every name as `{namespace}local`; one on a list of 2,000 items in a 60 KB namespace allocates at most eight times the document |
| `internal/value/benchmark_placement_test.go` | Every benchmark `internal/value` declares calls an unexported function or method that a non-test file of the package declares, matched by name; a benchmark that calls only the exported interface, reaches unexported code only through a test helper, or is declared by the external test package fails, and belongs in `internal/valuebench` |
| `tests/test_only_exports_test.go` | Every exported package-level identifier of an internal package, and every exported field of a struct type of one that the consumed surface mentions, belongs to the surface another package consumes: production code of another package names it, in any build the module supports, or it is a type that the signature or exported fields of a consumed identifier mention, or the signature of an exported method that production code of another package calls, or a constant of such a type that shares a declaration with a constant production code of another package names: a consumer that names one member of a set leaves the others to a default, and a constant alone in its declaration that no consumer names is its package's own. A type that only an exported method no other package calls mentions fails, and its fields are still checked, since another package can hold its values. An identifier or field only tests use, or only its own package uses, fails, so tests reach a module only through its real surface and no export exists that no consumer asked for. The one test package that consumes is `tests`, for `internal/corpus` alone: that package exists for the corpus harness, so the harness's uses of it count as production uses of another package, and its uses of every other package stay test uses. A command that only tests build and run, as `tests/phase_import_graph_test.go` lists them, is test code under any file name, so an export only it and tests use fails. An exported method of an exported type is consumed when production code of another package names it, or when it satisfies an interface its receiver is used as, decided from types: production code converts the receiver type to an interface declared outside the method's package that has the method (or to an interface of its own package whose method is consumed), or converts it to any interface that code outside its package, of the module or of a standard-library package the module imports, asserts to an interface having the method, as `fmt` reaches `String` and `errors` reaches `Unwrap`. Any other use inside its own package consumes nothing, so a method only its own package calls fails. An exported method of an unexported type or interface, whose receiver no other package can name, is consumed when production code of any package, its own included, names it, or by the same interface rules, so one only tests name fails. A field is named by a selector, by a promoted selector that passes through it, by a composite literal of its struct, keyed or not, and by a conversion between its struct and another struct type; production code of any package that hands a struct to `encoding/json` or `encoding/xml` consumes its exported fields not tagged `-`, and a struct tag alone consumes nothing. A consumed field must also be read by production code of some package, its own included: by a selector that is not only stored to, a conversion from its struct, a comparison of its struct with `==` or `!=`, or an encoder; a field another package sets and nothing reads fails. A field another package declares with an enumeration type of an internal package fails when every production read of it is an argument to a function or method of the type's package: the field carries a value only to hand it back, and the owner can answer from what it holds. An enumeration type has at least two constants and no value that production code converts from a value that is not a constant, which keeps out an ID type with a few well-known IDs, whose values are handles; a value copied to a variable first is not followed, which can only hide a field. The constants of one type in one parenthesised declaration, in any package of the module that declares the type, are all exported or all unexported, so a consumer can name every member of a set it handles or none; a second allowlist names the members that differ on purpose, such as a sentinel no consumer can hold, and a set without a type of its own or a member moved to its own declaration is not seen. The allowlist names intended exceptions with a reason, and an entry that matches nothing fails as stale. A field of an unexported struct type is checked when the consumed surface mentions the type, as a result, a field, an alias or a method, since another package then holds its values; a field of a struct type the surface does not mention is not reported on its own. A receiver used as an interface only as a type argument, a map key, a range variable or a comparison operand, an interface asserted only by reflection, by the method's own package or by a standard-library package the module does not import, and an asserted interface whose signatures hold function types with different parameter names are not recognised, each of which can only report a method; a struct that reaches an encoder through an interface-typed variable, field or result, a type parameter or a function of another package is not followed, and a read by a map keyed on the struct or by other reflection is not seen, each of which can only report a field; and an external test package whose other imports see the plain package variant is type-checked leniently, which can only hide a finding; the `tests` package, whose uses of `internal/corpus` are production uses, is type-checked strictly, since an unresolved use there would report one. No exported package-level declaration of a package of the module other than a command names an unexported named type of its own package, in any build the module supports: not the parameters, results or type parameters of an exported function, the type of an exported variable or constant, the target of an exported alias, nor the underlying type, exported or promoted fields, or exported methods, interface methods included, of an exported type; a type argument counts. Another package would hold values of a type it cannot name and reach its exported members. An unexported type parameter constraint holds no value, so the types it admits are read instead. The members of an unexported type that no exported declaration names are not read, since no other package reaches them |
| `tests/namespace_text_readers_test.go`, `tests/namespace_text_fixtures_test.go` | Every declaration that reads namespace text is named in `namespaceTextReaders` with the reads it makes and what pays for them. The test follows the text by the types of the code (`namespaceTextFlow`) from the places a namespace name enters (`namespaceTextSeeds`: the value of a namespace declaration the reader binds, and the targetNamespace, import namespace and wildcard namespace attributes of a schema document) through `internal/xmlstream`, `internal/schema`, `internal/validate`, `internal/format` and every package of the module that imports one: by assignment, composite literal, argument, result, field, element, substring, conversion, closure, function value, interface method and callback, with a field identified by its declaration. Every use that does not copy the string is a read: a comparison with anything but a constant, an ordering, a switch, a map lookup by the text or in a map keyed by it, a concatenation, a read of its bytes, a conversion to a type that holds no text, a channel send, a hand-off to a function outside those packages, and any form of expression the analysis does not know. An entry counts the lines of the declaration that make each kind of read outside the construction of an error, and names one payment, which the code is checked against: a charging function the declaration calls; the exact declarations that use it, which its stated bound is then about; or its callers, each call of it being a read by the declaration that makes the call. A read builds an error when what it yields is, within one expression, an argument of a call of a function `namespaceTextConstructors` names, or part of one through concatenations and calls of the functions `namespaceTextFormatters` names; a call is matched by the declaration of its callee. A constructor returns a diagnostic whenever it is called, so its arguments are evaluated once for each diagnostic; a function that can return nil or the error it was given is not one. The diagnostic must then be the result of a return or the value of an assignment, directly or as an argument of calls of constructors and of the functions `namespaceTextCarriers` names, which return an error whenever they are handed one: any other call it is an argument of can drop it, so the reads that built it are counted. A read in an argument of any other call is counted, whatever the call returns, as is one whose result a variable carries to the constructor, and a read through an interface method is decided at the call that makes it. A declaration that reads only to build an error is named without a payment. A reader that is not named, another read in a named one, another user of a reader bounded by its users, a charge the declaration does not call, an entry that matches nothing, a constructor or formatter that no read builds an error with, a carrier that is handed no error built from such a read, a listed constructor of those packages one of whose returns is not a call or a literal and a listed carrier of those packages that returns nil fail. A namespace name has no length limit below the token limit and any number of names share it, so a reader of one for each item is work no limit charges. The fixtures hold each kind of read and of move and each rule of an entry. Not seen: text after it is copied to bytes or concatenated, text an error value holds, a diagnostic that a variable holds and its declaration then drops, the keys of a map whose values hold text too, what a package outside the analysis does with the text handed to it (the hand-off is the read, as where `internal/value` gets a name beside the ID of its namespace), a second read of one kind on one line, a generic type as the receiver of an interface method, and files the host build does not compile. The stated bound of an entry is prose: the test checks which declarations use a reader, not how often they do. A constructor outside those packages is trusted to return a diagnostic from every call, and one inside them for what the calls it returns build; a carrier is trusted to return an error from every call that hands it one, as a copy and a mover are trusted by name. The name field of the standard library's XML name holds a prefix before the name is resolved and a namespace name after, so the declarations that read a prefix are named as well |
| `make lint` | The linter policy of `.golangci.yml` holds for every Go file of the module: it runs on the host build of every package and on the js/wasm build of `cmd/wasmxsd`, source and tests, whose bridge files no host build compiles |
| `internal/timeratio` with the `forbidigo` rule of `.golangci.yml` on a test file that reads the clock | A timing test is a Go test whose failure means the work took too long, whatever the margin between the work it forbids and the work it allows. No timing test bounds a time by a duration or by a ratio of its own. `timeratio.WithinControls` is the one verdict of a timing test: it runs the workload and each control in every round, takes each time as the shortest of its rounds, passes at the first round from the third in which the workload takes at most one and a half times as long as the controls together, and fails when the twelfth is over that; `internal/timeratio/timeratio_test.go` holds those three: the round counts through the clock, and the shortest round and the ratio, at one and a half times and one nanosecond over, from times the test states in place of the clock. A Go test file that reads the clock fails `make lint`, so a timing test has no measurement of its own to compare with a duration; the large-benchmark harness, which reports the elapsed time of a command and bounds nothing by it, is excused where it reads the clock. A watchdog is another class and keeps its duration: a test whose expiry means no answer came, which stops waiting, after a fixed time, for a goroutine, a server or a page that has not answered (two seconds for a goroutine to reach a blocked reader or a server to stop, one second for an HTTP request to `xsdweb`, thirty seconds for the browser page to load its WASM worker). Its duration is hundreds of times or more what the answer takes, so the speed and load of the machine do not reach it. The ten seconds of `web/js/xml-highlight.test.js` are the one work bound that keeps a duration, as its row says. Not seen by the lint rule: a timer, a deadline or a time.Until difference in place of a clock read, `testing.Benchmark(...).NsPerOp()` and `b.Elapsed()`, and a JavaScript test, so nothing but this row holds that a wait in a test is a watchdog. A control does the work its test allows, so the one ratio holds whatever the speed of the machine and whatever load comes and goes, since each time is the shortest of its rounds. It does not hold while other work keeps every CPU busy, because the scheduler then pauses a longer workload more often than its controls: in CI, with `make lint` and `make staticcheck` beside `make test-32bit` on four CPUs, a workload that does the work of its controls measured 1.58 and 2.11 times their time at the twelfth round, where an emulated 32-bit run alone measured 1.00 to 1.03. So a step of `.github/workflows/test.yml` that runs Go tests with timing rows runs alone. Over 20 runs of each test, a workload that does the work of its controls measured between 0.77 and 1.08 times their time at the third round under the race detector on a loaded machine, and between 0.81 and 1.37 without the detector, where workloads take from 1 ms and one collection shows; every run passed at the third round. Each test fails the work it forbids at 2.5 times or more without the race detector and at 1.68 or more under it, which slows the controls and not the comparison of two names |
| `make lint-test-only-code` (part of `make lint`) | Unexported production code that only tests reach: `unused` runs with tests excluded, on the host build and on the js/wasm build, which owns `cmd/wasmxsd`. It covers what `tests/test_only_exports_test.go` leaves out, unexported functions and unexported methods, and follows interface satisfaction. It counts an exported method of a used type as used whoever calls it, so exported methods of unexported types are `tests/test_only_exports_test.go`'s to check |
| `make wasm-test` | The tests of the facade, `xsderrors` and `cmd/wasmxsd` pass on js/wasm. `external_api_smoke_test.go` is not built there, since its test starts the go tool. No other package runs on js/wasm: `tests` and the work tests of `internal/schema` start the go tool too |
| `tests/architecture_names_test.go` | Every code span of this file shaped like a Go name (a mixed-case identifier or a selector ending in one) is declared at package level by some Go file of the module (a function, method, type, constant, variable, or field or method of a declared type), unless the test lists it as a name the module does not declare, and a listed name that is declared or no longer named fails as stale. It checks only that a name exists, in any package and under any build constraint, not that the sentence about it is true or that it is the declaration meant. In every other Markdown file of the module it checks only the code spans that can be nothing but a Go name, so that no list of exceptions is needed there: a test, benchmark, fuzz target or example name, and a selector of an exported identifier on a package of the module, each element of which must be declared. An unqualified name in those files is not checked |
| `tests/guard_directory_walk_test.go` | A guard of `tests/` that walks the Go source of the module reads every directory the go command builds: it skips a directory whose name starts with `.` or `_` and one named `testdata`, as the go command does, and no other, so a package in a directory named `bin` or `node_modules` at any depth is guarded like every other. The Markdown guard skips in addition every directory that the root `.gitignore` names as a bare `name/` pattern, at any depth, such as the npm dependencies and the browser test reports, which hold documents the module does not own. A fixture tree holds each walker to both lists |
| `tests/resource_limits_doc_test.go`, `internal/schema/limits_doc_test.go` and `internal/validate/limits_doc_test.go` | `docs/RESOURCE_LIMITS.md` option tables list every public option and no other, read through `internal/limitsdoc`, each with the default the owning package normalizes the zero option to, and `0` for `MaxSchemaNames` and `MaxFiniteOccurs`; its session retention section states the idle-session count once, equal to the number of sessions the `idle` field of `SessionPool` can hold by its declared type, and bounds one engine's idle sessions at that count times the per-session figure, which equals `publishedSessionRetentionBytes`, the bound `internal/validate/session_retention_test.go` asserts |
| `tests/test_file_placement_test.go` and the root `external_api_smoke_test.go` | External callers use only the supported public packages and interface. Root tests use `package xsd_test` and import no internal package, and a root test file that declares a test, example, fuzz target or benchmark is one of the listed facade files |
| `tests/test_file_placement_test.go` (the file list of `tests/`) | Every file of `tests/` that declares a test, example, fuzz target or benchmark is listed with its class: corpus harness, module-wide guard or large-document benchmark. An unlisted file, a listed file that is missing or declares none, and a benchmark in a file not listed as a large-document benchmark each fail, so a test of one package added to `tests/` fails until a reviewer lists it. The guard checks the list and the benchmark rule; that a file fits its class is the reviewer's judgement |
| `tests/fuzz_smoke_inventory_test.go` | Every fuzz target a test file of the module declares, under any build constraint, is run by exactly one line of the `fuzz-smoke` recipe of the `Makefile`, anchored to that one name in the target's package. A target with no line, a line for a target its package does not declare, which `go test` would pass while fuzzing nothing, a repeated line and a line of another shape each fail. It reads the recipe as text and does not run it |
| `internal/source/composition_test.go` (`TestACompositionWritesEachSpellingAsOftenAsPublished`) | Each way of resolving a composition writes the resolver spelling and the built-in spelling exactly as often as its row states, for a text of 1 MiB: the counts [Compilation](docs/RESOURCE_LIMITS.md#compilation) publishes and the smaller ones of cheaper compositions. A write added to a path fails its row, and so does one removed, until the row and the published count follow. A row asserts the bytes its two counts weigh together, which holds each count only where the spellings differ in length, so beside the rows whose text is as long in both, each published way has a row whose text is long in one spelling alone. A base of `a/%2e%2e/` repeated, of which the built-in backends keep nothing, and a long source name beside a value with a scheme, which they do not compose it with, hold the resolver count by itself; a base of `x//../` repeated, of which the resolver keeps nothing, holds the built-in count beside a composed directory and beside the rest of a base. The built-in counts beside a local source name that is not clean and beside a URI have no such row: the name is one text in both spellings, and the built-in spelling of a URI is longer than the resolver's only by its escapes. They are what the bytes of their row leave above a resolver count that another row holds by itself. With the two counts exchanged in the assertion a row of every `xml:base` way fails |
| `internal/source/composition_test.go` (`TestAnEnumeratedCompositionAllocatesInProportionToItsCharge`, `FuzzACompositionAllocatesInProportionToItsCharge`, `TestEveryCompositionPartIsInASampledComposition`) | `WithXMLBase` allocates at most the bytes that [Compilation](docs/RESOURCE_LIMITS.md#compilation) publishes for the charge `CompositionBytes` returns, and `ResolveFrom` at most those bytes for the built-in part of that charge (`compositionCase.checkAllocation`). The test holds it for every generated composition (`enumeratedCompositions`): every value made of a head, a repeated unit and a tail from its lists, and for each value every set of its source name, the value and its second value that can be long, the empty set included, so each text is long alone and with each other. The text of a value chooses its source name, second value, source kind and size, so a part added to a list changes those of no other value. A way of resolving a composition is reached by a part in those lists and not by a row for one shape; the two compositions that exceeded the bound at an earlier revision are enumerated as well, at every size. The fuzz target holds it for what the fuzzer makes of a sample of them (`sampledCompositions`): the value each head, unit and tail ranks highest, the two that exceeded the bound, and the first enumerated value that chooses each source name, second value, source kind and size those leave out. Every part of every list is in a seed, and beside the two that exceeded the bound the sample has at most one value for each part, which `TestEveryCompositionPartIsInASampledComposition` holds. The fuzzer runs every seed before it mutates one, inside the time `make fuzz-smoke` gives the target, so the seeds grow with the number of parts and not with its product, and a part added to a list takes at most one value's seeds, one to eight, from the search |
| `tests/ci_workflow_test.go` | `.github/workflows/test.yml` has no `if` key and no `paths` or `paths-ignore` filter, so a change to any file, a Markdown file included, runs every check of the workflow. It reads the keys as text and does not evaluate the workflow |
| `tests/stream_boundary_test.go` | Structural borrowed-type restrictions and intraprocedural retention checks, including raw byte fields and aliases erased to interfaces |
| `internal/schema/schema_private_state_external_test.go` | `schema.Schema` has no exported field, so code outside `internal/schema` reads a published schema only through that package's functions and cannot alter it |
| `tests/diagnostic_code_producers_test.go` | Every `xsderrors.Code` constant is named by production code of a package the root facade depends on, other than `xsderrors`, type-checked for the host platform, so the public catalog holds no code that is dead or that belongs to a package the facade does not reach. It checks that a code is named, not that the naming site builds a diagnostic: a code that is only compared passes |
| `xsderrors/code_names_test.go` | Every `xsderrors.Code` constant is named after its wire code: `Code` followed by the code with its `.` and `_` separators removed, compared without case, so two codes that differ on the wire differ by the same words in Go. An exception is listed with its reason, and one that has come to spell its code fails as stale |
| `tests/internal_invariant_cause_test.go` | In every package that imports `xsderrors`, type-checked for the host platform, no operand of an error type reaches an `xsderrors.InternalInvariant` message, directly, through a call such as `err.Error()` or `fmt.Sprintf`, through concatenation, or through a variable assigned in the same package; parameters are not followed into callers, so the error is passed as the cause. No call outside `xsderrors` passes the constant `CodeInternalInvariant`, so `xsderrors.InternalInvariant` is the one spelling of an internal invariant and the guards that find invariants by that name miss none |
| `internal/schema/schema_audit_classifier_external_test.go`, `internal/schema/content_model_table_audit_external_test.go`, `internal/schema/build_defect_test.go` and `internal/schema/content_model_test.go` | The publication audit (`schema_validate.go`, `schema_publish.go`, the content-model table audit and published simple-type reachability) builds no internal invariant with a cause and returns a callee's failure as it is only when the callee is another audit function or returns only diagnostics, so every other callee failure goes through `auditError`; no audit function calls a rule decider on the guard's list (content-model analysis, Element Declarations Consistent, Particle Valid (Restriction), Unique Particle Attribution, type derivation, attribute-use restriction, wildcard union, intersection and subset, NOTATION use, the keyref reference, the xs:ID rules of a value constraint and of an attribute-use set, and the reserved attribute namespace), which does not see a decider that is not listed, and a name on any of the guard's lists that `internal/schema` no longer declares where the list expects it fails as stale; only audit functions call the checks that prove the content-model table (`validateContentModelTable`, `validateContentModelKindShape`, `validateParticleShape`, `validateParticleRuntimeReference`), so no rule decider proves the table again; outside the audit, a lookup of a content model or wildcard by ID (`contentModelByID`, `wildcardByID`, the analysis's `contentModel`) answers a missing record with a build defect or an internal invariant, except in the functions the guard lists with the reason their answer is no rule verdict, and it does not see a lookup through another function or an unknown kind falling out of a switch; corrupt build state (particle, model or identity kind, an `xs:all` group nested in or holding a model group, a wildcard, element or content model outside its table met by overlap analysis, particle restriction, continuation analysis or the choice-without-branches test, out-of-range base or substitution head, a derivation cycle, short availability table, DFA counter slots, final masks outside their domain, NOTATION use of an unknown type) is reported as `internal.invariant` at publication or by the compile rule check, carrying the build defect where a defect-returning check sees it first; a plain error reaching the publication entry is `internal.invariant` |
| `internal/schema/published_element_id_conversion_external_test.go` | In the non-test files of `internal/schema`, only `newCompiledParticleRead` and the `noPublishedElement` constant produce a `publishedElementID` by conversion, constant expression, arithmetic, increment, decrement, arithmetic assignment or generic instantiation with that type, each function and each constant or variable specification checked separately. It does not see the zero value (a variable declared without a value, or a composite literal omitting the field), a conversion inside a generic function's body, or reflection and unsafe, so it bounds rather than proves which IDs a table holds. Tests convert freely to build corrupt tables. It does not check that the translation itself is correct; `internal/schema/unreached_element_declarations_external_test.go` compares validation against the schema without unreached declarations |
| `tests/nil_dependency_test.go` | In the non-test files of every package of the module other than a command, type-checked for the host platform, a function compares with nil a parameter or receiver whose type is a pointer to a struct type of its package only when the test's list for that package names the function and the parameter with the reason a caller passes nil; a listed one that no function compares fails as stale, and so does a list for a path that is not such a package. It does not see a nil comparison of a field, a local variable, a result, a parameter the function assigns or a parameter of a function literal |
| `tests/forwarding_functions_test.go` | In the non-test files of every package of the module, in every build `tests/module_builds_test.go` lists, no function or method, exported or not, is a forwarder: a body of one return or expression statement that calls one function or builtin with exactly the function's own parameters in order, a receiver the body uses counting as the first parameter and the receiver of a called method value, or the variable a chain of field selections ending in it starts from, as the first argument. An exported function or method of an exported type that reaches its target through an unexported field is not reported: it is the only way callers outside the package make that call without exposing the field. A method is not reported when production code calls it through an interface, which fixes its name: non-test code of the module converts a value whose method set supplies it to an interface having it (a call argument, an assigned or declared value, a result, a composite-literal element, a sent value, or a conversion), instantiates a type parameter whose constraint has it with such a type, or converts the type to any interface while code of the module or a standard-library package the module imports asserts an interface value to an interface the type implements that has it, the way fmt reaches `String` and errors reaches `Unwrap`. Implementing an interface no such code reaches the method through exempts nothing. A forwarder whose name carries a specification rule its target computes only under an invariant of the arguments is listed with that rule; an entry that names no forwarder fails as stale. It does not see a call through a function-valued variable or field, or an argument that is not a plain variable, such as a conversion |
| `tests/constant_parameters_test.go` | In the non-test files of every package of the module, in every build `tests/module_builds_test.go` lists, no parameter of an unexported function or method receives the same argument at every direct production call: the same package-level variable or function (the object an identifier or qualified identifier names), the same constant value or nil, or a call of the same niladic function. Calls in `_test.go` files are not read, so a test that passes another value justifies nothing. Exempt are a function used as a value, a method production code calls through an interface (the reach `tests/forwarding_functions_test.go` computes), a function with no production caller, and a variadic tail. `constantParameterExceptions` lists, as `Func#param` or `Type.method#param`, each parameter a test must vary to reach a state or bound that production reaches but a test cannot practically build, with that state or bound; an entry that names no constant parameter fails as stale. It does not compare composite literals, conversions, field selections or method calls as arguments |
| `tests/empty_switch_default_test.go` | No non-test Go file of the module has a `default` clause without statements in a `switch` or type switch; a `select`'s empty default, which makes the select non-blocking, is not reported |
| `internal/schema/component_dependency_test.go` | A dependency chain of 1,024 components compiles and one of 1,025 reports `schema.limit` with the one depth diagnostic and a source location, for chains of restrictions, of a list over restrictions, of restrictions over a list, of unions, complex types, model groups and attribute groups, each with referrer names sorting first and with base names sorting first, and for chains that cross component kinds: an attribute group, an attribute declaration and simple types; a complex type, a model group, a local element and simple types; nested model groups and an element declaration that a shallower group compiles first or later; a local complex type over attribute groups or model groups; and a complex type restriction whose base content or own content is a model group chain, the only bound on restriction normalization nesting. The value builder's `ErrDepthLimit` translates to the same diagnostic |
| `internal/schema/wildcard_work_external_test.go` with `internal/schema/wildcard_test.go` | The external test compiles interleaved namespace lists of 511 to 1,024 namespaces and requires at least 256 more steps of the owning budget when the lists are compared than when they are held apart, for UPA overlap, an element-wildcard restriction, an attribute-wildcard intersection and an attribute-wildcard restriction. `internal/schema/wildcard_test.go` requires each set operation to charge at least its visit count on lists of unequal length: overlap and intersection the shorter in-range run, subset the subset list, union both lists, intersection with `##other` the finite list, equality the list. Neither covers a consumer that passes a budget that does not charge, attribute-wildcard union through compilation, or sequence wildcard equivalence |
| `internal/schema/content_table_budget_external_test.go`, `internal/schema/content_compile_budget_test.go` and `internal/schema/content_run_index_test.go` | A compiled model needs exactly two steps for its record plus one per row, edge and `xs:all` term; pairs of one-type schemas that differ only in one compiled table (optional against required sequence, with and without repeated names, repeated against single choice, `xs:all` against sequence) differ in their least `MaxSchemaDependencySteps` by exactly the rows, edges, `xs:all` terms and name-index entries of the two tables, so a direct sequence's index grows with its names, not its rows. For one schema per index kind (map, dense, run, dense run), every row of that kind returns the match and next state a linear scan of its edges returns, at every state with counts 0 to 3, for unknown names, the schema's element names and known names in its wildcard namespaces. `content_compile_budget_test.go` also requires a sequence or choice holding a group that direct compilation cannot splice to need exactly the records of its automaton table, direct compilation to decline it within three analysis steps per particle and no `MaxSchemaDependencySteps`, and a direct build to fail with an internal invariant when its walk or rows exceed what admission counted |
| `internal/schema/content_model_language_external_test.go` | Content-model execution accepts exactly the language of the particle tree. Generated schemas of sequences, choices, `xs:all`, unqualified and qualified local elements, substitution-group references, wildcards with every namespace-constraint form, occurrence ranges including 0 and unbounded, named groups and complex extension are compiled with `schema.Compile` and validated through `validate.SessionPool`, and every word, up to some length, whose proper prefixes some word of instance items continues to a valid sequence, and random walks along such prefixes, validates exactly when an independent matcher built on partial derivatives of the particle tree accepts it; an invalid instance must fail with a validation diagnostic. A search that visits every configuration of that matcher once decides Unique Particle Attribution: a model the compiler rejects with a UPA violation must have a word whose last item two particles can consume, and an accepted model must have none. The matcher gives each choice without branches a leaf that consumes an item of its own, which no instance holds, so the search treats it as an element declaration no instance item matches, as [I-052](docs/spec/INTERPRETATIONS.md#i-052--unique-particle-attribution-compares-particles-a-required-empty-choice-cuts-off) requires. A named group may be referenced more than once, and each reference has leaves and empty-choice items of its own, as [I-028](docs/spec/INTERPRETATIONS.md#i-028--content-model-checks) requires |
| `internal/schema/content_completion_work_external_test.go` | An element end costs the same for every content model. `TestContentCompletionWorkIsConstant` follows each call from `Schema.CompleteContent` that statically names a function of `internal/schema` and fails on a `for` or `range` statement, on a call back into a function it is following, and on any call other than a conversion, `len` or `panic`, whose work it does not see. It does not cover the child step (`Schema.NextContent`), or what `internal/validate` does at an element start or end around the two calls |
| `internal/schema/type_derivation_work_external_test.go` | An `xsi:type` derivation check reads no list whose length a schema sets. `TestTypeDerivationWorkDoesNotReadAMemberList` applies the walk of `TestContentCompletionWorkIsConstant` to `Schema.LookupTypeDerivation` and allows the standard library's binary search and comparison, so a union base costs the logarithm of its members. `internal/schema/type_derivation_union_test.go` holds the answers for a union and a restriction of it to Type Derivation OK (Simple): a member, a restriction of one, a member of a nested union without facets, and none through a union with facets; and `TestTypeDerivationFromUnionsOfSharedMembers` holds that unions of one member set share one ordered list. `TestSimpleUnionMemberEntryLimitCountsAMemberOnceAcrossUnionsCompiledInsideAUnion` in `internal/schema/schema_compile_external_test.go` holds that a union keeps a member once when it compiles other unions between the names that repeat it, and `TestUnionResolvesEveryMemberBeforeItCountsOne` that a union resolves every member before it counts one against `MaxSimpleUnionMemberEntries` |
| `internal/validate/identity_default_reach_test.go`, `TestElementStartWorkDoesNotGrowWithDefaultsNoFieldCanReach` in `internal/validate/identity_work_external_test.go` and the corpus cases `project/identity/absent-attribute-value-field/child-step` and `descendant` | `identityEvaluation.awaitsAttributeFields` answers yes only at a depth from which an attribute field path of the schema reaches the element from a pending selection: at the selected element for `@*`, at its child for `item/@*`, below it for `.//item/@*`, across the hull of the step counts for `@d0 \| item/leaf/@*`, and nowhere below a selected element when the only attribute field belongs to another selector; the type of those elements declares fifty defaults, two of which a `*` test selects. The start of an element reads no default where the answer is no: 3,000 items below a selected element, of a type with 2,000 defaults that a field of another selector names one by one, validate within the control of the same items of a type with two. A default that a child-step or descendant field selects is its field value, duplicates and two nodes for one field included |
| `internal/schema/absent_value_slots_test.go` | An element start reads the default and fixed values of absent attributes only where validation can observe them. `TestAbsentValueSlotsAreTheOnesValidationObserves` compiles schemas and reads `AttributeUseSetRead.AbsentValueSlots` and `TypeStart.EmptyAttributesComplete`: a value nothing observes is in neither list; a value that carries an IDREF is listed whether or not fields are pending; a value a field path can select by name or by `@*`, and by namespace in `TestAbsentValueSlotsFollowANamespaceWildcardField`, only while they are; a required use never; and both observers together keep slot order. `TestAbsentValueSlotsHoldTwoValuesForEachWildcardFieldTest` reads the slots of types with up to fifty defaults: a `*` or `p:*` test lists the first two uses it selects that give every element a value, a use a path names or whose value carries an IDREF counting among them and a required use or one without a value not; a use a path names is listed wherever it stands; and a `p:*` test counts only the uses of its namespace |
| `internal/schema/namespace_name_compile_work_external_test.go` | Compile time does not grow with the length of a namespace name for each item that names it. Each test holds `schema.Compile` within control compilations (`timeratio.WithinControls`) that together do the work the schema is allowed. Unless its sentence names others, the controls are one item in the 1 MiB namespace, which reads the declarations of the name and looks it up as often as the schema does whatever its items, and all the items in a 16-byte namespace. `TestPublishingAttributeUsesDoesNotReadTheirNamespaceNameForAFieldNameTest`: 250 attribute uses with defaults in the namespace, inherited by 1,000 types, the items, under a field of nine `p:*` tests on other namespaces, with and without `@*`. `TestCompilingNameLiteralsDoesNotReadTheirNamespaceNameForEachLiteral`, with a 2 MiB name: 80,000 QName enumeration literals in one namespace, under a prefix or a default namespace that every second literal declares again or undeclares, and under declarations below the root element, and a default value that lists 80,000 names; it fails when the compiler interns the name for each literal and when a declaration gets a second number. `TestDeclaringIdentityConstraintsChargesTheirNamespaceNameBeforeReadingIt`: 50,000 unique constraints, and 50,000 keyrefs, of one element in the namespace are refused with `schema.limit` within the controls of compiling them in a 16-byte namespace and compiling 3,000 of the unique constraints, or 1,000 of the keyrefs, in the 1 MiB one, which make the lookups the limit admits; so declaring a constraint reads its namespace name only under the charge. `TestCompilingAChameleonDocumentDoesNotReadTheNamespacesItIsIncludedIn`: 1,500 local elements of a targetless document that two namespaces include, and 6,000 includes of one document below a document that thirty 256 KiB namespaces include. `TestRestrictingASubstitutionHeadDoesNotReadTheNamespacesOfItsMembers`: 300 restrictions that name a head whose 150 members are in another namespace, against three controls: the members under one restriction and the restrictions over one member, which between them make the charged lookups of the 1 MiB names, and the schema in 16-byte namespaces, where every restriction holds every member. `TestRankingSubstitutionMembersDoesNotReadTheirNamespaceNamesForEachHead`: 3,600 heads of one 256 KiB namespace, each with one member in another, held within one control: the same declarations, with every head named from one content model instead of by a substitution group, make the same charged lookups and the same sort of the declarations, and an order by name takes 1.8 times the control under the race detector and 2.5 times without it |
| `internal/validate/identity_wildcard_default_external_test.go` and the corpus case `project/identity/absent-attribute-value-field/several-values` | A schema whose field ends in `*` or `p:*` reports the same diagnostics, in the same order, as that schema with a second constraint that selects no element and names every attribute in a field, so that every default is read: over every choice of writing each of six attributes, validly or not, or leaving it out, with and without an attribute no use declares, on a selected element or its child, for eight field shapes, unique and key, and eight choices of which uses have a default or fixed value. A field `@*` over three defaults selects three nodes whether the instance writes none, some or all of them |
| `internal/schema/content_model_cost_external_test.go` | A choice without branches costs no more than its element twin. Content models from the oracle's generator, which then also makes content that is a choice without branches, several of them in one choice beside many distinct elements, and counts up to 20,000 on them with and without repeated groups around them, compile within the least `MaxContentModelStates`, `MaxContentModelAnalysisSteps` and `MaxSchemaDependencySteps` at which the same model compiles with one fresh element declaration added to each such choice; the least values are bisected. A twin that does not compile within 2^22 of each limit, or that Unique Particle Attribution rejects, is skipped |
| `internal/schema/content_model_analysis_growth_external_test.go` | The analysis steps a model needs grow no faster than the pairs Unique Particle Attribution compares, whether it is compiled without an automaton or to one. When a choice or an `xs:all` group of distinctly named elements doubles from 200 to 400 members, or a sequence of optional particles does (distinctly named elements, those elements followed by a wildcard or by a substitution head, and wildcards of distinct namespaces), its least `MaxContentModelAnalysisSteps` may grow at most fivefold, and that of a sequence of required elements, whose members compete with none, at most 2.5-fold; each limit lies between the growth the rule allows and the growth one degree above it. The same fivefold limit holds two sequences of optional elements that are compiled to an automaton, one with `maxOccurs="unbounded"` after a required element and one ending in an optional choice: a row of the automaton holds one edge per pair, and an edge whose follow set already has a state is charged at most `dfaSourceEdgeSteps` (`admitFollowState`). It bounds charged work, which the compile-work row below does not see. It does not cover a sequence with a finite `maxOccurs` above one, whose least limit grows 6.8-fold from 50 to 100 optional members through the pairs of edges its rows compare |
| `internal/schema/bound_chain_compile_time_external_test.go` | Completing a type does not prove again the bound pairs its base proved: a chain of 500 restrictions of `xs:decimal`, or of `xs:time`, that each declare both bounds, followed by 50 restrictions of its end that declare no facet, compiles within the control (`timeratio.WithinControls`) of five such chains of 100 restrictions with 10 restrictions of each end, which declare as many types and bounds; proving every pair of a type's ancestry again takes over twenty times the control |
| `internal/schema/namespace_scope_compile_time_external_test.go` | Resolving a QName costs nothing for the namespace declarations in scope: 20,000 `memberTypes` names, and 20,000 QName enumeration literals, below 60,000 declarations compile within the controls (`timeratio.WithinControls`) of one name below the declarations and the names below none; walking the declarations for each name takes over thirty times the controls |
| `internal/value/facet_storage_test.go` | The storage a builder charges covers the facet entries its types retain, and the bounds and the pattern groups of a restriction chain cost storage linear in its depth: 200 steps that each declare a bound or a pattern group, over a builtin or over a union of 1,000 members, complete under 1,500 bytes a step |
| `internal/value/union_restriction_work_test.go` | Completing and sealing a restriction of a union reads none of the union's members: 20,000 restrictions of a union of 200,000 members complete and seal within the controls (`timeratio.WithinControls`) of that union under one restriction and the restrictions of a union of two members, where reading the members takes hundreds of times as long |
| `internal/schema/union_restriction_work_external_test.go` with `internal/schema/internal/compilework` | A restriction of a union executes no statement of `internal/schema` for the union's members: the statements two added restrictions execute, with a facet and without one, may grow by at most 1.5 when the union grows from 64 to 4096 members. `TestAUnionReadsTheMembersItsMembersShareOnce` holds the same bound where one other union names every restriction, each without a facet and restricting the union or the restriction before it: that union reads the shared members once. Both have the measurement limits of the content-model row above |
| `internal/schema/union_member_set_work_external_test.go` with `internal/schema/internal/compilework` | Publication finds the member set of a union without reading the sets of the other unions: the statements 8,000 added unions of distinct four-member sets execute are at most 2.3 times those of 4,000 added unions, where a search that compares every pair of sets gives 3.4. It has the measurement limits of the content-model row above |
| `internal/schema/union_restriction_external_test.go`, `internal/schema/value_storage_limit_external_test.go` and `internal/schema/schema_compile_external_test.go` | A restriction of a union costs no storage, allocation or member entry that grows with the union: a chain of 1,000 restrictions of a union of 20,000 members compiles under a value storage budget of 53 MB, where a copy of the members for each step takes 80 MB; 512 restrictions of a union of 12,000 members allocate at most 16 KiB each, where a copy takes 47 KiB more; `MaxSimpleUnionMemberEntries` admits a union of two members and two restrictions of it at 2 and refuses it at 1; a union that names restrictions of a union, the union itself and an anonymous restriction of it holds and counts the shared members once (`TestUnionHoldsTheMembersOfARestrictedUnionOnce`); and a union spends one step of `MaxSchemaDependencySteps` for each restriction between a member type without facets and the union whose members it shares, and none for a restriction with a facet (`TestUnionSpendsADependencyStepForEachRestrictionBetweenAMemberAndItsUnion`) |
| `internal/value/restriction_chain_contract_test.go` | A type that keeps only the nearest bounds of its restriction chain decides as the whole chain does: on generated chains of every ordered builtin, with inclusive, exclusive and fixed bounds, a step is accepted exactly when it restricts the builtin and, alone, each bound an earlier step declared, and a value is accepted exactly when each declared bound alone accepts it |
| `internal/schema/derivation_reference_test.go` | On generated simple and complex type graphs (restriction and list chains, unions with and without facets, complex extension and restriction, simple-content extension, block masks), the compile-time walk `deriveTypeMask`, the published derivation index and `substitutionTypeBlocks` agree for every pair with a reference walk of Type Derivation OK and Substitution Group OK (Transitive) clause 2.3; cyclic graphs are outside it |
| `internal/schema/content_model_particle_reads_external_test.go` | A content model's particle list is read through `chargedParticles`, except by the functions it lists, each with the owner that charges the particles it reads. The list is followed to a fixpoint from the `Particles` field into every holder: a parameter of a static in-package call, including a variadic parameter it is spread into with an ellipsis; a variable, struct field or function result it is assigned, stored in a composite literal, or returned as; and an array, slice or map that holds it as an element, by an indexed assignment, an append or a literal (the continuation sets and their cache). A subslice, a container's element or range value, and a copy made by `copy` or by an append hold it too; the result of `chargedParticles` holds none. Copying a list's particles is a read at the source: the source of `copy`, and the operand or spread source of an append; the destination of `copy` and of an append is a write. A new function that reads a holder fails it, whether directly, through a package-level variable initializer, or through a list another function stored or returned, and so does a listed function that no longer exists or reads no particle list. A list passed to an interface method, a function value, or a variadic parameter without an ellipsis is read by the caller, and a list returned by a function that is exported, referenced other than as a callee, or a method named like an interface method is read by that function. Storing a container of lists in another container is a read. A slice that a particle a range loop takes from a list is appended to, or stored in by index or a literal, holds a list, so a list rebuilt that way (a merged continuation set, a model's wildcards) is followed. It does not catch an uncharged loop added inside a listed function, or a list rebuilt from particles taken by index or passed through a parameter or field and read past the function that rebuilds it |
| `internal/schema/content_model_charged_allocation_external_test.go` | The bytes one compilation allocates are at most a constant per analysis step it may spend plus a constant per source byte, at a `MaxContentModelAnalysisSteps` of 100,000 and at the default, however the compilation ends, for every content-model work family of the row below at its large size, for a type that references one collected group of 4,200 elements 4,200 times and for a sequence of 40,000 elements that each occur exactly twice. A second test holds a type that references two collected groups in turn 2,000 times to the constant per source byte alone, which room for every merge would exceed. It sees what the statement count of the row below cannot: an allocation sized before the step that pays for it, and work inside a library or builtin call that allocates. The constants are measured margins, so it catches an allocation that grows faster than the steps and the source, not a constant-factor regression, and it does not see uncharged work that allocates nothing |
| `internal/schema/content_model_compile_work_external_test.go` with `internal/schema/internal/compilework` | For each content-model work family (restrictions of all, choice, sequence and wildcard bases, extension, wildcards in a sequence, group references, spliced groups, an emptiable base restricted to empty content, substitution groups in a choice, blocked substitution members under indexed rows, a repeated sequence group, a sequence of counted particles, references to one group holding a substitution head, and two rejected shapes: a choice ending in a wildcard restricting an all group, and a sequence of references to one repeated choice group), the statements of `internal/schema` per charged step of the added components may grow by at most the family's limit when the components grow sixteenfold; each limit lies between the family's measured growth and its growth under an uncharged loop one degree above its charged steps. A compiling family adds two components to one; a rejecting family has one rejected component, because compilation stops at its first rejection, and compares it at its least size with it grown to the family's size, each ending with the rejection the family declares (code and message substring) and measured up to that rejection. Every function the particle-list guard allows must execute more often with the added components of some family. It catches only uncharged work that grows faster than the charged steps of its component, so a quadratic loop in a family whose charged steps are quadratic passes, and so does a loop that matches charged growth. It does not see work in a for-clause condition or post statement, inside a library or builtin call, or in another package; the row above bounds such work where it allocates |
| `internal/schema/attribute_derivation_work_external_test.go` with `internal/schema/internal/compilework` | Pins the compilation of a derived attribute-use set to index lookups: the statements of `internal/schema` per charged step of an added extension declaring one attribute, or of an added restriction redeclaring every base attribute, may grow by at most 1.4 when the base grows from 128 to 2048 attributes. It has the measurement limits of the row above |
| `internal/schema/identity_restriction_work_external_test.go` with `internal/schema/internal/compilework` | Comparing the identity constraints of a restricted element declaration with its base's is constant work: each constraint has one declarer (`validateIdentityConstraintOwnership`), so a declaration other than the base holds none of its constraints. The statements of `internal/schema` per charged step of two added restrictions of a type whose element declares unique constraints may grow by at most 1.4 when the constraints grow from 64 to 4096. It has the measurement limits of the content-model row above, and sees the search of a subset test only by the statement around it |
| `internal/schema/lookup_miss_guard_external_test.go` | In the non-test files of `internal/schema`, an `if` whose condition is `!ok`, alone or as an operand of `||`, where `ok` is the second value of a two-value assignment from a call, a map index or a type assertion, and whose body is a single return reporting success (a bare return in a function with an error result, or a return whose error result is `nil` and whose other results are zero literals) belongs to a function listed in `toleratedMisses` with the contract that permits the miss; a listed function with no such branch fails as stale. A fixture proves it reports the shape `base, ok := ct.Base.complexID(); if !ok { return nil }`. It does not see a miss flag copied to another variable, one tested with `== false`, or a success return that names a variable |
| `internal/value/type_lookup_miss_guard_test.go` | In the non-test files of `internal/value`, a type lookup (a call returning a `*typeDef` and a `bool`) whose `bool` is discarded with `_`, and any read of that `bool` other than a `!ok` condition, alone or as an operand of `||`, of an `if` whose body is a single return reporting the miss (a non-nil error result, or `false` as the last result of a function without one) or a return passing it on as the last result, belongs to a function listed in `toleratedTypeLookupMisses` with the contract that permits the miss; a listed function with no such read fails as stale. A type the program recorded (a base, list item or union member, or the type under evaluation after a lookup admitted it) is read with `recordedTypeDef`, which has no miss. A fixture proves it reports `t, _ := p.typeDef(id)`, `return ok && t.base == 0`, and `if !ok` branches returning a placeholder string or a nil error. A function `Builder.Complete` reaches through calls or function values that calls a type lookup (a function taking a `TypeID` and returning a `*typeDef`) fails unless the path passes through a step listed in `completeTypeAdmission`, `admitCoreDependencies` alone, whose `admittedSpec` carries the definitions the later steps read; a listed step `Complete` does not reach fails as stale. A fixture proves it reports a lookup two calls below `Complete` and one through a method value, and none in admission or in a function `Complete` does not reach |
| `internal/schema/linear_search_loop_external_test.go` | No for or range statement of the non-test files of `internal/schema` calls the linear searches of the standard `slices` package (Contains, ContainsFunc, Index and IndexFunc), unless its function is listed in `linearSearchesInLoops` with the bound that keeps the product of loop and search from growing with the schema; a listed function that no longer searches in a loop fails as stale. It sees only a search written in the loop, not one in a function the loop calls |
| `internal/schema/shared_attribute_group_work_external_test.go` with `internal/schema/internal/compilework` | Types that share one attribute-use set read it once: the statements of `internal/schema` per charged step of two added types referencing one attribute group may grow by at most 1.4 when the group grows from 64 to 2048 attributes, so the reachability walk does not reread the shared uses for each type. It has the measurement limits of the content-model row above |
| `internal/schema/diagnostic_label_external_test.go` | In the non-test files of `internal/schema`, no assignment or variable declaration binds the result of `nameTable.Format`, so a name is formatted where its diagnostic is built and a reference or declaration that reports nothing allocates no label. It does not see a label formatted as the argument of a call that reports only on some path |
| `internal/schema/namespace_name_charge_external_test.go` | Each lookup of a namespace name is charged to `MaxSchemaDependencySteps` before the name is read. For 2,000 type references, attribute references, member types of one union, declarations in the target namespace, unique constraints of one element, keyrefs naming one key and steps of one selector, the least limit that compiles is the same with a 4,095-byte namespace name as with a 16-byte one and at least 2,000 steps higher with a 4,096-byte one; 20,000 of each naming a 1 MiB namespace fail with `schema.limit` at the defaults |
| `internal/schema/fixed_value_comparison_external_test.go` with `internal/schema/value_constraint_test.go` | Comparing two fixed values is charged before it reads them: 64 restrictions that restate an attribute whose base use holds its own equal value of 64 KiB need exactly 16 more `MaxSchemaDependencySteps` steps each than with a 1-byte value, one for each 4 KiB; the same shape for element declarations needs 16 more `MaxContentModelAnalysisSteps` steps each; a value under 4 KiB, and a use restating the declaration its base references, cost nothing; and a limit one comparison exceeds is reported at the restating attribute. The unit test requires the charge to be the shorter canonical text and a spent budget to stop the comparison. No compile-work family covers this shape: the work is a string comparison in the runtime, which statement counts of `internal/schema` do not see |
| `internal/schema/attribute_use_sharing_external_test.go` | A derived type that declares no attribute, attribute group or attribute wildcard takes its base's attribute-use set and is charged for no inherited use: 4,000 extensions, and 4,000 restrictions, of a base type with 300 attributes compile at the default `MaxSchemaDependencySteps`, which one step for each inherited use would exceed. A restriction of a base type with an attribute wildcard holds a set of its own without the wildcard, and an extension keeps the wildcard |
| `internal/schema/attribute_use_retention_external_test.go`, `internal/schema/attribute_test.go` and `tests/resource_limits_doc_test.go` | An attribute use that a derived type inherits retains at most the bytes per `MaxSchemaDependencySteps` step that `docs/RESOURCE_LIMITS.md` derives: the live heap of 1,000 restrictions of a base type with 449 attributes, over that of one restriction, is at most that figure for each inherited use, whether the uses are optional, defaulted, or required and fixed; the use record is at most the 24 bytes the derivation starts from; and the document states the figure the test asserts. The heap test sees one shape, so a field that fits under the figure passes it and fails the size test |
| `internal/schema/inherited_value_constraint_work_external_test.go` with `internal/schema/internal/compilework`, and `internal/schema/inherited_value_constraint_external_test.go` | A type that inherits an attribute use does no work that grows with the use's value constraint: the statements of `internal/schema` per charged step of two added extensions may grow by at most 1.4 when the inherited `xs:NMTOKENS` default grows from 64 to 4096 tokens, and 64 extensions of a base whose default holds 4096 tokens allocate at most 16 KiB each. The first has the measurement limits of the content-model row above and sees only this package; the second sees allocation in any package and no work that allocates nothing |
| `internal/xsdregex/match_failure_external_test.go` | No function or method of the non-test files of `internal/xsdregex` reached from `Pattern.MatchString` or `Pattern.MatchBytes` names `errorInternal`, so the runners recheck nothing `checkTransitions` established at compile. A function is reached when a reached body names it, called or as a value, and methods are matched by name alone, which can only report more functions; a fixture proves the walk finds an internal error through a function value |
| `cmd/wasmxsd/api_test.go`, `cmd/wasmxsd/main_js_test.go`, `cmd/wasmxsd/build_test.go`, and the `cmd/xsdweb` tests | Go adapter response/build contracts, input bounds, the site catalog as served and as published, and server shutdown lifecycle |
| `web/js/validation-worker.test.js` | Worker queue, cancellation, timeout, generation, and state ownership |
| `web/js/xsd-runtime.test.js` | Go runtime readiness and single-fatal reporting on runtime exit or startup failure |
| `web/js/xml-highlight.test.js` | Token markup of each XML construct, and highlighting in time linear in the text: four texts of 2 MiB whose openers, names or literals never end each finish within ten seconds, in a worker the test terminates, where a linear scan takes a fraction of a second and a scan that rereads text needs minutes. The ten seconds are the one work bound with a duration, against the `internal/timeratio` row: the worker of a scan that needs minutes has to be terminated, which takes a time, and a JavaScript test has no `timeratio`; the margin, a fraction of a second against minutes, is what keeps machine speed from reaching it. It sees only those shapes |
| `web/js/browser/validator.spec.js` | Built WASM behavior, response branches, stale-input protection, main-thread bounds, highlighting of a document at the byte limit, and error marks placed from the editor's line height and padding |

The files own their exact test inventory. This contract records why each
enforcement family exists; it does not cache function names.

The stream retention guard tracks borrowed provenance intraprocedurally.
Synchronous helper calls remain reviewed non-retaining boundaries: the guard
does not prove arbitrary helper-return ownership or detect every use after
reader advance, reset, or detach. Those lifetime obligations remain with each
stream consumer.

A test in the root package MUST target the facade itself: nil handling, the
explicit-source requirement, `Open`, `Bytes` copying, resolver adaptation,
`Session` and `Engine` ownership and copy rules, the public classifiers, the
examples and the public API shape. Options reach their owners by struct
conversion, which the compiler checks, so no root test forwards them. Every
other test is a corpus case when the corpus harness can express it (default
options, explicit file roots, independent instances), and otherwise lives in the
package whose behavior it tests: `internal/schema` with `internal/source` for
compilation, `internal/validate` for instance validation.

A test file in `tests/` belongs to one of three classes. The corpus harness
runs the corpus and checks its manifest, allowlist and observations. A
module-wide guard reads the source, import graph or documents of more than one
package, or a file of the repository that no package owns, such as the CI
workflow or the `Makefile`, so no package owns it; a guard that reads one
package lives in that package, as the source guards of `internal/schema` do.
The check of facade diagnostic names against `internal/validate` message text
is such a guard. A
guard of the facade's own files, or of its seam with the internal packages, is
module-wide as well: the root package holds only tests of the facade's
behavior, so a guard there would have to list itself as one. A
test of the facade, including the external-module smoke test, lives in the
root package. The third class is the large-document benchmarks of the next
paragraph.

A benchmark follows the same rule. A root benchmark MUST measure what the
facade adds or what it exposes as a caller's choice: the compile entry point
through to a first session, one `Engine` shared by concurrent callers, the
per-call cost of `Engine.Validate` on its sequential pooled path (a document
small enough that the pool checkout and reset dominate), and `Engine`-owned
against caller-owned sessions. Every other benchmark lives in
the package it measures and calls that package's interface: `internal/schema`
for compilation, `internal/validate` for instance validation. The one
exception is `tests/`, the home of the large-document workloads of the
cross-validator comparison and the commit comparisons. They validate whole
generated documents through the facade as a caller runs them, with compilation
excluded, and the streaming and identity workloads share their generators
with the process-level harness, which no package can hold. They live in
`tests/large_benchmark_test.go` and `tests/payments_benchmark_test.go`, and
no other file of `tests/` declares a benchmark. A benchmark
keeps its name when it moves. `benchstat` pairs rows by package and name, so a
comparison across a move ignores the package, as
[commit comparisons](docs/BENCHMARKS.md#commit-comparisons) describes.

Root tests and benchmarks MUST use `package xsd_test`. Root tests MUST NOT
import `internal` packages. Implementation fuzz tests MUST live with the package
that owns the implementation being fuzzed.

Fuzz targets live with their implementation owner: stream parsing in
`internal/xmlstream`, formatting in `internal/format`, schema parsing in
`internal/schema`, regex syntax in
`internal/xsdregex`, document validation in `internal/validate`, URI-reference
parsing and resolution in `internal/uriref`, and reference resolution against
source names in `internal/source`. The `Makefile` owns the executable smoke
inventory, and `tests/fuzz_smoke_inventory_test.go` fails a fuzz target that
`make fuzz-smoke` does not run.

A benchmark must be correct at any `b.N`, including one or two iterations split
across workers: the benchmark smoke target runs every benchmark briefly, so an
oracle that fails, or that breaks on a reused second document, fails CI.

## Build Targets

The `Makefile` is the executable source of target names and commands. Its target
graph preserves these ownership rules:

- Library, race, lint, static-analysis, fuzz, and benchmark gates address the
  owning Go packages directly. The lint target runs the linter policy twice,
  on the host build and on the js/wasm build of `cmd/wasmxsd`, since the host
  build leaves out the bridge files. It also checks
  `.github/workflows` with zizmor through `uvx`, so it needs uv and, until
  zizmor is cached, access to PyPI.
- The 32-bit target runs the library tests as linux/386 on linux hosts, the
  only hosts that execute them, and vets the linux/386 build elsewhere.
- WASM build/test targets own the Go/JavaScript bridge and matching Go runtime
  support file. The WASM test target also runs the tests of the two public
  packages, the facade and `xsderrors`, on js/wasm, a supported platform.
- Deterministic worker tests remain separate from the browser-level built-WASM
  integration target.
- The web target builds assets before starting the bounded loopback server;
  the site target builds them and replaces `bin/site`, which it owns, with
  the site catalog for the Pages workflow. It publishes into a fresh directory
  beside `bin/site` and renames it into place only after a complete publish,
  so it can run again and a failed run leaves the previous site. The publish
  command itself refuses an existing directory, since it does not own the
  caller's path, and removes the directory it created when a publish fails.
- The CLI target builds `cmd/xmllint` directly; the Go build cache, not copied
  source prerequisites, decides when internal changes require rebuilding.
- The benchmark smoke target is separate from the timed exhaustive benchmark
  target.
- The libxml2 comparison target builds the CLI and runs the opt-in large
  benchmark harness against an explicitly selected libxml2 executable; it
  stays outside the verification contract.
- The oracle measurement target builds the pinned cross-validator image and
  rewrites `tests/oracles` from it. It needs Docker and stays outside the
  verification contract, which reads the rows it wrote and checks that their
  profile names the image inputs of the tree. No Make target builds the image
  alone:
  `go run ./tools/oracles/measure -build` owns its recipe and tag, and
  `tools/oracles/run.sh` and the measurement command run that build before
  they run the image.

`.github/workflows/test.yml` owns CI ordering and grouping. Documents are test
input: the document guards of `tests/` and `internal/xsdregex` read Markdown
files. The workflow therefore runs every step for every change, with no
condition on a job or step and no path filter on a trigger.

## Rejected Alternatives

- A hidden 16 Mi match-work default in `internal/xsdregex`, plus a state cap
  that also limited linear input length, was rejected: it rejected valid values
  below the documented text limits (a 100,001-rune value failed `[a-z]+`) and
  its diagnostic named an option callers could not raise.
- A documentation-only aggregate bound was rejected: it left the stated
  document bound false, since CPU grew as the number of values times about one
  second per value.
- Redefining `MaxInstancePatternWork` and `MaxSchemaPatternWork` as aggregates
  was rejected: one value needs a roughly one-second ceiling while large valid
  documents need far more total work, so one number cannot serve both.
- Uncharged re-evaluation of already-counted literals
  (`Builder.ValidateUncharged`) and publication replay of value constraints
  were rejected. The once-per-literal rule was an unenforced caller
  convention, and the replay multiplied a shared fixed/default literal by the
  number of attribute use sets. Consequence: publication no longer re-proves
  that a cached `Lexical` matches its cached `Value` (including IDs, IDRefs
  and `IdentityKey`), because the compiler-produced build is trusted within
  one compilation.
- An exported account pointer on `BuilderOptions` was rejected: `value.Builder`
  owns the compilation account so a caller cannot share or snapshot it; the
  option is a scalar.
- Charging pattern matching to `MaxInstanceValueWork` was rejected: that
  default is sized for type-graph traversal (text bytes times the type graph)
  and gives no time bound for matching, whose cost grows as runes times
  states. It would also change the documented meaning of an existing option.
- Charging pattern memory through the value-storage bound was rejected: that
  bound defaults to about 1.5 GiB, so a 925 MB pattern set passes, and its
  failure names no pattern option.
- Metering compiled patterns by state count alone, or by an unweighted
  state-plus-range count, was rejected: closures and range arrays escape a
  states-only measure, and an unweighted count rejects valid Unicode-category
  schemas whose ranges retain few bytes each. The unit is estimated retained
  bytes.
- Tunable `xsdregex` compile options were rejected: no production caller set
  them, and they contradicted fixed per-pattern bounds. Aggregate admission is
  the only tunable.

### Diagnostics

- Rejecting an include/import edge during loading, before its target's
  descendants are resolved, when the referrer declares a targetNamespace was
  rejected: the first diagnostic then depended on whether an unrelated
  document declared a targetNamespace, and chameleon referrers already reached
  planning with invalid edges. The edge is checked once, at plan time, and
  documents behind an invalid edge are loaded.
- Formatting every rejected value candidate, or replaying validation to explain
  a final error, was rejected: rejected union members occur on successful paths,
  and replay could repeat resolver effects and replenish work.
- Retaining identity tuple spellings or enlarging hot identity program reads
  for messages was rejected because it adds successful-validation cost; cold
  schema name projections, retained target IDs and field positions supply the
  context instead.
- Reimplementing content matching in the diagnostic layer was rejected because
  it would duplicate occurrence, wildcard and substitution rules.
- Deciding tag-decidable Schema Component Constraints when their component
  compiles (minOccurs above maxOccurs, the occurrence limits, the `xs:all`
  ranges, an attribute named `xmlns`, selector and field paths) and a repeated
  facet with the other facet rules was rejected: each then lost to a parse-tier
  violation later in the same document, so the reported violation depended on
  which tier owned a rule rather than on document order. The reason given for
  the `xs:all` ranges, one owner for All Group Limited, does not hold: the
  schema for schemas states the ranges of `xs:all` and its elements as a
  separate constraint from All Group Limited through a group reference, and
  each now has its own owner. A model group reference is the exception: its
  occurrence is not tag-decidable, since whether its range is the `xs:all`
  range and so whether a count above a cap is `schema.occurrence` or
  `schema.limit` depends on the group it names. Its relation and caps
  therefore compile with that range and can lose to a later parse-tier
  violation.
- Deciding a model group reference's relation at its tag and its `xs:all`
  range and caps once the group resolves was rejected: the ordered check of
  `occurrenceAdmission` would run in two places, and the same counts would
  report the relation first on a reference and the `xs:all` range first on
  `xs:all` itself.
- Keeping a model group reference's occurrence as a uint32 `occurrence` and
  checking the `xs:all` range on it after resolution was rejected: the caps
  had then already refused a count above them as `schema.limit` that the
  `xs:all` range makes invalid at any magnitude.
- Checking the syntax of selector and field paths only when the identity
  constraint compiles was rejected with the tier rule above.
- Checking each path at its tag without building it and parsing it again at
  compilation to intern its name tests was rejected: the second scan cost
  about 5–9% of compile time on `BenchmarkCompileIdentityPrograms` and kept
  the selector and field nodes' namespace context alive until compilation.
  Storing complete paths with namespace and local-name strings beside the
  interned paths was rejected because it allocated each path twice; the tag
  keeps only each branch's form and one slice of name tests per node, the
  compiler allocates the interned paths once, and a selector or field keeps no
  namespace binding.
- Interning the name tests into paths stored in the parsed document was
  rejected: the document is immutable and shared by chameleon views, and a
  second compiler of the same document would find the first compiler's name
  IDs there.
- Interning path names at the start tag was rejected. It gave them name IDs
  in document load order, ahead of every declaration, and the dense DFA index
  (`addDenseDFAIndexes`) admits a row only when the local-name IDs of its
  edges span a narrow range, so a content-model element named in a selector
  could cost its rows their dense index. It also put a `MaxSchemaNames` breach
  on one path's name ahead of the syntax and prefix errors of the paths after
  it.
- Checking a pattern at its facet's start tag and compiling it again when the
  restriction compiles was rejected: the tag compiled every occurrence of a
  text that the compiler cache would have compiled once, and compiled every
  distinct text before any `MaxSchemaPatternRetainedBytes` charge, so 200
  copies of one large pattern cost gigabytes instead of one compile. A
  syntax-only `xsdregex` check was rejected as well: parsing is most of the
  compile cost, so the check would save little over compiling once.

- Bounding segments inside an incremental path-text cache was rejected: escaped
  lengths need a per-element name scan on the element-start hot path, and every
  path consumer is diagnostic-only. A path-only `\uNNNN` escape dialect was
  rejected because one diagnostic would show a name in two renderings.
- One location target for every diagnostic site was rejected: deferred
  identity diagnostics and parent-content diagnostics have a different,
  legitimate target than the element being started.
- Aliases, parallel constructors, or a second set of location fields on
  `xsderrors.Error` were rejected: each would keep two representations and
  two location paths for one fact.
- One `xsderrors` constructor per category was rejected: the caller would
  state the category twice, by the function and by the code, and a pair that
  disagrees would be found only when it runs. One code type per category was
  rejected because `Error.Code` would no longer compare with a code constant
  of every category.

### Sources And Schema Graph

- Skipping the reopen for a repeated opener identity was rejected: the reopen
  is the only detection of an opener or resolver serving different content
  under one identity. Built-in File sources (same key, which `source.File`
  makes the name of a File source; a reread only detects an on-disk change,
  which the first read is not protected against) and in-memory sources that
  share the bytes of a source of the document skip it. Rereading File sources
  per edge was rejected: it made `MaxSchemaTotalBytes` scale with edges times
  size.
- Comparing every repeated in-memory source by its digest without charge was
  rejected. The digest is known only because `source.Bytes` copied and hashed
  the data when the source was built, and a resolver that builds its source
  per call does that once per reference: work of `MaxSchemaReferences` times
  `MaxSchemaSourceBytes` that no limit charged. Hashing lazily was rejected
  because a separately built copy must still be hashed to be compared, so the
  work only moves. Memoising a resolver's answer by base and location was
  rejected because the resolver is documented as consulted for every
  reference, and distinct referrers would still each build a copy. What stays
  uncharged is the copy and digest `Bytes` makes before the loader sees the
  source: at most the budget plus one source.
- Deduplicating schema documents by content fingerprint, and ignoring later
  documents for an already-loaded namespace (the XSD 1.0 note on `<import>`
  hints), were rejected (I-019): both hide real sch-props-correct.2 conflicts
  and would make the verdict depend on undefined load order.
- Implicit XML/XLink attribute declarations, including fallbacks used only when
  no source is supplied, were rejected because explicit sources own the schema
  component set; a fallback schema would need its own version and product
  contract.
- Restricting import-free XSD/XSI access to a builtin type catalogue was
  rejected after adopting WG correction 1890, which exempts both namespaces;
  namespace authorization still supplies no components and bypasses no kind,
  existence or duplicate checks.
- Skipping the custom resolver when an `xml:base` cannot be composed with
  the base in scope was rejected: the schema compiled without the resolver's
  documents and reported nothing, although a resolver keyed on the location
  alone could have answered. Reporting the uncomposable `xml:base` as a
  schema error was rejected because a location is a hint
  ([I-053](docs/spec/INTERPRETATIONS.md#i-053--a-reference-the-built-in-backend-cannot-represent-is-an-unavailable-hint)).
- Composing a base for every reference when its document is registered was
  rejected: each queued reference held its own copy of the root `xml:base`, so
  live memory grew with `MaxSchemaReferences` times `MaxSchemaTokenBytes`.
  A new public option for the reference text budget was rejected: the values
  composed are source text, which `MaxSchemaTotalBytes` already bounds, and
  only source names need the per-reference term. A budget that grows with the
  bytes read so far was rejected because the verdict would depend on load
  order. Charging a composed string after it is built was rejected: a
  composition the built-in backends cannot represent returns nothing to
  charge after reading the whole base. Charging the built-in spelling of a
  base to a reference with a scheme was rejected: the built-in backends
  compose such a reference with no base (`builtinBase`).
- Publishing three allocated bytes for each byte the reference text budget
  charges was rejected: a URI composition writes the built-in spelling four
  times, and a local one each spelling four times, which the allocator then
  rounds up. Charging the built-in spelling twice to keep the constant was
  rejected: the budget would admit a third fewer compositions to describe
  two passes of this module. Cleaning local paths in a buffer this module
  owns, two writes instead of four, was rejected: the URI composition would
  still set the constant at four and a half, for a second cleaner that must
  agree with the one of the standard library.
- Joining a reference in normal form to its directory for the path cleaner
  was rejected: with the buffer of the normal form the built-in spelling was
  written five times beside the four of the resolver spelling, and the rest
  of a base that is no local file up to six, so a composition allocated up
  to 6.5 bytes for each byte charged, for a value as plain as `../` before
  a long directory. Publishing seven bytes was rejected: a normal form holds
  no dot segment, so only the directory needs the cleaner. Climbing with the
  cleaner, the directory followed by the parent segments, was rejected: above
  a relative directory the parent segments stay, written four times with the
  buffer. `directoryAbove` therefore removes a parent segment itself, from a
  directory the cleaner has cleaned and from nothing else, and
  `TestDirectoryAboveIsTheCleanPathOfADirectoryUnderItsParentSegments`
  compares it with the cleaner. A table of hand-picked shapes for the
  allocation bound was rejected: the bound was exceeded twice by a
  composition that no row reached. Drawing which texts of a seed are long
  from one fixed sequence, with its source name, second value, kind and
  size, was rejected: no seed had a long second value under a short first
  value, so an undersized buffer for the rest of a base allocated 5.12 bytes
  for each byte charged and passed every seed, and a part added to a list
  moved the draws of every later value. Seeding the fuzz target with every
  enumerated composition was rejected: the fuzzer runs every seed before it
  mutates one, and on four workers 7,272 seeds outlasted the ten seconds
  `make fuzz-smoke` gives the target, which passed without a mutated input.
  A longer time for that line was rejected: the enumeration and the search
  would still share one budget, which each part added to a list spends by
  the product of the lists. Failing the line when its output reports no
  mutation was rejected: whether a run ends in its seeds depends on the load
  of the host, so the check would fail a change that altered nothing.
- Giving a canonical local path to the path cleaner as it is was rejected:
  the cleaner removes the `./` that keeps a relative path a local name, so
  it copied every such path twice and the `./` was written back with a
  third copy. Under a base like `./a:b/` followed by `x//../`, of which the
  cleaner keeps six bytes for the resolver and the URI normal form a third
  of the text for the built-in backends, `ResolveFrom` wrote the built-in
  spelling seven times and allocated up to 8.4 bytes for each byte charged.
  Publishing nine bytes was rejected: the writes repeated what was already
  canonical. Taking the key in `builtinTarget` from the path its
  composition returned was rejected as the whole fix: the key of the base
  itself, the directory of a composed base and the join for the resolver
  would still have paid for the `./`, each reader for itself. Measuring
  `ResolveFrom` against the whole charge was rejected: it composes one
  spelling, and the length of the other hid seven writes wherever the two
  were alike in length. A row of the write counts whose text is as long in
  both spellings holds the sum of its two counts for the same reason, so
  each published way has a row whose base is long in one spelling alone.
  Measuring the spellings apart, by calling `resolveResolverBase` and
  `resolveFallbackBase` from the test, was rejected: `WithXMLBase` and
  `ResolveFrom` reach a base that is long in one spelling, and a test of
  the two functions fails a change that moves no write. Stating in the
  documents that the test holds the writes of a row in total was rejected:
  the published counts are for each spelling, and a write moved from one
  to the other would pass where their lengths differ.
- Listing the segments of a path to remove its dot segments was rejected: a
  list holds a string header for each segment, 16 bytes for a segment of one
  byte, and composing built two lists three times over, so a base of 256 KiB
  of `/` allocated 52 bytes for each byte the reference text budget charged
  and a 310 KB document 16.3 GiB before the budget stopped it. One remover for
  `uriref` and `internal/source` was rejected: composition keeps a `..`
  segment that has no segment before it, as RFC 2396 does
  ([I-058](docs/spec/INTERPRETATIONS.md#i-058--uri-composition-is-rfc-2396-section-52-with-a-closed-list-of-repairs)),
  and identity removes it, as RFC 3986 section 5.2.4 does, so the two are
  different rules that share only how they hold their segments.
- Deciding from the spelling of a file URI whether it names a local file,
  and canonicalizing only what stays a URI, was rejected: removing a dot
  segment can remove the escaped separator that kept the URI from naming a
  file, so a reference resolved to a target that was not its own key, no
  loaded document matched it and the file was not opened. Reading an empty
  segment before a parent segment as a local path does, where
  `file:///a//../b` is `/b`, was rejected for the same reason: it projects a
  file URI before its normal form, in which the empty segment is the segment
  removed and the file is `/a/b`.
- A rule of its own for a reference beside a local file, which refused an
  escaped `/` or NUL in the spelling of the reference and left the dot
  segments to the path cleaner, was rejected: `a%2Fb/../b.xsd` and
  `a//../b.xsd` named one file beside `file:///d/r.xsd` and another, or
  none, beside `/d/r.xsd`, and a base that became a local path moved every
  reference under it from one rule to the other. Composing with `uriref`
  against the file URI of the local name was rejected: a relative name has
  none, and every local include would allocate the composed reference.
  Skipping the normal form for a spelling without an escape or an empty
  segment was rejected: it is a second place that decides from the spelling,
  for the 4 KiB of stack the normal form is written in.
- Composing a reference with the path an `xml:base` spelled, where the base
  holds a query or an escaped `/` its normal form keeps, was rejected: the
  resolver spelling was a second producer of the base the built-in backends
  read, which the path cleaner had normalized, so `b.xsd` under
  `a//../?q` named `b.xsd` beside `/d/r.xsd` and `a/b.xsd` beside
  `file:///d/r.xsd`, and under `x%2Fy/` it opened a directory named
  `x%2Fy`. Leaving such an `xml:base` no base was rejected: beside the
  file URI a parent segment of the reference removes the escaped `/`, and
  `../b.xsd` names a file. Decoding the path of a base that holds a query
  was rejected: the URI keeps its empty segments, which a parent segment of
  the reference removes one at a time. A second string for the rest of such
  a base was rejected: every queued reference holds a `ReferenceBase`, and
  the offset keeps it the size it was.
- Canonicalizing identities through `net/url` was rejected: it escapes and
  unescapes a URL on each of its passes, so a composition allocated up to 72
  bytes for each byte the reference text budget charged, 5.4 GiB for a 310 KB
  document, and the hosts it accepts change with the Go release and its
  compatibility settings, which would change document identity with them.
  Reproducing its output in this module was rejected for the second reason.
  It decodes and re-encodes user information, folds the case of a host by
  Unicode, and rewrites a path that would read as an authority with `%2F`,
  none of which RFC 3986 section 6.2.2 asks for, and the last gave
  `foo:/.//x` the identity of the opaque `foo:%2F/x`. Keeping it for source
  names `uriref` rejects was rejected: no reference resolves to such a name,
  so canonicalizing it joins no document to it, and identity would have two
  owners. Charging a reference three times its bytes instead of its escaped
  length was rejected: it triples the charge of the text XLink escaping
  leaves as it is.
- Keeping source buffers for exact byte equality was rejected: it retains
  complete inputs, and reopening cannot recover prior bytes. Raw byte length
  plus SHA-256 identifies content.
- Returning on the first parse failure was rejected for streamed acquisition
  because it hides later read, close, and limit failures that take precedence;
  `Input.Finish` drains and cleans up. `Input.Discard` closes without
  draining only where neither content nor read failures matter: a limit has
  already ended the load (the document over `MaxSchemaSources`), or a panic
  of the source's reader is unwinding the loader.
- Leaving a source whose reader panics unclosed was rejected: compilation
  owns a reader it opened, and a caller that recovers the panic would keep
  the reader's file or lock until a finalizer runs, if it has one. The price
  is that a closer which panics during that unwinding replaces the reader's
  panic value.
- Interleaving resolution, graph validation, and component compilation was
  rejected because partially known namespaces made ownership and failure state
  ambiguous. The loaded-graph-to-plan boundary is the only route into indexing.
- Traversing canonical source references per effective context was rejected:
  it exceeded the 3% compile CPU budget, so the planner keeps a transient
  filtered edge projection.
- A retained source vocabulary tag and copied declaration index were rejected
  because they duplicate admitted names and root-child order; allowlisting
  child names would discard unknown XSD grammar before its diagnostic owner.
  A semantic source
  struct with one nullable pointer per capability was rejected because it
  permits contradictory records; one closed variant owns at most one capability
  record.
- Keeping the `path/filepath` slash conversions (FromSlash, ToSlash) as
  markers of where a slash path meets an OS path was rejected: on every supported target
  they return their argument, so they are a compatibility shim for a platform
  the project excludes, and the separator they imply leaks into code that
  then handles a separator other than `/`.

### Schema Compilation And Content Models

- Bounding component dependency depth by the nesting of active compilation
  alone was rejected: a component that had already compiled added nothing to
  the chain of a later referrer, and global components compile in name order,
  so a chain of unions, complex types, model groups or attribute groups of any
  length compiled when its bases sorted first and was rejected at 1,025
  components when its referrers did. Leaving simple types to the value
  builder's depth was rejected for the same result: the compiler flattens
  union members, so a chain of unions has no value depth.

- A synthetic interned name for each anonymous type (`$complexN`, `$simpleN`)
  was rejected: no lookup reads it, yet the published name table retained it,
  about 70 bytes per anonymous type, `MaxSchemaNames` counted it, and a
  diagnostic that formatted a type name printed it.

- Flattening nested groups during lowering was rejected: the declared groups
  are what Particle Valid (Restriction) clause 2.2 reads
  ([I-028](docs/spec/INTERPRETATIONS.md#i-028--content-model-checks)), and
  copying a shared group's particles into every referring group grows the model
  table exponentially in reference depth. A lowered model holds one particle
  per declared child, so a group referenced N times is stored once; only the
  analysis walks and the execution projection expand it, each charged to
  `MaxContentModelAnalysisSteps` per particle visited. Materializing the
  execution projection as a flat particle list was rejected for the same
  reason: one step per particle bought 32 bytes or more of a list that direct
  compilation and automaton construction can read in place, so a fan-out of
  references to a large group reached hundreds of MiB within the default
  analysis budget. For the same reason automaton construction does not store
  one composed follow entry per tail and first position it charges: a 56-byte
  entry per step let a choice of 256 elements doubled through ten group
  references reach 640 MiB of heap. Each tail instead records one segment
  naming the shared first set and its interned guard and action prefix
  (`followTable`), sibling entry sets are unioned by appending, and each
  distinct follow set is materialized once, into reused storage, when a state
  first reaches it. An admitted state keeps only its key, a varint pair of
  position and prefix per entry. Its row is decoded from the key twice: once
  to charge the row and admit the states it leads to, and once, after every
  state is admitted, to build its edges. Composed entries therefore exist only
  while one row is read, and a model that stops at a limit while its states
  are admitted has allocated no row. Keeping each materialized set until its
  state's row was built was rejected: the start row of a sequence of optional
  elements reaches every position, so every follow set, at 56 bytes per entry,
  was live at once, 143 MiB for 1,700 positions. Direct compilation of a
  sequence gives each row a window of one shared edge run, since the rows an
  edge leaves are always a contiguous run ending at the newest row, instead of
  storing an edge per row and later element. Together these keep the measured
  heap of one model at about 4 bytes per step or less. Its dominant term in
  the shapes measured is row edges, bounded per step as the Go doc of
  `deterministicRow` derives (figures in `docs/RESOURCE_LIMITS.md`). Charging those entries more steps was
  rejected because it moves existing schemas toward or past
  `MaxContentModelAnalysisSteps`; a separate memory option was rejected because
  the analysis budget expresses the bound once each step admits bounded state.
  Building direct rows while deciding whether direct compilation applies was
  rejected: a sequence or choice that holds a group it cannot splice was
  charged `MaxSchemaDependencySteps` for rows it discarded, and spent work is
  never refunded. Collecting the walk's particles for the build was rejected
  as the flat list above; the build repeats the walk instead.
  Charging `len(Particles)` at `addModel` was rejected because the main path
  installs particles through `completeModel`, and shared variants would be
  charged for copies that do not happen. Cloning content models on read was
  rejected: it is uncharged work proportional to references times group size.
- Bounding the compiled tables retained across models with a schema-wide
  state cap was rejected because it does not bound edges or index entries and
  contradicts the per-model meaning of `MaxContentModelStates`; charging them
  to `MaxContentModelAnalysisSteps` by bytes was rejected because the largest
  corpus schema would keep only about 4× headroom against 68× for one
  dependency step per record; a new option was rejected as API that
  `MaxSchemaDependencySteps`, which already claims retained derived records,
  covers. Keeping a compiled table per model until publication and projecting
  it then was rejected: both forms were live at publication, about 2.5× the
  retained tables, and releasing compiled rows during publication still left
  the whole compiled table, larger than the published one in row-heavy shapes,
  live before publication starts. Projecting each model when it compiles
  makes the peak the retained tables plus one model's construction.
  Publishing a direct sequence with a copy of its edges and a name index per
  row was rejected: a sequence of n optional elements then retains about n²
  edges and index entries, so 800 types of 40 optional elements, which compile
  in under 170,000 steps with shared runs, exceeded the default
  `MaxSchemaDependencySteps`. Not charging those copies was rejected because
  the retained bytes would stay quadratic and unbounded. The run index resolves
  a name the run repeats by binary search over its positions, and a row whose
  window holds a name twice keeps linear dispatch, as a row with its own index
  does. Publication's per-row dense conversion skips run rows, which would
  need a dense table per row again; a run whose names allow it gets one dense
  table of run positions instead (`publishedDFARunDense`).
- Reading a namespace name for each reference and each declaration without
  a charge was replaced by a charge on every lookup of the name
  (`nameInterner`): the import check compared the name and looked it up in
  the imports, and interning hashed it, so 20,000 references into a 1 MiB
  namespace compiled in 1.1 s against 0.1 s with a 16-byte name, and no
  limit bounded the product of items and name length. One step pays for
  4 KiB, as for the comparison of fixed values, so no namespace name under
  4 KiB costs anything. Rejected: carrying the number of the namespace
  declaration on every QName attribute of the schema source and resolving a
  reference through a table of declarations for each target-namespace view,
  as deferred values do. It reads no name for a reference, but it adds eight
  bytes to each QName attribute of the source model and a table for each
  view, where compilation may not allocate more, and it leaves the
  declarations, XPath steps and wildcards that name the target namespace to
  a second mechanism.
- Indexing the declared identity constraints by expanded name was replaced
  by the ID of the namespace and the local name (`declaredIdentityName`):
  the map hashed the whole namespace name for the duplicate check, for the
  insert and for every key it moved when it grew, before the first charge, so
  100,000 constraints under a 4 MiB target namespace took 21 s to reach the
  refusal. `declareIdentityConstraint` now interns the namespace, which is
  the one charged lookup of a constraint, and `nameIdentityConstraint`
  interns the local name alone (`nameInterner.InternLocalName`). Rejected:
  charging the two lookups of the name-keyed map, which leaves a second
  reader of a namespace name beside `nameInterner`.
- Placing a substitution head among its members by comparing its name with
  each of theirs was replaced by the rank the substitution table gives every
  head and member when it sorts the members once: a restriction that names
  the head compared two namespace names for each member, one charged step
  whatever their length, so 300 restrictions of a head in one 1 MiB
  namespace with 150 members in another compiled in 2.9 s against 0.12 s in
  16-byte ones. Rejected: charging the comparison by the length of the
  names, which keeps a reader of namespace names for each use where the
  table already orders the members.
- Ordering the members of the substitution table by comparing their
  expanded names was replaced by the rank of each namespace, which the name
  table computes once for the table (`nameTable.namespaceRanks`), and then
  the local name: the sort of the members and the search that places each
  head among them compared two namespace names at every step, so 900 heads
  in one 1 MiB namespace, each with one member in another, compiled in
  0.47 s against 0.21 s. The overlap analysis places a head among its
  members by the ranks of the table (`substitutionTable.namedBefore`),
  where it searched the members by name. Rejected: charging each comparison
  by the length of the names, which bounds the work and keeps the reads.
- Telling the views of a document apart by its key joined with the target
  namespace of the view, and comparing target namespaces by name during
  planning, was replaced by the number of the view and by the document
  that first declares the name (`sourceNamespace`): every map of the
  compiler keyed by a node in a
  view hashed or compared the whole target namespace, and planning compared
  it for each context that reached a document and for each edge of each
  view, so 1,500 local elements of a document included in two 1 MiB
  namespaces compiled in 0.57 s against 14 ms in 16-byte ones. Rejected:
  interning the names through `nameInterner`, which charges
  `MaxSchemaDependencySteps` and belongs to the build that planning runs
  before; a table of the names, which every compilation would allocate,
  where the documents hold them already; and a map for every set, where up
  to eight target namespaces are found by comparison and allocate nothing.
- Giving each {content type} particle its own root record was rejected. It
  would stop copying a group's record when a type's whole content is a
  repeated reference to that group. A full implementation kept verdicts,
  diagnostics and compiled tables identical and lowered steps on about 417
  corpus schemas, but it added 227 net production lines for a root table and
  its identity rules, still needed the clone of the base root and
  `chargedParticles`, and raised compile B/op 3.5% on the reachable
  benchmarks.
- Holding particle lists and continuation sets in an opaque generic list type
  in its own package, readable only through an iterator that charges one step
  per element or through a named uncharged escape, was rejected. A prototype
  kept compile time and B/op within noise and every corpus verdict,
  diagnostic and step count identical, for 102 net production lines. But 33
  functions still needed the escape because a callee charges what they read,
  so the guard's allowlist moved to the escape instead of going away. An
  uncharged loop added inside one of those functions still passed every test.
  The functions that iterate through the charge did so only because charges
  were moved out of three callees, which a new caller of those callees would
  silently skip.
- Skipping all validation below a zero-count compositor was rejected because
  the mapping removes only that compositor's component (see
  `compileDeferredModelChildren`): each child particle keeps its own mapping,
  decided by its own occurrence. A child `xs:element` with minOccurs and
  maxOccurs 0 is itself absent (`occurrence.IsAbsent`, Structures §3.3.2), so
  its own `ref`, `type` and value constraint are not resolved, authorized or
  checked. The parse tier still decides at its start tag and at every start
  tag inside it (the occurrence relation and the `xs:all` range, XPath,
  pattern, a repeated facet, size and `xs:whiteSpace` values, namespace
  declaration names), and the definitions nested in it keep their own
  mapping: its inline type definition, as for a prohibited attribute
  ([I-008](docs/spec/INTERPRETATIONS.md#i-008--prohibited-attribute-use-with-fixed)),
  and its identity constraints (§3.11.2). Instance reachability detaches the
  complex types and identity constraints among those definitions, the
  declarations nested in them and the children of a zero-count compositor,
  unless a live type also reaches them, as it does a declaration in a named
  group that a live type references; it drops the value definitions of the
  simple types inside detached complex types and does not publish the element
  declarations (see `internal/schema`). The inline simple type of the
  zero-count element itself is dropped once checked
  (`compileUnheldSimpleType`). Treating the whole subtree as absent was
  rejected: §3.11.2 maps every identity constraint regardless of its parent.
- Renumbering simple types densely over the reached ones, as element
  declarations are, was rejected: the simple-type ID is the value-program ID,
  named by the value program's own base, item and member references, the
  derivation records, the global type map and every value constraint, so
  every holder would need a copy. A per-type indirection in the value
  program's type lookup would free the 200-byte slot of an unreached type but
  adds a dependent load to every value evaluation. Only the inline simple type
  of a source item that maps to no component is freed, by truncation, because
  no component can hold its ID; a simple type nested in a detached complex
  type keeps its slot, since the complex type's attribute uses and text type
  hold it.
- Removing from the name table the names that only unreached element
  declarations use was rejected. A distinct name retains about 61 bytes plus
  its text: 79,000 element declarations, each under its own zero-count
  sequence, retain about 67 bytes each with distinct names of about six bytes,
  about 99 bytes with names 32 bytes longer, and nothing with one repeated
  name. But name IDs are held by declarations, identity-constraint paths,
  resolved QName values, diagnostics and the published name indexes, and a
  holder the removal missed would silently change a verdict instead of failing
  a check.
- Copying the content tables over published IDs at publication was
  rejected: a schema with an unreached declaration before reached ones held
  two copies of every table naming a renumbered declaration at the
  compilation peak, up to about a fifth more peak and total allocation (a
  choice of 120 elements with `maxOccurs` 16,000), and copying only the
  tables that need it left two ways for a table to become published. Building
  the tables over published IDs needs the reachability walk before automaton
  construction, which costs nothing because the walk reads only models
  `complexTypeReachableModels` already charged.
- Rewriting the element IDs of the build's content tables in place after the
  last step that can reject the build was rejected: its correctness rested on
  that ordering and on every particle being reached exactly once, so a table
  whose rows shared an edge array would be renumbered twice without any check
  failing.
- Building the substitution table over published IDs during compilation was
  rejected: restriction checks, Unique Particle Attribution and automaton
  construction read it in build IDs, against declarations that unreached
  components still name, so compilation would hold two element ID spaces.
- Marking detachment lexically, on the definitions nested under a zero-count
  element or compositor, was rejected: a local element declaration is
  compiled once per source node, so a named group referenced by both a
  detached and a live type shares its declarations, and marking them from the
  detached reference would stop evaluating keys the live type reaches.
- Declaring identity constraints as the components holding them compile,
  with a later pass for the rest, was rejected: types and named groups
  compiled first, so a keyref in them resolved its `refer` before a constraint
  on an element was declared and was rejected as unknown.
- Deferring complex types only when their immediate base is active was
  rejected: intermediate bases still produce false cycles and renaming types
  changes acceptance (see `complexTypeCompletion`).
- Deriving maximum-one execution overrides from a repeated base choice was
  rejected: RecurseAsIfGroup adds only a comparison wrapper, and execution
  projects the admitted particle unchanged.
- Copying the complete model table per restriction was rejected because
  unrelated components amplify comparison cost; a private append-only view is
  used instead. Applying language-equivalent occurrence multiplication during
  semantic admission was rejected because it changes the XSD 1.0 structural
  rule.
- Rebuilding unchanged groups to relocate occurrence bounds, and cloning child
  slices inside trusted analysis, were rejected: comparison already composes
  both layers, and wide groups amplify copying cost.
- Testing a group for pointlessness again after its children are reduced was
  rejected: the processor tie-break settles clause 2.2 on the declared group
  ([I-028](docs/spec/INTERPRETATIONS.md#i-028--content-model-checks)), and a
  re-test makes a declared two-member group a singleton. Only the choice
  clause 2.1 generates for a substitution group, which is not declared, is
  reduced by its member count (`substitutionChoice`). Deciding that a group
  left with no members is empty from its declared member count or its
  occurrence was rejected: a required choice of required empty choices
  matches nothing although it was declared with members, and an optional
  group of empty groups is not pointless as declared. `emptyGroup` decides
  from what the ignored members matched.
- Checking the aggregate count range and emptiability of the whole content,
  or the count range of each particle pair before the case table, was
  rejected: Particle Valid (Restriction) has no aggregate range rule, so those
  checks duplicated the per-case range rules and rejected restrictions the
  text admits, such as a choice of `a` and an empty sequence restricting a
  choice of `a` and `b`.
- Sending a derived {content type} particle that clause 2.2.1 makes pointless
  through the case table, as Xerces-J does, was rejected: accepted W3C mgE014
  expects such an empty sequence to restrict a sequence of one optional
  element, which the case table forbids once that sequence reduces to its
  element ([I-028](docs/spec/INTERPRETATIONS.md#i-028--content-model-checks)).
- Keying the ur-type exemption on a content model kind or wildcard identity was
  rejected: a type that inherits xs:anyType's content shares that identity
  without being xs:anyType, and clause 5.1 names the base type. Particle
  comparison has no ur-type concept.
- Discarding generated-choice provenance during flattening, or using global
  unordered flags with permutation search, was rejected: either reintroduces
  storage-order dependence or waives explicit sibling order (I-005).
- Deciding schema rules again in the publication audit was rejected. The
  audit ran Particle Valid (Restriction) and Element Declarations Consistent
  a second time over the build compilation had just checked, with fresh
  caches, so that work was charged twice and a limit between one and two
  times it failed in the audit, located on the schema set instead of the
  derived type. It also held second implementations of the attribute-use
  extension and restriction rules and re-derived each attribute wildcard from
  stored provenance; a second implementation can disagree with compilation
  only by drifting from it, which turns an admitted schema into an internal
  invariant. It also applied the predicates it shared with compilation: NOTATION
  use, the keyref reference, the xs:ID rules of a value constraint and of an
  attribute-use set, and the reserved attribute names. The NOTATION replay
  charged one `MaxSchemaDependencySteps` step for each list item and union
  member a second time, so a limit inside that window failed on the schema set
  instead of the list or union. Replaying a deterministic check on unchanged
  input detects nothing, however cheap the check, and no production path
  mutates a build between compilation and publication.
- Recording the QNames a value constraint resolved and auditing that record
  at publication was rejected. Only the audit read the record, and it split
  the constraint's text into fields once for every attribute use that shared
  the constraint, inherited copies included, so compile time was uses times
  literal bytes under no budget. Auditing each distinct constraint once, or
  only constraints that recorded a name, was rejected too: either keeps a
  record no published read or schema rule consumes.
- Proving the content-model table again inside a rule decider was rejected.
  Particle Valid (Restriction) walked the whole graph of both operands before
  each comparison, checking record shapes, particle kinds, element scopes and
  wildcard IDs, with a fresh visited set per restriction, so every restriction
  of one base walked that base again and charged the walk to
  `MaxContentModelAnalysisSteps`. The automaton builders restated All Group
  Limited as a schema diagnostic, and overlap and restriction dispatch read a
  missing wildcard, a missing element or an unknown kind as "no overlap" or
  "restricts". The table has two writers that admit only valid records and one
  audit that proves it whole; a corrupt table a decider does not read is the
  audit's to report.
- Refunding work after failed publication validation was rejected because the
  computation has already occurred; repeated failures would evade the aggregate
  work bound. Retryability preserves build data, not spent resources.
- Sharing UPA results across roots and eager DFA follow interning were
  rejected because each changes work accounting or limit-failure order. The
  analysis facts the checks read (emptiability, count ranges, continuation
  sets, start sets, and whether a model holds any term) are shared: each is
  computed once per model, charged to the root that first reads it.
- Charging every edge of a source row the whole follow set of its position was
  rejected. An edge whose follow set already has a state reads the state from
  the follow class and keeps one 88-byte edge, so the whole-set charge made
  the least limit of a repeating sequence of optional particles grow with the
  cube of its width and stopped one of 450 members at the defaults for rows of
  about 100,000 edges. Such an edge is charged the set up to
  `dfaSourceEdgeSteps`, 32. One step per such edge was rejected because the
  edge is memory the step must pay for: a sequence of one required and 1,720
  optional elements with `maxOccurs="unbounded"` then allocates 155 MiB
  before it stops, against 31 MiB at 32 steps and the 48 MiB its test allows.
  Holding a row as the entries of its state, with no stored edge, would let
  such an edge cost one step; it was not taken because determinization reads
  every edge of a row once per counter configuration and its time is not
  measured.
- Materializing the continuation particles of each sequence member as a fresh
  list was rejected: a list per referring particle copies the lists of its
  nested groups, so shared emptiable groups nested N deep produce 2^N entries
  (277 MiB at N=16 on the doubling-groups schema). Continuation sets are
  memoized per model ID and deduplicated by particle, and the start particles
  of a repeated group are a shared prefix of its declared particles. Walking
  each path into a shared group elsewhere was rejected for the same reason:
  the start sets that overlap analysis compares are memoized per
  model the same way, and a group that holds no element, wildcard or choice
  without branches at any depth is decided once per model and gets no
  position, so the automaton builder and the execution projection do not
  descend into it. A choice without branches keeps one position per
  occurrence (I-052), so shared groups nested N deep around one still reach
  2^N positions; `MaxContentModelStates` or `MaxContentModelAnalysisSteps`
  rejects them.
- Locating content-model diagnostics at the particle was rejected: particles
  carry no source node, and one per particle adds a pointer to every retained
  particle. The precision limit is that a violation inside a referenced group
  is located at the first model, in source-ID order, whose check reaches it;
  types compile before groups, so a referring type in another document than
  the group can be named (`internal/schema/compile_diagnostic_location_external_test.go`). The root of a
  group referenced as a type's whole content with a non-unit occurrence is a
  record of its own located at the reference (`applyModelGroupOccurrence`),
  so the location depends on the occurrence when no model with a lower ID
  reaches the group (`internal/schema/compile_diagnostic_location_external_test.go`). A
  root that wraps the reference as the one particle of a 1..1 sequence naming
  the group's own model was rejected: the group's model is then reached and
  compiled on its own as well, which raises analysis and dependency steps, and
  an all group cannot be a member of a model group such as that sequence.
- Locating a Unique Particle Attribution violation at the complex type, as
  Xerces-J and libxml2 do, was rejected: it would split content-model
  diagnostics between two location rules. The violation is located at the
  innermost compositor or component scope, and its message (`upaViolation`)
  names the complex type and both competing particles instead.
- Publishing unentered content models through a sparse table was rejected (a
  zero `CompiledModel` reads as Empty and a remap adds a lookup per read);
  skipping the compilation of a reached nested model was rejected because its
  errors and work charges belong to admission, and compiling it on its own
  stops a group fan-out at the first nested group over the DFA state cap.
  Compiling a model no complex type reaches was rejected: Unique Particle
  Attribution belongs to the content models of complex types ([I-050](docs/spec/INTERPRETATIONS.md#i-050--unique-particle-attribution-applies-to-the-content-models-of-complex-types)), as W3C
  `addB194` expects. A table indexed by source model with zero entries for the
  unreached models was rejected because a zero `compiledModel` reads as an
  empty model; `compiledContent` names the source of each compiled model.
- Raising the DFA state cap to admit avoidable expansion was rejected; safe
  single-particle occurrence normalization prevents that expansion.
- Per-row pointers for optional content dispatch were rejected because they
  enlarge every published row. Deferring all map cloning was rejected to keep
  the original projection lifecycle and small-schema construction path.
- Inferring empty complex content from an empty normalized child model was
  rejected because element-only particles can accept no children while still
  permitting whitespace.
- For the name index Element Declarations Consistent collects each content
  model with, a fresh map per model was rejected: on
  `CompileReachableContentModels/models_5000` it costs 235,952 allocs/op and
  33.75 MB/op, against 225,951 allocs/op and 34.12 MB/op when the map itself was
  the cached result. One index per nesting depth, emptied by deleting the names
  its model added, costs 215,965 allocs/op and 32.16 MB/op
  (`elementDeclarationConsistencyChecker.scratch`). A pool of cleared indexes
  measured the same 215,965 allocs/op and 32.16 MB/op and was rejected: `clear`
  costs a map its buckets rather than its entries, so the pool needed a cap on
  the size of a reused index, and a second cap on how many it kept, to stay
  bounded.

### Values

- Folding `internal/valuebench` into the test packages of `internal/value`
  was rejected: the package boundary holds the value-program benchmarks to
  the interface `internal/schema` and `internal/validate` consume. In
  `package value_test` a benchmark can name every `export_test.go` hook, and
  in `package value` every unexported function, so it can time a path no
  consumer calls; `tests/test_only_exports_test.go` fails an export only
  tests name, so a benchmark in `internal/valuebench` cannot widen the
  interface instead. The price is a copy there of the text-facet adapter and
  the seal helper, since a package cannot import another's test files and a
  shared non-test package would be a production export only tests use. The
  pattern-account helper is not a copy: the benchmarks share one account so
  that a timed call allocates none, where a test of `internal/value` gets a
  fresh one. The benchmarks of unexported parsers stay in `package value`,
  which they need, and `internal/value/benchmark_placement_test.go` fails
  any other benchmark declared there.
- Canonical-text comparison for typed fixed values was rejected: equivalent
  duration and timezone-normalized g* values have different lexical
  projections, and canonical spelling can select a different union member.
  A second equality API, lexical shortcut or identity-key cache would
  duplicate value-owned policy.
- A `Complete` input that also carried the variety, primitive, builtin kind,
  item and members of a restriction, with a facet presence mask beside the
  facet fields, was rejected: the builder had to check each copy against its
  own record, and a compiler defect in a copy surfaced as a schema facet
  error.
- Giving `Builder.Complete` the text of a facet literal that a separate call
  had admitted was rejected: `Complete` parsed the text again without the
  facets of the base, so a literal was in its base's value space only while
  every compiler path made the first call; each literal's patterns were
  matched and charged twice; and the second evaluation needed a replayed name
  resolver, resolver callbacks inside `Complete`, a provisional type record
  for them to read and a guard against a callback changing the builder. An
  admitted bound costs one allocation, the record its completed type keeps,
  and an admitted enumeration literal costs one only when its value key is
  longer than the literal holds inline.
- Holding admitted literals in storage the builder owns and releases (a slice
  of bounds and a text arena for keys, with an epoch that refuses a stale
  literal) was rejected: the builder cannot tell a literal its caller dropped
  from one still awaiting its `Complete`, so a failed or abandoned
  restriction would hold the storage until `Truncate`, and `Complete` would
  still copy every bound out of it. A literal is a value instead: `Complete`
  takes an admitted bound as the record the type keeps, and the short keys of an
  enumeration travel in their literals until the group copies them into one
  string.
- Checking every enumeration of a restriction chain was rejected: the literals
  of a step are admitted as values of its base, so an inherited enumeration
  can reject only a value the nearest one also rejects, while each inherited
  group would cost a comparison or lookup for every value and each
  restriction a copy of its base's groups.
- Keeping every ancestor's bound on a side of a type was rejected: each
  restriction that declared a bound copied its base's bounds, so the storage
  of a chain was quadratic in its depth, and every value was compared with
  every ancestor's bound, a factor of the depth that no budget charged. A
  bound literal is a value of its base, as an enumeration literal is, so the
  nearest bound decides alone.
- Keeping the whole ancestry for `xs:time` alone was rejected. A derived
  `xs:time` bound can restrict a base bound by un-wrapped time and accept a
  value the base bound rejects: an upper bound `00:00:00` under
  `12:00:00-13:00` accepts `00:00:00`. No chain holds that pair, because
  `Builder.AdmitBound` refuses the literal, which is not a value of the base.
  On generated chains of every ordered primitive the nearest bounds decided
  each step and each value as the whole ancestry did.
- Copying a base's pattern groups into each restriction that declares one was
  rejected: the storage of a chain in which each step declares a pattern was
  quadratic in its depth. So was a slice of references to shared groups in
  each type, which still holds one entry for each inherited group. Appending
  a restriction's groups into spare capacity after its base's was rejected
  too: the second type derived from one base must copy, so a base with many
  derived types stays quadratic.
- Matching the nearest pattern group first, in a loop over the groups a type
  names, was rejected in favour of one nested call a group. The nearest-first
  order changes which group spends the pattern budget first, so a value that
  fails one group and exhausts the budget on another would report the other
  error. The nesting is bounded: a type declares at most one group, so it is
  at most the value dependency depth.
- A `FacetSpec` that holds several pattern groups for one type was rejected:
  a restriction step of a schema declares one group, and a spec with more
  made the match nesting depend on its caller, not on the dependency depth.
- Reading a union's members for each restriction of it, and charging a limit
  for the reads, was rejected: every fact a restriction took from the members
  is one its base already holds, so the reads bought nothing.
- Reading the member list of every member type a union names was rejected:
  the restrictions of a union without facets share its list, so a union that
  named R of them read R times the members of that union and was charged
  for them once: no limit but the size of the sources bounded the reads.
  Rejected in its place: a
  word for each simple type that names the union whose list it shares,
  because every compilation would allocate it for a walk few schemas take; a
  table of those unions filled as a walk finds them, because a type dropped
  with its ID (`dropSimpleTypesFrom`) would leave an entry for the type that
  takes the ID next; and walking the base chain without a charge, because a
  chain holds up to `maxComponentDependencyDepth` restrictions and every
  union that names its last one walks all of it.
- Counting a restriction of a union as its base's members in
  `MaxSimpleUnionMemberEntries` was rejected: the restriction holds and
  reads none of them, so the count refused schemas for a cost they do not
  have. A union of 20,000 members and 50 restrictions of it exceeded the
  default limit.
- Holding a union's members in the compiler's derivation record as a
  `ConstructorUses` view, which has no way to write them, was rejected in
  favour of the member slice itself. The derivation walks index the members
  and hand them on as a slice, and the view would add a call for each member
  read on that path. `ConstructorUses.Members` returns the slice without
  spare capacity, so an append to it copies; that no reader writes an element
  is a convention the type does not enforce.
- Keeping only the nearest bound of a side, of either kind, was rejected: a
  fixed `minInclusive` that a later `minExclusive` supersedes still forbids
  a later `minInclusive` of another value, so the bound of each kind stays.
- Folding bound-literal admission into `Builder.Complete` was rejected:
  bound and enumeration literal errors are located at their facet element,
  while Complete's errors name no facet and are located at the simple type, so
  keeping that location would need a facet-identifying error and relocation in
  the schema compiler, and enumeration literals keep the same
  admit-then-complete shape.
- Making the day a timezone moves an `xs:time` to part of its value was
  rejected: it contradicts the equality Xerces-J applies in enumerations,
  fixed values and identity constraints, where `00:30:00+14:00` is
  `10:30:00Z` (I-045 in `docs/spec/INTERPRETATIONS.md`).
- Keeping that day in `timeValue` for the order while equality ignores it was
  rejected: order and equality then disagree, so a bound separates two equal
  values and a value can equal an enumerated literal that a bound of the same
  spelling rejects.
- Extending the un-wrapped `xs:time` order beyond the same-side restriction
  clauses was rejected: W3C `time_maxInclusive007_119` requires it only
  there, no W3C test requires it elsewhere, and Xerces-J, apart from its
  distinct `24:00:00`, orders every other relation by time of day.
- A distinct end-of-day midnight value for `24:00:00`, as in Xerces-J and
  libxml2, was rejected for three reasons. Datatypes §3.2.8.2 gives midnight
  the canonical representation `00:00:00`, and §2.3.1 makes canonical
  representations one-to-one with values. Structures applies a value
  constraint through its canonical representation, so a distinct value needs
  either a canonical text that §3.2.8.2 excludes or, as in Xerces-J, a
  `fixed="24:00:00"` that rejects `24:00:00`. XSD 1.1 Datatypes §3.3.8.2 and
  XPath Functions and Operators 3.1 `op:time-equal` state that both forms
  denote one value.
- Combining Gregorian primitive parsers was rejected because their field
  grammars and failure precedence differ.
- Sharing temporal parts between the borrowed check and the typed parser
  through optional output destinations, a part that writes a field only when
  its caller passes a place for it, was rejected: matched baseline
  measurements showed both paths slower. Separate borrowed scanners and typed
  parsers were rejected too, since each restated the grammar of its kind and
  nothing but a test kept them in step. Each kind has instead one scanner
  that returns plain fields and offsets by value. `xs:duration` keeps a
  scanner (`validateDurationLexical`) beside its single-pass parser
  (`parseDurationLexical`), because splitting the parser into generic helpers
  lost its no-allocation string specialization;
  `internal/value/lexical_scanner_test.go` holds the two to one lexical
  space.
- Re-resolving schema-supplied QNames in instance namespaces was rejected
  because missing or rebound prefixes change the constraint's value; a bounded
  application-prefix projection replaces retaining the compiler's namespace
  history. Capturing only names resolved by the declared type is insufficient
  when a string-first union or anyType later selects QName.
- Adding normalized spelling to every parsed value was rejected because it
  enlarges the record every list item is parsed into; evaluation returns it
  instead.
- Retaining a list's items for enumeration membership was rejected: an
  item's evaluation record is 568 bytes, so a 2 MB value of 1,000,000 items
  allocated 580 MB, and growing that store lazily or capping it still scaled
  with input. Rejecting a list that exceeds an enclosing enumeration's item
  bound was rejected because it can change union member selection.
- Building a list's enumeration key in the caller's `value.Scratch` was
  rejected: it saves the one allocation a list under an enumeration makes,
  but `value.Scratch` is the matcher storage of `internal/xsdregex`, so the
  buffer needs a scratch type of its own, a builder that always holds one and
  a session release rule.
- Validating in value the namespace name a resolver returns was rejected: the
  check read the whole name for every QName or NOTATION value, so a list of
  1,000 items in one 64 KiB namespace, a 66 KB document, read 64 MB, and a
  namespace name can be as long as a token. Remembering the names an
  evaluation has validated was rejected because the reader has validated
  every one already.
- Writing the namespace name of every QName or NOTATION item in a list's
  enumeration key, canonical text and identity was rejected: a 2 KB value of
  1,000 items in one 64 KiB namespace allocated 338 MB under an enumeration
  and 412 MB with canonical text or an identity. Publishing that growth as an
  exception, or rejecting such a value at a new byte limit, was rejected
  because numbering the namespaces removes the growth and refuses no value.
  Writing each distinct name once into the value's own text was rejected too:
  every value and every default or fixed value then copied its namespace
  names, so 100 fixed QName attributes in one 60 KB namespace retained 6.6 MB
  and each instance value compared with one allocated the name again. Showing
  the numbered form in diagnostics was rejected: a reader cannot resolve
  `#1:b`, so text is expanded where it is shown and bounded there. Keeping a
  schema-side copy of a constraint's canonical text beside its `Value` was
  rejected: a value of names has none, and for any other it is the string
  the value already holds. Expanding every name of a value in
  `Value.CanonicalText` was rejected: nothing but tests read it, the text
  of a list held a namespace name for every item, and finding each name
  walked the list's distinct ones from the first, which took 861 ms for a
  349 KB list of 40,000 names that validates in 46 ms. Indexing the names
  for each call, to make the expansion linear, was rejected because it keeps
  a projection without a reader; a value under about 1 KB shows the same
  text in `DiagnosticText`. A linked name for an atom was
  rejected for the 24-byte allocation it adds to each value; a namespace
  string field in `Value` was rejected because it grows every value by 16
  bytes and the record of every default or fixed value past its size class.
  Numbering by item prefix, so that a repeated prefix skips the resolver, was
  rejected: two prefixes can bind one namespace, and the compiler's resolver
  records every name it resolves for a value constraint. Finding a namespace
  by scanning the list's distinct ones was rejected because a value can name
  as many in-scope namespaces as it has items, which makes the scan quadratic;
  namespaces after the first are found by map.
- Finding the namespace of a QName or NOTATION value by its name was
  rejected: an enumeration lookup, a NOTATION or `xsi:type` lookup and each
  list item outside the first namespace of its list compared or hashed the
  whole name, so validating 200,000 such values in 512 KiB namespaces took
  1.2 s to 6.6 s instead of about 0.1 s. Identifying a namespace by its schema
  symbol alone was rejected because a document can name namespaces the schema
  does not, and a list of names in them is numbered item by item; the reader
  numbers those. Numbering by binding, without comparing names, was rejected:
  two prefixes can bind one namespace, and equal names must share an ID.
  Identifying the enumeration namespaces only where the name table already
  held them was rejected: one foreign namespace among the literals would send
  every lookup back to names. Identifying them at publication, from names the
  compiler's resolvers had not identified, was rejected: every literal, and
  every item of a default or fixed list outside the first namespace of its
  list, then compared or hashed its whole namespace name while the schema
  compiled, work of items times name length that no limit charged, and the
  table kept a state in which it was not identified. A numbering of the
  compiler's own, kept apart from the name table so that the namespace of a
  default or fixed value does not count toward `MaxSchemaNames`, was rejected
  because the program would hold IDs a session does not return and need them
  renumbered at publication. Requiring an ID of every resolver, which would
  delete the lookups by name, was rejected: a session has no binding to
  number for the `xml` prefix. Interning a namespace when its scope is
  copied was rejected because the parser has no name table and the namespace
  of a value that holds no QName would count toward `MaxSchemaNames`.
  Telling declarations apart while the schema compiles, by the name last
  resolved for a prefix, was rejected: compilation follows references, so
  literals under two declarations of one prefix can alternate and each
  change reads the name. Telling them apart while the schema is parsed, by
  comparing the name the reader returns for a prefix with the name last
  copied for it, was rejected: a declaration that a nested one shadows, or
  that `xmlns=""` undeclares, got a number each time it came back into scope
  and the compiler read its whole name for every number, so 100,000 shadowing
  literals under a 4 MiB name compiled in 11 s to 20 s instead of 0.2 s; the
  reader owns which declaration binds a prefix and numbers it. Dropping a
  declaration's number when its element is popped, as the scoped numbers
  are, was rejected for the branch it adds to every end tag of a validated
  document, whose reader holds no such number. Numbering the declarations of
  the root element in the order asked, as those below it are, was rejected
  for the two allocations it adds to every document with a default namespace
  and a deferred value. Holding the declared names in a table of the
  document, with scopes that hold numbers alone, was rejected for the
  allocation it adds to every document with a default namespace and a
  deferred value. Holding the reader's numbers in the stack by
  value was rejected because it grew every reader past its size class, by
  128 bytes for each schema document parsed and 256 for each session. Storing
  the ID in the atom's `ExpandedName` was rejected because it grew the
  compiled record of a bound by 8 bytes; the atom keeps it apart, in padding.
  Keeping `Schema.LookupQName` beside `Schema.LookupValueName` was rejected:
  no production caller was left.
- Writing the namespace name of a QName or NOTATION in every enumeration key
  and in the canonical text of every literal was rejected: 100 literals in one
  60 KB namespace were charged 12 MB of the storage budget and allocated
  20 MB, and each value under the enumeration copied the name into its key.
  Numbering the namespaces of one enumeration was rejected for a table the
  program shares, because a list builds one key that the enumeration of its
  own type and that of a union selecting it both read. Charging a name when a
  type is completed was rejected because the name is held from admission.
  Retaining a literal's canonical text in full and sharing only the key was
  rejected because the text holds the name as often as the key does.
- Unindexed or string-only enumeration membership was rejected because it made
  compilation quadratic in repeated literals; charging membership to value
  work was rejected because it slowed raw validation, and capping literals
  would reject valid schemas.
- An AST guard on the arms of a switch over `primitiveKind` that no caller
  routes to was rejected because "unroutable" is not a syntactic property: an
  explicit case list followed by a trailing return routes as well as a
  `default` does. `internal/value/primitive_kind_domain_test.go` enforces
  instead that a kind outside a function's domain is `ErrMetadata`.

### Regular Expressions

- Merging every mention of an escape in a character class was rejected,
  whether by flattening the ranges, whose temporary storage scales with the
  mentions, or by merging their heads, whose work does:
  `[\w\w…]` with 64,000 mentions read 53 million ranges to build the 839
  of `\w`. A class keeps one set per escape it names. A global
  named-category cache was rejected because parser-local caching already has
  the needed bounded lifetime.
- Leaving set construction unmetered was rejected: 99,000 classes `[a-[\w]]`,
  792 KB of pattern, allocated about 2 GB that no option counted. Drawing its steps
  from the table attempt's step bound was rejected: exhausting that bound
  selects another matcher, so how a pattern writes its sets would decide which
  matcher it gets, while sets that cannot be built must fail the pattern.
  Charging a union one step per range whatever its size was rejected: a class
  of a million single characters merges them through a heap twenty levels
  deep, so one of its steps would cost several steps of a two-term class. Bounding sets
  by the aggregate option alone was rejected because the option is charged
  after a pattern compiles; the fixed bound is what limits the overrun.
- Reading general categories from the `unicode` package was rejected: a Go
  release that updates its tables would change which documents are valid with
  no change in this repository.
- A DFA whose rows are built during matching was rejected: a `Pattern` is
  immutable and shared, so the rows would live in each caller's scratch or
  behind shared mutable state, and match work would depend on what earlier
  matches had built instead of on pattern and input only.
- Rechecking transitions while matching was rejected. The input never
  chooses a state index: every index a runner reads is the start or a
  transition of the compiled machine, which `checkTransitions` confirms once
  at compile, and a `Pattern` is immutable after it. Checks spread over some
  runner functions give no guarantee, since others index the same states
  unchecked, and no caller reads `IsInternal` from a match.
- A backtracking matcher was rejected: `(a*)*b` and its kind take time
  exponential in the input, and the work budget would reject values a linear
  matcher accepts.
- Matchers specialised by shape (a literal set, fixed-width fields, a fixed
  prefix and suffix around one repeat) ahead of the table were rejected for
  now. The table already matches the values of `BenchmarkPatternValues` in 8
  to 71 ns each, and each shape would be one more path for a language the
  table covers. Their case is compile cost: measured in one run, a table costs
  1.9 to 5.9 times the run-length compile of the same pattern (1.3 to 11.3 µs
  for the ASCII patterns of `BenchmarkPatternValueCompile`, against 0.5 to
  4.7 µs), which a pattern repays after 10 to 54 matches, and a
  Unicode-category pattern after about 260. The cost grows with the table: a
  repeat bounded at 3,000 or 4,094 costs 0.3 to 0.5 ms. Compiling a
  message-shaped schema of about 300
  components and 14 patterns measured within 1% of the same schema with
  run-length matchers; a schema of 1,678 pattern-restricted simple types and
  nothing else took 2.3 times as long, and one of 3,000 Unicode-category
  patterns bounded from 1 to 3,000 took 6.7 times as long (517 ms against
  77 ms).
- Trying the run-length matcher before the table was rejected: on the values
  of `BenchmarkPatternValues` it takes 2.6 to 11 times as long per match.
- Building no more tables once a compilation has spent its
  `MaxSchemaPatternAnalysisSteps`, in place of reporting `schema.limit`, was
  rejected: the matcher of a pattern, and so its match work and retained
  bytes, would depend on the patterns declared before it, and `schemaPatterns`
  shares a compiled pattern by text because Compile takes no other input.
  Passing the remaining steps into Compile was rejected for the same reason;
  the steps are charged after each compile, which overruns the limit by at
  most one pattern's bound. Leaving the attempts unbounded was rejected: 10,000
  patterns of 12 characters that each defeat the table compiled in 6.5 s
  against 47 ms without the attempts.
- Releasing the NFA runner's markers and thread lists at `Scratch.Reset` when
  they exceed the caller's rune bound was rejected: they are sized by the
  pattern, so a session validating many small documents allocated and zeroed
  them again for every document (328 KB for `(a|b){1,20000}`) while its
  schema needs them for each one. The cost is idle memory: a session keeps up
  to about 11 MB at the state bound.
- Compiling the pattern facets of a restriction chain into one program
  (alternatives of one step united, inherited steps intersected) was rejected:
  8 of the 4,165 pattern-bearing restriction steps of the corpora declare more
  than one pattern, `internal/value` owns grouping and reports the pattern
  texts a value failed, and `internal/schema` shares compiled patterns by
  text, which a per-chain program cannot.

### XML Stream And Namespaces

- Judging each construct by a byte class of its own, the set of bytes that can
  be in it, was rejected because a class misses grammar positions: the byte
  after a name's colon, a character reference's digits after `&#x`, the
  order of the XML declaration's pseudo-attributes, and the document region
  all admit fewer bytes than the construct's class, so the reader read on and
  failed late or on the token limit. The reader judges each byte by its state
  in the grammar and in the document instead.
- Judging the XML declaration also in `Reader.Reset`, from an uncharged
  preview of its first 64 KiB, was rejected: a declaration ending inside the
  preview reported an unsupported version or encoding at the document start
  ahead of the token limit, and one ending after it at its closing quote
  behind the limit, so the failure and its location depended on the
  declaration's length.
- Publishing an immutable view of every binding in scope, kept by the schema
  parser for the values it resolves after the element closes, was rejected: a
  lookup in the view walked the declarations in scope, uncharged, so a schema
  with 30,000 declarations in scope and 200,000 QNames in a `memberTypes`
  list or in QName enumerations took 14 seconds to compile, and one published
  view made the reader keep every binding of the document. Bounding the
  declarations in scope with another limit was rejected because it leaves the
  walk in place and adds an option; the schema parser resolves at the start
  tag and copies only the bindings its deferred values spell.
- Checking only named token types or immediate selectors for borrowed-data
  retention was rejected because borrowed fields and aliases lose that type;
  intraprocedural provenance closes the gap without SSA.
- Caching complete lexical QNames instead of prefix/local components was
  rejected because independently cacheable components can form whole names
  exceeding the length or entry limit, introducing repeated allocations.
- A per-document memo of resolved schema names was rejected: a 64-entry
  two-way memo showed no significant gain on the element-start and
  content-dispatch benchmarks and cost 9% on
  `BenchmarkSessionElementStartWideVocabulary`, because every miss pays the
  hash, probe, and insert on top of the two schema map lookups it replaces.
- Other homes for the reader's name symbols were rejected. Symbols in widened
  entries of the shared spelling cache, with a wider start token and a wider
  `Attr` to carry them, cost up to 11% on the `BenchmarkParserNameVocabulary`
  rows for readers that attach nothing, and passing the two lookups as
  function values cost two allocations per session. Symbols beside the ring
  and table slots only, with none in the spelling map, made
  `BenchmarkSessionElementStartWideVocabulary` 3.1% slower: 512 spellings
  cycling through 64 slots seldom hit, so every start paid a lookup through
  the interface. A slice of binding symbols parallel to the binding chain
  was rejected for a field on the binding: pop and reset each
  truncate the chain, and the wider binding left compile bytes unchanged.
- Holding a namespace symbol only for an attribute in no namespace was
  replaced by a symbol on every attribute record. The session looked the
  name of each prefixed attribute up in the schema's name table, which
  hashes and compares the namespace name: 100,000 elements with two
  attributes in a 512 KiB namespace validated in 2.4 s against 45 ms in a
  16-byte one, and no limit charged that product. Rejected: a ninth word on
  the record, because 72 bytes widen the attribute storage of every reader,
  schema parsing included, where the bounds of a skipped value free the
  flag's word; and a slice of symbols parallel to the attributes of the
  start tag, because reading a symbol would need the position of the
  attribute and every start tag would write a second slice.
- Two ways of reading an element's symbols were rejected for the calls they
  add to every element start. Looking the namespace symbol up by prefix
  when `Reader.StartSymbols` is called, instead of returning it from prefix
  resolution and keeping it on the stack, calls a lookup that does not
  inline and made `BenchmarkLargePaymentsValidation` 2.5% slower. Resolving
  the start name in a session helper around `Schema.ResolveSymbols` is past
  the inlining budget: with it, and with the ring scanned through a helper
  that returned a slot, the benchmark was 2.1% slower than with both
  written out in `session.start` and
  `nameCache.internSymbol`.
- The reader's 8-entry ring in front of its spelling map is promoted, after 1024
  ring misses, to a two-way set-associative table of 32 sets indexed by a hash
  of the name bytes, and the ring entries move into it. A ring that inserts on a
  miss gets no hits on cyclic vocabularies wider than itself; the table gave
  5.8% on `BenchmarkLargeStreamingValidation/memory`, but each warm hit costs
  about 2 ns more than a ring hit. Allocating the full table from the start was
  rejected: a fresh session validating a one-row document was 2 to 4% slower on
  `BenchmarkIdentityDispatchFirstUse`, and every compile allocated 2 KiB more. A
  four-set hashed table that grows was rejected because its per-hit cost made
  small compiles 1 to 2% slower. Checking the last hit first was rejected: it
  slowed two-name rotations by 49%. Larger spelling caches are deferred: no
  qualified CPU result justifies their retained strings.
- Adding document depth to the tokenizer was rejected: the `Reader` already
  owns topology, and lexical text origin supplies the outside-root fact.
- Linear live namespace lookup was rejected because deep binding chains
  amplify churn; a second authoritative map was rejected because the binding
  chain is the undo log that restores a shadowed prefix when its element
  closes, so the active-prefix map is only a projection of it.
- A duplicate-attribute set that switched to a map at the first start tag
  with more than 16 attributes and kept the map for the rest of the session
  was rejected: every later attributed element then paid the hash, insert
  and clear. In single probes on a loaded host at 189950df2 (best of 7), a
  two-attribute element cost 34% more at the reader after one 17-attribute
  element and 175% more after one 4,096-attribute element, and 13% more
  through `Session.Validate` after a root with 17 attributes and namespace
  declarations. The representation is a function of the start tag being
  admitted: up to 16 names are compared pairwise, a wider tag uses the map
  and leaves it empty, and `BenchmarkNamespaceAdmissionAfterWideStart`
  compares a narrow start on a fresh stack and after a wide one.
- Ordering the alternatives of an expected-child diagnostic by the text of
  their namespace names was replaced by the rank of each namespace, which
  publication computes once: each of up to 256 inspected alternatives was
  compared with up to eight kept ones, and two names of one length were read
  whole each time, so 400 diagnostics under a choice of 255 elements in two
  1 MiB namespaces took 3.1 s against 10 ms in 16-byte ones. Rejected:
  ordering by namespace ID, which makes the text depend on interning order;
  and a rank table beside the names, which is one more allocation for each
  compiled schema, where the rank shares the entry of the name.
- Finding the namespace of a kept path segment by its name was replaced by
  the number of its namespace declaration: encoding a path compared the name
  with the others of the path, and reusing a sibling's stored segment
  compared it with the sibling's, so 50,000 IDs on sibling elements that
  alternate between two 512 KiB namespaces validated in 0.67 s against 37 ms
  in 16-byte ones. Two declarations of one name now store the name's string
  header twice in a path and do not share a sibling's segment. Rejected: the
  scoped number of the binding, which another name takes once the binding is
  popped, where a stored segment outlives its element; the namespace
  symbol, which every namespace the schema lacks shares; and the number
  beside each stored name, which grows a stored namespace from 16 to 24
  bytes, 36% more bytes for 32,000 kept paths in distinct namespaces, where
  only the open elements need the numbers.
- Finding duplicate attributes by comparing and hashing expanded names was
  replaced by local names and the bindings that supply the namespaces
  (`attributeNamespace`): two attributes of one local name in two
  namespaces whose names have one length compared the names to their last
  byte, and the set of a wide tag hashed the namespace name of every
  attribute, so 100,000 elements with 17 attributes in a 512 KiB namespace
  validated in 27 s against 0.27 s in a 16-byte one. Rejected: a namespace
  symbol comparison, because the reader does not know which symbol stands for
  a namespace the schema lacks, and a reader without symbols has none.
- Parser-mode-specific line counters were rejected because CR/CRLF positions
  would diverge; the byte stream owns positions and token modes own payload
  normalization.
- Rejecting relative namespace names, and keeping lexical `xmlns` sentinels
  after expansion, were rejected; expanded declarations use the reserved XMLNS
  URI, which ordinary bindings cannot claim.
- Storing the expanded element name in the start token at admission, so that
  `Reader.StartLocation` reads it instead of resolving the lexical name
  again, was rejected: `Reader.StartLocation`, which locates a failure, would
  be its only reader, and every element start would pay the store. The timed
  loops of the namespace admission benchmarks, which admit the same start
  element again, would also have to restore its name.
- Reading a construct up to its closing delimiter and judging its syntax
  afterwards was rejected: one missing delimiter made the reader take the rest
  of the document as that construct, and the failure surfaced as
  `LimitTokenBytes` far from the defect, misclassifying malformed input as a
  resource limit.
- Charging the text of a comment or a processing instruction to the token
  limit was rejected: the reader holds none of it, so a limit defined by held
  bytes refused a schema or a formatter input for a long comment, while
  validation, which never charged, accepted the same markup. Keeping the
  charge behind a consumer mode and defining the limit to cover scanned
  length as well was rejected with it: the input limits already bound the
  scan, and compilation and validation would still disagree.

### Validation, Sessions And Identity

- A global or unbounded session pool was rejected: schema ownership and
  retained memory would become implicit. The standard library's sync.Pool was
  rejected on the same ground: the collector, not the engine, would decide
  which sessions stay. Each engine keeps the idle sessions its `SessionPool`
  (`internal/validate/session_pool.go`) holds, each within the session
  retention policy; [docs/RESOURCE_LIMITS.md](docs/RESOURCE_LIMITS.md#session-retention)
  states the count and the memory bound it gives callers, and
  `tests/resource_limits_doc_test.go` ties both to the declared type of the
  pool's idle slot. Checkout is one swap and return one compare-and-swap on
  that slot, and no call waits: a call that finds the slot empty allocates a
  session, and a call that finds it full on return drops its own.
- Two idle slots per engine were rejected. With one slot, a call that
  returns its session while another call is between its own return and its
  next checkout drops it: of 200,000 validations of
  `BenchmarkSessionOwnershipSteady` by 16 workers, a median of 2,204
  allocated a session with one slot and 34 with two; of 200,000 of
  `BenchmarkValidateConcurrent`, 39,603 and 13,450. A second slot cuts those
  allocations but keeps a second session after every burst:
  `BenchmarkSessionOwnershipRetained/engine-1` retained about 60% more live
  heap with two slots than with one. One slot reaches the
  allocation figures instead by making each dropped session cheaper: a reader
  that states its length is read into one input window of that length
  (`internal/xmlstream`), so a session allocated for the 7.5 KB document of
  `BenchmarkValidateConcurrent` costs about 12.4 KB rather than 16.5 KB, and
  that benchmark allocates about 3,100 B/op and
  `BenchmarkSessionOwnershipSteady/engine/workers-16` about 200 B/op, against
  about 4,200 and 430 with one slot and a window grown from 4 KiB. More slots
  were rejected on the retention ground: four and eight leave about 900 and 8
  allocating sessions of `BenchmarkValidateConcurrent`, the first session of
  each of its workers, but each slot is one more session an engine can hold
  at its retention bound after one burst (docs/RESOURCE_LIMITS.md: under
  40 MiB at the default limits), and a caller with wider overlap can own its
  sessions. A count taken from `GOMAXPROCS`
  was rejected because the bound would depend on the host. Padding the slots
  onto separate cache lines was rejected: at 16 workers it changed the time
  of a validation by less than the variation between runs.
- Reporting a zero or nil `Engine` or `Session` as `internal.invariant` was
  rejected: only a caller can produce one, and `internal.invariant` reports a
  defect of this module. Panicking on it was rejected too, because every
  failure a caller can cause is a returned diagnostic: the panics of this
  module report a corrupt document path, which the path renderers of
  `xmlDocument` cannot return as an error and only this module's own code
  can produce. It is `validation.session`, the code for a receiver that
  cannot run the call.
- A published start record per element declaration was rejected. Spiked on
  the same base and with the same attribute rule as the computed read, it
  validated `BenchmarkLargePaymentsValidation` 1.8% faster, but raised
  `retained-B/op` on `BenchmarkCompileRetainedContentModels/reachable_20000`
  by 23%, about 64 bytes per declaration, and repeated facts
  `elementReadTable` owns.
- Returning the element start by value was rejected: a record the session
  copied into its own made `BenchmarkLargePaymentsValidation` 1.5% slower than
  the three separate reads it replaced, where filling the session's record in
  place makes it 3.7% faster.
- Deciding the end of an `xs:all` element from its term marks was rejected:
  completion read one mark per term, so a document cost its elements times
  the terms of their group, a product no instance limit bounds. Fields of
  their own for the two counts were rejected because they would add eight
  bytes to the frame of every element, whatever its model; an `xs:all` state
  uses the row and count fields, which only a DFA model reads otherwise.
  Passing the `ContentScratch` to `Schema.CompleteContent` was rejected:
  without it completion cannot read a mark. A test timing two group widths
  was rejected as the guard, because its outcome would depend on the load of
  the machine; `TestContentCompletionWorkIsConstant` reads the code instead.
- An inlinable test in front of `identityEvaluation.assessValue` was rejected.
  The test for a value no identity state reads has four terms (no fixed-value
  mismatch, an unmatched target, no active target, no ID or IDREF in the
  value); with the call of an outlined body it costs 92 against the compiler's
  inlining budget of 80, and 77 without the value term, which no shorter test
  replaces. Moving the test to the six call sites was rejected because each
  would restate the target protocol. The value pays one call that returns at
  the test.
- Containing a failed-selection subtree was rejected: it hid descendant facet,
  identity, and IDREF diagnostics that Xerces reports, and needed a third
  element mode. Lax assessment reuses the anyType and lax-wildcard paths.
- Scanning every scope index on close, closure callbacks, and a
  registration journal were rejected. The evaluator unwinds its own scope
  declarations directly.
- A stored self flag on identity paths and a schema-wide list of self selector
  branches were rejected. The flag gave self two encodings, and the list joined
  every self constraint at every start, although a self branch matches only
  where its scope opened.
- Scanning every active selection's field paths instead of terminal-filtered
  dispatch was rejected after unrelated field names regressed.
- Publishing raw step bounds of field paths was rejected because validation
  would duplicate the matcher's depth rule; `BaseDepths` returns the range
  the rule gives instead.
- Joining field paths and pending selections from one side only was rejected.
  From the selections alone (the schema-wide attribute window with a field map
  for each constraint, and for elements a scan or a copy of the selections
  sorted by constraint for each value), a node cost every pending selection,
  up to `MaxIdentityEntries`, whatever it matched: a 9.7 KB valid document of
  2,000 empty elements below 250 open scopes took 24 s under default options.
  From the paths alone, a node costs one read of the constraint map for each
  constraint that names it in a field, which a schema with hundreds of
  constraints on `@id` would pay at every `id` attribute although one
  selection waits for it. The attribute index by name replaced the field maps
  of each constraint, so the schema holds each field path once.
- Choosing the side of the field join by the number of pending selections
  alone was replaced. A selection reads every candidate of its constraint
  under the name test, so a field of P alternatives that end in one name
  cost a node up to 8 × P × P path matches where following the paths costs
  P, and no limit charges that product. Rejected: a header for each name
  test that holds its widest run, because it widens every entry of the index
  maps and a schema with identity constraints would allocate more to
  compile, where the candidate record has the padding; one widest run for
  the schema, because one wide field would move every name test to the join
  by path; counting candidates while joining by selection and following the
  paths once the count is spent, because such a node pays eight times its
  paths before it follows them; and matching each candidate once for a node
  inside the join by selection, because it needs scratch keyed by path.
- Walking the chain once for each path of a field that matches was replaced:
  P paths of one field that match one value each visited every selection
  that captures it, P × `MaxIdentityEntries` for one node. Rejected: removing
  equal paths of a field at compilation, because different paths
  (`.//v | .//*/v`) match from the same base depths; and a set of walked
  depths for each field, because the step order makes one bound enough.
- Slices of pending selections for each constraint, searched by depth, were
  rejected for the chain through the selections: a session would retain one
  slice for each constraint, where the chain adds three 32-bit indexes to a
  selection. A selection stays 64 bytes because its field slots are indexed in
  32 bits as well, which is why `MaxIdentityEntries` admits at most
  2,147,483,647; wider links made the documents that hold thousands of
  selections pending allocate up to 28% more.
- Dropping `AttributeFieldBaseDepths` for the attribute index was rejected:
  it is the constant-time test by which an attribute of an element that no
  selection waits on reads no map, the common case in a document with
  constraints.
- A source guard alone for the per-node bound was rejected:
  `TestIdentityCodeDoesNotScanPendingSelections` reads names, so a loop over
  an alias passes it. `TestIdentityWorkPerNodeDoesNotGrowWithPendingSelections`
  times documents although a timing guard was rejected for `xs:all`
  completion: its bound is a control measured in the same rounds
  (`timeratio.WithinControls`), where a pass over the pending selections for
  each leaf costs from nine to hundreds of times the control.
- A duration in the bound of a timing test was rejected, as a limit (five
  seconds for a compilation) and as an allowance beside a ratio (three times
  the time under a 16-byte namespace name plus 300 ms). Either holds at one
  speed of the machine: under the race detector a compilation whose 30
  declarations of a 256 KiB name the allowance was meant to cover took 724 ms
  against 129 ms and failed. A ratio that each test chooses was rejected with
  it: a test could then widen its bound without naming the work it allows,
  and the tests it replaced allowed from seven fifths to twenty times. A
  ratio to the same
  workload under short names alone was rejected too, because reading the
  declarations of a long name, and the lookups of it that the compiler
  charges, are work the workload is allowed; the controls of a test do that
  work, and the test fails only on work they do not do. Counting the reads
  instead of timing them was rejected: nothing a caller of `schema.Compile`
  or `SessionPool.Validate` observes counts a comparison of names, and a
  counter in the comparators would be production code only a test reads.
  The decision covers timing tests and not watchdogs, which
  **Tests And Enforcement** tells apart. Forbidding timers and deadlines in
  test files beside clock reads was rejected: each one a Go test waits on is
  a watchdog, the interruption its test is about or a sampling interval, so
  each would carry an excuse, and the rule cannot tell a watchdog from a
  bound on work, which is the judgement that remains. Holding the scans of
  `web/js/xml-highlight.test.js` to a control of plain text was rejected:
  the test would still need a duration to terminate the worker of a scan that
  needs minutes, and JavaScript has no shared verdict to own a ratio.
- Replacing published selector-path records with a scalar registration
  invariant is deferred: allocation-byte comparisons did not establish
  nonexpansion, and smaller records with matching allocation counts do not
  prove it.
- Clearing every match word per value was rejected because sparse matches then
  cost work proportional to all field slots.
- Handing the tables of every closed scope to its parent, up to the root, and
  never returning an entry was replaced. Nothing but keyref resolution reads an
  inherited row, so a valid document whose constraints are scoped to a
  repeated element was refused once its closed scopes summed to
  `MaxIdentityEntries` rows, and a caller who raised the limit bought heap
  proportional to the document. Counting a row twice when a local row replaces
  an inherited one, and keeping the count of rows a merge or a completion
  removes, went with it: the count is the rows stored, so a released table
  returns exactly what it took.
- Propagating conflict markers to the nearest declared ancestor was rejected,
  because every intervening element completes its own inherited tables. Eager
  empty frames on every element were rejected in favour of sparse inherited
  frames.
- Alternative field states for undeclared lax attributes are rejected in
  [I-022](docs/spec/INTERPRETATIONS.md#i-022--undeclared-lax-attributes-are-unknown-field-values).
- A retained set of hint namespaces with `MaxSchemaLocationNamespaces` and
  `MaxSchemaLocationNamespaceBytes` was removed: hint names never take part in
  selection, so the set's only subject was its own accounting, and it made a
  schema-valid document with many hint namespaces fatal. `MaxInstanceTokenBytes`
  already bounds every hint attribute.
- Evaluating `xsi:schemaLocation` as one list value was rejected: its
  diagnostic would quote the whole attribute instead of the invalid item, and
  the items would share one `MaxInstanceValueWork` budget, so a work limit
  would count hint items.
- An even item count for `xsi:schemaLocation` was rejected: the declared type
  is a list of anyURI, Xerces-J, .NET, xmlschema and libxml2 accept odd counts,
  and the library never uses hints.
- Checking hints before selection was rejected: it checked skip-processed
  content and needed a guessed path mode.
- Storing the path mode of a pending start was rejected: assessment can
  replace the start, so the mode is passed at the failure site.
- Rolling a failed element start back (a checkpoint of the XML stack and
  retained paths, a journal of identity mutations, the parent's content
  transition staged until the start succeeded) was rejected: an error from a
  start ends the document and the session is reset before it validates again,
  so nothing read the restored state, while every start paid for the
  checkpoint and every new piece of document state had to join it.
- Per-value heap staging and post-hoc limit checks for ID/IDREF batches were
  rejected: they created garbage per value and could exceed the identity budget
  before failing.
- A separate `MaxIdentityFieldSlots` option was rejected as an extra public
  tuning dimension. `MaxIdentityEntries` owns identity cardinality through
  three independent ceilings.
- Eager path strings, per-element path nodes, chunked encodings, and global
  interners were rejected because they copied shared prefixes or namespaces per
  fact, or added document-wide state. An identity-owned path
  arena or separate path limit would add a competing writer or public policy
  dimension. Equal consecutive siblings share one path node through a slot on
  their parent's frame, not a document-wide index, so a pop clears it with
  the frame. Retained paths hold only a node reference; the store pointer they
  carried cost 8 bytes per ID, IDREF, and identity fact, and diagnostics
  receive the document explicitly. Together these cut the live heap at 99% of
  the 100k-row identity document from 55.0 to 44.8 MiB. Narrowing references
  to 32 bits was not needed for the RSS target and would require bounding
  `MaxIdentityEntries` at normalization rather than by a hidden cap.
- Matching `xmllint --stream` by skipping ID uniqueness and dangling-IDREF
  checks, and tuning `GOGC` or a memory limit in the CLI, were rejected as ways
  to close the libxml2 gap: the first weakens conformance, and the second hides
  validator memory behind runtime policy.
- A schema-wide switch that disables ID/IDREF evaluation when no declared
  type carries document identity was rejected: `xsi:type` can select `xs:ID`,
  `xs:IDREF`, or a type derived from them in any instance. The evaluator
  instead skips per value: with no identity constraint in scope and no
  selection pending, a value is recorded only when
  `value.Value.CarriesDocumentIdentity` reports an ID or IDREF fact. It gave
  2.5% on `BenchmarkLargeStreamingValidation/memory` and 1.8% on
  `BenchmarkLargeIdentityValidation`.
- Reading every default and fixed attribute of the type at each element start
  was replaced by the per-slot lists of `AttributeUseSetRead.AbsentValueSlots`:
  the read cost each element the constrained uses of its type, and no limit
  charges that product. The schema-wide switch above is unsound because
  `xsi:type` gives an element value a type the schema did not declare for it.
  A declared attribute use keeps the type and the value its schema gave it
  whichever type `xsi:type` selects, so publication knows whether its absent
  value carries document identity and whether a field path can name it.
  Rejected: one list that validation filters, because the filter reads every
  constrained slot; two lists read one after the other, because an element
  with an IDREF default and a field-selected default would then report their
  diagnostics out of slot order; and a set of field attribute names for each
  constraint or scope, because the session would have to choose a list for
  each element, where the schema-wide set and the base-depth window of
  attribute field dispatch already limit the read to defaults a field can
  name on elements a field path reaches.
- Reading the field-selectable defaults of every element while any selection
  was pending was replaced by the base-depth window that attribute field
  dispatch already reads for each attribute: with no selection inside it, the
  dispatch of every default returned no match, so an element below a selected
  one paid its defaults for an `@*` field that reaches only the selected
  element. The window joins every attribute field path of the schema, so an
  element at a depth the path of one constraint reaches, below a selection of
  another, still reads its defaults, and a schema with a `.//` attribute
  field path reads them below every selection. Rejected: the reach of each
  pending selection's own constraint (a count of pending selections whose
  constraint has an attribute field, or counters of reached depths), because
  every start and finish of a selection would maintain it, and it removes
  only the elements another constraint's path reaches; and testing the first
  few selections of the window for an attribute field, because the cost of an
  element would then change at a count of pending selections.
- Reading every default that a wildcard name test of a field path selects
  was replaced by the first two: below a selected element, a field `e/@*`
  cost each `e` of a type with 5,000 defaults 5,000 dispatches that changed
  nothing after the second, 18 to 26 s for a 160 KB document of 40,000
  elements. Publication decides it, because a use that is not required and
  has a default or fixed value gives every element its attribute, so how
  many attributes a wildcard test has selected before a use is a fact of the
  type. Rejected: ending the read in the session once every field the
  base-depth window reaches is invalid, because that takes a count of live
  field slots for each window, which every capture and every start and
  finish of a selection would maintain. The defaults a field path names are
  still read on every element a path reaches, and no limit charges that
  product: a key with a field for each of N names takes N values from each
  selected element, absent attributes included, so the read is the tuple
  the constraint asks for. A field that lists N names in its own paths
  (`@a | @b | …`) reads them all although it is in error at the second;
  dropping those reads would bound nothing, since the N fields of the key
  above cost the same.
- Holding the `prefix:*` tests of the identity dispatch index under their
  namespace names was replaced by the namespace IDs the compiled tests
  already hold. A map with more than eight string keys hashes the whole key
  for each lookup, so every reader paid the length of a namespace name:
  publication for each valued attribute use it listed, twice, which made a
  2.5 MB schema of 250 uses in a 1 MiB namespace, inherited by 3,000 types,
  compile in 24 s instead of 0.14 s, and validation for each element and
  attribute it dispatched. A `RuntimeName` now carries the ID of an interned
  namespace when the schema does not know its local name, which is what the
  session needed the name-keyed lookup for. Rejected: a set of tested
  namespace IDs for the observers beside the name-keyed map, because one
  fact would have two representations and the session would still hash the
  name.
- Matching a wildcard by the namespace name of the instance name was
  replaced by the namespace ID the `RuntimeName` holds. `WildcardView` held
  the names of its namespaces and compared or binary-searched them for each
  element and attribute a wildcard met, so 100,000 elements in a 512 KiB
  namespace under a wildcard of two namespaces validated in 4.2 s, and
  200,000 attributes in 8.4 s, against 17 and 43 ms with 16-byte names, and
  no limit charged that product.
- A document-local memo of type-derivation pairs, with a scratch the session
  owned, handed to `Schema.LookupTypeDerivation` and reset, was replaced by ordered
  member lists in the published index. The memo stored the first 256 pairs
  of a document and never evicted one, so each later `xsi:type` on a
  union-typed element searched every member of the union, and validation
  held a schema type only to hand it back. Rejected: a larger or evicting
  memo, because the work behind a miss stays proportional to the union's
  width. Rejected: ordering the member list of the value program, because a
  value is tried against the members in declared order. Rejected: one
  ordered slice for each union, because it adds an allocation for each union;
  the index holds the bounds of every type and every ordered member in one
  allocation, in place of its table of member slices, and holds one list
  for the unions of one member set. The lists still cost four bytes for each
  member of each distinct set, which a compilation pays for by allocating no
  set for each union to find a member it names again: a union resolves every
  member before it flattens one, so the unions of a compiler share one table
  of positions (`unionMemberPositions`). Rejected: lending each compiling
  union a set from a free list, because a chain of unions that each name the
  next holds every set at once and reuses none.
- Publication finds the unions of one member set in a map keyed by the
  set's member IDs in ascending order (`shareEqualUnionMemberSets`), so no
  code of the schema compares two sets and the work for a union does not
  depend on the sets of the others. The map and one key for each distinct
  set live until the lists are placed; a schema with one union allocates
  neither. Rejected: sorting the unions by a hash of their members and
  comparing those of one hash, because the hash was a sum without a key: a
  schema author chooses type IDs by naming types, a generalized-birthday
  search gave 66,890 sets of 16 members with one hash, and K such unions
  cost K(K-1)/2 comparisons that no limit charged. Rejected: keying that
  hash with a random seed, because the comparison of every pair stays and
  publication would draw randomness. Rejected: ordering every union's list
  and sorting the lists, because the lists of equal sets would all exist at
  once, four bytes for each member of every union, where 200 unions that
  name one union of 1,000 members need one list. Rejected: a trie of member
  IDs, because its edges need a map entry for each member of each distinct
  set, which is more than one key for each set.
- A session-held check that reuses the previous name's namespace lookup was
  rejected: the namespace lookup is about 2% of streaming CPU, the check gave
  no significant change on `BenchmarkLargeStreamingValidation/memory`
  (n=24), and it cost 2.1% on a document that alternates namespaces.

### Formatting

- A one-pass pretty printer was rejected because later mixed content changes
  earlier indentation and malformed input must produce no output; repeated full
  tokenization was rejected on measured cost.
- Unlimited zero-value limits were rejected because formatting retains spans,
  decisions, and frames; zero selects finite defaults.
- Trusting a writer's nil error after an incomplete write was rejected because
  formatter success must imply complete XML output; the bounded writer checks
  every delegated write in one place.
- Reporting formatter failures as `xsderrors` diagnostics, with a format
  category and format codes in the public catalog, was rejected: the facade
  does not import the formatter, so the catalog promised codes no public
  operation returns and every change to the formatter's failure classes was a
  change to the public API. A per-feature code for unsupported input was
  rejected with it: the formatter decides nothing by feature, so the reader's
  text is the message and a feature the reader adds needs no formatter edit.
- A failure kind and an input position on formatter errors were rejected: no
  consumer branched on the kind, and the page formats only a document the
  validator's reader accepted under tighter limits, so the one failure a user
  can cause there is the output limit, which has no position. A format action
  on text that was not validated first would need the position.
- Resuming indentation at `xml:space="default"` inside a preserved element
  was rejected: it needs a third layout state (inline by preservation, which a
  descendant could reset, beside inline by content, which none can) for an
  attribute value no consumer has asked the formatter to honour, and writing a
  subtree as it was read is always correct. Analysis reads only whether a
  start tag itself says `xml:space="preserve"`; the renderer alone passes
  inline layout down to descendants.

### Public API, Browser And Tooling

- Command import edges are an explicit allowlist enforced by
  `tests/phase_import_graph_test.go` (host and `GOOS=js GOARCH=wasm`):
  `cmd/wasmxsd` imports the root package, `xsderrors`, `internal/format`, and
  `internal/validate`; `cmd/xmllint` imports the root package and `xsderrors`;
  `cmd/xsdweb` imports no repository package. A new command fails the test until
  listed. `cmd/wasmxsd` calls `validate.CheckXMLWellFormed` directly to give
  schema-free XML diagnostics when compilation fails, with options converted from
  its single `xsd.ValidateOptions` value. A public root `CheckWellFormed` was
  rejected because it would add public API for one adapter.
- Path-based asset checks followed by unrestricted serving were rejected because
  symlinked ancestors and replacements could escape the configured directory.
  One standard-library root handle contains both operations.
- Context-bearing compilation and validation APIs were rejected because the
  library cannot interrupt arbitrary resolvers, openers, files, or readers;
  they would add parallel APIs without providing cancellation.
- A universal low cognitive-complexity limit was rejected because it fragments
  cohesive parsers, state machines, and invariant audits; the configured
  `gocognit` limit flags exceptional review targets only.
- Treating single-caller functions as findings was rejected: `gocognit` and
  `funlen` require decomposition, which yields single-caller functions, and a
  wrapper that translates a conversion, location or error is a boundary. The
  finding is the forwarder shape, which `tests/forwarding_functions_test.go`
  rejects whatever the number of callers.
- Counting test call sites when judging a constant parameter was rejected:
  tests vary parameters for convenience, which hid the UPA model count and the
  seeds `nameTable.Validate` took. `unparam` was rejected as the enforcement
  because it does not flag package-variable or call-result arguments (it
  reported 0 issues on these), so `tests/constant_parameters_test.go` compares
  arguments by object identity, constant value and niladic callee.
- A comment line width was rejected as a review finding and as a lint
  (`lll`): gofmt owns Go formatting and sets no width, and the option doc
  comments of `compile.go` and `session.go` keep one sentence per line beside
  their `docs/RESOURCE_LIMITS.md` link, which a width would split. Rewrapping
  a comment the change does not otherwise touch is not a finding.
- `default-signifies-exhaustive: true` for `exhaustive` was rejected because
  a default arm would then hide a new kind from every switch that has one.
- Naming files by processing tier was rejected: it oscillates with the
  component axis. b2f8bc107 grouped wildcard parsing by component, and a later
  review proposed regrouping it by tier, so each pass would undo the last.
- Placing a helper in the file of its only caller was rejected: measured, it
  is wrong for most helpers. In `internal/xmlstream` 26 of 29 helpers called
  from one other file were correctly placed by capability, and in
  `internal/value` at least 7 of 12 were.
- A test-enforced table from each file to its capability was rejected: its
  upkeep costs more than the misplacements it prevents. The file-placement
  rule is not mechanically checkable; review applies it at file level only.
- Linter import rules for one package were rejected because
  `tests/phase_import_graph_test.go` holds a row for every package and fails on
  a package without one. A lint rule beside a row would restate the row or an
  import cycle the compiler rejects, and would have to repeat the row's
  test-only imports as file exclusions. The linter keeps the two import rules
  stated over every file or every internal package: no dependency outside the
  module, and no internal import of the facade.
- Skipping CI steps for a change to Markdown files alone was rejected: the
  document guards take Markdown as their checked input, so a skipped job
  reported a wrong published default or a renamed identifier as a passing
  required check. Running only the Go tests for such a change was rejected
  too: it keeps a classification of changed files that every later guard has
  to fall on the right side of.
- Main-thread WASM execution was rejected because synchronous validation blocks
  rendering and cannot be interrupted. Worker termination is the cancellation
  boundary.
- Giving every member of an unexported type an unexported name was rejected.
  The spelling of a member of an unexported type exposes nothing: measured over
  the module, 419 of 421 such fields and methods reached no other package, and
  the other two were reachable only because an exported field had the
  unexported type. Interface methods such as `Error`, `Unwrap` and `String` must keep
  exported names, and renaming the rest is churn reviewers disagree about.
  This covers renames package by package too: a review finding that asks for
  one is decided, not material.
  Exposure is decided by reachability: an exported declaration that names an
  unexported type of its own package fails
  `tests/test_only_exports_test.go`, which owns that rule. revive's
  `unexported-return` sees results only.
- Boolean-only WASM results and object-valued window globals were rejected. A
  tagged response distinguishes invalid documents from operational failures,
  while worker-owned limits keep the browser boundary explicit and isolated.

## Documentation Ownership

- `AGENTS.md` is the low-context execution router. It points to this contract
  and holds the project contract, repository-specific agent workflow, worktree
  safety, and the verification contract. It does not copy the package graph;
  design rules belong to **Change Protocol** and test-practice rules to
  **Tests And Enforcement**.
- This file owns cross-module boundaries, ownership, contracts, flows, and
  rejected alternatives. Package-local mechanisms, data layouts, constants,
  bounds, and invariants live in Go doc comments at their owning type,
  function, constant, or package `doc.go`; this file names those owners rather
  than restating them. Comments explain non-obvious intent, constraints, and
  consequences, not the code itself.
- `README.md` documents public usage, command workflows, and benchmark results.
- Default limit values are owned by the constants in
  `internal/validate/options.go` and `internal/schema/options.go`.
  `docs/RESOURCE_LIMITS.md` owns the public option reference (zero-value rules,
  meaning, limit interaction) and the session retention bound;
  `internal/schema/limits_doc_test.go` and
  `internal/validate/limits_doc_test.go` check the default of every option in
  its tables against the limits zero-value options normalize to, and
  `tests/resource_limits_doc_test.go` checks that the tables list every public
  option and no other, its idle-session count and memory
  bound against the declared type of the pool's idle slot, which no other
  document restates, and its per-session bound against
  `publishedSessionRetentionBytes`. The
  godoc of each public option carries only a one-line summary, the zero rule
  and a link to its section; the same test fails an option whose godoc lacks
  the link or whose table row is missing.
- `docs/BENCHMARKS.md` owns benchmark methodology, reproduction commands, and
  comparison workloads.
- `docs` holds only documentation: `docs/BENCHMARKS.md`,
  `docs/RESOURCE_LIMITS.md`, and `docs/spec`. Review reports, comparison
  reports, completed plans, benchmark evidence, and verification logs do not
  belong there.
- `docs/spec` records XSD 1.0 source authority (editions, errata, and selected
  corrections), the corrected E1-56 reading, interpretation decisions, and
  attribution; it bundles no specification copies and does not define corpus
  coverage.
- `web` holds the browser validator: `web/index.html`, `web/js`, and the built
  `web/xsd.wasm` and `web/wasm_exec.js`, with the JavaScript tests and their
  manifests beside the modules. The catalog in `cmd/xsdweb` is the one
  statement of which of those files are the site: the command serves them, and
  the Pages workflow publishes the directory the command writes.
- `tools/oracles` owns the cross-validator image: provider pins, offline
  adapters, the `run.sh` interface, and the measurement command that writes
  `tests/oracles`. `tests/README.md` owns when and how its results enter
  diagnosis.
- `tests/README.md` documents corpus and harness operation. Counts and other
  cheap derived facts come from the inventory or test commands rather than
  manually maintained prose.
- This file is the sole architecture source of truth. Other documentation may
  link here but must not restate a competing package graph or lifecycle model.
