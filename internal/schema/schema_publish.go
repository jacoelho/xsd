package schema

import "github.com/jacoelho/xsd/xsderrors"

// publishSchema validates compiler-owned state, constructs one immutable
// validation program, and seals the result. The caller must provide exclusive
// access to build for the duration of the call. A rejected build must be
// discarded: a rejection after its value program is sealed leaves the value
// builder sealed. On success, build is cleared and the returned schema owns
// all validation-facing storage. The schema takes the global attribute and type
// bindings, the notation declarations, the name indexes, the indexes of the
// attribute-use sets and the compiled content tables, already over published
// element IDs, without copying them, and copies the substitution table over
// published element IDs while sharing its name index with build.
func publishSchema(build *schemaBuild, work contentModelWork) (*Schema, error) {
	published, err := sealSchemaProgram(build, work)
	if err != nil {
		return nil, untypedFailure(err)
	}
	*build = schemaBuild{}
	return published, nil
}

func sealSchemaProgram(build *schemaBuild, work contentModelWork) (*Schema, error) {
	if err := validateSchemaBuildIDDomain(build); err != nil {
		return nil, err
	}
	if err := validateSchemaBuildOwnership(build); err != nil {
		return nil, err
	}
	audit := publicationAudit{build: build, contentModelWork: work}
	if err := validateSchema(&audit); err != nil {
		return nil, err
	}
	program, err := newSchemaProgram(build, work)
	if err != nil {
		return nil, auditError("", err)
	}
	if err = validatePublishedSimpleTypes(&program, build); err != nil {
		return nil, err
	}
	valueProgram, err := build.valueBuilder.SealKeeping(build.ReachableSimpleTypes)
	if err != nil {
		return nil, auditError("sealing the value program", err)
	}
	program.Value = valueProgram
	published := &Schema{program: program}
	if !published.TypeStart(complexRef(program.TypeDerivations.AnyTypeID()), NoElement, &published.program.AnyTypeStart) {
		return nil, xsderrors.InternalInvariant("schema anyType start metadata is invalid", nil)
	}
	// Dense conversion rewrites rows that build still shares, so it follows
	// every other step that can reject the build, and rewrites none when it
	// rejects the build itself.
	dense := defaultDenseIndexBudget()
	if err := addDenseDFAIndexes(published.program.CompiledModels, &dense); err != nil {
		return nil, auditError("", err)
	}
	return published, nil
}

func validateSchemaBuildIDDomain(build *schemaBuild) error {
	tables := [...]struct {
		name   string
		length int
		limit  uint32
	}{
		{name: "namespace", length: len(build.Names.namespaces), limit: nameIDLimit},
		{name: "local-name", length: len(build.Names.locals), limit: nameIDLimit},
		{name: "simple-type", length: len(build.SimpleTypes), limit: invalidID},
		{name: "complex-type", length: len(build.ComplexTypes), limit: invalidID},
		{name: "element-declaration", length: len(build.Elements), limit: invalidID},
		{name: "attribute-declaration", length: len(build.Attributes), limit: invalidID},
		{name: "content-model", length: len(build.Models), limit: invalidID},
		{name: "compiled-content-model", length: len(build.CompiledContent.Models), limit: invalidID},
		{name: "attribute-use-set", length: len(build.AttributeUseSets), limit: invalidID},
		{name: "wildcard-definition", length: len(build.Wildcards), limit: invalidID},
		{name: "identity-constraint", length: len(build.Identities), limit: invalidID},
	}
	for _, table := range tables {
		if !validIDTableLength(table.length, table.limit) {
			return xsderrors.InternalInvariant("schema "+table.name+" table exceeds runtime ID domain", nil)
		}
	}
	if err := validateCompiledContent(build); err != nil {
		return err
	}
	if !build.Substitutions.validNameOrder() {
		return xsderrors.InternalInvariant("schema substitution table has no expanded-name order", nil)
	}
	return nil
}

// validateCompiledContent proves that the compiled table names ascending
// source models, one compiled model each.
func validateCompiledContent(build *schemaBuild) error {
	content := &build.CompiledContent
	if len(content.Sources) != len(content.Models) || len(content.Runs) != len(content.Models) {
		return xsderrors.InternalInvariant("schema compiled content-model table does not match its sources", nil)
	}
	for i, id := range content.Sources {
		if !validContentModelID(id, len(build.Models)) || (i > 0 && content.Sources[i-1] >= id) {
			return xsderrors.InternalInvariant("schema compiled content-model sources are not ascending source models", nil)
		}
	}
	return nil
}

