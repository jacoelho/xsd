package xmlstream

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"unsafe"
)

func isLimit(err error, want Limit) bool {
	got, ok := LimitOf(err)
	return ok && got == want
}

func TestLimitClassification(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		limit  Limit
		atMax  Limits
		over   Limits
		line   int
		column int
	}{
		{name: "input bytes", input: `<a>xx</a>`, limit: LimitInputBytes, atMax: Limits{MaxInputBytes: 9}, over: Limits{MaxInputBytes: 8}},
		{name: "token bytes", input: `<a>xxxx</a>`, limit: LimitTokenBytes, atMax: Limits{MaxTokenBytes: 4}, over: Limits{MaxTokenBytes: 3}},
		{name: "attributes", input: `<a b="1" c="2"/>`, limit: LimitAttrs, atMax: Limits{MaxAttrs: 2}, over: Limits{MaxAttrs: 1}},
		{name: "depth", input: `<a><b><c/></b></a>`, limit: LimitDepth, atMax: Limits{MaxDepth: 3}, over: Limits{MaxDepth: 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(strings.NewReader(tt.input), Config{Limits: tt.atMax}); err != nil {
				t.Fatal(err)
			}
			if err := drainReader(&reader); err != nil {
				t.Fatalf("document at limit: %v", err)
			}
			if err := reader.Reset(strings.NewReader(tt.input), Config{Limits: tt.over}); err != nil {
				t.Fatal(err)
			}
			err := drainReader(&reader)
			if !isLimit(err, tt.limit) {
				t.Fatalf("LimitOf(%v) is not %v", err, tt.limit)
			}
			boundary, ok := errors.AsType[*boundaryError](err)
			if !ok || classOf(boundary) != failureLimit {
				t.Fatalf("error = %#v, want *boundaryError with failureLimit", err)
			}
			if boundary.line < 1 || boundary.column < 1 || boundary.line > 1 || boundary.column > len(tt.input)+1 {
				t.Fatalf("position = %d:%d, want within the one-line document", boundary.line, boundary.column)
			}
		})
	}
}

func TestReaderBoundsAttributeRecordsByTokenBytes(t *testing.T) {
	startTag := func(attrs int) string {
		var b strings.Builder
		b.WriteString("<a")
		for i := range attrs {
			fmt.Fprintf(&b, ` a%d="1"`, i)
		}
		b.WriteString("/>")
		return b.String()
	}
	tests := []struct {
		name     string
		attrs    int
		limits   Limits
		exceeded Limit
	}{
		{name: "at the token bound", attrs: 20, limits: Limits{MaxTokenBytes: 20 * 176}},
		{name: "above the token bound", attrs: 21, limits: Limits{MaxTokenBytes: 20 * 176}, exceeded: LimitTokenBytes},
		{name: "one byte short of the twentieth record", attrs: 20, limits: Limits{MaxTokenBytes: 20*176 - 1}, exceeded: LimitTokenBytes},
		{name: "sixteen attributes under a limit below one record", attrs: 16, limits: Limits{MaxTokenBytes: 175}},
		{name: "seventeen attributes under a limit below one record", attrs: 17, limits: Limits{MaxTokenBytes: 175}, exceeded: LimitTokenBytes},
		{name: "attribute limit below the token bound", attrs: 6, limits: Limits{MaxTokenBytes: 20 * 176, MaxAttrs: 5}, exceeded: LimitAttrs},
		{name: "attribute limit equal to the token bound", attrs: 21, limits: Limits{MaxTokenBytes: 20 * 176, MaxAttrs: 20}, exceeded: LimitAttrs},
		{name: "attribute limit above the token bound", attrs: 21, limits: Limits{MaxTokenBytes: 20 * 176, MaxAttrs: 40}, exceeded: LimitTokenBytes},
		{name: "no token limit", attrs: 5000, limits: Limits{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(strings.NewReader(startTag(tt.attrs)), Config{Limits: tt.limits}); err != nil {
				t.Fatal(err)
			}
			tok, err := reader.Next()
			if tt.exceeded == 0 {
				if err != nil {
					t.Fatalf("Next() error = %v, want the start token", err)
				}
				if got := len(tok.Start.Attr); got != tt.attrs {
					t.Fatalf("start token has %d attributes, want %d", got, tt.attrs)
				}
				return
			}
			if !isLimit(err, tt.exceeded) {
				t.Fatalf("Next() error = %v, want limit %v", err, tt.exceeded)
			}
		})
	}
}

