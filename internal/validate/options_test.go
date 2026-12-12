package validate

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/jacoelho/xsd/xsderrors"
)

func TestNormalizeOptionsCopiesLimits(t *testing.T) {
	limits, err := normalizeOptions(Options{
		MaxErrors:                   1,
		MaxIdentityScopes:           2,
		MaxIdentityEntries:          3,
		MaxIdentityTupleBytes:       4,
		MaxInstanceDepth:            7,
		MaxInstanceAttributes:       8,
		MaxInstanceTextBytes:        9,
		MaxInstanceTokenBytes:       10,
		MaxInstanceBytes:            11,
		MaxInstanceValueWork:        12,
		MaxInstancePatternWork:      13,
		MaxInstanceTotalPatternWork: 14,
	})
	if err != nil {
		t.Fatalf("normalizeOptions() error = %v", err)
	}
	want := validationLimits{
		MaxErrors:                   1,
		MaxIdentityScopes:           2,
		MaxIdentityEntries:          3,
		MaxIdentityTupleBytes:       4,
		MaxInstanceDepth:            7,
		MaxInstanceAttributes:       8,
		MaxInstanceTextBytes:        9,
		MaxInstanceTokenBytes:       10,
		MaxInstanceBytes:            11,
		MaxInstanceValueWork:        12,
		MaxInstancePatternWork:      13,
		MaxInstanceTotalPatternWork: 14,
	}
	if limits != want {
		t.Fatalf("limits = %+v, want %+v", limits, want)
	}
}

func TestNormalizeOptionsCapsIdentityEntriesAt32BitIndexes(t *testing.T) {
	for _, entries := range []int{math.MaxInt32 - 1, math.MaxInt32, math.MaxInt} {
		limits, err := normalizeOptions(Options{MaxIdentityEntries: entries})
		if err != nil {
			t.Fatalf("normalizeOptions(MaxIdentityEntries: %d) error = %v", entries, err)
		}
		if want := min(entries, math.MaxInt32); limits.MaxIdentityEntries != want {
			t.Fatalf("normalizeOptions(MaxIdentityEntries: %d).MaxIdentityEntries = %d, want %d", entries, limits.MaxIdentityEntries, want)
		}
	}
}

func TestNormalizeOptionsAcceptsUnsignedValueWorkAboveMaxInt64(t *testing.T) {
	const configured = ^uint64(0)>>1 + 1
	limits, err := normalizeOptions(Options{MaxInstanceValueWork: configured})
	if err != nil {
		t.Fatalf("normalizeOptions() error = %v", err)
	}
	if limits.MaxInstanceValueWork != configured {
		t.Fatalf("MaxInstanceValueWork = %d, want %d", limits.MaxInstanceValueWork, configured)
	}
}

func TestNormalizeOptionsRejectsNegativeLimits(t *testing.T) {
	tests := []struct {
		option string
		opts   Options
	}{
		{option: "MaxErrors", opts: Options{MaxErrors: -1}},
		{option: "MaxIdentityScopes", opts: Options{MaxIdentityScopes: -2}},
		{option: "MaxIdentityEntries", opts: Options{MaxIdentityEntries: -3}},
		{option: "MaxIdentityTupleBytes", opts: Options{MaxIdentityTupleBytes: -4}},
		{option: "MaxInstanceDepth", opts: Options{MaxInstanceDepth: -5}},
		{option: "MaxInstanceAttributes", opts: Options{MaxInstanceAttributes: -6}},
		{option: "MaxInstanceTextBytes", opts: Options{MaxInstanceTextBytes: -7}},
		{option: "MaxInstanceTokenBytes", opts: Options{MaxInstanceTokenBytes: -8}},
		{option: "MaxInstanceBytes", opts: Options{MaxInstanceBytes: -9}},
	}
	for _, tt := range tests {
		t.Run(tt.option, func(t *testing.T) {
			_, err := normalizeOptions(tt.opts)
			if err == nil {
				t.Fatal("normalizeOptions() succeeded")
			}
			xerr, ok := errors.AsType[*xsderrors.Error](err)
			if !ok {
				t.Fatalf("error type = %T, want *xsderrors.Error", err)
			}
			if xerr.Code() != xsderrors.CodeValidationOption {
				t.Fatalf("code = %s, want %s", xerr.Code(), xsderrors.CodeValidationOption)
			}
			if named, _, _ := strings.Cut(xerr.Message(), " "); named != tt.option {
				t.Fatalf("message %q names option %q, want %q", xerr.Message(), named, tt.option)
			}
		})
	}
}
