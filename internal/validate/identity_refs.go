package validate

// identityReferences counts permanent matches against MaxIdentityEntries
// and keeps only deferred references in document order. The tail
// grows like an ordinary slice up to the session retention limit. Beyond
// that, appending moves only slice headers, and only the tail can be reused.
type identityReferences[T identityRef | identityTupleRef] struct {
	full     [][]T
	tail     []T
	resolved int
}

func (r *identityReferences[T]) add(ref T) {
	if len(r.tail) == maxRetainedSliceCap {
		r.full = append(r.full, r.tail)
		r.tail = make([]T, 0, maxRetainedSliceCap)
	}
	r.tail = append(r.tail, ref)
}

func (r *identityReferences[T]) count() int {
	return r.resolved + len(r.full)*maxRetainedSliceCap + len(r.tail)
}

func (r *identityReferences[T]) deferred(yield func(T) bool) {
	for _, page := range r.full {
		for _, ref := range page {
			if !yield(ref) {
				return
			}
		}
	}
	for _, ref := range r.tail {
		if !yield(ref) {
			return
		}
	}
}