func TestAttrRecordBytesCoversTheRecordsOfOneAttribute(t *testing.T) {
	held := unsafe.Sizeof(Attr{}) + unsafe.Sizeof(wideAttribute{})
	if attrRecordBytes < held {
		t.Fatalf("attrRecordBytes = %d, below the %d bytes of records one attribute holds", attrRecordBytes, held)
	}
}

func TestAttrRecordHoldsBothSymbolsInEightWords(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the record is ten words on a 32-bit build")
	}
	if got := unsafe.Sizeof(Attr{}); got > 64 {
		t.Fatalf("an attribute record is %d bytes, want at most 64: every reader holds one for each attribute of its widest start tag", got)
	}
}

func TestLimitAndInputFailureClassifyOnlyTheirOwnFailures(t *testing.T) {
	tests := []struct {
		name  string
		input string
		cfg   Config
		run   func(*Reader) error
	}{
		{name: "input limit", input: `<a>xx</a>`, cfg: Config{Limits: Limits{MaxInputBytes: 3}}},
		{name: "token limit", input: `<a>xxxx</a>`, cfg: Config{Limits: Limits{MaxTokenBytes: 3}}},
		{name: "attribute limit", input: `<a b="1" c="2"/>`, cfg: Config{Limits: Limits{MaxAttrs: 1}}},
		{name: "depth limit", input: `<a><b/></a>`, cfg: Config{Limits: Limits{MaxDepth: 1}}},
		{name: "malformed syntax", input: `<a><b></a>`},
		{name: "bad namespace", input: `<p:a/>`},
		{name: "unsupported dtd", input: `<!DOCTYPE a><a/>`},
		{name: "unexpected eof", input: `<a>`},
		{name: "negative limit", input: `<a/>`, cfg: Config{Limits: Limits{MaxDepth: -1}}},
		{name: "nil input", cfg: Config{}, run: func(r *Reader) error { return r.Reset(nil, Config{}) }},
		{name: "reader error", run: func(r *Reader) error {
			return drainScripted(r, scriptedRead{data: []byte(`<a>`), err: errReadFailed}, Config{})
		}},
		{name: "wrapped reader error", run: func(r *Reader) error {
			return drainScripted(r, scriptedRead{data: []byte(`<a>`), err: fmt.Errorf("transport: %w", errReadFailed)}, Config{})
		}},
		{name: "no progress", run: func(r *Reader) error {
			return drainScripted(r, scriptedRead{err: io.ErrNoProgress}, Config{})
		}},
		{name: "joined read error and input limit", run: func(r *Reader) error {
			return drainScripted(r, scriptedRead{data: []byte(`<a>xxxxx</a>`), err: errReadFailed}, Config{Limits: Limits{MaxInputBytes: 3}})
		}},
		{name: "caller contract", input: `<a/>`, run: func(r *Reader) error {
			if err := r.Reset(strings.NewReader(`<a/>`), Config{}); err != nil {
				return err
			}
			_, _, err := r.Start()
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			var err error
			if tt.run != nil {
				err = tt.run(&reader)
			} else if err = reader.Reset(strings.NewReader(tt.input), tt.cfg); err == nil {
				err = drainReader(&reader)
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			_, limited := LimitOf(err)
			wantInput := tt.name == "nil input" || tt.name == "reader error" || tt.name == "wrapped reader error" || tt.name == "no progress"
			if IsInputFailure(err) != wantInput {
				t.Fatalf("IsInputFailure = %v, want %v for %v", !wantInput, wantInput, err)
			}
			wantLimited := strings.HasSuffix(tt.name, "limit") && tt.name != "negative limit"
			if limited != wantLimited {
				t.Fatalf("LimitOf = %v, want %v for %v", limited, wantLimited, err)
			}
		})
	}
}

func TestResetRejectsNegativeLimitsAsState(t *testing.T) {
	for name, limits := range map[string]Limits{
		"input": {MaxInputBytes: -1},
		"token": {MaxTokenBytes: -1},
		"attrs": {MaxAttrs: -1},
		"depth": {MaxDepth: -1},
	} {
		t.Run(name, func(t *testing.T) {
			var reader Reader
			err := reader.Reset(strings.NewReader(`<a/>`), Config{Limits: limits})
			boundary, ok := errors.AsType[*boundaryError](err)
			if !ok || classOf(boundary) != failureMisuse {
				t.Fatalf("Reset() = %#v, want failureMisuse", err)
			}
			if _, limited := LimitOf(err); limited {
				t.Fatalf("negative limit classified as exceeded limit: %v", err)
			}
		})
	}
}

var errReadFailed = errors.New("read failed")

func drainScripted(r *Reader, read scriptedRead, cfg Config) error {
	if err := r.Reset(&scriptedReader{reads: []scriptedRead{read}}, cfg); err != nil {
		return err
	}
	return drainReader(r)
}

func TestCharacterReferenceLengthIsBoundedOnlyByTheTokenLimit(t *testing.T) {
	const zeros = 5 << 20
	input := "<r>&#" + strings.Repeat("0", zeros) + "65;</r>"
	tests := []struct {
		name     string
		limit    int64
		exceeded Limit
	}{
		{name: "limit above the reference", limit: 8 << 20},
		{name: "limit below the reference", limit: 4 << 20, exceeded: LimitTokenBytes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader Reader
			t.Cleanup(reader.Detach)
			if err := reader.Reset(strings.NewReader(input), Config{Limits: Limits{MaxTokenBytes: tt.limit}}); err != nil {
				t.Fatal(err)
			}
			_ = mustNextToken(t, &reader)
			if _, _, err := reader.Start(); err != nil {
				t.Fatal(err)
			}
			tok, err := reader.Next()
			if tt.exceeded != 0 {
				if !isLimit(err, tt.exceeded) {
					t.Fatalf("Next() error = %v, want limit %v", err, tt.exceeded)
				}
				return
			}
			if err != nil || string(tok.Data) != "A" {
				t.Fatalf("Next() = %q, %v; want the character A", tokenData(tok), err)
			}
		})
	}
}

