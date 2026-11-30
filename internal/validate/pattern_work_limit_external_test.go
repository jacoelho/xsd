package validate_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/internal/validate"
	"github.com/jacoelho/xsd/xsderrors"
)

func patternSchema(pattern string) string {
	return `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:element name="root"><xs:simpleType><xs:restriction base="xs:string">
    <xs:pattern value="` + pattern + `"/>
  </xs:restriction></xs:simpleType></xs:element>
</xs:schema>`
}

func compilePatternSchema(t *testing.T, pattern string) *validate.SessionPool {
	t.Helper()
	pool := validate.NewSessionPool(compileSchema(t, patternSchema(pattern)))
	return pool
}

// Each W is derived by hand from docs/RESOURCE_LIMITS.md (Pattern matching
// cost): input bytes, plus the clause named beside the row.
func TestMaxInstancePatternWorkFollowsDocumentedUnit(t *testing.T) {
	for _, test := range []struct {
		name, pattern, value string
		work                 uint64
	}{
		// Table: 1000 bytes + 1000 characters.
		{"table", "[a-z]+", strings.Repeat("a", 1_000), 2_000},
		// Table: 1000 bytes + 500 characters of two bytes each.
		{"table over two-byte characters", "[à-ÿ]+", strings.Repeat("é", 500), 1_500},
		// Table: 4 bytes + 4 characters.
		{"table for exact counts", "a{3}b", "aaab", 8},
		// 1000 bytes + one run-length atom: 4*1001+1.
		{"single run-length atom", "[a-z]{1,5000}", strings.Repeat("a", 1_000), 5_005},
		// 1001 bytes + 2 run-length atoms, literal atom included: 2*(4*1002+1).
		{"literal atom plus set", "x[a-z]{1,5000}", "x" + strings.Repeat("a", 1_000), 9_019},
		// Atom order is irrelevant.
		{"set plus literal atom", "[a-z]{1,5000}x", strings.Repeat("a", 1_000) + "x", 9_019},
		// 5001 bytes + 2 atoms of 4*5002+1, exact-count atoms charged too.
		{"run-length exact count", "a{5000}b", strings.Repeat("a", 5_000) + "b", 45_019},
		// Literal pattern: input bytes only.
		{"literal", "abc", "abc", 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			pool := compilePatternSchema(t, test.pattern)
			instance := "<root>" + test.value + "</root>"
			validateDocument := func(limit uint64) error {
				return pool.Validate(strings.NewReader(instance), validate.Options{
					MaxInstancePatternWork: limit,
					// Far above the lexical charge, so only matching can fire.
					MaxInstanceValueWork: 1 << 40,
				})
			}
			if err := validateDocument(test.work); err != nil {
				t.Fatalf("MaxInstancePatternWork=%d: %v", test.work, err)
			}
			err := validateDocument(test.work - 1)
			requireDiagnostic(t, err, xsderrors.CodeValidationLimit, "MaxInstancePatternWork="+strconv.FormatUint(test.work-1, 10))
		})
	}
}

// A many-state NFA on a maximum-size text value is stopped by the per-value
// budget, not by input length, whether its repeats compile unrolled or to
// counters. The limit sits above the input-byte charge so only NFA work can
// exhaust it. Work, not wall time, is the contract: the default budget's CPU
// cost is a measurement in docs/RESOURCE_LIMITS.md, and asserting it here
// would fail on slow or race-instrumented runners.
func TestMaxTextBytesAgainstManyStatePatternIsBoundedByPatternWork(t *testing.T) {
	value := strings.Repeat("a", 4<<20-64)
	limit := uint64(len(value)) + 1<<20
	for _, pattern := range []string{"(a|b)*a(a|b){24000}", "(a|aa){1,300}(a{1,100}){1,300}b"} {
		t.Run(pattern, func(t *testing.T) {
			pool := compilePatternSchema(t, pattern)
			err := pool.Validate(strings.NewReader("<root>"+value+"</root>"), validate.Options{
				MaxInstancePatternWork: limit,
			})
			requireDiagnostic(t, err, xsderrors.CodeValidationLimit, "MaxInstancePatternWork="+strconv.FormatUint(limit, 10))
		})
	}
}

// k elements of cost C = 2,002 (x[a-z]+ on "x" and 1,000 "a") are charged to
// one document total.
func TestMaxInstanceTotalPatternWorkSumsValues(t *testing.T) {
	const cost, k = 2_002, 4
	pool := compileRepeatedPatternSchema(t, "x[a-z]+")
	document := repeatedValues(k, "x"+strings.Repeat("a", 1_000))
	validateDocument := func(total uint64) error {
		return pool.Validate(strings.NewReader(document), validate.Options{MaxInstanceTotalPatternWork: total, MaxInstanceValueWork: 1 << 40})
	}
	if err := validateDocument(k * cost); err != nil {
		t.Fatalf("total k*C: %v", err)
	}
	err := validateDocument(k*cost - 1)
	requireDiagnostic(t, err, xsderrors.CodeValidationLimit, "MaxInstanceTotalPatternWork="+strconv.Itoa(k*cost-1))
	if strings.Contains(err.Error(), "MaxInstancePatternWork=") {
		t.Fatalf("error names the per-value option: %v", err)
	}
}

