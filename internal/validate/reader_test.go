package validate

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/value"
	"github.com/jacoelho/xsd/internal/xmlstream"
	"github.com/jacoelho/xsd/xsderrors"
)

type oneByteReader struct {
	s     string
	off   int
	reads int
}

func (r *oneByteReader) Read(p []byte) (int, error) {
	if r.off >= len(r.s) {
		return 0, io.EOF
	}
	p[0] = r.s[r.off]
	r.off++
	r.reads++
	return 1, nil
}

func TestParserPreflightRejectsInvalidInputs(t *testing.T) {
	tests := []struct {
		name string
		in   string
		code xsderrors.Code
	}{
		{name: "utf16 be bom", in: string([]byte{0xFE, 0xFF}) + "<root/>", code: xsderrors.CodeUnsupportedNonUTF8},
		{name: "utf16 le bom", in: string([]byte{0xFF, 0xFE}) + "<root/>", code: xsderrors.CodeUnsupportedNonUTF8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var direct xmlstream.Reader
			wantLine, wantColumn := direct.ErrorPos(direct.Reset(strings.NewReader(tt.in), xmlstream.Config{}))
			var reader xmlstream.Reader
			var doc xmlDocument[struct{}]
			diagnostic := requireDiagnostic(t, resetInstanceReader(&reader, strings.NewReader(tt.in), &doc, validationLimits{}), tt.code)
			if diagnostic.Line() != wantLine || diagnostic.Column() != wantColumn || diagnostic.Path() != "/" {
				t.Fatalf("location = %d:%d %q, want %d:%d /", diagnostic.Line(), diagnostic.Column(), diagnostic.Path(), wantLine, wantColumn)
			}
		})
	}
}

func TestParserPreflightLeavesTheXMLDeclarationToTheStream(t *testing.T) {
	for _, in := range []string{
		`<?xml version="1.0" encoding="ISO-8859-1"?><root/>`,
		`<?xml version="1.1"?><root/>`,
	} {
		var reader xmlstream.Reader
		var doc xmlDocument[struct{}]
		if err := resetInstanceReader(&reader, strings.NewReader(in), &doc, validationLimits{}); err != nil {
			t.Fatalf("resetInstanceReader(%q) = %v, want nil", in, err)
		}
	}
}

func TestParserPreflightRejectsNilReader(t *testing.T) {
	var reader xmlstream.Reader
	var doc xmlDocument[struct{}]
	diagnostic := requireDiagnostic(t, resetInstanceReader(&reader, nil, &doc, validationLimits{}), xsderrors.CodeValidationRead)
	if diagnostic.Line() != 0 || diagnostic.Column() != 0 || diagnostic.Path() != "" {
		t.Fatalf("location = %d:%d %q, want none", diagnostic.Line(), diagnostic.Column(), diagnostic.Path())
	}
}

const xmlDeclarationProbeLen = len("<?xml ")

func TestParserPreflightDoesNotReadWholeDocumentWithoutDeclaration(t *testing.T) {
	r := &oneByteReader{s: `<root>` + strings.Repeat("x", 1024)}
	var reader xmlstream.Reader
	if err := reader.Reset(r, xmlstream.Config{}); err != nil {
		t.Fatalf("Reader.Reset() error = %v", err)
	}
	if r.reads > xmlDeclarationProbeLen {
		t.Fatalf("Reader.Reset() reads = %d, want at most %d", r.reads, xmlDeclarationProbeLen)
	}
}

func TestStreamErrorClassifiesParserErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		code xsderrors.Code
	}{
		{name: "non utf8", in: `<?xml version="1.0" encoding="ISO-8859-1"?><root/>`, code: xsderrors.CodeUnsupportedNonUTF8},
		{name: "xml 11", in: `<?xml version="1.1"?><root/>`, code: xsderrors.CodeUnsupportedXMLVersion},
		{name: "dtd", in: `<!DOCTYPE root><root/>`, code: xsderrors.CodeUnsupportedDTD},
		{name: "entity", in: `<root>&missing;</root>`, code: xsderrors.CodeUnsupportedExternalEntity},
		{name: "attribute entity", in: `<root a="&missing;"/>`, code: xsderrors.CodeUnsupportedExternalEntity},
		{name: "colon entity name", in: `<root>&a:b;</root>`, code: xsderrors.CodeValidationXML},
		{name: "colon PI target", in: `<root><?a:b?></root>`, code: xsderrors.CodeValidationXML},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader xmlstream.Reader
			err := parserErr(t, &reader, tt.in)
			wantLine, wantColumn := reader.ErrorPos(err)
			var doc xmlDocument[struct{}]
			diagnostic := requireDiagnostic(t, streamError(&reader, err, &doc, validationLimits{}), tt.code)
			if diagnostic.Line() != wantLine || diagnostic.Column() != wantColumn || diagnostic.Path() != "/" {
				t.Fatalf("location = %d:%d %q, want %d:%d /", diagnostic.Line(), diagnostic.Column(), diagnostic.Path(), wantLine, wantColumn)
			}
			if tt.code == xsderrors.CodeUnsupportedXMLVersion && diagnostic.Cause() != nil {
				t.Fatalf("XML 1.1 cause = %T, want nil", diagnostic.Cause())
			}
		})
	}
}