func tokenData(tok *Token) []byte {
	if tok == nil {
		return nil
	}
	return tok.Data
}

func TestReaderDoesNotChargeDiscardedCommentPayload(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r><!--12345--></r>`), Config{Limits: Limits{MaxTokenBytes: 4}}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	frame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	end := mustNextToken(t, &reader)
	if end.Kind != KindEnd {
		t.Fatalf("token kind = %v, want end after discarded comment", end.Kind)
	}
	if err := reader.endForTest(frame); err != nil {
		t.Fatal(err)
	}
}

func TestCommentAndProcessingInstructionTextIsNotChargedToTheTokenLimit(t *testing.T) {
	const input = `<r><!--123456789--><?p 123456789?></r>`
	var reader Reader
	if err := reader.Reset(strings.NewReader(input), Config{EmitCommentPI: true, Limits: Limits{MaxTokenBytes: 8}}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	frame, _, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		kind   TokenKind
		source string
	}{{KindComment, `<!--123456789-->`}, {KindPI, `<?p 123456789?>`}} {
		tok, err := reader.Next()
		if err != nil {
			t.Fatalf("Next() error = %v, want the token of %s", err, want.source)
		}
		if got := input[tok.StartOffset:tok.EndOffset]; tok.Kind != want.kind || got != want.source {
			t.Fatalf("token = kind %v spanning %q, want kind %v spanning %q", tok.Kind, got, want.kind, want.source)
		}
	}
	if end := mustNextToken(t, &reader); end.Kind != KindEnd {
		t.Fatalf("token kind = %v, want end", end.Kind)
	}
	if err := reader.endForTest(frame); err != nil {
		t.Fatal(err)
	}
}

func TestReaderDepthAndParserLimitsAreTyped(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r><c/></r>`), Config{Limits: Limits{MaxDepth: 1}}); err != nil {
		t.Fatal(err)
	}
	_ = mustNextToken(t, &reader)
	_, element, err := reader.Start()
	if err != nil {
		t.Fatal(err)
	}
	if element.Local != "r" {
		t.Fatalf("root expanded name = %+v", element)
	}
	_ = mustNextToken(t, &reader)
	if _, _, err := reader.Start(); err == nil {
		t.Fatal("Start() accepted depth beyond limit")
	} else {
		boundaryErr, ok := errors.AsType[*boundaryError](err)
		if !ok || classOf(boundaryErr) != failureLimit || !isLimit(err, LimitDepth) {
			t.Fatalf("depth error = %T %v, want failureLimit/LimitDepth", err, err)
		}
	}
	if err := reader.Reset(strings.NewReader(`<fresh/>`), Config{}); err != nil {
		t.Fatal(err)
	}

	if err := reader.Reset(strings.NewReader(`<r a="123"/>`), Config{Limits: Limits{MaxTokenBytes: 2}}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Next(); err == nil {
		t.Fatal("Next() accepted token beyond token limit")
	} else {
		var boundaryErr *boundaryError
		if !errors.As(err, &boundaryErr) || classOf(boundaryErr) != failureLimit {
			t.Fatalf("token limit error = %T %v, want failureLimit", err, err)
		}
	}
}
