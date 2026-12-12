package schema

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestNameIDAllocatorsReserveAbsentSentinel(t *testing.T) {
	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatalf("newRuntimeNameTable() error = %v", err)
	}
	if names.ValidQName(noQName()) {
		t.Fatal("NameTable.ValidQName() accepted NoQName()")
	}
	if _, err := nextNameID[namespaceID](-1, errNamespaceLimit); !errors.Is(err, errNamespaceLimit) {
		t.Fatalf("next namespace ID(-1) error = %v, want ErrNamespaceLimit", err)
	}
	if _, err := nextNameID[localNameID](-1, errLocalNameLimit); !errors.Is(err, errLocalNameLimit) {
		t.Fatalf("next local-name ID(-1) error = %v, want ErrLocalNameLimit", err)
	}
	if strconv.IntSize <= 32 {
		return
	}
	for _, refused := range []uint32{nameIDLimit, invalidID} {
		if _, err := nextNameID[namespaceID](int(refused), errNamespaceLimit); !errors.Is(err, errNamespaceLimit) {
			t.Fatalf("next namespace ID(%d) error = %v, want errNamespaceLimit", refused, err)
		}
		if _, err := nextNameID[localNameID](int(refused), errLocalNameLimit); !errors.Is(err, errLocalNameLimit) {
			t.Fatalf("next local-name ID(%d) error = %v, want errLocalNameLimit", refused, err)
		}
	}
	limit := nameIDLimit
	last := int(limit) - 1
	if id, err := nextNameID[namespaceID](last, errNamespaceLimit); err != nil || int(id) != last {
		t.Fatalf("next namespace ID(%d) = %d, %v", last, id, err)
	}
	if id, err := nextNameID[localNameID](last, errLocalNameLimit); err != nil || int(id) != last {
		t.Fatalf("next local-name ID(%d) = %d, %v", last, id, err)
	}
}

func TestNameTableOwnsEmptyNamespaceIdentity(t *testing.T) {
	for _, namespaces := range [][]string{nil, {"urn:other"}, {"urn:other", ""}, {"", "urn:other", ""}} {
		names, err := newRuntimeNameTable()
		if err != nil {
			t.Fatal(err)
		}
		interner := newNameInterner(&names)
		for _, uri := range namespaces {
			if _, err := interner.InternNamespace(uri); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := interner.InternQName("", "item"); err != nil {
			t.Fatal(err)
		}
		name, ok := names.LookupQName("", "item")
		if !ok || names.Namespace(name.namespace) != "" {
			t.Fatalf("unqualified name after interning %q resolves to %q, found %v", namespaces, names.Namespace(name.namespace), ok)
		}
		if name.namespace != emptyNamespaceID {
			t.Fatalf("empty namespace ID = %d, want %d", name.namespace, emptyNamespaceID)
		}
		published := &Schema{program: schemaProgram{Names: newNameReadView(&names)}}
		if resolved, known := published.ResolveName("", "item").LookupQName(); !known || resolved != name {
			t.Fatalf("the published name view resolves the unqualified name to %+v, known %v, want %+v", resolved, known, name)
		}
		if err := names.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNameLimitBelowTheHeldNamesIncludingTheEmptyNamespaceIsAnOptionError(t *testing.T) {
	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatal(err)
	}
	held := names.NameCount()
	err = names.limitNames(held - 1)
	if xerr, ok := errors.AsType[*xsderrors.Error](err); !ok || xerr.Code() != xsderrors.CodeSchemaOption {
		t.Fatalf("a limit one name short of the %d held = %v, want %s", held, err, xsderrors.CodeSchemaOption)
	}
	if err = names.limitNames(held); err != nil {
		t.Fatalf("a limit with room for the %d held = %v, want success", held, err)
	}
}

func TestNameTableValidationRejectsMisplacedEmptyNamespace(t *testing.T) {
	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatal(err)
	}
	other := names.nsIndex[XSDNamespaceURI]
	names.namespaces[emptyNamespaceID], names.namespaces[other] = names.namespaces[other], names.namespaces[emptyNamespaceID]
	names.nsIndex[EmptyNamespaceURI], names.nsIndex[XSDNamespaceURI] = other, emptyNamespaceID
	if err := names.Validate(); err == nil {
		t.Fatal("Validate accepted an empty namespace with a nonzero ID")
	}
}

func TestNameTableLimitStopsGrowthAfterFailure(t *testing.T) {
	t.Parallel()

	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatalf("newRuntimeNameTable() error = %v", err)
	}
	if err = names.limitNames(names.NameCount() + 1); err != nil {
		t.Fatalf("limitNames() error = %v", err)
	}
	base := names.NameCount()
	interner := newNameInterner(&names)

	if _, err := interner.InternQName("urn:new", "new"); !errors.Is(err, errNameLimit) {
		t.Fatalf("InternQName() error = %v, want ErrNameLimit", err)
	}
	if got := names.NameCount(); got != base {
		t.Fatalf("name count after first failure = %d, want %d", got, base)
	}

	if _, err := interner.InternQName("urn:other", "other"); !errors.Is(err, errNameLimit) {
		t.Fatalf("second InternQName() error = %v, want ErrNameLimit", err)
	}
	if got := names.NameCount(); got != base {
		t.Fatalf("name count after second failure = %d, want %d", got, base)
	}
}

