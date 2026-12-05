package diagnostictext

import "strings"

// MaxAlternatives bounds displayed alternatives in a diagnostic.
const MaxAlternatives = 8

// WriteList writes at most MaxAlternatives of count items to message as a
// bracketed, comma-separated list; a last entry "..." marks the items past
// the bound. item returns the text of one item, already bounded and escaped.
func WriteList(message *strings.Builder, count int, item func(index int) string) {
	shown := min(count, MaxAlternatives)
	message.WriteByte('[')
	writeItems(message, shown, listSeparator, item)
	if shown < count {
		writeOmitted(message, shown)
	}
	message.WriteByte(']')
}

// WriteDisjunction is WriteList for at most limit items that " or " separates.
// It returns how many items it wrote.
func WriteDisjunction(message *strings.Builder, count, limit int, item func(index int) string) (shown int) {
	shown = min(count, limit)
	message.WriteByte('[')
	writeItems(message, shown, " or ", item)
	if shown < count {
		writeOmitted(message, shown)
	}
	message.WriteByte(']')
	return shown
}

// WriteTruncatedList is WriteList for items the caller already cut from a
// longer list: the last entry "..." is always present.
func WriteTruncatedList(message *strings.Builder, count int, item func(index int) string) {
	shown := min(count, MaxAlternatives)
	message.WriteByte('[')
	writeItems(message, shown, listSeparator, item)
	writeOmitted(message, shown)
	message.WriteByte(']')
}

// QuoteList is WriteList over quoted values.
func QuoteList(values []string) string {
	var list strings.Builder
	WriteList(&list, len(values), quotedItem(values))
	return list.String()
}

// QuoteTruncatedList is WriteTruncatedList over quoted values.
func QuoteTruncatedList(values []string) string {
	var list strings.Builder
	WriteTruncatedList(&list, len(values), quotedItem(values))
	return list.String()
}

const listSeparator = ", "

func quotedItem(values []string) func(index int) string {
	return func(index int) string { return Quote(values[index]) }
}

func writeItems(message *strings.Builder, shown int, separator string, item func(index int) string) {
	for i := range shown {
		if i > 0 {
			message.WriteString(separator)
		}
		message.WriteString(item(i))
	}
}

func writeOmitted(message *strings.Builder, shown int) {
	if shown > 0 {
		message.WriteString(listSeparator)
	}
	message.WriteString(Omitted)
}
