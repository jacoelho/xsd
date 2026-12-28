package diagnostictext

import "strings"

// MaxAlternatives bounds displayed alternatives in a diagnostic.
const MaxAlternatives = 8

// WriteList writes a bracketed list of bounded, escaped items. more reports
// items omitted by the producer, even when it supplied fewer than MaxAlternatives.
func WriteList(message *strings.Builder, count int, more bool, item func(index int) string) {
	writeItems(message, count, MaxAlternatives, listSeparator, more, item)
}

// WriteDisjunction writes up to limit alternatives separated by " or "
// and returns how many it showed.
func WriteDisjunction(message *strings.Builder, count, limit int, item func(index int) string) int {
	return writeItems(message, count, limit, " or ", false, item)
}

// QuoteList is WriteList over quoted values.
func QuoteList(values []string, more bool) string {
	var list strings.Builder
	WriteList(&list, len(values), more, func(index int) string { return Quote(values[index]) })
	return list.String()
}

const listSeparator = ", "

func writeItems(message *strings.Builder, count, limit int, separator string, more bool, item func(index int) string) int {
	shown := min(count, limit)
	omitted := more || shown < count
	message.WriteByte('[')
	for i := range shown {
		if i > 0 {
			message.WriteString(separator)
		}
		message.WriteString(item(i))
	}
	if omitted {
		if shown > 0 {
			message.WriteString(listSeparator)
		}
		message.WriteString(Omitted)
	}
	message.WriteByte(']')
	return shown
}
