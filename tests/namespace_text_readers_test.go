package tests_test

import (
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// namespaceTextHolders are the packages whose values hold namespace names:
// the XML reader, the schema compiler and its published tables, the
// validator and the formatter.
var namespaceTextHolders = []string{"internal/xmlstream", "internal/schema", "internal/validate", "internal/format"}

// namespaceTextPackages are namespaceTextHolders and every package of the
// module that imports one, in dependency order: the packages a namespace
// name can reach without leaving the analysis.
var namespaceTextPackages = append(slices.Clone(namespaceTextHolders), ".", "cmd/wasmxsd", "internal/schema/internal/compilework")

// namespaceTextSeeds are the places a namespace name enters the module: the
// value of a namespace declaration the reader binds, and the attributes of a
// schema document that spell a namespace name outside a declaration.
var namespaceTextSeeds = []string{
	"internal/xmlstream: stack.appendBinding(uri)",
	"internal/schema: schemaDefaults.TargetNamespace",
	"internal/schema: schemaReferenceSource.Namespace",
	"internal/schema: wildcardNamespaceSyntax.members",
}

// namespaceTextCopies are the functions the analysis trusts to return only
// what they are given (namespaceTextRules.copies), with what each returns.
var namespaceTextCopies = map[string]string{
	"internal/schema: nameArena.store":           "returns a copy of the name it is given",
	"internal/schema: nameInterner.own":          "returns the copy nameArena.store makes of the name it is given",
	"internal/validate: resetRetainedReferences": "returns the slice it is given, emptied, or nil",
	"internal/validate: resetRetainedValues":     "returns the slice it is given, emptied, or nil",
	"internal/xmlstream: resetRetainedSlice":     "returns the slice it is given, emptied, or nil",
}

// namespaceTextMovers are the functions outside namespaceTextPackages that
// the analysis trusts to read none of the text they are handed.
var namespaceTextMovers = map[string]string{
	"maps.Keys": "yields the keys of a map without hashing them",
}

// namespaceTextConstructors are the functions that return a diagnostic
// built from their arguments whenever they are called
// (namespaceTextRules.constructors), with what each builds. A function that
// can return nil, or the error it was given, is not one: its caller names
// the read and what pays for it. One declared in namespaceTextPackages fails
// when a return of it is no call and no literal.
var namespaceTextConstructors = map[string]string{
	"errors.New":                                         "an error of its text",
	"fmt.Errorf":                                         "an error of its format and operands",
	"xsderrors.New":                                      "a diagnostic of its message",
	"xsderrors.InternalInvariant":                        "an internal diagnostic of its message",
	"internal/schema: schemaCompileAt":                   "a located diagnostic of its message",
	"internal/schema: schemaComponentCycleError":         "the diagnostic of a cyclic component, which it names",
	"internal/schema: schemaComponentMissingError":       "the diagnostic of an unknown component, which it names",
	"internal/schema: schemaComponentRecursionError":     "the diagnostic of a recursive reference, whose component it names",
	"internal/schema: schemaTypeNameConflictError":       "the diagnostic of a duplicate type, which it names",
	"internal/validate: attributeValidation":             "a located attribute diagnostic of its message",
	"internal/validate: identitySelection.identityError": "an identity diagnostic of its message, located at the selection",
	"internal/validate: locatedValidation":               "a diagnostic of its message, located at the path and position it is given",
	"internal/validate: validation":                      "a located diagnostic of its message",
}

// namespaceTextFormatters are the functions that return text made of the
// text they are handed (namespaceTextRules.formatters).
var namespaceTextFormatters = map[string]string{
	"fmt.Sprintf":                          "formats its operands",
	"internal/diagnostictext.ExpandedName": "writes a namespace name and a local name as one expanded name",
	"internal/diagnostictext.Quote":        "quotes its text",
}

// namespaceTextCarriers are the functions that return an error whenever they
// are handed one (namespaceTextRules.carriers), with what each returns. A
// diagnostic that is an argument of a call of any other function can be
// dropped by it, so the reads that built it are counted.
var namespaceTextCarriers = map[string]string{
	"internal/schema: compiler.atGlobalElement":            "the diagnostic it is given at the declaration of the element, or an internal diagnostic",
	"internal/schema: withSchemaCompileLocation":           "the error it is given, located",
	"internal/validate: session.rejectUnassessedAttribute": "the reason it is given, or the failure of rejecting the identity value of the attribute",
}

// namespaceTextReader is what pays for the reads of namespace text that one
// declaration makes.
type namespaceTextReader struct {
	// reads counts, for each kind of read, the lines of the declaration
	// that make one outside the construction of an error: a read builds an
	// error when what it yields is an argument of a call of one of
	// namespaceTextConstructors (namespaceTextFlow.written). A declaration
	// whose every read builds an error names none and no payment: it reads
	// once for the error it returns.
	reads map[string]int
	// paid says what bounds the reads or charges them.
	paid string
	// charge names the function that charges the reads, which the
	// declaration calls.
	charge string
	// callers names every declaration that uses this one, which makes paid
	// a statement about them: another user fails until paid holds for it.
	callers []string
	// callerPays leaves the reads to the callers: each call is a read by
	// the declaration that makes it.
	callerPays bool
}

const (
	textDiagnostic  = "the text of one diagnostic, of which a session reports at most MaxErrors"
	textPrefix      = "a prefix, which the tag that is read spells: xml.Name.Space holds a prefix before a name is resolved and a namespace name after, and the analysis cannot tell them apart"
	textPublication = "each interned namespace name once when the name table is validated for publication"
	textSymbols     = "Schema.ResolveSymbols looks up by text only the part of a name the reader holds no symbol for, which is the namespace only of the xml prefix, a constant"
	textXSIName     = "looks up an XSI attribute by the XSI namespace name, a constant"
	textValueName   = "hands value the namespace name of a QName or NOTATION beside the ID of the namespace; value tells namespaces apart by the ID and reads the name only to write a diagnostic or an identity key"
	textCharged     = "one step of MaxSchemaDependencySteps for each 4 KiB of the name, before the lookup"
)

// namespaceTextReaders names every declaration of namespaceTextPackages that
// reads namespace text, with the reads it makes and what pays for them. A
// namespace name has no length limit below the token limit and any number of
// names share it, so a declaration that reads one for each item it handles
// does work in the product of the items and the length, which no limit
// charges unless the declaration says how.
var namespaceTextReaders = map[string]namespaceTextReader{
	"internal/schema: RuntimeName.Quoted":     {reads: map[string]int{"hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/schema: Schema.LookupValueName": {reads: map[string]int{"hashes text": 1}, callerPays: true},
	"internal/schema: Schema.NamespaceSymbol": {reads: map[string]int{"calls internal/schema: nameReadView.namespaceID": 1}, callerPays: true},
	"internal/schema: Schema.NotationDeclared": {
		reads:   map[string]int{"calls internal/schema: Schema.LookupValueName": 1},
		callers: []string{"internal/validate: session.simpleValueQNameResolver"},
		paid:    "one lookup for each NOTATION value a session validates; Schema.LookupValueName finds the namespace by the ID the resolver returned and hashes its name only for a value whose resolver gave none",
	},
	"internal/schema: Schema.ResolveName":         {reads: map[string]int{"calls internal/schema: Schema.NamespaceSymbol": 1}, callerPays: true},
	"internal/schema: Schema.ResolveSymbols":      {reads: map[string]int{"calls internal/schema: Schema.NamespaceSymbol": 1}, callerPays: true},
	"internal/schema: Schema.WildcardDescription": {reads: map[string]int{"calls internal/schema: describeWildcard": 1}, callerPays: true},
	"internal/schema: addNotation":                {},
	"internal/schema: addSchemaComponent":         {},
	"internal/schema: checkReferenceNamespace":    {reads: map[string]int{"compares text": 1, "hashes text": 1}, callerPays: true},
	"internal/schema: compareNamespaceURI":        {reads: map[string]int{"hands text to cmp.Compare": 1}, callerPays: true},
	"internal/schema: compareQNameText":           {reads: map[string]int{"calls internal/schema: nameTable.compareNamespaces": 1}, callerPays: true},
	"internal/schema: compareUPAParticles": {
		reads:   map[string]int{"calls internal/schema: compareQNameText": 1, "hands text to strings.Compare": 1},
		callers: []string{"internal/schema: upaPairText"},
		paid:    "the two particles of the one Unique Particle Attribution diagnostic of a compilation",
	},
	"internal/schema: compiler.atGlobalElement":                      {},
	"internal/schema: compiler.checkIdentityConstraintNameAvailable": {},
	"internal/schema: compiler.compileAttributeByQName":              {},
	"internal/schema: compiler.compileAttributeGroupByQName":         {},
	"internal/schema: compiler.compileElementByQName":                {},
	"internal/schema: compiler.compileModelGroupRef":                 {},
	"internal/schema: compiler.compileSimpleByQName":                 {},
	"internal/schema: compiler.complexTypeCycleError":                {},
	"internal/schema: compiler.indexType":                            {},
	"internal/schema: compiler.referenceQName": {
		reads:  map[string]int{"calls internal/schema: checkReferenceNamespace": 1},
		charge: "internal/schema: nameInterner.chargeNamespaceLookup",
		paid:   textCharged,
	},
	"internal/schema: compiler.rejectSimpleTypeCycle":          {},
	"internal/schema: compiler.reserveNamedComplexType":        {},
	"internal/schema: compiler.resolveIdentityConstraintRefer": {},
	"internal/schema: compiler.resolveModelGroupRef":           {},
	"internal/schema: compiler.substitutionMembershipError": {
		reads:   map[string]int{"calls internal/schema: schemaBuild.elementTypeLabel": 2, "calls internal/schema: schemaBuild.formatName": 2},
		callers: []string{"internal/schema: compiler.substitutionTableError"},
		paid:    "the names and type labels of the one substitution membership diagnostic of a compilation",
	},
	"internal/schema: compiler.unresolvedTypeReference": {},
	"internal/schema: compiler.validateValueConstraint": {
		reads:   map[string]int{"calls internal/schema: schemaBuild.formatName": 1, "concatenates text": 1},
		callers: []string{"internal/schema: compiler.validateAttributeValueConstraint", "internal/schema: compiler.validateElementValueConstraints"},
		paid:    "the name of the declaration in the one value constraint diagnostic of a compilation, written after the value failed",
	},
	"internal/schema: complexTypeLabel.label": {reads: map[string]int{"calls internal/schema: nameTable.Format": 2, "concatenates text": 3, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/schema: declaredTargets.declare": {
		reads:   map[string]int{"hashes text": 2},
		callers: []string{"internal/schema: numberSourceNamespaces"},
		paid:    "each targetNamespace once when planning numbers the sources, and the first declaredTargetLinearLimit of them once more when the index is built",
	},
	"internal/schema: declaredTargets.find": {
		reads:   map[string]int{"compares text": 1, "hashes text": 1},
		callers: []string{"internal/schema: declaredTargets.declare", "internal/schema: numberSourceNamespaces"},
		paid:    "each targetNamespace and each import namespace once when planning numbers the sources: against at most declaredTargetLinearLimit names, or by one hash",
	},
	"internal/schema: describeWildcard": {reads: map[string]int{"concatenates text": 3, "hands text to internal/diagnostictext.Quote": 1, "hands text to internal/diagnostictext.QuoteList": 1, "hands text to internal/diagnostictext.QuoteTruncatedList": 1}, callerPays: true},
	"internal/schema: firstNamespacesInOrder": {
		reads:   map[string]int{"calls internal/schema: nameTable.compareNamespaces": 1},
		callers: []string{"internal/schema: newWildcardExpectation"},
		paid:    "at most diagnostictext.MaxAlternatives comparisons for each namespace of a wildcard list; publication orders by rank (nameReadView) and reads no name, and the Unique Particle Attribution diagnostic orders the namespaces of its wildcards by name once for a compilation",
	},
	"internal/schema: literalNames.resolve": {
		reads:   map[string]int{"stores text in a field of internal/value": 1},
		callers: []string{"internal/schema: literalNames.of"},
		paid:    textValueName,
	},
	"internal/schema: nameArena.store": {
		reads:   map[string]int{"hands text to strings.Builder.WriteString": 1, "hands text to strings.Clone": 1},
		callers: []string{"internal/schema: nameInterner.own"},
		paid:    "copies a name once when the name table first holds it, after nameInterner charged the lookup",
	},
	"internal/schema: nameInterner.InternNamespace": {
		reads:  map[string]int{"hashes text": 2},
		charge: "internal/schema: nameInterner.chargeNamespaceLookup",
		paid:   textCharged,
	},
	"internal/schema: nameInterner.InternQName": {
		reads:  map[string]int{"hashes text": 2},
		charge: "internal/schema: nameInterner.chargeNamespaceLookup",
		paid:   textCharged,
	},
	"internal/schema: nameReadView.namespaceID":    {reads: map[string]int{"hashes text": 1}, callerPays: true},
	"internal/schema: nameTable.Format":            {reads: map[string]int{"hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/schema: nameTable.LookupNamespace":   {reads: map[string]int{"hashes text": 1}, callerPays: true},
	"internal/schema: nameTable.LookupQName":       {reads: map[string]int{"calls internal/schema: nameTable.LookupNamespace": 1}, callerPays: true},
	"internal/schema: nameTable.compareNamespaces": {reads: map[string]int{"calls internal/schema: compareNamespaceURI": 1}, callerPays: true},
	"internal/schema: nameTable.namespaceRanks": {
		reads:   map[string]int{"calls internal/schema: nameTable.compareNamespaces": 1},
		callers: []string{"internal/schema: buildSubstitutionTable"},
		paid:    "sorts the interned namespaces once for the substitution table of a compilation, which then orders its heads and members by rank",
	},
	"internal/schema: nameTable.validateNamespaceIndex": {
		reads:   map[string]int{"compares text": 1, "hashes text": 1},
		callers: []string{"internal/schema: nameTable.Validate"},
		paid:    textPublication,
	},
	"internal/schema: nameTable.validateRequiredNames": {
		reads:   map[string]int{"calls internal/schema: nameTable.LookupQName": 1},
		callers: []string{"internal/schema: nameTable.Validate"},
		paid:    textPublication,
	},
	"internal/schema: nameTable.validateRequiredNamespaces": {
		reads:   map[string]int{"compares text": 1},
		callers: []string{"internal/schema: nameTable.Validate"},
		paid:    textPublication,
	},
	"internal/schema: newNameReadView": {
		reads:   map[string]int{"calls internal/schema: compareNamespaceURI": 1},
		callers: []string{"internal/schema: newSchemaProgram"},
		paid:    "sorts the interned namespace names once when the names are published, to rank them",
	},
	"internal/schema: newWildcardRuntime": {
		reads:   map[string]int{"hands text to internal/lex.XMLFieldsSeq": 1},
		callers: []string{"internal/schema: compiler.compileWildcard"},
		paid:    "splits the namespace attribute of one wildcard once, which spells every byte read",
	},
	"internal/schema: schemaBuild.elementTypeLabel":  {reads: map[string]int{"calls internal/schema: nameTable.Format": 2, "concatenates text": 2}, callerPays: true},
	"internal/schema: schemaBuild.formatName":        {reads: map[string]int{"calls internal/schema: nameTable.Format": 1}, callerPays: true},
	"internal/schema: schemaComponentMissingError":   {},
	"internal/schema: schemaComponentRecursionError": {},
	"internal/schema: schemaDocumentImports": {
		reads:   map[string]int{"hashes text": 1},
		callers: []string{"internal/schema: schemaSetLoader.appendDocuments"},
		paid:    "the namespace of each import of a document, hashed once when the document is loaded",
	},
	"internal/schema: schemaTypeNameConflictError": {},
	"internal/schema: sortedQNames": {
		reads:   map[string]int{"calls internal/schema: compareQNameText": 1},
		callers: []string{"internal/schema: sortedBuildQNames"},
		paid:    "sorts the global components of one kind once for a compilation, a logarithm of their number in comparisons for each; nameInterner charged each of them for its namespace name when it was declared, so MaxSchemaDependencySteps bounds how many can have a long one",
	},
	"internal/schema: substitutionCompilation.cycleError": {},
	"internal/schema: substitutionMembershipDiagnostic":   {},
	"internal/schema: upaOverlapSuffix":                   {reads: map[string]int{"calls internal/schema: nameTable.Format": 1, "calls internal/schema: upaWildcardOverlapSuffix": 1, "concatenates text": 1}, callerPays: true},
	"internal/schema: upaPairText":                        {reads: map[string]int{"calls internal/schema: upaParticleText": 2, "hands text to fmt.Sprintf": 2}, callerPays: true},
	"internal/schema: upaParticleText":                    {reads: map[string]int{"calls internal/schema: describeWildcard": 1, "calls internal/schema: nameTable.Format": 1, "hands text to fmt.Sprintf": 1}, callerPays: true},
	"internal/schema: upaViolation":                       {},
	"internal/schema: upaWildcardOverlapSuffix":           {reads: map[string]int{"calls internal/schema: compareNamespaceURI": 1, "concatenates text": 1, "hands text to internal/diagnostictext.Quote": 1}, callerPays: true},
	"internal/schema: validateRetainedAncestorAttributes": {
		reads:   map[string]int{"calls internal/schema: schemaBuild.formatName": 1, "hands text to fmt.Sprintf": 1},
		callers: []string{"internal/schema: validateComplexExtensionAttributeAncestry"},
		paid:    "the name of the one attribute in the one retained ancestor attribute diagnostic of a compilation, written after the restriction of that attribute failed",
	},
	"internal/schema: wrapUnlessLimit":          {},
	"internal/validate: abstractElementMessage": {reads: map[string]int{"concatenates text": 1, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: appendDiagnosticPathSegment": {
		reads:   map[string]int{"hands text to internal/diagnostictext.AppendEscaped": 1},
		callers: []string{"internal/validate: elideDiagnosticPath", "internal/validate: renderDiagnosticPath", "internal/validate: xmlDocument.pathPrefix", "internal/validate: xmlDocument.pathStringWithChild"},
		paid:    "writes the namespace name of one segment of a path: diagnostictext.AppendEscaped keeps at most MaxEscapedValueBytes of a name, and a path at most maxDiagnosticPathBytes",
	},
	"internal/validate: contentExpectationMessage":                   {reads: map[string]int{"calls internal/schema: Schema.WildcardDescription": 1, "hands text to internal/diagnostictext.ExpandedName": 1, "hands to another package what a callback returns": 2}, callerPays: true},
	"internal/validate: elementStartDiagnosticIssue":                 {reads: map[string]int{"calls internal/validate: typeDiagnosticLabel": 1, "concatenates text": 2, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: fixedAttributeMessage":                       {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: identityConstraintLabel":                     {reads: map[string]int{"concatenates text": 1, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: identityDuplicateMessage":                    {reads: map[string]int{"calls internal/validate: identityConstraintLabel": 1}, callerPays: true},
	"internal/validate: identityFieldMessage":                        {reads: map[string]int{"calls internal/validate: identityConstraintLabel": 1}, callerPays: true},
	"internal/validate: identityReferenceMessage":                    {reads: map[string]int{"calls internal/validate: identityConstraintLabel": 1}, callerPays: true},
	"internal/validate: identityState.finishSelectionWithConstraint": {},
	"internal/validate: invalidAttributeMessage":                     {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: invalidWildcardAttributeMessage":             {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: missingKeyFieldMessage":                      {reads: map[string]int{"calls internal/validate: identityConstraintLabel": 1}, callerPays: true},
	"internal/validate: requiredAttributeError":                      {},
	"internal/validate: requiredAttributeMessage":                    {reads: map[string]int{"concatenates text": 1, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: resolveLexicalQName": {
		reads:   map[string]int{"stores text in a field of internal/value": 1},
		callers: []string{"internal/validate: session.resolveLexicalQName"},
		paid:    textValueName,
	},
	"internal/validate: resolveXSIType": {
		reads:   map[string]int{"calls internal/schema: Schema.LookupValueName": 1},
		callers: []string{"internal/validate: session.assessXSIType", "internal/validate: session.selectRootXSIType"},
		paid:    "one lookup for each xsi:type attribute; Schema.LookupValueName finds the namespace by the ID the resolver returned and hashes its name only for a value whose resolver gave none",
	},
	"internal/validate: session.acceptChild": {
		reads:   map[string]int{"calls internal/validate: strictMissingChildIssue": 1},
		callers: []string{"internal/validate: session.startType"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.assessElementStart": {
		reads:   map[string]int{"calls internal/validate: elementStartDiagnosticIssue": 1},
		callers: []string{"internal/validate: session.start"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.assessXSIType": {},
	"internal/validate: session.attributeValueError": {
		reads:   map[string]int{"calls internal/validate: invalidAttributeMessage": 1, "calls internal/validate: invalidWildcardAttributeMessage": 1},
		callers: []string{"internal/validate: session.assessAttributeValue"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.captureXSIAttributeIdentity": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveName": 1},
		callers: []string{"internal/validate: session.validateReservedAttribute"},
		paid:    textXSIName,
	},
	"internal/validate: session.completeElementStartAssessment": {
		reads:   map[string]int{"calls internal/validate: elementStartDiagnosticIssue": 1},
		callers: []string{"internal/validate: session.assessXSIElementStart"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.incompleteContentError": {},
	"internal/validate: session.initialElementAssessment": {
		reads:   map[string]int{"calls internal/validate: unavailableElementTypeMessage": 1},
		callers: []string{"internal/validate: session.assessElementStart"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.locatePendingStart": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveSymbols": 1},
		callers: []string{"internal/validate: session.failPendingStart", "internal/validate: session.recoverElementStartAssessment"},
		paid:    textSymbols,
	},
	"internal/validate: session.markIntrinsicAttributePresent": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveSymbols": 1},
		callers: []string{"internal/validate: session.validateAttribute"},
		paid:    textSymbols,
	},
	"internal/validate: session.rootStartType": {},
	"internal/validate: session.start": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveSymbols": 1},
		callers: []string{"internal/validate: session.validateToken"},
		paid:    textSymbols,
	},
	"internal/validate: session.unexpectedContentIssue": {
		reads:   map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "calls internal/validate: contentExpectationMessage": 1, "calls internal/validate: unexpectedChildIssue": 1, "concatenates text": 1},
		callers: []string{"internal/validate: session.acceptChild"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.validateAttribute": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveSymbols": 1},
		callers: []string{"internal/validate: session.validateAttributeSet"},
		paid:    textSymbols,
	},
	"internal/validate: session.validateAttributeTypeAvailable": {},
	"internal/validate: session.validateDeclaredAttribute": {
		reads:   map[string]int{"calls internal/validate: unavailableAttributeTypeMessage": 1},
		callers: []string{"internal/validate: session.validateAttribute"},
		paid:    textDiagnostic,
	},
	"internal/validate: session.validateSimpleTypeAttributes": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveSymbols": 1, "calls internal/validate: simpleTypeAttributeMessage": 1},
		callers: []string{"internal/validate: session.validateAttributes"},
		paid:    textSymbols + "; " + textDiagnostic,
	},
	"internal/validate: session.validateWildcardAttribute": {},
	"internal/validate: simpleTypeAttributeMessage":        {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: strictAttributeMessage":            {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: strictMissingChildIssue":           {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: typeDiagnosticLabel":               {reads: map[string]int{"hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: unavailableAttributeTypeMessage":   {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: unavailableElementTypeMessage":     {reads: map[string]int{"calls internal/validate: typeDiagnosticLabel": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: undeclaredAttributeMessage":        {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: undeclaredRootMessage":             {reads: map[string]int{"concatenates text": 1, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: unexpectedChildIssue":              {reads: map[string]int{"calls internal/schema: RuntimeName.Quoted": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: unknownXSITypeMessage":             {reads: map[string]int{"concatenates text": 1, "hands text to internal/diagnostictext.ExpandedName": 1}, callerPays: true},
	"internal/validate: validateIdentityScopeRefs":         {},
	"internal/validate: validateXSITypeOverride":           {},
	"internal/validate: xsiEvaluation.declaredType": {
		reads:   map[string]int{"calls internal/schema: Schema.ResolveName": 1},
		callers: []string{"internal/validate: xsiEvaluation.checkSchemaLocationHint", "internal/validate: xsiEvaluation.identityKey"},
		paid:    textXSIName,
	},
	"internal/validate: xsiTypeBlockedByDeclarationMessage": {reads: map[string]int{"calls internal/validate: typeDiagnosticLabel": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: xsiTypeBlockedByTypeMessage":        {reads: map[string]int{"calls internal/validate: typeDiagnosticLabel": 1, "concatenates text": 1}, callerPays: true},
	"internal/validate: xsiTypeDerivationMessage":           {reads: map[string]int{"calls internal/validate: typeDiagnosticLabel": 1, "concatenates text": 1}, callerPays: true},
	"internal/xmlstream: duplicateAttributeError":           {},
	"internal/xmlstream: expectedNameLen": {
		reads:   map[string]int{"reads the bytes of text": 1},
		callers: []string{"internal/xmlstream: parser.readExpectedEndName"},
		paid:    textPrefix,
	},
	"internal/xmlstream: quoteLexical": {reads: map[string]int{"hands text to internal/diagnostictext.QuoteParts": 1}, callerPays: true},
	"internal/xmlstream: scopedNamespaces.number": {
		reads:   map[string]int{"hashes text": 2},
		callers: []string{"internal/xmlstream: stack.scopedNumber"},
		paid:    "the namespace name of a binding once, when the binding is first asked for its number",
	},
	"internal/xmlstream: scopedNamespaces.release": {
		reads:   map[string]int{"hashes text": 3},
		callers: []string{"internal/xmlstream: stack.pop"},
		paid:    "the namespace name of a numbered binding once, when the binding is popped",
	},
	"internal/xmlstream: stack.declaration": {
		reads:   map[string]int{"hashes text": 1},
		callers: []string{"internal/xmlstream: Reader.NamespaceDeclaration", "internal/xmlstream: Reader.StartNamespaceDeclaration"},
		paid:    textPrefix,
	},
	"internal/xmlstream: stack.matchClosingName": {
		reads:   map[string]int{"compares text": 1},
		callers: []string{"internal/xmlstream: Reader.MatchEnd"},
		paid:    textPrefix,
	},
	"internal/xmlstream: stack.namespaceSymbol": {
		reads:   map[string]int{"calls internal/schema: Schema.NamespaceSymbol": 1},
		callers: []string{"internal/xmlstream: stack.appendBinding", "internal/xmlstream: stack.setSymbols"},
		paid:    "one lookup of the symbol of a namespace name for each namespace declaration read, which spells the name, and one of the empty name when symbols are attached",
	},
	"internal/xmlstream: stack.resolveAttribute": {
		reads:   map[string]int{"hashes text": 1},
		callers: []string{"internal/xmlstream: stack.resolveAttributes", "internal/xmlstream: stack.resolveWideAttributes"},
		paid:    textPrefix,
	},
	"internal/xmlstream: stack.resolveElement": {},
	"internal/xmlstream: stack.resolvePrefix": {
		reads:   map[string]int{"hashes text": 1},
		callers: []string{"internal/xmlstream: Reader.LookupNamespace", "internal/xmlstream: stack.lookup", "internal/xmlstream: stack.matchClosingName", "internal/xmlstream: stack.resolveElement"},
		paid:    textPrefix,
	},
	"internal/xmlstream: trimSpelling": {
		reads:   map[string]int{"compares text": 1},
		callers: []string{"internal/xmlstream: expectedNameLen"},
		paid:    textPrefix,
	},
}

// TestNamespaceTextReadersAreNamedWithWhatPaysForThem follows namespace text
// from namespaceTextSeeds by the types of the code (namespaceTextFlow) and
// fails for a read that namespaceTextReaders does not name.
func TestNamespaceTextReadersAreNamedWithWhatPaysForThem(t *testing.T) {
	root := repoRoot(t)
	module := moduleImportPath(t, root, root)
	analyzed := make(map[string]bool)
	for _, dir := range namespaceTextPackages {
		analyzed[moduleImportPath(t, root, filepath.Join(root, dir))] = true
	}
	for importPath, listed := range listPackages(t, "./...") {
		for _, imported := range listed.Imports {
			if slices.Contains(namespaceTextHolders, strings.TrimPrefix(imported, module+"/")) && !analyzed[importPath] {
				t.Errorf("%s imports %s and is not in namespaceTextPackages", importPath, imported)
			}
		}
	}
	fset := token.NewFileSet()
	imports := fixtureImporter{fixtures: make(map[string]*types.Package), standard: importer.ForCompiler(fset, "source", nil)}
	info := newTextFlowInfo()
	packages := make([]textFlowPackage, 0, len(namespaceTextPackages))
	for _, dir := range namespaceTextPackages {
		importPath, files := parsePackage(t, fset, root, filepath.Join(root, dir))
		pkg, err := (&types.Config{Importer: imports}).Check(importPath, fset, files, info)
		if err != nil {
			t.Fatal(err)
		}
		imports.fixtures[importPath] = pkg
		packages = append(packages, textFlowPackage{pkg: pkg, dir: dir, files: files})
	}
	for owner, reader := range namespaceTextReaders {
		if reader.callerPays && !strings.HasPrefix(owner, "internal/") {
			t.Errorf("%s leaves its reads to callers outside the module, which the analysis does not see", owner)
		}
	}
	rules := namespaceTextRules{
		module: module, seeds: namespaceTextSeeds, copies: namespaceTextCopies, movers: namespaceTextMovers,
		constructors: namespaceTextConstructors, formatters: namespaceTextFormatters, carriers: namespaceTextCarriers,
	}
	for _, failure := range namespaceTextFailures(fset, info, packages, rules, namespaceTextReaders) {
		t.Error(strings.ReplaceAll(failure, root+"/", ""))
	}
}

// namespaceTextFailures analyzes packages under rules, with the caller-paid
// functions readers names, and returns what readers gets wrong: a reader it
// does not name, reads it miscounts, a payment the code does not make, and
// an entry or a rule that matches nothing.
func namespaceTextFailures(fset *token.FileSet, info *types.Info, packages []textFlowPackage, rules namespaceTextRules, readers map[string]namespaceTextReader) []string {
	rules.callerPaid = make(map[string]bool)
	for owner, reader := range readers {
		if reader.callerPays {
			rules.callerPaid[owner] = true
		}
	}
	analysis := analyzeNamespaceText(fset, info, packages, rules)
	var failures []string
	for _, seed := range analysis.missing {
		failures = append(failures, fmt.Sprintf("seed %s names no field, variable or parameter", seed))
	}
	found := make(map[string][]namespaceTextRead)
	counted := make(map[string]map[string]int)
	lines := make(map[[3]string]bool)
	writes := make(map[string]bool)
	for _, read := range analysis.reads {
		found[read.owner] = append(found[read.owner], read)
		for _, function := range read.written {
			writes[function] = true
		}
		if line := [3]string{read.owner, read.reads, read.line}; read.written == nil && !lines[line] {
			lines[line] = true
			if counted[read.owner] == nil {
				counted[read.owner] = make(map[string]int)
			}
			counted[read.owner][read.reads]++
		}
	}
	describe := func(reads []namespaceTextRead) string {
		var out strings.Builder
		for _, read := range reads {
			fmt.Fprintf(&out, "\n\t%s: %s", read.position, read.reads)
			if at := slices.IndexFunc(read.written, func(function string) bool { _, constructs := rules.constructors[function]; return constructs }); at >= 0 {
				out.WriteString(" for an error of " + read.written[at])
			}
			if read.path != "" {
				fmt.Fprintf(&out, "\n\t\tthe text of %s", read.path)
			}
		}
		return out.String()
	}
	for _, owner := range slices.Sorted(maps.Keys(found)) {
		reader, named := readers[owner]
		switch {
		case !named:
			failures = append(failures, fmt.Sprintf("%s reads namespace text and is not named in namespaceTextReaders:%s", owner, describe(found[owner])))
		case !maps.Equal(reader.reads, counted[owner]):
			failures = append(failures, fmt.Sprintf("%s makes the reads %v outside an error and its entry names %v:%s", owner, counted[owner], reader.reads, describe(found[owner])))
		}
	}
	for _, owner := range slices.Sorted(maps.Keys(readers)) {
		reader := readers[owner]
		payments := 0
		for _, pays := range []bool{reader.charge != "", reader.callers != nil, reader.callerPays} {
			if pays {
				payments++
			}
		}
		users := slices.Sorted(maps.Keys(analysis.uses[owner]))
		switch {
		case len(found[owner]) == 0:
			failures = append(failures, fmt.Sprintf("%s is named in namespaceTextReaders and reads no namespace text", owner))
		case len(counted[owner]) == 0:
			if payments != 0 || reader.paid != "" {
				failures = append(failures, fmt.Sprintf("%s reads only to build an error and names a payment", owner))
			}
		case payments != 1:
			failures = append(failures, fmt.Sprintf("%s names %d of charge, callers and callerPays, and must name one", owner, payments))
		case reader.callerPays:
			switch {
			case reader.paid != "":
				failures = append(failures, fmt.Sprintf("%s leaves its reads to its callers and says what pays for them", owner))
			case len(users) == 0:
				failures = append(failures, fmt.Sprintf("%s leaves its reads to its callers and has none", owner))
			}
		case reader.paid == "":
			failures = append(failures, fmt.Sprintf("%s does not say what pays for its reads", owner))
		case reader.charge != "":
			if !analysis.declared[reader.charge] || !analysis.uses[reader.charge][owner] {
				failures = append(failures, fmt.Sprintf("%s does not call %s, which its entry says charges its reads", owner, reader.charge))
			}
		case !slices.Equal(users, reader.callers):
			failures = append(failures, fmt.Sprintf("%s is used by %q and its entry names %q", owner, users, reader.callers))
		}
	}
	for _, function := range slices.Sorted(maps.Keys(rules.copies)) {
		if !analysis.declared[function] {
			failures = append(failures, fmt.Sprintf("%s is named as a copy and is no function of the analyzed packages", function))
		}
	}
	for _, function := range slices.Sorted(maps.Keys(rules.movers)) {
		if len(analysis.uses[function]) == 0 {
			failures = append(failures, fmt.Sprintf("%s is named as a mover and nothing calls it", function))
		}
	}
	failures = append(failures, analysis.unbuilt...)
	for _, function := range slices.Sorted(maps.Keys(rules.constructors)) {
		if !writes[function] {
			failures = append(failures, fmt.Sprintf("%s is named as a constructor and no read of namespace text builds an error of it", function))
		}
	}
	for _, function := range slices.Sorted(maps.Keys(rules.formatters)) {
		if !writes[function] {
			failures = append(failures, fmt.Sprintf("%s is named as a formatter and no read of namespace text builds an error through it", function))
		}
	}
	for _, function := range slices.Sorted(maps.Keys(rules.carriers)) {
		if !writes[function] {
			failures = append(failures, fmt.Sprintf("%s is named as a carrier and is handed no error built from namespace text", function))
		}
	}
	return failures
}
