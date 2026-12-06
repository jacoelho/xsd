package validate

import (
	"encoding/xml"

	"github.com/jacoelho/xsd/internal/diagnostictext"
)

// maxDiagnosticPathBytes is an upper bound on every rendered instance path.
// One escaped value renders to at most diagnostictext.MaxEscapedValueBytes
// (515) bytes, so an expanded segment ("/{" namespace "}" local) is at most
// 3+2*515 = 1033 bytes, under half the budget: the first and last segments
// always fit.
const maxDiagnosticPathBytes = 4096

const diagnosticPathElision = "/..."

type xmlPathSegment struct {
	name xml.Name
	mode xmlPathMode
}

func appendDiagnosticPathSegment(buf []byte, segment xmlPathSegment) []byte {
	buf = append(buf, '/')
	switch segment.mode {
	case xmlPathExpanded:
		buf = append(buf, '{')
		buf = diagnostictext.AppendEscaped(buf, segment.name.Space)
		buf = append(buf, '}')
	case xmlPathLexical:
	case xmlPathInvalid:
		panic("XML path mode is invalid")
	default:
		panic("XML path mode is unknown")
	}
	return diagnostictext.AppendEscaped(buf, segment.name.Local)
}

// maxDiagnosticPathSegmentBytes bounds one rendered segment; see
// maxDiagnosticPathBytes.
const maxDiagnosticPathSegmentBytes = 3 + 2*diagnostictext.MaxEscapedValueBytes

// renderDiagnosticPath renders count segments, read through segmentAt, as a
// display path. Names are bounded and escaped by diagnostictext. A path over
// maxDiagnosticPathBytes has its middle elided. Segments are read by index and
// rendering stops once the budget is exceeded, so the work and the scratch
// memory are bounded by the budget, not by the depth.
func renderDiagnosticPath(count int, segmentAt func(int) xmlPathSegment) string {
	if count == 0 {
		return "/"
	}
	// The loop exits after the first segment that crosses the budget, so this
	// buffer never grows.
	var stack [maxDiagnosticPathBytes + maxDiagnosticPathSegmentBytes]byte
	buf := stack[:0]
	prefix, prefixBytes := 0, 0
	for i := range count {
		buf = appendDiagnosticPathSegment(buf, segmentAt(i))
		if len(buf) > maxDiagnosticPathBytes {
			return elideDiagnosticPath(count, segmentAt, buf[:prefixBytes], prefix)
		}
		if len(buf) <= maxDiagnosticPathBytes/2 {
			prefix, prefixBytes = i+1, len(buf)
		}
	}
	return string(buf)
}

// elideDiagnosticPath writes head, the longest whole-segment prefix within half
// the budget covering the first prefix segments, then "/...", then the longest
// whole-segment suffix that fits the rest.
func elideDiagnosticPath(count int, segmentAt func(int) xmlPathSegment, head []byte, prefix int) string {
	remainder := maxDiagnosticPathBytes - len(head) - len(diagnosticPathElision)
	var scratch [maxDiagnosticPathSegmentBytes]byte
	suffix, suffixBytes := count, 0
	for suffix > prefix {
		segment := appendDiagnosticPathSegment(scratch[:0], segmentAt(suffix-1))
		if suffixBytes+len(segment) > remainder {
			break
		}
		suffixBytes += len(segment)
		suffix--
	}
	out := make([]byte, 0, len(head)+len(diagnosticPathElision)+suffixBytes)
	out = append(out, head...)
	out = append(out, diagnosticPathElision...)
	for i := suffix; i < count; i++ {
		out = appendDiagnosticPathSegment(out, segmentAt(i))
	}
	return string(out)
}
