package schema

import (
	"strings"
	"testing"
)

func TestDerivationKindValidity(t *testing.T) {
	t.Parallel()

	for _, kind := range []derivationKind{
		derivationKindNone,
		derivationKindRestriction,
		derivationKindExtension,
	} {
		if !validDerivationKind(kind) {
			t.Fatalf("ValidDerivationKind(%d) = false", kind)
		}
	}
	if validDerivationKind(derivationKind(99)) {
		t.Fatal("invalid derivation kind was accepted")
	}
}

func TestContentKind(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		kind   complexContentVariety
		mixed  bool
		simple bool
	}{
		{name: "element only", kind: contentElementOnly},
		{name: "mixed", kind: contentMixed, mixed: true},
		{name: "simple", kind: contentSimple, simple: true},
		{name: "empty", kind: contentEmpty},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if !validContentKind(tt.kind) {
				t.Fatalf("ValidContentKind(%d) = false", tt.kind)
			}
			if got := tt.kind.Mixed(); got != tt.mixed {
				t.Fatalf("Mixed() = %v, want %v", got, tt.mixed)
			}
			if got := tt.kind.Simple(); got != tt.simple {
				t.Fatalf("Simple() = %v, want %v", got, tt.simple)
			}
		})
	}
	if validContentKind(complexContentVariety(99)) {
		t.Fatal("invalid content kind was accepted")
	}
}

func TestComplexTypeContentHelpers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		ct            complexTypeMetadata
		mixed         bool
		simpleContent bool
	}{
		{name: "element only", ct: complexTypeMetadata{ContentKind: contentElementOnly}},
		{name: "mixed", ct: complexTypeMetadata{ContentKind: contentMixed}, mixed: true},
		{name: "simple", ct: complexTypeMetadata{ContentKind: contentSimple}, simpleContent: true},
		{name: "empty", ct: complexTypeMetadata{ContentKind: contentEmpty}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.ct.Mixed(); got != tt.mixed {
				t.Fatalf("Mixed() = %v, want %v", got, tt.mixed)
			}
			if got := tt.ct.SimpleContent(); got != tt.simpleContent {
				t.Fatalf("SimpleContent() = %v, want %v", got, tt.simpleContent)
			}
		})
	}
}

func TestComplexTypeByID(t *testing.T) {
	t.Parallel()

	types := []complexTypeMetadata{
		{Name: QName{local: 1}},
		{Name: QName{local: 2}},
	}
	got, ok := complexTypeByID(types, 1)
	if !ok || got.Name != types[1].Name {
		t.Fatalf("ComplexTypeByID(valid) = %+v, %v; want type 1, true", got, ok)
	}
	for _, id := range []complexTypeID{noComplexType, 2} {
		got, ok := complexTypeByID(types, id)
		if ok || got != nil {
			t.Fatalf("ComplexTypeByID(%d) = %+v, %v; want nil, false", id, got, ok)
		}
	}
}

