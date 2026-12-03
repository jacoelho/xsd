package lex

import "testing"

var xmlWhitespaceSink string

func BenchmarkXMLWhitespaceNormalizeReplaceASCII(b *testing.B) {
	in := "alpha\tbeta\ngamma\rdelta alpha\tbeta\ngamma\rdelta"
	for b.Loop() {
		xmlWhitespaceSink = ReplaceXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeCollapseASCII(b *testing.B) {
	in := " \talpha  beta\ngamma\r delta \t alpha  beta\ngamma\r delta "
	for b.Loop() {
		xmlWhitespaceSink = CollapseXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeReplaceNoop(b *testing.B) {
	in := "alpha beta gamma delta"
	for b.Loop() {
		xmlWhitespaceSink = ReplaceXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeCollapseNoop(b *testing.B) {
	in := "alpha beta gamma delta"
	for b.Loop() {
		xmlWhitespaceSink = CollapseXMLWhitespace(in)
	}
}

func BenchmarkXMLWhitespaceNormalizeReplaceUnicode(b *testing.B) {
	in := "alpha\tβeta\ngamma\rδelta alpha\tβeta\ngamma\rδelta"
	for b.Loop() {
		xmlWhitespaceSink = ReplaceXMLWhitespace(in)
	}
}

var nameBytesSink bool

func BenchmarkNameBytes(b *testing.B) {
	for _, bench := range []struct {
		name  string
		input string
		valid func([]byte) bool
	}{
		{name: "NCNameASCII", input: "purchaseOrder-2026.07", valid: IsNCNameBytes},
		{name: "NCNameShortASCII", input: "id", valid: IsNCNameBytes},
		{name: "XMLNameASCIIColon", input: "po:purchaseOrder-2026", valid: IsXMLNameBytes},
		{name: "NCNameNonASCII", input: "commande-été-2026", valid: IsNCNameBytes},
	} {
		b.Run(bench.name, func(b *testing.B) {
			input := []byte(bench.input)
			for b.Loop() {
				nameBytesSink = bench.valid(input)
			}
		})
	}
}

var qnameSink QName

func BenchmarkSplitQName(b *testing.B) {
	for _, input := range []string{"purchaseOrder", "po:purchaseOrder"} {
		b.Run(input, func(b *testing.B) {
			for b.Loop() {
				qnameSink, nameBytesSink = SplitQName(input)
			}
		})
	}
}
