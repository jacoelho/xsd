package value

import (
	"errors"
	"testing"
)

func TestMissingPatternIsAMetadataDefectOnBothInputForms(t *testing.T) {
	t.Parallel()
	group := []*Pattern{nil}
	budget := func() *evaluationBudget {
		var account PatternAccount
		account.Reset(1 << 20)
		return &evaluationBudget{limit: 1 << 20, patternLimit: 1 << 20, total: &account}
	}
	if _, err := matchPatternGroupString(group, "a", nil, budget()); !errors.Is(err, ErrMetadata) {
		t.Errorf("string input error = %v, want ErrMetadata", err)
	}
	if _, err := matchPatternGroupBytes(group, []byte("a"), nil, budget()); !errors.Is(err, ErrMetadata) {
		t.Errorf("bytes input error = %v, want ErrMetadata", err)
	}
}
