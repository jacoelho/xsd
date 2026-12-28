package tests_test

import (
	"errors"
	"go/build"
	"go/importer"
	"go/token"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

// testOnlyExportAllowlist lists exported identifiers and struct fields of
// internal packages that only tests use on purpose, with the reason.
var testOnlyExportAllowlist = map[string]string{
	"github.com/jacoelho/xsd/internal/corpus.IndexPath":         "tests of the measure tool write an inventory tree and name its index file through the owner",
	"github.com/jacoelho/xsd/internal/limitsdoc.CheckDefaults":  "schema and validate tests compare the normalized defaults with the option tables",
	"github.com/jacoelho/xsd/internal/limitsdoc.Defaults":       "the tests of internal/schema, internal/validate and tests read the option tables of docs/RESOURCE_LIMITS.md through one grammar",
	"github.com/jacoelho/xsd/internal/timeratio.WithinControls": "the timing tests of internal/schema, internal/validate and internal/value bound a workload by its controls through one owner",
}

// constantBlockAllowlist lists the constants whose visibility differs on
// purpose from the other constants of their type in one declaration, with the
// reason.
var constantBlockAllowlist = map[string]string{
	"github.com/jacoelho/xsd/internal/value.varietyDiscarded": "marks a sealed type SealKeeping did not keep; no TypeSpec can carry it, so no consumer can hold or name it",
}

// testPackageConsumers names, for an internal package that exists for a test
// package, that package: its tests are production code of another package to
// the exports of the internal one, and test code to every other export.
// internal/corpus is the file layout and grammar of the conformance corpus,
// which the harness in tests reads.
var testPackageConsumers = map[string]string{
	"github.com/jacoelho/xsd/internal/corpus": "github.com/jacoelho/xsd/tests",
}

// TestInternalExportsHaveProductionUses fails when an exported package-level
// identifier of an internal package, or an exported field of a struct type
// one declares, is not part of the surface another package consumes: one only
// tests use lets tests reach past the module's real surface, and one only its
// own package uses is surface no consumer asked for.
// The consumed surface is every identifier production code of another package
// names, in the host build or the js/wasm build, or that a test of the package
// testPackageConsumers gives for its package names, and every type that the
// signature or fields of a consumed identifier mention, with the constants of
// such a type that share a declaration with a constant production code of
// another package names: a consumer that names one member of a set leaves the
// rest to a default, and a constant no consumer's set holds is its package's
// own. The types a method's signature mentions are consumed only when
// production code of another package calls it: a type that nothing else
// mentions is reported, and its fields are still checked, because another
// package can hold its values. A file of a command that testCommands lists is
// test code under any name.
//
// A method of an exported type is consumed when production code of another
// package names it, or when it satisfies an interface that code outside its
// package declares and production code uses its receiver as. An exported
// method of an unexported type or interface is checked too, because the
// unused lint counts an exported method of a used type as used whoever calls
// it. No other package can name its receiver, so production code of its own
// package consumes it by naming it, and a method only tests name fails; the
// interface rules below apply to it as to any other method. Production code
// of any package uses a type as an interface when it converts a value of the
// type to the interface: as a call argument, an assigned or declared value, a
// result, an element of a composite literal, a sent value, or by a conversion.
// The method then satisfies that interface when the interface has it and is
// declared outside the method's package; when its own package declares the
// interface, the method is consumed only if the interface's method is. A
// method also satisfies an interface that code outside its package asserts an
// interface value to, by a type assertion or a type switch, when production
// code converts the receiver type to any interface: that is how fmt reaches
// String and errors reaches Unwrap. The asserting code is production code of
// the module or a standard-library package it imports, whose function bodies
// are type-checked for this. For an exported receiver type, a use inside the
// method's package alone consumes nothing. A method of an interface is consumed when production code of
// another package calls it, or converts a type declared outside the
// interface's package to the interface.
//
// Production code of another package consumes a field when it selects the
// field, selects a promoted field or method through it, keys it in a
// composite literal, writes a literal of its struct without keys, or converts
// between its struct and another struct type, which compiles only while both
// declare the same fields. Production code of any package consumes a field
// when it hands the struct to encoding/json or encoding/xml, which read and
// set exported fields only: the static type of the argument holds the struct,
// the field is not tagged "-", and the struct has no Marshal or Unmarshal
// method of its own. A parameter that a function passes on to an encoder is
// followed through the calls of that function's package. A struct tag
// consumes nothing. A field of a struct type the consumed surface does not
// mention is not reported on its own, because no other package holds a value
// to select it from: an exported type is reported itself, and an unexported
// one is its package's own. A field of an unexported struct type that the
// consumed surface does mention, as a result, a field, an alias or a method,
// is checked like any other.
//
// A consumed field must also be read by production code of some package, its
// own included, wherever the value came from: by a selector that is not only
// stored to, by a conversion from its struct, by a comparison of its struct
// with == or !=, or by an encoder. A composite literal, an assignment, an
// increment, a range clause and a conversion to its struct only store to it,
// so a field that another package sets and nothing reads fails.
//
// The constants of one type in one parenthesised declaration, in any package
// of the module that declares the type, are all exported or all unexported,
// apart from those constantBlockAllowlist names: a consumer that can name
// only part of a set handles the rest by elimination or reaches it another
// way. A set without a type of its own, constants of another package's type
// and a member moved to its own declaration are not seen.
//
// A field that another package declares with an enumeration type of an
// internal package must be read for itself by production code: compared,
// switched on, stored elsewhere or used as a receiver. A field whose every
// read is an argument to a function or method of the type's package carries a
// value only to hand it back, and that package can answer from what it
// already holds. An enumeration type has at least two constants and no value
// that production code converts from a value that is not a constant, which
// keeps out an ID type with a few well-known IDs: its values are handles, and
// handing one back is their purpose. A value copied to a variable first is not
// followed, which can only hide a field.
//
// The fields of a struct type written inside another type are not checked. A
// type that is used as an interface only as a type argument, a map key, a
// range variable or a comparison operand, an interface asserted by a
// standard-library package the module does not import directly or by
// reflection, an interface that only the method's own package asserts, and an
// asserted interface whose signatures hold function types with different
// parameter names, are not recognised, which can only report a method, never
// hide one. A struct that reaches an encoder through
// an interface-typed variable, field or result, a type parameter or a
// function of another package, a struct assigned to an unnamed struct type
// without a conversion, and a read by a map keyed on the struct or by
// reflection other than the two encoders, are not recognised, which can only
// report a field, never hide one.
//
// No exported package-level declaration of a package of the module other than
// a command names an unexported named type of its own package, in any build
// the module supports, as unexportedSurfaceTypes reads it: another package would
// hold values of a type it cannot name and call that type's exported members.
// The members of an unexported type that no such declaration names are not
// read, since no other package reaches them, whatever their spelling.
func TestInternalExportsHaveProductionUses(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	commands := make([]string, len(testCommands))
	for i, dir := range testCommands {
		commands[i] = path.Join(module, dir)
	}
	uses := newExportUses(testPackageConsumers, commands)
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "source", nil)
	var imported, surface []string
	for _, dir := range moduleGoPackageDirs(t, root) {
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		importPath := path.Join("github.com/jacoelho/xsd", rel)
		host, err := build.Default.ImportDir(dir, 0)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		plain := uses.checkStrict(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: host.GoFiles})
		surface = append(surface, unexportedSurfaceTypes(fset, plain)...)
		underTest := uses.checkStrict(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: slices.Concat(host.GoFiles, host.TestGoFiles)})
		// An external test package sees the helpers of the package's own test
		// files (export_test.go), so it imports that variant. Packages it
		// imports still see the plain variant, so their types do not match
		// and errors are ignored; a use left unresolved can only hide a
		// test-only export, never report one, because production uses come
		// from the strict checks. A test package testPackageConsumers names
		// gives production uses, where an unresolved one would report a
		// false finding, so it is checked strictly.
		xtestImp := testVariantImporter{base: imp, path: importPath, pkg: underTest}
		xtest := packageVariant{importPath: importPath + "_test", dir: dir, files: host.XTestGoFiles}
		if slices.Contains(slices.Collect(maps.Values(testPackageConsumers)), importPath) {
			uses.checkStrict(t, fset, xtestImp, xtest)
		} else {
			uses.checkLenient(t, fset, xtestImp, xtest)
		}
		imported = append(imported, host.Imports...)
		for _, cross := range crossBuilds {
			context := build.Default
			context.GOOS, context.GOARCH = cross.goos, cross.goarch
			built, err := context.ImportDir(dir, 0)
			if err != nil || slices.Equal(built.GoFiles, host.GoFiles) {
				continue
			}
			// The source importer resolves imports for the host build, so an
			// import only another build has, such as syscall/js, does not
			// type-check; the uses it leaves resolvable still count.
			crossPkg := uses.checkLenient(t, fset, imp, packageVariant{importPath: importPath, dir: dir, files: built.GoFiles})
			surface = append(surface, unexportedSurfaceTypes(fset, crossPkg)...)
			imported = append(imported, built.Imports...)
		}
	}
	slices.Sort(imported)
	for _, importPath := range slices.Compact(imported) {
		uses.checkStandardAssertions(t, fset, imp, importPath)
	}
	for _, line := range uses.report(testOnlyExportAllowlist) {
		t.Error(line)
	}
	for _, line := range uses.reportHandedBackFields() {
		t.Error(line)
	}
	for _, line := range uses.reportMixedConstantBlocks(constantBlockAllowlist) {
		t.Error(line)
	}
	slices.Sort(surface)
	for _, line := range slices.Compact(surface) {
		t.Error(line)
	}
}

// moduleGoPackageDirs returns every directory of the module holding a Go
// package, outside the directories the go command ignores.
func moduleGoPackageDirs(t *testing.T, root string) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if p != root && goCommandIgnores(entry.Name()) {
			return filepath.SkipDir
		}
		if _, err := build.ImportDir(p, 0); err != nil {
			if _, ok := errors.AsType[*build.NoGoError](err); ok {
				return nil
			}
			return err
		}
		dirs = append(dirs, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}
