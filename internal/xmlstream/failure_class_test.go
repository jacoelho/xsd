package xmlstream

// failureClass is the class the exported predicates give a reader failure.
type failureClass uint8

const (
	failureDocument failureClass = iota
	failureInput
	failureLimit
	failureUnsupported
	failureMisuse
)

func classOf(err error) failureClass {
	if IsMisuse(err) {
		return failureMisuse
	}
	if _, ok := UnsupportedFeatureOf(err); ok {
		return failureUnsupported
	}
	if _, ok := LimitOf(err); ok {
		return failureLimit
	}
	if IsInputFailure(err) {
		return failureInput
	}
	return failureDocument
}
