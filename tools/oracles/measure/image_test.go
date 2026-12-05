package main

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jacoelho/xsd/internal/corpus"
)

func TestBuildContextHoldsExactlyTheInputsRelativeToTheContextRoot(t *testing.T) {
	inputs := []imageInput{
		{path: "tools/oracles/Dockerfile", data: []byte("FROM scratch\n")},
		{path: "tools/oracles/libxml2/oracle.sh", data: []byte("#!/bin/sh\n")},
	}
	data, err := buildContext("tools/oracles", inputs)
	if err != nil {
		t.Fatal(err)
	}
	type entry struct {
		name string
		mode int64
		data string
	}
	var got []entry
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, entry{hdr.Name, hdr.Mode, string(body)})
	}
	want := []entry{{"Dockerfile", 0o755, "FROM scratch\n"}, {"libxml2/oracle.sh", 0o755, "#!/bin/sh\n"}}
	if !slices.Equal(got, want) {
		t.Fatalf("build context = %+v, want %+v", got, want)
	}
}

func TestProfileNamesTheImageInputsOfThisTree(t *testing.T) {
	t.Chdir(filepath.Join("..", "..", ".."))
	if _, err := os.Stat(".git"); err != nil {
		t.Skipf("the image inputs are the files git tracks, and this tree is no checkout: %v", err)
	}
	tree := os.DirFS("tests")
	inv, err := corpus.LoadInventory(tree)
	if err != nil {
		t.Fatal(err)
	}
	obs, err := corpus.LoadObservations(tree, &inv)
	if err != nil {
		t.Fatal(err)
	}
	inputs, err := readImageInputs(context.Background(), imageDir)
	if err != nil {
		t.Fatal(err)
	}

	if got := imageDigest(inputs); obs.Profile.Image != got {
		t.Fatalf("tests/%s names image inputs %s, but the tracked files under %s are %s: the rows were measured with another image, so measure every case (make oracle-measure)", corpus.ProfilePath, obs.Profile.Image, imageDir, got)
	}
}
