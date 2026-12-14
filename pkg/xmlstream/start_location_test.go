package xmlstream

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestReaderStartLocationUsesAdmittedNamespacesAndTokenPosition(t *testing.T) {
	for _, test := range []struct {
		name, start string
	}{
		{"prefixed", `<p:root xmlns:p="urn:root"/>`},
		{"default", `<root xmlns="urn:root"/>`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reader Reader
			if err := reader.Reset(strings.NewReader("\n  "+test.start), Config{}); err != nil {
				t.Fatal(err)
			}
			mustNextToken(t, &reader)
			mustNextToken(t, &reader)
			want := StartLocation{Name: xml.Name{Space: "urn:root", Local: "root"}, Line: 2, Column: 3}
			for range 2 {
				got, err := reader.StartLocation()
				if err != nil || got != want {
					t.Fatalf("StartLocation = %+v, %v; want %+v", got, err, want)
				}
			}
		})
	}
}

func TestReaderStartLocationRejectsUnavailableStart(t *testing.T) {
	for _, state := range []string{"before admission", "failed admission", "advance", "reset", "detach"} {
		t.Run(state, func(t *testing.T) {
			var reader Reader
			input := `<root/>`
			if state == "failed admission" {
				input = `<p:root/>`
			}
			if err := reader.Reset(strings.NewReader(input), Config{}); err != nil {
				t.Fatal(err)
			}
			switch state {
			case "failed admission":
				if _, err := reader.Next(); err == nil {
					t.Fatal("unbound prefix accepted")
				}
			case "advance":
				mustNextToken(t, &reader)
				mustNextToken(t, &reader)
			case "reset":
				mustNextToken(t, &reader)
				if err := reader.Reset(strings.NewReader(`<other/>`), Config{}); err != nil {
					t.Fatal(err)
				}
			case "detach":
				mustNextToken(t, &reader)
				reader.Detach()
			}
			_, err := reader.StartLocation()
			if !IsMisuse(err) {
				t.Fatalf("StartLocation error = %v, want misuse", err)
			}
		})
	}
}
