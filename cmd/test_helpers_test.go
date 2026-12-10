package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/google/go-github/v93/github"
)

const (
	fixtureOwner = "Kong"
	fixtureRepo  = "kong"
)

type fixtureUmbrella struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// fixturePR is the canned GitHub response for one changelog entry, read from
// testdata/fixtures/pulls.json. A nil entry means the commit resolves to no
// pull request at all.
type fixturePR struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Merged bool   `json:"merged"`
	// ViaCommitMessage serves no PR for the commit, so resolution has to
	// fall back to the "(#NNNN)" reference in CommitSubject.
	ViaCommitMessage bool   `json:"viaCommitMessage"`
	CommitSubject    string `json:"commitSubject"`
	// UmbrellaPRs are merged PRs returned before the real one, as GitHub
	// returns every PR whose branch contains the commit, oldest first.
	UmbrellaPRs []fixtureUmbrella `json:"umbrellaPRs"`
}

func runGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, gitStderr(err))
	}
	return strings.TrimSpace(string(out))
}

// gitStderr returns what a failed git command wrote to stderr. exec's
// Output() keeps it on the *ExitError, but err.Error() only says
// "exit status 128", so without this a failure in CI has nothing to debug.
// stdout stays separate, because callers use it as a value (a commit SHA).
func gitStderr(err error) string {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return strings.TrimSpace(string(exitErr.Stderr))
	}
	return ""
}

// buildFixtureRepo copies the changelog fixtures into a throwaway git repo
// and commits each entry separately, so every entry has its own adding
// commit the way a real repository does. Returns the repo path and a
// commit SHA -> PR map for the stub server.
func buildFixtureRepo(t *testing.T) (string, map[string]fixturePR, map[string]string) {
	t.Helper()

	var pulls map[string]*fixturePR
	raw, err := os.ReadFile(filepath.Join("testdata", "fixtures", "pulls.json"))
	if err != nil {
		t.Fatalf("read pulls.json: %v", err)
	}
	if err := json.Unmarshal(raw, &pulls); err != nil {
		t.Fatalf("parse pulls.json: %v", err)
	}

	repo := t.TempDir()
	runGitIn(t, repo, "init", "-q", "-b", "main")
	runGitIn(t, repo, "config", "user.email", "test@example.com")
	runGitIn(t, repo, "config", "user.name", "test")
	// A contributor with commit.gpgsign enabled globally would otherwise
	// hang here on a pinentry prompt.
	runGitIn(t, repo, "config", "commit.gpgsign", "false")

	src := filepath.Join("testdata", "fixtures", "changelog")
	entries := make([]string, 0)
	err = filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".yml") {
			return err
		}
		rel, relErr := filepath.Rel(filepath.Join("testdata", "fixtures"), path)
		if relErr != nil {
			return relErr
		}
		entries = append(entries, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk fixtures: %v", err)
	}
	// Commit in a stable order so SHAs are reproducible within a run.
	sort.Strings(entries)

	shaToPR := make(map[string]fixturePR)
	prByNumber := make(map[string]string)
	for _, rel := range entries {
		content, readErr := os.ReadFile(filepath.Join("testdata", "fixtures", rel))
		if readErr != nil {
			t.Fatalf("read fixture %s: %v", rel, readErr)
		}
		dest := filepath.Join(repo, rel)
		if mkErr := os.MkdirAll(filepath.Dir(dest), 0o750); mkErr != nil {
			t.Fatal(mkErr)
		}
		if wErr := os.WriteFile(dest, content, 0o600); wErr != nil {
			t.Fatal(wErr)
		}

		name := filepath.Base(rel)
		pr := pulls[name]

		subject := "chore(changelog): add " + name
		if pr != nil && pr.CommitSubject != "" {
			subject = pr.CommitSubject
		}
		runGitIn(t, repo, "add", rel)
		runGitIn(t, repo, "commit", "-q", "--no-gpg-sign", "-m", subject)
		sha := runGitIn(t, repo, "rev-parse", "HEAD")

		if pr != nil {
			shaToPR[sha] = *pr
			prByNumber[fmt.Sprintf("%d", pr.Number)] = sha
		}
	}

	return repo, shaToPR, prByNumber
}