func TestValidateComplexTypeRuntime(t *testing.T) {
	t.Parallel()

	names, err := newNameTable(8, []string{EmptyNamespaceURI}, []ExpandedName{{Local: "type"}})
	if err != nil {
		t.Fatalf("NewNameTable() error = %v", err)
	}
	name, ok := names.LookupQName("", "type")
	if !ok {
		t.Fatal("missing type QName")
	}
	models := []contentModelNode{
		{Kind: modelEmpty},
		{Kind: modelSequence, Occurs: occurrence{Min: 1, Max: 1}},
		{Kind: modelSequence, Occurs: occurrence{Min: 1, Max: 1}, Particles: []contentParticle{elementParticle(0, occurrence{Min: 1, Max: 1})}},
		{Kind: modelEmpty},
		{Kind: modelChoice, Occurs: occurrence{Min: 1, Max: 1}},
		{Kind: modelAll, Occurs: occurrence{Min: 0, Max: 1}},
	}
	limits := complexTypeRefLimits{
		SimpleTypeCount:      1,
		ComplexTypeCount:     2,
		AttributeUseSetCount: 1,
		AnyType:              0,
	}
	valid := complexTypeMetadata{
		Name:        name,
		Base:        complexRef(0),
		Content:     0,
		Attrs:       0,
		TextType:    NoSimpleType,
		ContentKind: contentElementOnly,
		Derivation:  derivationKindRestriction,
	}
	tests := []struct {
		name    string
		wantErr string
		ct      complexTypeMetadata
		id      complexTypeID
	}{
		{
			name: "valid",
			id:   1,
			ct:   valid,
		},
		{
			name: "anyType can omit base",
			id:   0,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Base = TypeID{}
				ct.Derivation = derivationKindNone
				return ct
			}(),
		},
		{
			name: "invalid content kind",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = complexContentVariety(99)
				return ct
			}(),
			wantErr: "complex type has invalid content kind",
		},
		{
			name: "invalid derivation kind",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Derivation = derivationKind(99)
				return ct
			}(),
			wantErr: "complex type has invalid derivation kind",
		},
		{
			name: "invalid block",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Block = derivationSubstitution
				return ct
			}(),
			wantErr: "complex type block mask contains invalid derivation",
		},
		{
			name: "invalid final",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Final = derivationList
				return ct
			}(),
			wantErr: "complex type final mask contains invalid derivation",
		},
		{
			name: "non-anyType needs base",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Base = TypeID{}
				return ct
			}(),
			wantErr: "complex type has no base type",
		},
		{
			name: "invalid base",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Base = complexRef(2)
				return ct
			}(),
			wantErr: "complex type references invalid base",
		},
		{
			name: "invalid content model",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Content = 6
				return ct
			}(),
			wantErr: "complex type references invalid content model",
		},
		{
			name: "invalid attribute use set",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.Attrs = 1
				return ct
			}(),
			wantErr: "complex type references invalid attribute use set",
		},
		{
			name: "text type without simple content",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.TextType = 0
				return ct
			}(),
			wantErr: "complex type stores text type without simple content",
		},
		{
			name: "empty content uses empty model",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentEmpty
				ct.Content = 0
				return ct
			}(),
		},
		{
			name: "empty content rejects element-only sequence",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentEmpty
				ct.Content = 1
				return ct
			}(),
			wantErr: "empty complex type must reference an empty content model",
		},
		{
			name: "empty content rejects sequence with particles",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentEmpty
				ct.Content = 2
				return ct
			}(),
			wantErr: "empty complex type must reference an empty content model",
		},
		{
			name: "empty content rejects choice model",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentEmpty
				ct.Content = 4
				return ct
			}(),
			wantErr: "empty complex type must reference an empty content model",
		},
		{
			name: "empty content rejects all model",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentEmpty
				ct.Content = 5
				return ct
			}(),
			wantErr: "empty complex type must reference an empty content model",
		},
		{
			name: "simple content invalid text type",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentSimple
				ct.TextType = 1
				return ct
			}(),
			wantErr: "complex type references invalid text type",
		},
		{
			name: "simple content requires empty model",
			id:   1,
			ct: func() complexTypeMetadata {
				ct := valid
				ct.ContentKind = contentSimple
				ct.Content = 1
				ct.TextType = 0
				return ct
			}(),
			wantErr: "complex type simple content must have empty content model",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateComplexTypeRuntime(tt.id, tt.ct, models, limits)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateComplexTypeRuntime() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateComplexTypeRuntime() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateComplexTypeGraph(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr string
		types   []complexTypeMetadata
	}{
		{
			name: "valid forward backward and shared bases",
			types: []complexTypeMetadata{
				{Base: complexRef(2)},
				{Base: simpleRef(0)},
				{},
				{Base: complexRef(2)},
				{Base: complexRef(0)},
			},
		},
		{
			name:    "invalid base",
			types:   []complexTypeMetadata{{Base: complexRef(1)}},
			wantErr: "complex type graph references invalid base",
		},
		{
			name:    "self cycle",
			types:   []complexTypeMetadata{{Base: complexRef(0)}},
			wantErr: "complex type graph contains cycle",
		},
		{
			name: "multi-node cycle",
			types: []complexTypeMetadata{
				{Base: complexRef(1)},
				{Base: complexRef(0)},
			},
			wantErr: "complex type graph contains cycle",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateComplexTypeGraph(tt.types)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("validateComplexTypeGraph() error = %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("validateComplexTypeGraph() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateComplexTypeGraphHandlesDeepForwardChain(t *testing.T) {
	t.Parallel()

	const depth = 10_000
	types := make([]complexTypeMetadata, depth)
	for i := range depth - 1 {
		types[i].Base = complexRef(complexTypeID(i + 1))
	}
	types[depth-1].Base = simpleRef(0)
	if err := validateComplexTypeGraph(types); err != nil {
		t.Fatalf("validateComplexTypeGraph() error = %v", err)
	}
}

func TestComplexTypeDerivationBaseID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		wantErr string
		count   int
		base    TypeID
		want    complexTypeID
	}{
		{
			name:  "valid complex base",
			base:  complexRef(1),
			count: 2,
			want:  1,
		},
		{
			name:    "simple base",
			base:    simpleRef(0),
			count:   2,
			want:    noComplexType,
			wantErr: "complex type derivation references non-complex base",
		},
		{
			name:    "zero type",
			base:    TypeID{},
			count:   2,
			want:    noComplexType,
			wantErr: "complex type derivation references non-complex base",
		},
		{
			name:    "complex base out of range",
			base:    complexRef(2),
			count:   2,
			want:    noComplexType,
			wantErr: "complex type derivation references non-complex base",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := complexTypeDerivationBaseID(tt.base, tt.count)
			if got != tt.want {
				t.Fatalf("ComplexTypeDerivationBaseID() id = %d, want %d", got, tt.want)
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ComplexTypeDerivationBaseID() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ComplexTypeDerivationBaseID() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateComplexTypeFinalAllows(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		wantErr    string
		final      DerivationMask
		derivation DerivationMask
	}{
		{
			name:       "extension allowed",
			derivation: DerivationExtension,
		},
		{
			name:       "restriction allowed",
			derivation: DerivationRestriction,
		},
		{
			name:       "extension blocked",
			final:      DerivationExtension,
			derivation: DerivationExtension,
			wantErr:    "complex type extension is blocked by base final",
		},
		{
			name:       "restriction blocked",
			final:      DerivationRestriction,
			derivation: DerivationRestriction,
			wantErr:    "complex type restriction is blocked by base final",
		},
		{
			name:       "invalid final mask",
			final:      derivationList,
			derivation: DerivationExtension,
			wantErr:    "complex type final mask contains invalid derivation",
		},
		{
			name:       "invalid derivation",
			derivation: derivationList,
			wantErr:    "complex type final derivation is invalid",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateComplexTypeFinalAllows(tt.final, tt.derivation)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateComplexTypeFinalAllows() error = %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("ValidateComplexTypeFinalAllows() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestValidateSimpleBaseComplexExtensionFinalAllows(t *testing.T) {
	t.Parallel()

	if err := validateSimpleBaseComplexExtensionFinalAllows(0); err != nil {
		t.Fatalf("ValidateSimpleBaseComplexExtensionFinalAllows() error = %v", err)
	}
	err := validateSimpleBaseComplexExtensionFinalAllows(DerivationExtension)
	if err == nil || err.Error() != "complex type extension is blocked by simple base final" {
		t.Fatalf("ValidateSimpleBaseComplexExtensionFinalAllows() error = %v, want blocked extension", err)
	}
}

func TestValidateSimpleContentRestrictionTextType(t *testing.T) {
	t.Parallel()

	rt := derivationFixture{simple: restrictionFixtureTypes()}
	tests := []struct {
		name    string
		wantErr string
		derived SimpleTypeID
		base    SimpleTypeID
	}{
		{name: "mixed base has no text type", derived: fixtureUnrelated, base: NoSimpleType},
		{name: "derived text type restricts base", derived: fixtureRestriction, base: fixtureRoot},
		{name: "same text type", derived: fixtureRoot, base: fixtureRoot},
		{name: "unrelated text type", derived: fixtureUnrelated, base: fixtureRoot, wantErr: "simpleContent restriction type is not derived from base"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateSimpleContentRestrictionTextType(rt.build(), tt.derived, tt.base, unboundedTypeDerivationWork)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateSimpleContentRestrictionTextType() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("ValidateSimpleContentRestrictionTextType() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestSimpleContentDerivationBaseAllowed(t *testing.T) {
	t.Parallel()

	const (
		emptyID contentModelID = iota
		seqID
	)
	rt := particleFixture{
		models: []contentModelNode{
			{Kind: modelEmpty},
			{
				Kind:      modelSequence,
				Occurs:    occurrence{Min: 1, Max: 1},
				Particles: []contentParticle{elementParticle(0, occurrence{Min: 1, Max: 1})},
			},
		},
	}
	tests := []struct {
		name       string
		base       complexTypeMetadata
		derivation derivationKind
		want       bool
	}{
		{
			name: "simple base",
			base: complexTypeMetadata{
				Content:     emptyID,
				TextType:    0,
				ContentKind: contentSimple,
			},
			derivation: derivationKindExtension,
			want:       true,
		},
		{
			name: "emptiable mixed restriction",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentMixed,
			},
			derivation: derivationKindRestriction,
			want:       true,
		},
		{
			name: "emptiable mixed extension",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentMixed,
			},
			derivation: derivationKindExtension,
		},
		{
			name: "non-emptiable mixed restriction",
			base: complexTypeMetadata{
				Content:     seqID,
				ContentKind: contentMixed,
			},
			derivation: derivationKindRestriction,
		},
		{
			name: "element-only restriction",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindRestriction,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			analysis := unlimitedContentModelAnalysis(rt.build())
			got, err := simpleContentDerivationBaseAllowed(analysis, tt.base, tt.derivation)
			if err != nil {
				t.Fatalf("SimpleContentDerivationBaseAllowed() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("SimpleContentDerivationBaseAllowed() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestComplexContentMixedDerivationBaseAllowed(t *testing.T) {
	t.Parallel()

	const (
		emptyID contentModelID = iota
		seqID
	)
	tests := []struct {
		name       string
		base       complexTypeMetadata
		derivation derivationKind
		want       bool
	}{
		{
			name: "mixed base",
			base: complexTypeMetadata{
				Content:     seqID,
				ContentKind: contentMixed,
			},
			derivation: derivationKindRestriction,
			want:       true,
		},
		{
			name: "simple base restriction",
			base: complexTypeMetadata{
				Content:     emptyID,
				TextType:    0,
				ContentKind: contentSimple,
			},
			derivation: derivationKindRestriction,
			want:       false,
		},
		{
			name: "true empty extension",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentEmpty,
			},
			derivation: derivationKindExtension,
			want:       true,
		},
		{
			name: "normalized element-only extension",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindExtension,
		},
		{
			name: "empty element-only restriction",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindRestriction,
		},
		{
			name: "non-empty element-only extension",
			base: complexTypeMetadata{
				Content:     seqID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindExtension,
		},
		{
			name: "simple base without mixed",
			base: complexTypeMetadata{
				Content:     emptyID,
				TextType:    0,
				ContentKind: contentSimple,
			},
			derivation: derivationKindExtension,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := complexContentMixedDerivationBaseAllowed(tt.base, tt.derivation); got != tt.want {
				t.Fatalf("ComplexContentMixedDerivationBaseAllowed() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestValidateComplexContentMixedDerivationBase(t *testing.T) {
	t.Parallel()

	const (
		emptyID contentModelID = iota
		seqID
	)
	tests := []struct {
		name       string
		wantErr    string
		base       complexTypeMetadata
		derivation derivationKind
		content    complexContentVariety
	}{
		{
			name: "not mixed",
			base: complexTypeMetadata{
				Content:     seqID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindRestriction,
			content:    contentElementOnly,
		},
		{
			name: "mixed base",
			base: complexTypeMetadata{
				Content:     seqID,
				ContentKind: contentMixed,
			},
			derivation: derivationKindRestriction,
			content:    contentMixed,
		},
		{
			name: "true empty extension",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentEmpty,
			},
			derivation: derivationKindExtension,
			content:    contentMixed,
		},
		{
			name: "non-empty element-only extension",
			base: complexTypeMetadata{
				Content:     seqID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindExtension,
			content:    contentMixed,
			wantErr:    "complexContent mixed derivation requires mixed base",
		},
		{
			name: "empty element-only restriction",
			base: complexTypeMetadata{
				Content:     emptyID,
				ContentKind: contentElementOnly,
			},
			derivation: derivationKindRestriction,
			content:    contentMixed,
			wantErr:    "complexContent mixed derivation requires mixed base",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := validateComplexContentMixedDerivationBase(tt.base, tt.derivation, tt.content)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateComplexContentMixedDerivationBase() error = %v", err)
				}
				return
			}
			if err == nil || err.Error() != tt.wantErr {
				t.Fatalf("ValidateComplexContentMixedDerivationBase() error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}