// publishedElementReads are the published holders of element IDs, built over
// published IDs (publishedElements).
type publishedElementReads struct {
	globals       map[QName]ElementID
	models        []compiledModelRead
	substitutions substitutionTable
	elements      elementReadTable
}

func newPublishedElementReads(build *schemaBuild, entered []int) (publishedElementReads, error) {
	elements, err := compiledNumbering(build)
	if err != nil {
		return publishedElementReads{}, err
	}
	if err = validateReachableHolders(build); err != nil {
		return publishedElementReads{}, err
	}
	models, err := publishedContentModels(&build.CompiledContent, entered, elements.count)
	if err != nil {
		return publishedElementReads{}, err
	}
	globals, substitutions, err := publishedElementMaps(build, elements)
	if err != nil {
		return publishedElementReads{}, err
	}
	return publishedElementReads{
		globals:       globals,
		models:        models,
		substitutions: substitutions,
		elements:      newElementReadTable(build.Elements, elements),
	}, nil
}

func newSchemaProgram(build *schemaBuild, work contentModelWork) (schemaProgram, error) {
	content, err := enterContentModels(build.ComplexTypes, &build.CompiledContent)
	if err != nil {
		return schemaProgram{}, err
	}
	elementReads, err := newPublishedElementReads(build, content.Models)
	if err != nil {
		return schemaProgram{}, err
	}
	typeDerivations, err := newTypeDerivationReadForTypes(
		build.AnyType,
		build.valueBuilder,
		build.SimpleTypes,
		build.ComplexTypes,
	)
	if err != nil {
		return schemaProgram{}, err
	}
	for _, count := range []int{len(build.Names.locals), len(build.Identities), len(build.SimpleTypes) + build.droppedSimpleTypes, len(build.ComplexTypes)} {
		if workErr := work(count); workErr != nil {
			return schemaProgram{}, workErr
		}
	}
	names := newNameReadView(&build.Names)
	reads := schemaProgram{
		DiagnosticNames:       newDiagnosticNames(build, names),
		GlobalAttributes:      build.GlobalAttributes,
		GlobalElements:        elementReads.globals,
		GlobalTypes:           build.GlobalTypes,
		Substitutions:         elementReads.substitutions,
		Names:                 names,
		Notations:             publishedNotations(build.Notations),
		Attributes:            newAttributeDeclReadsForDecls(build.Attributes),
		TypeDerivations:       typeDerivations,
		SimpleTypeUnavailable: append([]bool(nil), build.simpleTypeUnavailable...),
		Wildcards:             newWildcardViews(build.Wildcards),
		CompiledModels:        elementReads.models,
		Elements:              elementReads.elements,
		IdentityDispatch:      newIdentityDispatchRead(build.Identities),
	}
	if err = validatePublishedIdentityConstraints(&reads.Elements, build.Identities); err != nil {
		return schemaProgram{}, err
	}
	var sets []attributeUseSet
	reads.ComplexTypes, sets, err = newComplexTypeReads(build.ComplexTypes, content.Published, build.AttributeUseSets)
	if err != nil {
		return schemaProgram{}, err
	}
	reads.AttributeUseSets, err = newAttributeUseSetReads(&build.Names, sets, build.valueBuilder, build.simpleTypeUnavailable, &reads.IdentityDispatch)
	if err != nil {
		return schemaProgram{}, err
	}
	return reads, nil
}

func (c *compiler) publishSchema() (*Schema, error) {
	if len(c.deferredModelChildren) != 0 {
		return nil, xsderrors.InternalInvariant("omitted compositor descendants were not completed", nil)
	}
	for _, definition := range c.complexDefinitions {
		if definition.state != complexTypeComplete {
			return nil, xsderrors.InternalInvariant("complex type definitions were not completed", nil)
		}
	}
	if len(c.pendingElementConstraints) != 0 {
		return nil, xsderrors.InternalInvariant("element value constraints were not finalized", nil)
	}
	return publishSchema(&c.rt, c.contentWork.spend)
}

// publishedNotations returns the notation declarations a published schema
// reads, which it shares with the build: nil when the schema declares none.
func publishedNotations(notations map[QName]struct{}) map[QName]struct{} {
	if len(notations) == 0 {
		return nil
	}
	return notations
}