// stubGitHub serves the three endpoints the generator calls, from the canned
// fixture data. Nothing leaves the machine, so the test is deterministic and
// needs no token.
func stubGitHub(t *testing.T, shaToPR map[string]fixturePR, prToSHA map[string]string) {
	t.Helper()

	renderPR := func(pr fixturePR, mergeSHA string) map[string]any {
		out := map[string]any{
			"number": pr.Number,
			"title":  pr.Title,
			"body":   pr.Body,
			"base":   map[string]any{"ref": "main"},
		}
		if pr.Merged {
			out["merged_at"] = "2026-10-30T08:49:55Z"
			out["merge_commit_sha"] = mergeSHA
		}
		return out
	}

	mux := http.NewServeMux()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(v); err != nil {
			t.Errorf("encode stub response: %v", err)
		}
	}

	prefix := fmt.Sprintf("/repos/%s/%s/", fixtureOwner, fixtureRepo)
	mux.HandleFunc(prefix, func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, prefix)

		switch {
		// List PRs associated with a commit.
		case strings.HasPrefix(rest, "commits/") && strings.HasSuffix(rest, "/pulls"):
			sha := strings.TrimSuffix(strings.TrimPrefix(rest, "commits/"), "/pulls")
			pr, ok := shaToPR[sha]
			if !ok || pr.ViaCommitMessage {
				write(w, []any{})
				return
			}
			// Oldest first, matching GitHub: the umbrella PRs merely
			// contain the commit; the last entry is the one that merged it.
			out := make([]any, 0, len(pr.UmbrellaPRs)+1)
			for _, umbrella := range pr.UmbrellaPRs {
				out = append(out, map[string]any{
					"number":           umbrella.Number,
					"title":            umbrella.Title,
					"body":             "",
					"base":             map[string]any{"ref": "main"},
					"merged_at":        "2026-10-29T00:00:00Z",
					"merge_commit_sha": "0000000000000000000000000000000000000000",
				})
			}
			write(w, append(out, renderPR(pr, sha)))

		// Read a single commit (used by the commit-message fallback).
		case strings.HasPrefix(rest, "commits/"):
			sha := strings.TrimPrefix(rest, "commits/")
			pr, ok := shaToPR[sha]
			message := "chore(changelog): add an entry"
			if ok && pr.CommitSubject != "" {
				message = pr.CommitSubject
			}
			write(w, map[string]any{"sha": sha, "commit": map[string]any{"message": message}})

		// Read a single PR by number.
		case strings.HasPrefix(rest, "pulls/"):
			number := strings.TrimPrefix(rest, "pulls/")
			sha, ok := prToSHA[number]
			if !ok {
				http.NotFound(w, r)
				return
			}
			write(w, renderPR(shaToPR[sha], sha))

		default:
			t.Errorf("unexpected GitHub call: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	baseURL := server.URL + "/"
	c, err := github.NewClient(github.WithURLs(&baseURL, &baseURL))
	if err != nil {
		t.Fatalf("stub client: %v", err)
	}
	client = c
}

// renderFixtures runs the real pipeline — walk the folders, resolve each
// entry's PR, render — over the fixture repo. It returns the rendered
// markdown and the entries the generator dropped.
func renderFixtures(t *testing.T) (string, []EntryProcessingFailure) {
	t.Helper()

	repo, shaToPR, prToSHA := buildFixtureRepo(t)
	stubGitHub(t, shaToPR, prToSHA)

	options = GenerateCmdOptions{
		RepoPath: repo,
		ChangelogPaths: []string{
			"changelog/unreleased/kong",
			"changelog/unreleased/kong-manager",
		},
		Title:           "Changelog - Kong AI Gateway 2.4.0",
		GithubApiOwner:  fixtureOwner,
		GithubApiRepo:   fixtureRepo,
		GithubIssueRepo: fixtureOwner + "/" + fixtureRepo,
		WithJiras:       true,
	}

	data, failures, err := collect()
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	data.Title = options.Title

	var buf bytes.Buffer
	if err := generate(data, &buf); err != nil {
		t.Fatalf("generate: %v", err)
	}
	return buf.String(), failures
}

// diffText returns a unified line diff of want against got, produced by
// `git diff --no-index`.
//
// git is already required by these tests -- they build throwaway repositories
// -- so this adds no Go dependency, and the output is the format every
// reviewer already reads. Lines starting with "-" are in the golden file and
// missing from the rendered output; "+" is the reverse.
func diffText(t *testing.T, want, got string) string {
	t.Helper()

	dir := t.TempDir()
	for name, content := range map[string]string{
		"changelog.golden.md":   want,
		"changelog.rendered.md": got,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	cmd := exec.Command("git", "diff", "--no-index", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/", "--", "changelog.golden.md", "changelog.rendered.md")
	cmd.Dir = dir
	out, err := cmd.Output()

	// `git diff --no-index` exits 1 when the files differ, which is the case
	// this helper exists for. Anything else is a real failure.
	var exitErr *exec.ExitError
	if err != nil && (!errors.As(err, &exitErr) || exitErr.ExitCode() != 1) {
		t.Fatalf("git diff: %v\n%s", err, gitStderr(err))
	}
	return string(out)
}

func mockChangelogEntry(msg string) []*ChangelogEntry {
	return []*ChangelogEntry{{Message: msg}}
}

func extractOrderedScopes(scopes map[string][]*ChangelogEntry) string {
	data := buildTemplateData(map[string]map[string][]*ChangelogEntry{"bugfix": scopes})
	names := make([]string, 0, len(scopes))
	for _, scope := range data.Type["bugfix"] {
		names = append(names, scope.ScopeName)
	}
	return strings.Join(names, ",")
}
