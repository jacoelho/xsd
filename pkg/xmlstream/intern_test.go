package xmlstream

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func TestReaderInternBytesReusesShortValues(t *testing.T) {
	var reader Reader
	raw := []byte("value")
	if got := reader.InternBytes(raw); got != "value" {
		t.Fatalf("InternBytes() = %q, want value", got)
	}
	var got string
	if allocs := testing.AllocsPerRun(100, func() {
		got = reader.InternBytes(raw)
	}); allocs != 0 {
		t.Fatalf("InternBytes() allocations = %v, want 0 after warmup", allocs)
	}
	if got != "value" {
		t.Fatalf("InternBytes() after warmup = %q, want value", got)
	}
	if err := reader.Reset(strings.NewReader(`<r/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	if got := reader.InternBytes(raw); got != "value" {
		t.Fatalf("InternBytes() after Reset = %q, want value", got)
	}
}

func TestReaderInternBytesOwnsInput(t *testing.T) {
	var reader Reader
	raw := []byte("owned")
	retained := reader.InternBytes(raw)
	raw[0] = 'x'
	if retained != "owned" {
		t.Fatalf("retained spelling after input mutation = %q, want owned", retained)
	}
	if got := reader.InternBytes([]byte("owned")); got != "owned" {
		t.Fatalf("InternBytes() after input mutation = %q, want owned", got)
	}
}

func TestReaderInternBytesRotatingVocabulary(t *testing.T) {
	var reader Reader
	spellings := make([][]byte, 10)
	for i := range spellings {
		spellings[i] = []byte("spelling-" + strconv.Itoa(i))
		if got := reader.InternBytes(spellings[i]); got != string(spellings[i]) {
			t.Fatalf("InternBytes(%q) = %q", spellings[i], got)
		}
	}

	var got string
	allocs := testing.AllocsPerRun(100, func() {
		for _, spelling := range spellings {
			got = reader.InternBytes(spelling)
		}
	})
	if allocs != 0 {
		t.Fatalf("warmed map lookup allocations = %v, want 0", allocs)
	}
	if got != "spelling-9" {
		t.Fatalf("warmed rotating lookup = %q, want spelling-9", got)
	}
}

func TestReaderInternBytesReturnsEachSpellingAcrossWideVocabulary(t *testing.T) {
	var spellings []string
	for _, length := range []int{1, 3, 4, 7, 8, 9, 63, 64, 65, 200, maxByteStringCacheLen, maxByteStringCacheLen + 1} {
		for i := range 40 {
			b := bytes.Repeat([]byte{'n'}, length)
			b[length/2] = byte('A' + i%26)
			if length > 1 {
				b[0] = byte('a' + i/26)
			}
			spellings = append(spellings, string(b))
		}
	}
	var reader Reader
	for round := range 3 {
		for _, spelling := range spellings {
			if got := reader.InternBytes([]byte(spelling)); got != spelling {
				t.Fatalf("round %d: InternBytes(%q) = %q", round, spelling, got)
			}
		}
	}
}

func TestReaderInternBytesOwnershipSurvivesResetAndDetach(t *testing.T) {
	var reader Reader
	if err := reader.Reset(strings.NewReader(`<r/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	raw := []byte("stable")
	retained := reader.InternBytes(raw)
	raw[0] = 'x'
	if err := reader.Reset(strings.NewReader(`<r/>`), Config{}); err != nil {
		t.Fatal(err)
	}
	if got := reader.InternBytes([]byte("stable")); got != "stable" {
		t.Fatalf("InternBytes() after Reset = %q, want stable", got)
	}

	reader.Detach()
	if retained != "stable" {
		t.Fatalf("retained spelling after Reset and Detach = %q, want stable", retained)
	}
	if got := reader.InternBytes([]byte("stable")); got != "stable" {
		t.Fatalf("InternBytes() after Detach = %q, want stable", got)
	}
}
