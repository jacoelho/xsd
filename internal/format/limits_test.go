package format

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/xmlstream"
)

func TestFormatLimitsNodes(t *testing.T) {
	t.Parallel()
	const input = `<?p?><r><!--c-->x<a/></r>`
	t.Run("at limit", func(t *testing.T) {
		t.Parallel()
		var out strings.Builder
		if err := formatWithin(&out, input, limitsWith(func(l *limits) { l.nodes = 5 })); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), "<?p?>\n<r><!--c-->x<a></a></r>"; got != want {
			t.Fatalf("formatted XML = %q, want %q", got, want)
		}
	})
	t.Run("one below", func(t *testing.T) {
		t.Parallel()
		var out strings.Builder
		err := formatWithin(&out, input, limitsWith(func(l *limits) { l.nodes = 4 }))
		if want := "XML node limit 4 exceeded"; err == nil || err.Error() != want {
			t.Fatalf("error = %v, want %q", err, want)
		}
		if out.Len() != 0 {
			t.Fatalf("wrote %q before admitting the complete tape", out.String())
		}
	})
}

func TestFormatAllowsATokenAtTheTokenLimit(t *testing.T) {
	var out strings.Builder
	err := formatWithin(&out, `<r>abcde</r>`, limitsWith(func(l *limits) { l.tokenBytes = 5 }))
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != "<r>abcde</r>" {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatAllowsInputAtTheInputLimit(t *testing.T) {
	var out strings.Builder
	input := `<r/>`
	err := formatWithin(&out, input, limitsWith(func(l *limits) { l.inputBytes = int64(len(input)) }))
	if err != nil {
		t.Fatalf("XML() error = %v", err)
	}
	if out.String() != "<r></r>" {
		t.Fatalf("XML() = %q", out.String())
	}
}

func TestFormatRejectsInputBytesAfterSniff(t *testing.T) {
	var out strings.Builder
	input := `<r/>`
	err := formatWithin(&out, input+"X", limitsWith(func(l *limits) { l.inputBytes = int64(len(input)) }))
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if limit, ok := xmlstream.LimitOf(err); !ok || limit != xmlstream.LimitInputBytes {
		t.Fatalf("XML() error = %v, want input limit", err)
	}
}

func TestFormatBoundsTheAttributesOfOneStartTagByTheTokenLimit(t *testing.T) {
	var out strings.Builder
	input := "<a" + strings.Repeat(` x=""`, 100_000) + "/>"
	err := XML(&out, input, Options{})
	if limit, ok := xmlstream.LimitOf(err); !ok || limit != xmlstream.LimitTokenBytes {
		t.Fatalf("XML() error = %v, want the token limit", err)
	}
	if !strings.Contains(err.Error(), "MaxTokenBytes") {
		t.Fatalf("XML() error = %v, want it to name MaxTokenBytes", err)
	}
}

func TestFormatReaderLimitsNameOptions(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		limits limits
		option string
	}{
		{name: "depth", input: `<a><b><c/></b></a>`, limits: limitsWith(func(l *limits) { l.depth = 2 }), option: "MaxDepth=2 exceeded"},
		{name: "input", input: `<a>xx</a>`, limits: limitsWith(func(l *limits) { l.inputBytes = 4 }), option: "MaxInputBytes=4 exceeded"},
		{name: "token", input: `<a>` + strings.Repeat("x", 17) + `</a>`, limits: limitsWith(func(l *limits) { l.tokenBytes = 16 }), option: "MaxTokenBytes=16 exceeded"},
		{name: "token default", input: `<a>` + strings.Repeat("x", int(maxFormatTokenBytes)+1) + `</a>`, limits: defaultLimits(), option: "MaxTokenBytes=" + strconv.FormatInt(maxFormatTokenBytes, 10) + " exceeded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := formatWithin(io.Discard, tt.input, tt.limits)
			if err == nil || !strings.Contains(err.Error(), tt.option) {
				t.Fatalf("error %q does not name %s", err, tt.option)
			}
		})
	}
}

func TestFormatXMLRejectsExcessiveDepth(t *testing.T) {
	var input strings.Builder
	for range maxFormatDepth + 1 {
		input.WriteString("<a>")
	}
	for range maxFormatDepth + 1 {
		input.WriteString("</a>")
	}

	var out strings.Builder
	err := XML(&out, input.String(), Options{})
	if err == nil {
		t.Fatal("XML() succeeded")
	}
	if !strings.Contains(err.Error(), "MaxDepth") {
		t.Fatalf("XML() error = %v", err)
	}
}

func TestFormatReportsAnAttributeLimitAsItsOwnDefectAndKeepsTheReaderError(t *testing.T) {
	t.Parallel()

	cause := errors.New("reader error")
	err := formatReaderLimitErr(xmlstream.LimitAttrs, cause, defaultLimits())
	if err == nil || err.Error() != "format reader has no attribute limit: reader error" || !errors.Is(err, cause) {
		t.Errorf("error = %v, want the missing attribute limit named and the reader error wrapped", err)
	}
}

func limitsWith(set func(*limits)) limits {
	within := defaultLimits()
	set(&within)
	return within
}