func TestNameTableValidateRejectsInconsistentIndexes(t *testing.T) {
	t.Parallel()

	newNames := func() nameTable {
		t.Helper()
		names, err := newRuntimeNameTable()
		if err != nil {
			t.Fatalf("newRuntimeNameTable() error = %v", err)
		}
		return names
	}

	missingLocal := newNames()
	delete(missingLocal.localIndex, "type")
	if err := missingLocal.Validate(); err == nil {
		t.Fatal("Validate() accepted missing local reverse map")
	}

	staleNamespace := newNames()
	staleNamespace.nsIndex[XSDNamespaceURI] = emptyNamespaceID
	if err := staleNamespace.Validate(); err == nil {
		t.Fatal("Validate() accepted stale namespace reverse map")
	}
}

func TestRuntimeNameTableIncludesRequiredSeeds(t *testing.T) {
	t.Parallel()

	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatalf("NewRuntimeNameTable() error = %v", err)
	}
	if err := names.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	for _, uri := range []string{
		EmptyNamespaceURI,
		XSDNamespaceURI,
		XSINamespaceURI,
		XMLNamespaceURI,
		XMLNSNamespaceURI,
	} {
		if _, ok := names.LookupNamespace(uri); !ok {
			t.Fatalf("runtime name table missing namespace %q", uri)
		}
	}
	for _, name := range []ExpandedName{
		{Namespace: XSINamespaceURI, Local: "type"},
		{Namespace: XSINamespaceURI, Local: "nil"},
		{Namespace: XSINamespaceURI, Local: "schemaLocation"},
		{Namespace: XSINamespaceURI, Local: "noNamespaceSchemaLocation"},
	} {
		if _, ok := names.LookupQName(name.Namespace, name.Local); !ok {
			t.Fatalf("runtime name table missing name %+v", name)
		}
	}

	delete(names.localIndex, "type")
	if err := names.Validate(); err == nil {
		t.Fatal("Validate() accepted missing required name")
	}
}

func TestInternedNamesDoNotRetainTheirSourceString(t *testing.T) {
	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatal(err)
	}
	const source = `p:row | .//urn:only-in-this-attribute/cell`
	within := func(s string) bool {
		start := uintptr(unsafe.Pointer(unsafe.StringData(source))) //nolint:gosec // Compares string backing addresses only; nothing is dereferenced.
		at := uintptr(unsafe.Pointer(unsafe.StringData(s)))         //nolint:gosec // Compares string backing addresses only; nothing is dereferenced.
		return at >= start && at < start+uintptr(len(source))
	}
	namespace := source[strings.Index(source, "urn:"):strings.LastIndex(source, "/")]
	local := source[strings.LastIndex(source, "/")+1:]
	interner := newNameInterner(&names)
	q, err := interner.InternQName(namespace, local)
	if err != nil {
		t.Fatal(err)
	}
	if gotNS, gotLocal := names.Namespace(q.namespace), names.Local(q.local); within(gotNS) || within(gotLocal) || gotNS != "urn:only-in-this-attribute" || gotLocal != "cell" {
		t.Fatalf("interned {%s}%s shares the backing array of its source string", gotNS, gotLocal)
	}
	id, err := interner.InternNamespace(source[2:5])
	if err != nil {
		t.Fatal(err)
	}
	if ns := names.Namespace(id); within(ns) || ns != "row" {
		t.Fatalf("interned namespace %q shares the backing array of its source string", ns)
	}
	if allocs := testing.AllocsPerRun(10, func() {
		if _, err := interner.InternQName(namespace, local); err != nil {
			t.Fatal(err)
		}
	}); allocs != 0 {
		t.Fatalf("interning a held name allocated %v times, want 0", allocs)
	}
}

