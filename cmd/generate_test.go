package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var goldenChangelogPath = filepath.Join("testdata", "render", "changelog.golden.md")
var changelogSchemaPath = filepath.Join("..", "changelog-schema.json")

// -update rewrites the golden file instead of comparing against it:
//
//	go test ./cmd -run Golden -update
//
// Review the resulting diff: it is the exact change a reader of the
// changelog would see.
var update = flag.Bool("update", false, "rewrite golden files")

// The changelog rendered from the YAML fixtures is compared byte-for-byte
// against a committed file.
//
// The generator has one job — produce the markdown a human reads — and
// nothing pinned what that markdown looks like. This runs the real pipeline
// (folder walk, YAML parsing, scope defaulting, PR and Jira resolution,
// ordering, rendering) over entries that look like the ones in a real
// changelog folder, with GitHub stubbed from recorded responses. A change to
// the template, to ScopePriority, or to how entries are resolved shows up
// here as a reviewable diff instead of landing unnoticed.
//
// Note what the golden does NOT contain: fix-unresolvable-pr.yml. No PR can be
// resolved for it and such entries are currently dropped; see
// TestUnresolvableEntryIsDropped, which pins why.
func TestRenderGolden(t *testing.T) {
	got, _ := renderFixtures(t)

	if *update {
		if err := os.WriteFile(goldenChangelogPath, []byte(got), 0o600); err != nil {
			t.Fatalf("update golden: %v", err)
		}
		t.Logf("updated %s", goldenChangelogPath)
		return
	}

	want, err := os.ReadFile(goldenChangelogPath)
	if err != nil {
		t.Fatalf("read golden (run with -update to create it): %v", err)
	}

	if got != string(want) {
		t.Errorf("rendered changelog differs from %s "+
			"(re-run with -update if the change is expected):\n\n%s",
			goldenChangelogPath, diffText(t, string(want), got))
	}
}

// The current behavior: an entry without a resolvable PR is skipped with
// a log line rather than rendered. Changing that should change this test.
func TestUnresolvableEntryIsDropped(t *testing.T) {
	_, failures := renderFixtures(t)

	if len(failures) != 1 {
		t.Fatalf("expected 1 dropped entry, got %d: %v", len(failures), failures)
	}

	var missingPR *MissingPullRequestError
	if !errors.As(failures[0].Err, &missingPR) {
		t.Errorf("not a missing-PR drop: %v", failures[0].Err)
	}
	if !strings.HasSuffix(failures[0].FileName, "fix-unresolvable-pr.yml") {
		t.Errorf("dropped the wrong entry: %s", failures[0].FileName)
	}
}

// Every scope the schema allows must have a priority. A scope that is
// missing scores 0, sorting it ahead of everything else, and two missing
// scopes tie — which is how "Portal" and "CLI Command" behaved.
func TestEverySchemaScopeHasAPriority(t *testing.T) {
	raw, err := os.ReadFile(changelogSchemaPath)
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}

	var schema struct {
		Properties struct {
			Scope struct {
				Enum []string `json:"enum"`
			} `json:"scope"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("parse schema: %v", err)
	}
	if len(schema.Properties.Scope.Enum) == 0 {
		t.Fatal("schema declares no scopes; the test is not checking anything")
	}

	for _, scope := range schema.Properties.Scope.Enum {
		if _, ok := ScopePriority[scope]; !ok {
			t.Errorf("scope %q is allowed by changelog-schema.json but has no ScopePriority entry", scope)
		}
	}
}

// A scope with no entry in the table ranks with "Default" -- both mean the
// tool has no opinion about where the entry belongs -- and keeps its own
// header. Reading the map directly would give it 0 and put it at the top
// of the section instead.
func TestUnknownScopesRankWithDefault(t *testing.T) {
	// Both sort after every known scope, and between themselves by name --
	// so an unknown scope can land either side of "Default".
	if got, want := extractOrderedScopes(map[string][]*ChangelogEntry{
		"Observability": mockChangelogEntry("a"),
		"Core":          mockChangelogEntry("b"),
		defaultScope:    mockChangelogEntry("c"),
	}), "Core,Default,Observability"; got != want {
		t.Errorf("scope order = %q, want %q", got, want)
	}

	if got, want := extractOrderedScopes(map[string][]*ChangelogEntry{
		"Analytics":  mockChangelogEntry("a"),
		"Core":       mockChangelogEntry("b"),
		defaultScope: mockChangelogEntry("c"),
	}), "Core,Analytics,Default"; got != want {
		t.Errorf("scope order = %q, want %q", got, want)
	}
}

// Several unknown scopes share one priority, and the scope list comes from
// map iteration, so only an explicit tiebreak keeps them predictable.
func TestSeveralUnknownScopesAreOrderedDeterministically(t *testing.T) {
	first := ""
	for i := 0; i < 50; i++ {
		got := extractOrderedScopes(map[string][]*ChangelogEntry{
			"Core":          mockChangelogEntry("a"),
			"Observability": mockChangelogEntry("b"),
			"Telemetry":     mockChangelogEntry("c"),
			"Wasm":          mockChangelogEntry("d"),
		})

		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("unknown scopes are not ordered deterministically:\n %q\n %q", first, got)
		}
	}

	want := "Core,Observability,Telemetry,Wasm"
	if first != want {
		t.Errorf("scope order = %q, want %q (known first, then unknown by name)", first, want)
	}
}

// Scope order must come from ScopePriority alone. Go randomises map
// iteration, so without distinct priorities this is decided per run — and a
// golden test would flake rather than fail honestly.
func TestScopeOrderIsDeterministic(t *testing.T) {
	first := ""
	for i := 0; i < 50; i++ {
		got := extractOrderedScopes(map[string][]*ChangelogEntry{
			"Clustering":    mockChangelogEntry("a"),
			"Core":          mockChangelogEntry("b"),
			defaultScope:    mockChangelogEntry("c"),
			"PDK":           mockChangelogEntry("d"),
			"Plugin":        mockChangelogEntry("e"),
			"Admin API":     mockChangelogEntry("f"),
			"Configuration": mockChangelogEntry("g"),
			"Performance":   mockChangelogEntry("h"),
			// Both of these used to score 0 and tie with each other.
			"Portal":      mockChangelogEntry("i"),
			"CLI Command": mockChangelogEntry("j"),
		})

		if i == 0 {
			first = got
			continue
		}
		if got != first {
			t.Fatalf("scope order is not deterministic:\n %q\n %q", first, got)
		}
	}

	want := "Performance,Configuration,Core,PDK,Plugin,Admin API,Clustering,Portal,CLI Command,Default"
	if first != want {
		t.Errorf("scope order =\n %q\nwant\n %q", first, want)
	}
}
