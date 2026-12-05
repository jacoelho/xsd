package xmlstream

import (
	"errors"
	"strings"
	"sync"
	"testing"
)

// viabilitySeeds are well-formed documents, or documents a DOCTYPE ends as
// unsupported, that together reach every construct the reader reads. Every
// proper prefix of a seed is therefore viable: some bytes complete it.
var viabilitySeeds = []string{
	`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><r/>`,
	`<?xml version='1.0' encoding='utf8' standalone='no' ?> <r/> `,
	`<?xml version="1.0" standalone="no"?><r/>`,
	"<?xml\tversion = '1.0'\tencoding = \"UTF-8\" ?>\t<r/>",
	`<?xml version="1.0" ?><!-- c- --><?p d?>	<r xmlns="urn:d" xmlns:p="urn:p" p:a="x&amp;&#65;&#x4a;y" b='&lt;&#9;'>t&gt;&#10;&#x3B;a]b<p:c d="1"/><e:f xmlns:e='urn:e'></e:f><![CDATA[x]]]><!--y--><?q?><?q r?>u</r>	<!--z--><?e f?> `,
	`<r a = 'v' ></r >`,
	`<r>&quot;&apos;&lt;&gt;&amp;<a-b.c_d1:e2 xmlns:a-b.c_d1='u' a-b.c_d1:f='&#x10FFFF;'/></r>`,
	`<?pi?><r/>`,
	`<!DOCTYPE r><r/>`,
}

// viabilityClosers end a viable prefix: each is tried after the prefix and
// before one of the seed's resume points.
var viabilityClosers = []string{
	"", "---->", "[CDATA[]]>", "p?>", "?p?>", "!---->", "OCTYPE r>", ";", "0;", "9;", "a;", "'", "\"", "=''", "='v'", "/>", ">", "-->", "?>", "]]>",
	"'/>", "\"/>", "=''/>", "''/>", "\"\"/>", "'?>", "\"?>", " ?>", "=''?>", "?><r/>", "<r/>",
	"/></r>", "></r>", "</r>", ";</r>", "a;</r>", "0;</r>", "9;</r>", "'/></r>", "\"/></r>", "a/>",
	"a'?>", "a\"?>", "1.0'?>", "1.0\"?>", "s'?>", "s\"?>", "es'?>", "es\"?>", "o'?>", "o\"?>",
	"no'?>", "no\"?>", "tandalone='no'?>", "--->", "r>", "a>", "a=''/>", "00;", "CDATA[]]>",
}

// A byte is admissible exactly when some bytes after it complete a document,
// so a reader that judges each byte by its state in the grammar and in the
// document fails at the first byte no completion follows. Each proper prefix
// of a seed is extended by every ASCII byte; when that extension, or the
// extension followed by one or two filler bytes, has no completion, the
// reader must fail there with a syntax error and not read on into a token
// limit of filler. A completion is a closer and a resume point the reader
// accepts as a whole document, so the test holds the byte-level failure point
// to the reader's own document verdict; the corpus owns that verdict's
// conformance. A completion missing from the closers fails the test rather
// than hiding a defect.
func TestReaderFailsAtTheFirstByteNoCompletionFollows(t *testing.T) {
	t.Parallel()
	for _, seed := range viabilitySeeds {
		if !viable(seed) {
			t.Fatalf("seed %q is not accepted", seed)
		}
	}
	var checked sync.Map
	for _, seed := range viabilitySeeds {
		t.Run(seed, func(t *testing.T) {
			t.Parallel()
			oracle := newViabilityOracle(seed)
			for i := range len(seed) {
				prefix := seed[:i]
				for b := range byte(0x80) {
					extended := prefix + string(b)
					if _, seen := checked.LoadOrStore(extended, true); seen {
						continue
					}
					if b == seed[i] {
						continue
					}
					oracle.check(t, extended, i)
				}
			}
		})
	}
}

type viabilityOracle struct {
	seed string
}

func newViabilityOracle(seed string) *viabilityOracle {
	return &viabilityOracle{seed: seed}
}

// viableAt reports whether prefix, which deviates from seed at index i, has
// a completion among the closers and the seed's own continuations.
func (o *viabilityOracle) viableAt(prefix string, i int) bool {
	for _, other := range viabilitySeeds {
		if strings.HasPrefix(other, prefix) {
			return true
		}
	}
	resumes := []string{"", "<r/>", "</r>", o.seed[min(i, len(o.seed)):], o.seed[min(i+1, len(o.seed)):], o.seed[min(i+2, len(o.seed)):]}
	if gt := strings.IndexByte(o.seed[min(i, len(o.seed)):], '>'); gt >= 0 {
		resumes = append(resumes, o.seed[i+gt+1:])
	}
	for _, closer := range viabilityClosers {
		for _, resume := range resumes {
			if viable(prefix + closer + resume) {
				return true
			}
		}
	}
	return false
}

