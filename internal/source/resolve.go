package source

import (
	"errors"

	"github.com/jacoelho/xsd/internal/uriref"
	"github.com/jacoelho/xsd/xsderrors"
)

// ResolveFrom resolves location from a base whose custom-resolver spelling and
// built-in fallback capability have been tracked independently.
//
// A custom resolver is consulted for every location. It receives the raw
// whitespace-normalized location and the raw composed base even when the local
// backend cannot represent them; the base is empty when an xml:base in scope
// could not be composed. A custom resolver failure stops resolution unless it
// is exclusively not-found, in which case the built-in backends are tried. A
// reference those backends cannot represent yields an empty Resolution, an
// unavailable optional hint rather than an error.
//
// ResolverFailure tells the two origins of the error apart: a failure of the
// custom resolver, or internal.invariant when uriref breaks its Resolve
// contract.
func (s Source) ResolveFrom(base ReferenceBase, location uriref.Reference) (Resolution, error) {
	resolved, err := s.resolveWithCustomResolver(base, location)
	if err != nil {
		return Resolution{}, err
	}
	if resolved.supplied {
		return resolved, nil
	}
	return s.resolveWithBuiltins(base, location)
}

// Resolution is the result of resolving one schema reference. It contains a
// source when a backend supplied the referenced document, only a target when a
// generic document identity is representable, and neither when the valid
// reference is unavailable to the configured backends.
type Resolution struct {
	target   string
	source   Source
	supplied bool
}

// Source returns the resolved source and whether a backend supplied it.
func (r Resolution) Source() (Source, bool) {
	return r.source, r.supplied
}

// Target returns the singular referenced document identity, when one is
// representable independently of a backend.
func (r Resolution) Target() string {
	return r.target
}

// ResolverFailure returns the failure of the custom resolver that err, an
// error of ResolveFrom, reports, and nil for every other error. Only err
// itself is tested, never an error it wraps.
func ResolverFailure(err error) error {
	failure, ok := err.(*resolverError) //nolint:errorlint // origin boundary: the chain below is the resolver's.
	if !ok {
		return nil
	}
	return failure.cause
}

func (s Source) resolveWithCustomResolver(base ReferenceBase, location uriref.Reference) (Resolution, error) {
	if s.context.resolver == nil {
		return Resolution{}, nil
	}
	resolved, err := s.context.resolver.resolve(base.resolver.value, location.Raw())
	if err != nil {
		if errorIsOnly(err, xsderrors.ErrSchemaNotFound) {
			return Resolution{}, nil
		}
		return Resolution{}, &resolverError{cause: err}
	}
	if resolved.name == "" {
		return Resolution{}, &resolverError{cause: errors.New("schema resolver returned a source without a name")}
	}
	resolved.context.resolver = s.context.resolver
	return Resolution{source: resolved, target: Key(resolved.name), supplied: true}, nil
}

// resolverError marks a failure of the custom resolver: the error it
// returned, or its answer of a source without a name. Only
// resolveWithCustomResolver builds one, so nothing a resolver returns can pass
// for another failure of ResolveFrom, whatever its chain holds.
type resolverError struct{ cause error }

func (e *resolverError) Error() string { return e.cause.Error() }

func (e *resolverError) Unwrap() error { return e.cause }

func (s Source) resolveWithBuiltins(base ReferenceBase, location uriref.Reference) (Resolution, error) {
	if location.HasFragment() {
		return Resolution{}, nil
	}
	target, err := base.builtinTarget(location)
	if err != nil {
		return Resolution{}, err
	}
	if s.context.localFileFallback && target != "" && isLocalName(target) {
		resolved := File(target)
		resolved.context.resolver = s.context.resolver
		return Resolution{source: resolved, target: Key(resolved.name), supplied: true}, nil
	}
	return Resolution{target: target}, nil
}
