package corpus

import (
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

const testIndex = `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","w3c/msMeta/Regex_w3c"]}`

func inventoryFS(projectCases, w3cCases string) fstest.MapFS {
	return fstest.MapFS{
		"manifest/index.json":                {Data: []byte(testIndex)},
		"manifest/project/top-level.json":    {Data: []byte(`{"cases":[` + projectCases + `]}`)},
		"manifest/w3c/msMeta/Regex_w3c.json": {Data: []byte(`{"cases":[` + w3cCases + `]}`)},
	}
}

const validProjectCase = `{"id":"project/a","expectedSource":"project",
	"schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}],"rule":{"specRef":"https://example.test/#r","clause":"r clause 1"},
		"differences":{"xerces":{"record":"I-001"},"libxml2":{"record":"limits"}}},
	"instances":[{"testName":"i","file":"corpus/i.xml","expected":"invalid","oracle":{"project":{"expected":"valid","reason":"corrected"}}}]}`

const validW3CCase = `{"id":"w3c/msMeta/Regex_w3c.xml/g","expectedSource":"w3c","schema":{"expected":"invalid","documents":[{"file":"corpus/w.xsd"}]}}`

func TestLoadInventoryConcatenatesShardsInIndexOrder(t *testing.T) {
	inv, err := LoadInventory(inventoryFS(validProjectCase, validW3CCase))
	if err != nil {
		t.Fatalf("LoadInventory() error = %v", err)
	}
	if len(inv.Cases) != 2 || inv.Cases[0].ID != "project/a" || inv.Cases[1].ID != "w3c/msMeta/Regex_w3c.xml/g" {
		t.Fatalf("cases = %+v, want project/a then the W3C case", inv.Cases)
	}
	phases := inv.Cases[0].Phases()
	if len(phases) != 2 || phases[0].Name != SchemaPhase || phases[1].Name != "i" || phases[1].Expected != ExpectedInvalid {
		t.Fatalf("Phases() = %+v, want schema then instance i", phases)
	}
	if got := phases[0].Differences[Xerces].Record; got != "I-001" {
		t.Fatalf("schema difference for xerces = %q, want I-001", got)
	}
	if got := phases[0].rule.Clause; got != "r clause 1" {
		t.Fatalf("schema rule clause = %q, want %q", got, "r clause 1")
	}
}

func TestLoadInventoryRejectsInvalidCases(t *testing.T) {
	for _, tt := range []struct {
		name, project, w3c, want string
	}{
		{name: "case in another shard", project: `{"id":"project/area/a","expectedSource":"project"}`, want: `case "project/area/a" is in shard "project/top-level", want "project/area"`},
		{name: "duplicate case", project: `{"id":"project/a","expectedSource":"project"},{"id":"project/a","expectedSource":"project"}`, want: `case "project/a" is duplicated`},
		{name: "unknown expected source", project: `{"id":"project/a","expectedSource":"vendor"}`, want: `unknown expectedSource "vendor"`},
		{name: "id outside its source", w3c: `{"id":"w3c/msMeta/Regex_w3c.xml/g","expectedSource":"project"}`, want: `is not prefixed by its expectedSource "project"`},
		{name: "unknown schema expected", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"unknown"}}`, want: `phase "schema": unknown expected value "unknown"`},
		{name: "unknown instance expected", project: `{"id":"project/a","expectedSource":"project","instances":[{"file":"corpus/i.xml","testName":"i","expected":""}]}`, want: `phase "i": unknown expected value ""`},
		{name: "duplicate instance", project: `{"id":"project/a","expectedSource":"project","instances":[{"file":"corpus/i.xml","testName":"i","expected":"valid"},{"file":"corpus/i.xml","testName":"i","expected":"invalid"}]}`, want: `duplicates instance "i"`},
		{name: "instance named schema", project: `{"id":"project/a","expectedSource":"project","instances":[{"file":"corpus/i.xml","testName":"schema","expected":"valid"}]}`, want: `instance test name "schema"`},
		{name: "unnamed instance", project: `{"id":"project/a","expectedSource":"project","instances":[{"file":"corpus/i.xml","expected":"valid"}]}`, want: `instance test name ""`},
		{name: "duplicate schema document", project: `{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/s.xsd"},{"file":"corpus/s.xsd"}]}}`, want: `duplicates schema document "corpus/s.xsd"`},
		{name: "provider oracle entry", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","oracle":{"xerces":{"expected":"valid","reason":"r"}}}}`, want: `unknown oracle key "xerces"`},
		{name: "oracle without reason", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","oracle":{"w3c":{"expected":"invalid","reason":" "}}}}`, want: `oracle "w3c" has no reason`},
		{name: "w3c oracle equal to the effective expectation", w3c: `{"id":"w3c/msMeta/Regex_w3c.xml/g","expectedSource":"w3c","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","oracle":{"w3c":{"expected":"valid","reason":"retained"}}}}`, want: `phase "schema": oracle "w3c" expectation "valid" equals the effective expectation`},
		{name: "project oracle equal to the effective expectation", project: `{"id":"project/a","expectedSource":"project","instances":[{"file":"corpus/i.xml","testName":"i","expected":"invalid","oracle":{"project":{"expected":"invalid","reason":"r"}}}]}`, want: `phase "i": oracle "project" expectation "invalid" equals the effective expectation`},
		{name: "oracle status", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","oracle":{"project":{"status":"blocked","reason":"r"}}}}`, want: `unknown object member name "status"`},
		{name: "rule without specRef", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","rule":{"clause":"c"}}}`, want: "rule has no specRef"},
		{name: "difference for unknown provider", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","differences":{"dotNet":{"record":"I-001"}}}}`, want: `difference for unknown provider "dotNet"`},
		{name: "difference with only a note", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","differences":{"dotnet":{"note":"n"}}}}`, want: `unknown object member name "note"`},
		{name: "malformed record", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","differences":{"dotnet":{"record":"I-1"}}}}`, want: `names record "I-1", want I-NNN or a row anchor`},
		{name: "malformed row anchor", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","differences":{"dotnet":{"record":"Temporal boundaries"}}}}`, want: `names record "Temporal boundaries"`},
		{name: "empty difference", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","differences":{"dotnet":{}}}}`, want: "difference for dotnet has no record"},
		{name: "schema without documents", project: `{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[]}}`, want: `case "project/a" has a schema phase without documents`},
		{name: "error code on a schema expected valid", project: `{"id":"project/a","expectedSource":"project","schema":{"documents":[{"file":"corpus/s.xsd"}],"expected":"valid","errorCode":"schema.facet"}}`, want: `phase "schema": errorCode "schema.facet" on a phase expected valid`},
		{name: "error code on an instance expected valid", project: `{"id":"project/a","expectedSource":"project","instances":[{"file":"corpus/i.xml","testName":"i","expected":"valid","errorCode":"validation.content"}]}`, want: `phase "i": errorCode "validation.content" on a phase expected valid`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadInventory(inventoryFS(tt.project, tt.w3c))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadInventory() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestLoadInventoryRejectsDeclaredFilesOutsideTheCorpus(t *testing.T) {
	kinds := []struct {
		name string
		body func(fileMember string) string
	}{
		{name: "schema document", body: func(fileMember string) string {
			return `"schema":{"expected":"valid","documents":[{` + fileMember + `"role":"principal"}]}`
		}},
		{name: "instance", body: func(fileMember string) string {
			return `"instances":[{` + fileMember + `"testName":"i","expected":"valid"}]`
		}},
		{name: "files entry", body: func(fileMember string) string {
			return `"files":[{` + fileMember + `"role":"dependency"}]`
		}},
	}
	load := func(body string) error {
		_, err := LoadInventory(inventoryFS(`{"id":"project/a","expectedSource":"project",`+body+`}`, validW3CCase))
		return err
	}
	for _, kind := range kinds {
		t.Run(kind.name, func(t *testing.T) {
			if err := load(kind.body(`"file":"corpus/a.xsd",`)); err != nil {
				t.Fatalf("LoadInventory() error = %v, want corpus/a.xsd to load", err)
			}
			for _, tt := range []struct {
				name, fileMember, file string
			}{
				{name: "absent"},
				{name: "empty", fileMember: `"file":"",`},
				{name: "parent element", fileMember: `"file":"corpus/../x.xsd",`, file: "corpus/../x.xsd"},
				{name: "leaves through a parent element", fileMember: `"file":"corpus/../../x.xsd",`, file: "corpus/../../x.xsd"},
				{name: "absolute", fileMember: `"file":"/corpus/a.xsd",`, file: "/corpus/a.xsd"},
				{name: "another directory of tests", fileMember: `"file":"manifest/index.json",`, file: "manifest/index.json"},
				{name: "directory with the corpus prefix", fileMember: `"file":"corpus-old/a.xsd",`, file: "corpus-old/a.xsd"},
				{name: "backslash separator", fileMember: `"file":"corpus\\a.xsd",`, file: `corpus\a.xsd`},
				{name: "backslash below the corpus", fileMember: `"file":"corpus/b\\a.xsd",`, file: `corpus/b\a.xsd`},
				{name: "current element", fileMember: `"file":"corpus/./a.xsd",`, file: "corpus/./a.xsd"},
				{name: "leading current element", fileMember: `"file":"./corpus/a.xsd",`, file: "./corpus/a.xsd"},
				{name: "empty element", fileMember: `"file":"corpus//a.xsd",`, file: "corpus//a.xsd"},
				{name: "the corpus directory", fileMember: `"file":"corpus",`, file: "corpus"},
				{name: "trailing slash", fileMember: `"file":"corpus/",`, file: "corpus/"},
			} {
				t.Run(tt.name, func(t *testing.T) {
					err := load(kind.body(tt.fileMember))
					if err == nil {
						t.Fatalf("LoadInventory() error = nil, want file %q rejected", tt.file)
					}
					for _, want := range []string{`case "project/a"`, strconv.Quote(tt.file)} {
						if !strings.Contains(err.Error(), want) {
							t.Errorf("LoadInventory() error = %v, want containing %s", err, want)
						}
					}
				})
			}
		})
	}
}

func TestLoadInventoryRejectsUndeclaredKeys(t *testing.T) {
	for _, tt := range []struct {
		name, index, project, at, want string
	}{
		{name: "index key", index: `{"version":"2.0","specification":"XSD 1.0","shard":["project/top-level"],"shards":["project/top-level","w3c/msMeta/Regex_w3c"]}`, project: validProjectCase, at: `manifest/index.json`, want: `unknown object member name "shard"`},
		{name: "case key", project: `{"id":"project/a","expectedSource":"project","titel":"t"}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "titel"`},
		{name: "schema key", project: `{"id":"project/a","expectedSource":"project","schema":{"expected":"invalid","errrorCode":"schema.reference","documents":[{"file":"corpus/a.xsd"}]}}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "errrorCode"`},
		{name: "instance key", project: `{"id":"project/a","expectedSource":"project","instances":[{"testName":"i","file":"corpus/i.xml","expected":"valid","rules":{"specRef":"r"}}]}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "rules"`},
		{name: "provenance key", project: `{"id":"project/a","expectedSource":"project","schema":{"expected":"invalid","documents":[{"file":"corpus/a.xsd"}],"oracle":{"project":{"expected":"valid","reason":"r","specification":"s"}}}}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "specification"`},
		{name: "difference key", project: `{"id":"project/a","expectedSource":"project","schema":{"expected":"valid","documents":[{"file":"corpus/a.xsd"}],"differences":{"xerces":{"records":"I-001"}}}}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "records"`},
		{name: "repeated key", project: `{"id":"project/a","expectedSource":"project","title":"a","title":"b"}`, at: `manifest/project/top-level.json`, want: `duplicate object member name "title"`},
		{name: "repeated key in another case", project: `{"id":"project/a","expectedSource":"project","Title":"a","title":"b"}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "Title"`},
		{name: "key in another case", project: `{"id":"project/a","expectedSource":"project","schema":{"expected":"invalid","errorcode":"schema.reference","documents":[{"file":"corpus/a.xsd"}]}}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "errorcode"`},
		{name: "key in another case beside its spelling in provenance metadata", project: `{"id":"project/a","expectedSource":"project","Title":"t","internal":{"Title":1}}`, at: `manifest/project/top-level.json case 0 "project/a"`, want: `unknown object member name "Title"`},
		{name: "index key in another case", index: `{"Version":"2.0","specification":"XSD 1.0","shards":["project/top-level","w3c/msMeta/Regex_w3c"]}`, project: validProjectCase, at: `manifest/index.json`, want: `unknown object member name "Version"`},
		{name: "data after the index", index: testIndex + `{}`, project: validProjectCase, at: `manifest/index.json`, want: `after top-level value`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fsys := inventoryFS(tt.project, validW3CCase)
			if tt.index != "" {
				fsys["manifest/index.json"] = &fstest.MapFile{Data: []byte(tt.index)}
			}
			_, err := LoadInventory(fsys)
			if err == nil || !strings.HasPrefix(err.Error(), tt.at) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadInventory() error = %v, want %s: ... %s", err, tt.at, tt.want)
			}
		})
	}
}

func TestLoadInventoryRejectsBadIndex(t *testing.T) {
	for _, tt := range []struct {
		name, index, want string
	}{
		{name: "no shards", index: `{"version":"2.0","specification":"XSD 1.0","shards":[]}`, want: "needs a version, a specification and shards"},
		{name: "repeated shard", index: `{"version":"2.0","specification":"XSD 1.0","shards":["project/top-level","project/top-level"]}`, want: `lists shard "project/top-level" twice`},
		{name: "missing shard file", index: `{"version":"2.0","specification":"XSD 1.0","shards":["project/absent"]}`, want: "manifest/project/absent.json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fsys := inventoryFS(validProjectCase, validW3CCase)
			fsys["manifest/index.json"] = &fstest.MapFile{Data: []byte(tt.index)}
			_, err := LoadInventory(fsys)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("LoadInventory() error = %v, want containing %q", err, tt.want)
			}
		})
	}
}

func TestShardName(t *testing.T) {
	for _, tt := range []struct{ id, want string }{
		{"project/name", "project/top-level"},
		{"project/datatypes/numeric/x", "project/datatypes"},
		{"xerces-j/idc/idc_1", "xerces-j"},
		{"w3c/msMeta/Regex_w3c.xml/g", "w3c/msMeta/Regex_w3c"},
		{"w3c/sunMeta/ElemDecl.testSet/g", "w3c/sunMeta/ElemDecl"},
		{"w3c/nistMeta/NISTXMLSchemaDatatypes.testSet/list-ID-length-1", "w3c/nistMeta/NISTXMLSchemaDatatypes-list"},
	} {
		got, err := shardName(tt.id)
		if err != nil || got != tt.want {
			t.Errorf("ShardName(%q) = %q, %v; want %q", tt.id, got, err, tt.want)
		}
	}
	for _, id := range []string{"project", "w3c/msMeta/Regex_w3c.xml", "vendor/a/b"} {
		if _, err := shardName(id); err == nil {
			t.Errorf("ShardName(%q) error = nil, want an error", id)
		}
	}
}
