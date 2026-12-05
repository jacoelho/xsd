// Package main implements an xmllint-style validation CLI.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
)

type config struct {
	schema             string
	doc                string
	maxErrors          int
	maxIdentityEntries int
	maxInstanceBytes   int64
}

// The exit status classifies the run, so a script can tell a document that
// violates the schema from one that was never assessed.
const (
	statusValid = iota
	// statusInvalid: the document was assessed and violates the schema
	// (xsderrors.IsConclusiveValidation), even when closing it then failed.
	statusInvalid
	statusUsage
	// statusNotAssessed: the schema did not compile, the document could not be
	// opened or read, closing a document not found invalid failed, a limit was
	// reached, the document is not well-formed, or the result could not be
	// written.
	statusNotAssessed
)

func main() {
	code := runWithOpen(os.Args[1:], os.Stdout, os.Stderr, openDocument)
	os.Exit(code)
}

func openDocument(path string) (io.ReadCloser, error) {
	f, err := os.Open(path) //nolint:gosec // xmllint intentionally validates caller-provided document paths.
	if err != nil {
		return nil, err
	}
	return f, nil
}

func runWithOpen(args []string, stdout, stderr io.Writer, openDoc func(string) (io.ReadCloser, error)) int {
	cfg, err := parseArgs(args)
	if errors.Is(err, flag.ErrHelp) {
		if _, writeErr := io.WriteString(stdout, help()); writeErr != nil {
			return statusNotAssessed
		}
		return statusValid
	}
	if err != nil {
		return report(stderr, statusUsage, "%v\n", err)
	}
	engine, err := xsd.Compile(xsd.File(cfg.schema))
	if err != nil {
		return report(stderr, statusNotAssessed, "%s fails to compile\n%v\n", cfg.schema, err)
	}
	f, err := openDoc(cfg.doc)
	if err != nil {
		return report(stderr, statusNotAssessed, "%s could not be validated\n%v\n", cfg.doc, err)
	}
	validationErr := engine.ValidateWithOptions(f, xsd.ValidateOptions{
		MaxErrors:          cfg.maxErrors,
		MaxIdentityEntries: cfg.maxIdentityEntries,
		MaxInstanceBytes:   cfg.maxInstanceBytes,
	})
	return reportValidation(stderr, cfg.doc, validationErr, f.Close())
}

func reportValidation(stderr io.Writer, doc string, validationErr, closeErr error) int {
	if validationErr == nil && closeErr == nil {
		return statusValid
	}
	for _, diagnostic := range xsderrors.Flatten(validationErr) {
		if _, err := fmt.Fprintln(stderr, diagnostic); err != nil {
			return statusNotAssessed
		}
	}
	status, verdict := statusNotAssessed, "could not be validated"
	if xsderrors.IsConclusiveValidation(validationErr) {
		status, verdict = statusInvalid, "fails to validate"
	}
	if closeErr != nil {
		return report(stderr, status, "%s %s\n%v\n", doc, verdict, closeErr)
	}
	return report(stderr, status, "%s %s\n", doc, verdict)
}

func report(stderr io.Writer, status int, format string, args ...any) int {
	if _, err := fmt.Fprintf(stderr, format, args...); err != nil {
		return statusNotAssessed
	}
	return status
}

// newFlags declares every flag once: parseArgs reads their values into cfg and
// help prints their descriptions.
func newFlags(cfg *config) *flag.FlagSet {
	fs := flag.NewFlagSet("xmllint", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVar(&cfg.maxErrors, "max-errors", 0, "maximum validation errors to collect")
	fs.IntVar(&cfg.maxIdentityEntries, "max-identity-entries", 0, "maximum for stored identity entries, pending selector matches, and pending field values")
	fs.Int64Var(&cfg.maxInstanceBytes, "max-instance-bytes", 0, "maximum raw XML bytes to read")
	fs.StringVar(&cfg.schema, "schema", "", "schema path")
	return fs
}

func help() string {
	var text strings.Builder
	text.WriteString("Usage: xmllint --schema PATH [options] XML\n")
	fs := newFlags(new(config))
	fs.SetOutput(&text)
	fs.PrintDefaults()
	return text.String()
}

func parseArgs(args []string) (config, error) {
	var cfg config
	fs := newFlags(&cfg)
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if cfg.schema == "" {
		return cfg, errors.New("--schema is required")
	}
	if cfg.maxErrors < 0 {
		return cfg, errors.New("--max-errors cannot be negative")
	}
	if cfg.maxIdentityEntries < 0 {
		return cfg, errors.New("--max-identity-entries cannot be negative")
	}
	if cfg.maxInstanceBytes < 0 {
		return cfg, errors.New("--max-instance-bytes cannot be negative")
	}
	if fs.NArg() != 1 {
		return cfg, errors.New("one XML document path is required")
	}
	cfg.doc = fs.Arg(0)
	return cfg, nil
}