func (o *viabilityOracle) check(t *testing.T, extended string, i int) {
	t.Helper()
	filler := strings.Repeat("a", 4096)
	line, column, err := readWithTokenLimit(t, extended+filler)
	if err != nil && isSyntaxFailure(err) {
		if wantLine, wantColumn := lastBytePosition(extended); line == wantLine && column == wantColumn {
			return
		}
	}
	failAt := extended
	switch {
	case !o.viableAt(extended, i):
	case !o.viableAt(extended+"a", i):
		failAt = extended + "a"
	case !o.viableAt(extended+"aa", i):
		failAt = extended + "aa"
	default:
		return
	}
	if err == nil {
		t.Errorf("%q: reader accepted bytes no completion follows", failAt)
		return
	}
	if !isSyntaxFailure(err) {
		t.Errorf("%q: %v; want a syntax error at its last byte", failAt, err)
		return
	}
	wantLine, wantColumn := lastBytePosition(failAt)
	if line != wantLine || column != wantColumn {
		t.Errorf("%q: ErrorPos(%v) = %d:%d, want %d:%d", failAt, err, line, column, wantLine, wantColumn)
	}
}

func isSyntaxFailure(err error) bool {
	if _, ok := LimitOf(err); ok {
		return false
	}
	if _, ok := UnsupportedFeatureOf(err); ok {
		return false
	}
	return !IsInputFailure(err)
}

// lastBytePosition is the position the reader records for a failure at the
// last byte of input: a line break moves to column 0 of the next line, before
// any byte of it.
func lastBytePosition(input string) (line, column int) {
	line = 1
	for i := range len(input) {
		switch {
		case input[i] == '\r' && i+1 < len(input) && input[i+1] == '\n':
		case input[i] == '\r' || input[i] == '\n':
			line++
			column = 0
		default:
			column++
		}
	}
	return line, column
}

// viable reports whether the reader accepts input, or rejects it only as an
// unsupported feature, which ends what the reader judges, or only in Start or
// MatchEnd, which judge names' bindings and identities on complete tokens
// that another spelling of the same names would satisfy.
func viable(input string) bool {
	var reader Reader
	defer reader.Detach()
	err := reader.Reset(strings.NewReader(input), Config{})
	if err == nil {
		var tokenJudged bool
		tokenJudged, err = drainJudgingNames(&reader)
		if tokenJudged {
			return true
		}
	}
	if err == nil {
		return true
	}
	_, unsupported := UnsupportedFeatureOf(err)
	return unsupported
}

// drainJudgingNames reads reader to its end, and reports whether it failed in
// Start or MatchEnd.
func drainJudgingNames(reader *Reader) (bool, error) {
	var handles []Handle
	for {
		tok, err := reader.Next()
		if IsEOF(err) {
			return false, reader.Complete()
		}
		if err != nil {
			return false, err
		}
		switch tok.Kind {
		case KindStart:
			handle, _, err := reader.Start()
			if err != nil {
				return true, err
			}
			handles = append(handles, handle)
		case KindEnd:
			handle := handles[len(handles)-1]
			if err := reader.MatchEnd(handle); err != nil {
				return true, err
			}
			if err := reader.CommitEnd(handle); err != nil {
				return false, err
			}
			handles = handles[:len(handles)-1]
		case KindCharData, KindComment, KindPI:
		}
	}
}

// readWithTokenLimit reads input to its first failure under a 1024-byte token
// limit and returns that failure with the position the reader recorded, which
// tells a failure at a line break from one at the byte after it.
func readWithTokenLimit(t *testing.T, input string) (line, column int, err error) {
	t.Helper()
	var reader Reader
	defer reader.Detach()
	err = reader.Reset(strings.NewReader(input), Config{Limits: Limits{MaxTokenBytes: 1024}})
	if err == nil {
		err = drainReader(&reader)
	}
	if err == nil {
		return 0, 0, nil
	}
	if boundary, ok := errors.AsType[*boundaryError](err); ok && boundary.line > 0 {
		return boundary.line, boundary.column, err
	}
	line, column = reader.ErrorPos(err)
	return line, column, err
}