func TestMaxInstanceTotalPatternWorkCountsLiteralPatterns(t *testing.T) {
	const cost, k = 3, 4
	pool := compileRepeatedPatternSchema(t, "abc")
	document := repeatedValues(k, "abc")
	validateDocument := func(total uint64) error {
		return pool.Validate(strings.NewReader(document), validate.Options{MaxInstanceTotalPatternWork: total})
	}
	if err := validateDocument(k * cost); err != nil {
		t.Fatalf("total k*C: %v", err)
	}
	requireDiagnostic(t, validateDocument(k*cost-1), xsderrors.CodeValidationLimit, "MaxInstanceTotalPatternWork=")
}

func TestManyValuesWithinPerValueLimitPassUnderLargeTotal(t *testing.T) {
	const cost = 2_002
	pool := compileRepeatedPatternSchema(t, "x[a-z]+")
	document := repeatedValues(50, "x"+strings.Repeat("a", 1_000))
	err := pool.Validate(strings.NewReader(document), validate.Options{MaxInstancePatternWork: cost, MaxInstanceTotalPatternWork: 1 << 40, MaxInstanceValueWork: 1 << 40})
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
}

func TestMaxInstanceTotalPatternWorkSessionReuse(t *testing.T) {
	const cost, k = 2_002, 4
	pool := compileRepeatedPatternSchema(t, "x[a-z]+")
	value := "x" + strings.Repeat("a", 1_000)
	full, one := repeatedValues(k, value), repeatedValues(1, value)
	options := func(total uint64) validate.Options {
		return validate.Options{MaxInstanceTotalPatternWork: total, MaxInstanceValueWork: 1 << 40}
	}
	session, err := pool.NewSession(options(k*cost - 1))
	if err != nil {
		t.Fatal(err)
	}
	// (a) exhausts the total; (b) a small document then succeeds.
	requireDiagnostic(t, session.Validate(strings.NewReader(full)), xsderrors.CodeValidationLimit, "MaxInstanceTotalPatternWork=")
	if err = session.Validate(strings.NewReader(one)); err != nil {
		t.Fatalf("small document after exhaustion: %v", err)
	}
	// (c) per-call totals decide the first document independently of history.
	if err = pool.Validate(strings.NewReader(full), options(k*cost)); err != nil {
		t.Fatalf("larger per-call total: %v", err)
	}
	requireDiagnostic(t, pool.Validate(strings.NewReader(full), options(k*cost-1)), xsderrors.CodeValidationLimit, "MaxInstanceTotalPatternWork=")
	// (d) a document that consumes most of the total and then fails
	// mid-stream must not leak its usage into the next document.
	reuse, err := pool.NewSession(options(k * cost))
	if err != nil {
		t.Fatal(err)
	}
	truncated := strings.TrimSuffix(repeatedValues(k-1, value), "</root>") + "</wrong>"
	requireDiagnostic(t, reuse.Validate(strings.NewReader(truncated)), xsderrors.CodeValidationXML, "")
	if err = reuse.Validate(strings.NewReader(full)); err != nil {
		t.Fatalf("full document after mid-stream failure: %v", err)
	}
}

func TestMaxInstanceTotalPatternWorkIsPerDocumentAcrossGoroutines(t *testing.T) {
	t.Parallel()
	const cost, k = 2_002, 4
	pool := compileRepeatedPatternSchema(t, "x[a-z]+")
	document := repeatedValues(k, "x"+strings.Repeat("a", 1_000))
	for i := range 8 {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			err := pool.Validate(strings.NewReader(document), validate.Options{MaxInstanceTotalPatternWork: k * cost, MaxInstanceValueWork: 1 << 40})
			if err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
		})
	}
}

func compileRepeatedPatternSchema(t *testing.T, pattern string) *validate.SessionPool {
	t.Helper()
	pool := validate.NewSessionPool(compileSchema(t, `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <xs:simpleType name="T"><xs:restriction base="xs:string"><xs:pattern value="`+pattern+`"/></xs:restriction></xs:simpleType>
  <xs:element name="root"><xs:complexType><xs:sequence>
    <xs:element name="v" type="T" maxOccurs="unbounded"/>
  </xs:sequence></xs:complexType></xs:element>
</xs:schema>`))
	return pool
}

func repeatedValues(n int, value string) string {
	return "<root>" + strings.Repeat("<v>"+value+"</v>", n) + "</root>"
}

func TestPatternWorkLimitIndependentOfSessionHistory(t *testing.T) {
	pool := compilePatternSchema(t, "(a|ab){1,60}x")
	instance := "<root>" + strings.Repeat("a", 30) + "x</root>"
	newSession := func(limit uint64) *validate.Session {
		s, err := pool.NewSession(validate.Options{MaxInstancePatternWork: limit, MaxInstanceValueWork: 1 << 40})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	validateDocument := func(s *validate.Session) error { return s.Validate(strings.NewReader(instance)) }
	// minimal returns the smallest passing limit; with warm, the probe is the
	// second run on a session that already ran the document once.
	minimal := func(warm bool) uint64 {
		lo, hi := uint64(1), uint64(1<<30)
		for lo < hi {
			mid := lo + (hi-lo)/2
			s := newSession(mid)
			if warm {
				_ = validateDocument(s) //nolint:errcheck // Only warms the session.
			}
			if validateDocument(s) == nil {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		return lo
	}
	cold, warm := minimal(false), minimal(true)
	if cold != warm {
		t.Fatalf("minimal MaxInstancePatternWork: cold %d, warm %d", cold, warm)
	}
	below := newSession(cold - 1)
	at := newSession(cold)
	for range 2 {
		requireDiagnostic(t, validateDocument(below), xsderrors.CodeValidationLimit, "MaxInstancePatternWork=")
		if err := validateDocument(at); err != nil {
			t.Fatalf("at limit %d: %v", cold, err)
		}
	}
}
