// Copyright The Carnyx Authors
// SPDX-License-Identifier: Apache-2.0

// Package vectortest runs golden test vectors against an adapter and checks
// each record against spec/event.schema.json.
package vectortest

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.opentelemetry.io/collector/pdata/plog"

	"github.com/carnyx/carnyx/contract"
)

var update = flag.Bool("update", false, "rewrite golden expected.json files")

// Run calls gen for every case directory under dir (sorted by name) and
// compares contract.Canonical of its output with caseDir/expected.json.
// With -update the expected files are rewritten instead.
func Run(t *testing.T, dir string, gen func(t *testing.T, caseDir string) plog.Logs) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var cases []string
	for _, e := range entries {
		if e.IsDir() {
			cases = append(cases, e.Name())
		}
	}
	sort.Strings(cases)
	if len(cases) == 0 {
		t.Fatalf("no vector cases in %s", dir)
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			caseDir := filepath.Join(dir, name)
			got, err := contract.Canonical(gen(t, caseDir))
			if err != nil {
				t.Fatalf("canonical: %v", err)
			}
			var recs []json.RawMessage
			if err := json.Unmarshal(got, &recs); err != nil {
				t.Fatalf("canonical output: %v", err)
			}
			for i, r := range recs {
				if err := ValidateRecord(r); err != nil {
					t.Errorf("record %d fails schema: %v", i, err)
				}
			}
			path := filepath.Join(caseDir, "expected.json")
			if *update {
				if err := os.WriteFile(path, got, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read expected (run with -update to create): %v", err)
			}
			if !bytes.Equal(want, got) {
				t.Errorf("output differs from %s\n--- got ---\n%s", path, got)
			}
		})
	}
}

var (
	schemaOnce sync.Once
	schema     *jsonschema.Schema
	schemaErr  error
)

// ValidateRecord checks one canonical record against spec/event.schema.json.
func ValidateRecord(raw []byte) error {
	schemaOnce.Do(func() { schema, schemaErr = loadSchema() })
	if schemaErr != nil {
		return schemaErr
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return schema.Validate(inst)
}

func loadSchema() (*jsonschema.Schema, error) {
	root, err := repoRoot()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(filepath.Join(root, "spec", "event.schema.json"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("event.schema.json", doc); err != nil {
		return nil, err
	}
	return c.Compile("event.schema.json")
}

func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found above working directory")
		}
		dir = parent
	}
}
