package valuebench

import "strings"

// rejectedBy reports whether err is the diagnostic of a value that a facet
// rejected, which states the facet with phrase, rather than a lexical failure.
func rejectedBy(err error, phrase string) bool {
	return err != nil && strings.Contains(err.Error(), phrase)
}

const (
	enumerationRejection = " is not one of "
	patternRejection     = " does not satisfy pattern groups "
)
