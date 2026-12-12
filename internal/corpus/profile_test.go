package corpus

import (
	"maps"
	"strings"
	"testing"
	"testing/fstest"
)

const testProfile = `{"providers":{"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"},"date":"2026-11-19","image":"sha256:0"}`

func TestFormatProfileLoadsBack(t *testing.T) {
	p := Profile{
		Providers: map[Provider]string{Xerces: "Xerces-J 2.12.2", DotNet: ".NET 10.0.14", XMLSchema: "xmlschema 4.3.2", LibXML2: "libxml2 2.9.13"},
		Date:      "2026-11-19",
		Image:     "sha256:0",
	}
	data, err := FormatProfile(p)
	if err != nil {
		t.Fatalf("FormatProfile() error = %v", err)
	}
	want := `{
  "providers": {
    "dotnet": ".NET 10.0.14",
    "libxml2": "libxml2 2.9.13",
    "xerces": "Xerces-J 2.12.2",
    "xmlschema": "xmlschema 4.3.2"
  },
  "date": "2026-11-19",
  "image": "sha256:0"
}
`
	if string(data) != want {
		t.Fatalf("FormatProfile() = %q, want %q", data, want)
	}
	fsys := observationFS("")
	fsys["oracles/profile.json"] = &fstest.MapFile{Data: data}
	inv, err := LoadInventory(fsys)
	if err != nil {
		t.Fatal(err)
	}
	obs, err := LoadObservations(fsys, &inv)
	if err != nil {
		t.Fatalf("LoadObservations() error = %v", err)
	}
	if !maps.Equal(obs.Profile.Providers, p.Providers) || obs.Profile.Date != p.Date || obs.Profile.Image != p.Image {
		t.Fatalf("loaded profile = %+v, want %+v", obs.Profile, p)
	}
}

func TestFormatProfileRejectsAProfileThatDoesNotLoad(t *testing.T) {
	if data, err := FormatProfile(Profile{Providers: map[Provider]string{Xerces: "Xerces-J 2.12.2"}, Date: "2026-11-19", Image: "sha256:0"}); err == nil || !strings.Contains(err.Error(), "has no version for dotnet") {
		t.Fatalf("FormatProfile(only xerces) = %q, %v; want the missing dotnet version", data, err)
	}
}

func TestLoadObservationsRejectsInvalidProfile(t *testing.T) {
	const versions = `"xerces":"Xerces-J 2.12.2","dotnet":".NET 10.0.14","xmlschema":"xmlschema 4.3.2","libxml2":"libxml2 2.9.13"`
	for _, tt := range []struct {
		name, profile, want string
	}{
		{name: "missing version", profile: `{"providers":{"xerces":"Xerces-J 2.12.2"},"date":"2026-11-19","image":"sha256:0"}`, want: "has no version for dotnet"},
		{name: "no date", profile: `{"providers":{` + versions + `},"image":"sha256:0"}`, want: "needs a date and an image"},
		{name: "no image", profile: `{"providers":{` + versions + `},"date":"2026-11-19","image":""}`, want: "needs a date and an image"},
		{name: "unknown provider", profile: `{"providers":{` + versions + `,"saxon":"Saxon 12"},"date":"2026-11-19","image":"sha256:0"}`, want: "lists an unknown provider"},
		{name: "misspelt key", profile: `{"providers":{` + versions + `},"date":"2026-11-19","imag":"sha256:0"}`, want: `unknown object member name "imag"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fsys := observationFS("")
			fsys["oracles/profile.json"] = &fstest.MapFile{Data: []byte(tt.profile)}
			inv, err := LoadInventory(fsys)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := LoadObservations(fsys, &inv); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadObservations() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}
