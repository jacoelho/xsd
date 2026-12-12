package schema

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestAppendModelParticles(t *testing.T) {
	t.Parallel()

	one := occurrence{Min: 1, Max: 1}
	zero := occurrence{}
	repeated := occurrence{Min: 1, Max: 2}

	tests := []struct {
		name      string
		modelKind modelKind
		occurs    occurrence
		particle  func(occurrence) contentParticle
		models    []contentModelNode
		wantLen   int
		wantCode  xsderrors.Code
		wantErr   string
	}{
		{name: "rejects zero count", modelKind: modelSequence, occurs: zero, wantErr: "absent particle reaches a content model"},
		{name: "sequence accepts repeating particle", modelKind: modelSequence, occurs: repeated, wantLen: 1},
		{name: "all accepts non-repeating particle", modelKind: modelAll, occurs: one, wantLen: 1},
		{
			name:      "sequence accepts repeating particle naming unit model",
			modelKind: modelSequence,
			occurs:    repeated,
			particle:  func(occurs occurrence) contentParticle { return modelParticle(0, occurs) },
			models:    []contentModelNode{{Kind: modelChoice, Occurs: one}},
			wantLen:   1,
		},
		{
			name:      "rejects particle naming optional model",
			modelKind: modelSequence,
			occurs:    one,
			particle:  func(occurs occurrence) contentParticle { return modelParticle(0, occurs) },
			models:    []contentModelNode{{Kind: modelChoice, Occurs: occurrence{Min: 0, Max: 1}}},
			wantErr:   "model particle names a model with a non-unit occurrence",
		},
		{
			name:      "rejects particle naming repeated model",
			modelKind: modelSequence,
			occurs:    repeated,
			particle:  func(occurs occurrence) contentParticle { return modelParticle(0, occurs) },
			models:    []contentModelNode{{Kind: modelChoice, Occurs: repeated}},
			wantErr:   "model particle names a model with a non-unit occurrence",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			model := contentModelNode{Kind: tt.modelKind, Occurs: one}
			particle := func(occurs occurrence) contentParticle {
				return elementParticle(1, occurs)
			}
			if tt.particle != nil {
				particle = tt.particle
			}
			err := appendModelParticles(testDependencyWork(), tt.models, &model, particle(tt.occurs))
			if tt.wantCode != "" {
				expectDiagnostic(t, err, xsderrors.CategorySchema, tt.wantCode)
				return
			}
			if tt.wantErr != "" {
				expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
				if diag, _ := errors.AsType[*xsderrors.Error](err); diag.Message() != tt.wantErr {
					t.Fatalf("appendModelParticles() error = %v, want %q", err, tt.wantErr)
				}
				if len(model.Particles) != 0 {
					t.Fatalf("rejected particle was appended: %v", model.Particles)
				}
				return
			}
			if err != nil {
				t.Fatalf("appendModelParticles() error = %v", err)
			}
			if len(model.Particles) != tt.wantLen {
				t.Fatalf("particle count = %d, want %d", len(model.Particles), tt.wantLen)
			}
		})
	}
}

func TestContentTypeParticleNormalizesRepeatedModel(t *testing.T) {
	t.Parallel()

	repeated := occurrence{Min: 2, Max: 3}
	rt := newContentModelLoweringRuntime([]contentModelNode{{
		Kind:   modelSequence,
		Occurs: repeated,
		Particles: []contentParticle{
			elementParticle(1, occurrence{Min: 1, Max: 1}),
		},
	}})
	p, err := contentTypeParticle(rt.build(), rt.addModel, 0)
	if err != nil {
		t.Fatalf("contentTypeParticle() error = %v", err)
	}
	if p.Kind != particleModel || p.Model != 1 || p.Occurs != repeated {
		t.Fatalf("contentTypeParticle() = %+v; want normalized model particle", p)
	}
	if len(rt.models) != 2 || !rt.models[1].Occurs.IsExactlyOne() {
		t.Fatalf("normalized model = %#v, want appended exactly-one model", rt.models)
	}

	zero := contentModelNode{Kind: modelSequence, Occurs: occurrence{}}
	rt = newContentModelLoweringRuntime([]contentModelNode{zero})
	_, err = contentTypeParticle(rt.build(), rt.addModel, 0)
	expectDiagnostic(t, err, xsderrors.CategoryInternal, xsderrors.CodeInternalInvariant)
}

type contentModelLoweringFixture struct {
	models []contentModelNode
}

func newContentModelLoweringRuntime(models []contentModelNode) *contentModelLoweringFixture {
	return &contentModelLoweringFixture{models: cloneContentModels(models)}
}

func cloneContentModels(models []contentModelNode) []contentModelNode {
	out := make([]contentModelNode, len(models))
	for i, model := range models {
		out[i] = cloneContentModel(model)
	}
	return out
}

func (s *contentModelLoweringFixture) addModel(model contentModelNode) (contentModelID, error) {
	id, err := nextID[contentModelID](len(s.models), "content model")
	if err != nil {
		return noContentModel, xsderrors.New(xsderrors.CodeSchemaLimit, "content model limit exceeded", nil)
	}
	s.models = append(s.models, cloneContentModel(model))
	return id, nil
}

func (s *contentModelLoweringFixture) build() *schemaBuild {
	return &schemaBuild{Models: s.models, typeWork: testDependencyWork()}
}

// testDependencyWork returns an unlimited dependency budget for fixtures that
// reach the lowering functions directly.
func testDependencyWork() *workBudget {
	b := newWorkBudget(dependencyWorkBudget, math.MaxInt)
	return &b
}

// cloneContentModel deep-clones content-model metadata for test fixtures.
func cloneContentModel(in contentModelNode) contentModelNode {
	in.Particles = slices.Clone(in.Particles)
	return in
}