func TestStreamDTDDiagnosticPreservesCause(t *testing.T) {
	var reader xmlstream.Reader
	streamErr := parserErr(t, &reader, "\n<!DOCTYPE root><root/>")
	var doc xmlDocument[struct{}]
	err := streamError(&reader, streamErr, &doc, validationLimits{})
	if feature, ok := xmlstream.UnsupportedFeatureOf(err); !ok || feature != xmlstream.UnsupportedDTD {
		t.Fatalf("DTD cause lost: %v", err)
	}
}

func parserErr(t *testing.T, reader *xmlstream.Reader, doc string) error {
	t.Helper()
	if err := reader.Reset(strings.NewReader(doc), xmlstream.Config{}); err != nil {
		return err
	}
	var frames []xmlstream.Handle
	for {
		tok, err := reader.Next()
		if err != nil {
			return err
		}
		switch tok.Kind {
		case xmlstream.KindStart:
			handle, _, startErr := reader.Start()
			if startErr != nil {
				return startErr
			}
			frames = append(frames, handle)
		case xmlstream.KindEnd:
			if len(frames) == 0 {
				t.Fatal("unexpected end element")
			}
			handle := frames[len(frames)-1]
			if matchErr := reader.MatchEnd(handle); matchErr != nil {
				return matchErr
			}
			if commitErr := reader.CommitEnd(handle); commitErr != nil {
				return commitErr
			}
			frames = frames[:len(frames)-1]
		case xmlstream.KindCharData, xmlstream.KindComment, xmlstream.KindPI:
			continue
		}
	}
}

func requireCode(t *testing.T, err error, want xsderrors.Code) {
	t.Helper()
	if requireDiagnostic(t, err, want) == nil {
		t.Fatal("requireDiagnostic returned nil")
	}
}

func requireDiagnostic(t *testing.T, err error, want xsderrors.Code) *xsderrors.Error {
	t.Helper()
	xerr, ok := errors.AsType[*xsderrors.Error](err)
	if !ok {
		t.Fatalf("error type = %T, want *xsderrors.Error", err)
	}
	if xerr.Code() != want {
		t.Fatalf("code = %s, want %s", xerr.Code(), want)
	}
	return xerr
}

func TestUnknownInstanceFeatureKeepsTheReaderError(t *testing.T) {
	t.Parallel()

	cause := errors.New("reader error")
	err := unsupportedInstanceFeature(xmlstream.UnsupportedFeature(255), cause)
	if xerr := requireDiagnostic(t, err, xsderrors.CodeInternalInvariant); !errors.Is(xerr, cause) {
		t.Fatalf("unsupportedInstanceFeature(unknown) = %v, want it to wrap the reader error", err)
	}
}

func TestTerminalValueErrorKeepsValueMetadataFailure(t *testing.T) {
	t.Parallel()

	err := terminalValueError(identityTestContext("", 0, 0), value.ErrMetadata, testEval())
	if xerr := requireDiagnostic(t, err, xsderrors.CodeInternalInvariant); !errors.Is(xerr, value.ErrMetadata) {
		t.Fatalf("terminalValueError(ErrMetadata) = %v, want it to wrap value.ErrMetadata", err)
	}
}

func TestStreamErrorMapsReaderMisuseToInternalInvariant(t *testing.T) {
	var reader xmlstream.Reader
	misuse := reader.Complete()
	if !xmlstream.IsMisuse(misuse) {
		t.Fatalf("Complete on an inactive reader = %v, want misuse", misuse)
	}
	var doc xmlDocument[struct{}]
	requireCode(t, streamError(&reader, misuse, &doc, validationLimits{}), xsderrors.CodeInternalInvariant)
}