func TestInterningDistinctShortNamesAllocatesFarFewerTimesThanThereAreNames(t *testing.T) {
	const count = 10_000
	source := make([]string, count)
	for i := range source {
		source[i] = fmt.Sprintf("name-%07d", i)
	}
	var last QName
	allocs := testing.AllocsPerRun(3, func() {
		names, err := newRuntimeNameTable()
		if err != nil {
			t.Fatal(err)
		}
		interner := newNameInterner(&names)
		for _, local := range source {
			if last, err = interner.InternQName("", local); err != nil {
				t.Fatal(err)
			}
		}
		if got := names.Local(last.local); got != source[count-1] {
			t.Fatalf("last interned local name = %q, want %q", got, source[count-1])
		}
	})
	if limit := float64(count/16 + 8); allocs > limit {
		t.Fatalf("interning %d distinct short names into a fresh table allocated %v times, want at most %v", count, allocs, limit)
	}
}

func TestNameArenaStoresAnyNameUpToAQuarterChunkWithAtMostOneAllocation(t *testing.T) {
	for length := 1; length <= nameArenaChunk/4; length++ {
		name := strings.Repeat("n", length)
		var stored string
		allocs := testing.AllocsPerRun(5, func() {
			stored = newNameArena().store(name)
		})
		if allocs > 2 {
			t.Fatalf("a fresh arena storing a %d-byte name allocated %v times, want the arena and at most one chunk", length, allocs)
		}
		if stored != name {
			t.Fatalf("stored %d-byte name = %q, want %q", length, stored, name)
		}
	}
}

func TestTheRuntimeNameSeedFitsTheFirstArenaChunk(t *testing.T) {
	t.Parallel()

	stored := make(map[string]bool)
	for _, ns := range requiredRuntimeNamespaces {
		stored[ns] = true
	}
	for _, name := range requiredRuntimeNames {
		stored[name.Namespace] = true
		stored[name.Local] = true
	}
	bytes := 0
	for name := range stored {
		bytes += len(name)
	}
	if bytes > nameArenaFirstChunk {
		t.Fatalf("the runtime name seed stores %d bytes of names, more than the first arena chunk, %d", bytes, nameArenaFirstChunk)
	}
}

// newNameTable returns a table that holds the empty namespace, with
// emptyNamespaceID, then namespaces and names, interned in order, and none of
// the runtime seeds, so a test reads the IDs of its own names.
func newNameTable(maxNames int, namespaces []string, names []ExpandedName) (nameTable, error) {
	table := nameTable{nsIndex: map[string]namespaceID{}, localIndex: map[string]localNameID{}, maxNames: maxNames}
	interner := newNameInterner(&table)
	for _, uri := range append([]string{EmptyNamespaceURI}, namespaces...) {
		if _, err := interner.InternNamespace(uri); err != nil {
			return nameTable{}, err
		}
	}
	for _, name := range names {
		if _, err := interner.InternQName(name.Namespace, name.Local); err != nil {
			return nameTable{}, err
		}
	}
	return table, nil
}

func TestPublishedNamespacesKeepTheirIDsAndRankInTextOrder(t *testing.T) {
	seeds := []string{"urn:m", "urn:z", "urn:a", "urn:mm", "http://b", "urn:c", "urn:y", "urn:b"}
	names, err := newRuntimeNameTable()
	if err != nil {
		t.Fatal(err)
	}
	interner := newNameInterner(&names)
	for _, uri := range seeds {
		if _, err := interner.InternNamespace(uri); err != nil {
			t.Fatal(err)
		}
	}
	view := newNameReadView(&names)
	ids := make([]namespaceID, 0, len(names.namespaces))
	for id, name := range names.namespaces {
		if got := view.Namespace(namespaceID(id)); got != name {
			t.Fatalf("published namespace %d = %q, want %q", id, got, name)
		}
		ids = append(ids, namespaceID(id))
	}
	if want := len(seeds) + len(requiredRuntimeNamespaces); len(ids) != want {
		t.Fatalf("the table holds %d namespaces, want the %d interned and the %d runtime seeds", len(ids), len(seeds), len(requiredRuntimeNamespaces))
	}
	for _, a := range ids {
		for _, b := range ids {
			if got, want := view.compareNamespaces(a, b), strings.Compare(names.Namespace(a), names.Namespace(b)); got != want {
				t.Fatalf("compareNamespaces(%q, %q) = %d, want %d, the order of their text", names.Namespace(a), names.Namespace(b), got, want)
			}
		}
	}
}
