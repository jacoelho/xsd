// Package source acquires schema documents for compilation. It holds the
// sources a caller names (bytes, an opener or a file), opens each within a
// byte bound, resolves include and import locations through a custom
// resolver and the built-in backends, and gives every source name its
// identity (Key). It knows no XSD vocabulary and no schema graph:
// internal/schema decides which references to follow, charges their text and
// names the limit a read crosses. It loads nothing over a network.
//
// Source names are identities, not schema-provided URI syntax. Local names
// (absolute paths and scheme-less names) are handled as paths and never parsed
// as uriref.Reference values, so '#' and '?' in a file name are not
// reinterpreted. A scheme-bearing name serves as a URI base only when it parses
// as a reference; otherwise it remains an opaque identity.
package source

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Source identifies a schema document passed to compilation.
type Source struct {
	open    func() (io.ReadCloser, error)
	digest  *[sha256.Size]byte
	context ResolutionContext
	name    string
	data    []byte
	kind    sourceKind
}

// File returns a file schema source and resolves local schemaLocation refs.
// The source is named by its Key: Key(s.Name()) is s.Name(), so two File
// sources with one key have one name and open one file.
func File(file string) Source {
	file = filepath.Clean(file)
	absolute, absoluteErr := filepath.Abs(file)
	if absoluteErr == nil {
		file = absolute
	}
	return Source{
		name: file,
		kind: sourceFile,
		open: func() (io.ReadCloser, error) {
			if absoluteErr != nil {
				return nil, absoluteErr
			}
			reader, err := os.Open(file)
			if err != nil {
				return nil, err
			}
			return reader, nil
		},
		context: ResolutionContext{localFileFallback: true},
	}
}

// Bytes returns an in-memory schema source.
func Bytes(name string, data []byte) Source {
	if data == nil {
		data = []byte{}
	}
	data = bytes.Clone(data)
	digest := sha256.Sum256(data)
	return Source{name: name, data: data, digest: &digest, kind: sourceBytes}
}

// Opener returns a schema source backed by an opener.
func Opener(name string, open func() (io.ReadCloser, error)) Source {
	return Source{name: name, open: open, kind: sourceOpener}
}

// Resolver resolves schema include/import locations during compilation.
type Resolver func(base, location string) (Source, error)

// WithResolver returns s with r used for schema include/import resolution. A
// nil r removes the custom resolver and keeps the built-in backends of s.
func (s Source) WithResolver(r Resolver) Source {
	s.context.resolver = nil
	if r != nil {
		s.context.resolver = &resolverOwner{resolve: r}
	}
	return s
}

// Name returns the source name.
func (s Source) Name() string {
	return s.name
}

// ResolutionContext identifies how a source resolves descendants: two
// sources with equal contexts have the same resolver owner and built-in
// backend capabilities.
type ResolutionContext struct {
	resolver          *resolverOwner
	localFileFallback bool
}

// ResolutionContext returns the context in which s resolves descendants.
func (s Source) ResolutionContext() ResolutionContext {
	return s.context
}

// ContentIdentity identifies the bytes of an in-memory source.
type ContentIdentity struct {
	// The digest's address identifies one Bytes call without keeping the input alive.
	digest *[sha256.Size]byte
}

// ContentIdentity returns the identity of the bytes of s, and false when s is
// not an in-memory source. Two in-memory sources over the same bytes, as a
// source and a copy of it are, have equal identities, which proves equal
// content without reading it. Non-empty sources built by separate Bytes calls
// have different identities, even when built from equal data.
func (s Source) ContentIdentity() (ContentIdentity, bool) {
	if s.kind != sourceBytes {
		return ContentIdentity{}, false
	}
	if len(s.data) == 0 {
		return ContentIdentity{}, true
	}
	return ContentIdentity{digest: s.digest}, true
}

// ContentFixedByName reports whether the source's content is determined by its
// name alone for the duration of one compilation. It is true only for built-in
// File sources: two of them with the same name open the same file, and File
// names each by its Key, so content read through one need not be reread
// through another with that key. It is false for Bytes sources
// (ContentIdentity is their proof) and for Opener sources, whose content is
// whatever the opener returns. The resolution context is
// irrelevant: WithResolver does not change what a File source opens.
func (s Source) ContentFixedByName() bool { return s.kind == sourceFile }

type sourceKind uint8

const (
	sourceInvalid sourceKind = iota
	sourceBytes
	sourceOpener
	sourceFile
)

type resolverOwner struct {
	resolve Resolver
}

func errorIsOnly(err, target error) bool {
	if err == nil {
		return false
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		return errorsAreOnly(joined.Unwrap(), target)
	}
	if wrapped, ok := err.(interface{ Unwrap() error }); ok {
		if cause := wrapped.Unwrap(); cause != nil {
			return errorIsOnly(cause, target)
		}
	}
	return errors.Is(err, target)
}

func errorsAreOnly(causes []error, target error) bool {
	if len(causes) == 0 {
		return false
	}
	for _, cause := range causes {
		if !errorIsOnly(cause, target) {
			return false
		}
	}
	return true
}
