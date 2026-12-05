// Package format writes XML documents consistently indented for the
// repository's tools: the WASM adapter is its caller, and the root package
// exposes none of it. It owns the layout and the formatter's input, token,
// node, depth and output bounds. internal/xmlstream owns XML syntax,
// well-formedness and namespace admission, and a failure the reader reports
// keeps the reader's text.
package format

import (
	"errors"
	"fmt"
	"io"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

// Options sets the limit a caller of XML chooses.
type Options struct {
	// MaxOutputBytes limits the bytes written to w. Zero uses the default
	// limit of 64 MiB.
	MaxOutputBytes int64
}

// XML writes the XML document input to w, consistently indented, within the
// limits opts sets. It reads the whole document before it writes, so
// malformed input writes nothing. An element whose start tag says
// xml:space="preserve" is written with no whitespace added to or removed from
// its content, whatever xml:space its descendants say. A nil result means the
// complete document was written; on a writer failure or the output limit, w
// may hold partial output. A writer failure is returned as the writer
// returned it, or as [io.ErrShortWrite] for an incomplete write. The text of
// any other failure is the whole report: it has no classification and no
// input position.
func XML(w io.Writer, input string, opts Options) error {
	if opts.MaxOutputBytes < 0 {
		return errors.New("MaxOutputBytes cannot be negative")
	}
	within := defaultLimits()
	if opts.MaxOutputBytes != 0 {
		within.outputBytes = opts.MaxOutputBytes
	}
	return formatWithin(w, input, within)
}

func formatWithin(w io.Writer, input string, within limits) error {
	tape, err := analyze(input, within)
	if err != nil {
		return err
	}
	f := xmlFormatter{
		w:     newMaxBytesWriter(w, within.outputBytes),
		input: input,
		tape:  tape,
	}
	return f.format()
}

// limits are the bounds of one formatting, each positive.
type limits struct {
	depth       int
	nodes       int
	inputBytes  int64
	outputBytes int64
	tokenBytes  int64
}

func defaultLimits() limits {
	return limits{
		depth:       maxFormatDepth,
		nodes:       defaultMaxFormatNodes,
		inputBytes:  defaultMaxFormatInputBytes,
		outputBytes: defaultMaxFormatOutputBytes,
		tokenBytes:  defaultMaxFormatTokenBytes,
	}
}

const (
	maxFormatDepth              = 4096
	defaultMaxFormatNodes       = 1_000_000
	defaultMaxFormatInputBytes  = int64(64 << 20)
	defaultMaxFormatOutputBytes = int64(64 << 20)
	defaultMaxFormatTokenBytes  = int64(4 << 20)
)

// readerError is the one mapping of xmlstream reader failures, on both the
// Reset and token paths.
func readerError(err error, within limits) error {
	if xmlstream.IsMisuse(err) {
		return fmt.Errorf("xml reader lifecycle misuse: %w", err)
	}
	if limit, ok := xmlstream.LimitOf(err); ok {
		return formatReaderLimitErr(limit, err, within)
	}
	return err
}

// formatReaderLimitErr names the formatter option behind every reader limit.
// The formatter configures no attribute limit, so LimitAttrs is an invariant
// violation.
func formatReaderLimitErr(limit xmlstream.Limit, err error, within limits) error {
	var option string
	var configured int64
	switch limit {
	case xmlstream.LimitInputBytes:
		option, configured = "MaxInputBytes", within.inputBytes
	case xmlstream.LimitTokenBytes:
		option, configured = "MaxTokenBytes", within.tokenBytes
	case xmlstream.LimitDepth:
		option, configured = "MaxDepth", int64(within.depth)
	case xmlstream.LimitAttrs:
		return fmt.Errorf("format reader has no attribute limit: %w", err)
	}
	return fmt.Errorf("%s=%d exceeded: %w", option, configured, err)
}
