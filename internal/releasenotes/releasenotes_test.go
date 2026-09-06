package releasenotes

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/marcuwynu23/git-rndocs/internal/config"
	"github.com/marcuwynu23/git-rndocs/internal/git"
	"github.com/marcuwynu23/git-rndocs/internal/template"
)

type fakeRepo struct {
	tags    []git.Tag
	commits map[string][]git.Commit
}

func commitKey(from, to string) string {
	return from + "\x00" + to
}

func (f *fakeRepo) Open(path string) error { return nil }
func (f *fakeRepo) Root() string           { return "" }
func (f *fakeRepo) Tags(ctx context.Context) ([]git.Tag, error) {
	return f.tags, nil
}
func (f *fakeRepo) CommitsBetween(ctx context.Context, from, to string) ([]git.Commit, error) {
	if c, ok := f.commits[commitKey(from, to)]; ok {
		return c, nil
	}
	return []git.Commit{}, nil
}
func (f *fakeRepo) CommitCount(ctx context.Context, from, to string) (int, error) {
	c, _ := f.CommitsBetween(ctx, from, to)
	return len(c), nil
}
func (f *fakeRepo) DiffStatsBetween(ctx context.Context, from, to string) (*git.DiffStats, error) {
	return &git.DiffStats{}, nil
}
func (f *fakeRepo) Contributors(ctx context.Context, from, to string) ([]string, error) {
	return []string{}, nil
}
func (f *fakeRepo) DetachedHead(ctx context.Context) (bool, error) {
	return false, nil
}

func testSetup(tags []git.Tag, commits map[string][]git.Commit) (*Generator, *config.GenerateOptions) {
	cfg := config.DefaultConfig()
	cfg.Statistics = false
	cfg.Contributors = false
	cfg.Template = "default"
	repo := &fakeRepo{tags: tags, commits: commits}
	gen := NewGenerator(repo, cfg, template.NewEngine(""))
	return gen, &config.GenerateOptions{}
}

func sampleCommit(msg string) git.Commit {
	return git.Commit{
		Hash:        "abc123",
		Author:      "Test",
		AuthorEmail: "test@test.com",
		Message:     msg,
		Date:        time.Now(),
	}
}

func twoTagFixture() ([]git.Tag, map[string][]git.Commit) {
	tags := []git.Tag{
		{Name: "v1.0.0", Date: time.Now().Add(-2 * time.Hour)},
		{Name: "v1.0.1", Date: time.Now().Add(-1 * time.Hour)},
	}
	commits := map[string][]git.Commit{
		commitKey("", "v1.0.0"):      {sampleCommit("feat: first feature")},
		commitKey("v1.0.0", "v1.0.1"): {sampleCommit("fix: a bug fix")},
		// Unreleased commits after the last tag. These must NOT produce
		// a "<version>-next" release anymore.
		commitKey("v1.0.1", "HEAD"): {sampleCommit("feat: unreleased work")},
	}
	return tags, commits
}

func assertNoNextSuffix(t *testing.T, versions []string) {
	t.Helper()
	for _, v := range versions {
		if strings.Contains(v, "-next") {
			t.Errorf("version %q must not contain -next suffix", v)
		}
	}
}

// Default generate must emit one release per tag and no extra <version>-next.
func TestGenerateAll_NoNextRelease(t *testing.T) {
	tags, commits := twoTagFixture()
	gen, opts := testSetup(tags, commits)

	result, err := gen.GenerateAll(context.Background(), opts)
	if err != nil {
		t.Fatalf("GenerateAll failed: %v", err)
	}

	if len(result.Releases) != 2 {
		t.Fatalf("expected 2 releases (one per tag), got %d", len(result.Releases))
	}
	if result.Releases[0].Version != "v1.0.0" {
		t.Errorf("expected first release v1.0.0, got %s", result.Releases[0].Version)
	}
	if result.Releases[1].Version != "v1.0.1" {
		t.Errorf("expected second release v1.0.1, got %s", result.Releases[1].Version)
	}
	assertNoNextSuffix(t, []string{result.Releases[0].Version, result.Releases[1].Version})
}

// --all must behave the same: tags only, no -next.
func TestGenerateAll_AllFlag_NoNext(t *testing.T) {
	tags, commits := twoTagFixture()
	gen, opts := testSetup(tags, commits)
	opts.All = true

	result, err := gen.GenerateAll(context.Background(), opts)
	if err != nil {
		t.Fatalf("GenerateAll failed: %v", err)
	}

	if len(result.Releases) != 2 {
		t.Fatalf("expected 2 releases with --all, got %d", len(result.Releases))
	}
	assertNoNextSuffix(t, []string{result.Releases[0].Version, result.Releases[1].Version})
}

// Re-running generate must be stable: second run produces identical versions.
func TestGenerateAll_RerunStable(t *testing.T) {
	tags, commits := twoTagFixture()
	gen, opts := testSetup(tags, commits)

	first, err := gen.GenerateAll(context.Background(), opts)
	if err != nil {
		t.Fatalf("first GenerateAll failed: %v", err)
	}
	second, err := gen.GenerateAll(context.Background(), opts)
	if err != nil {
		t.Fatalf("second GenerateAll failed: %v", err)
	}

	if len(first.Releases) != len(second.Releases) {
		t.Fatalf("rerun changed release count: %d vs %d", len(first.Releases), len(second.Releases))
	}
	for i := range first.Releases {
		if first.Releases[i].Version != second.Releases[i].Version {
			t.Errorf("rerun changed version at index %d: %s vs %s", i, first.Releases[i].Version, second.Releases[i].Version)
		}
	}
}

func TestGenerateAll_NoTags_Initial(t *testing.T) {
	commits := map[string][]git.Commit{
		commitKey("", "HEAD"): {sampleCommit("feat: first commit")},
	}
	gen, opts := testSetup(nil, commits)

	result, err := gen.GenerateAll(context.Background(), opts)
	if err != nil {
		t.Fatalf("GenerateAll failed: %v", err)
	}
	if len(result.Releases) != 1 {
		t.Fatalf("expected 1 release, got %d", len(result.Releases))
	}
	if result.Releases[0].Version != "initial" {
		t.Errorf("expected version initial, got %s", result.Releases[0].Version)
	}
}

// Preview path (GenerateSingle) for unreleased HEAD range must not use -next.
func TestGenerateSingle_Unreleased_NoNextSuffix(t *testing.T) {
	tags, commits := twoTagFixture()
	gen, _ := testSetup(tags, commits)

	release, err := gen.GenerateSingle(context.Background(), &config.GenerateOptions{})
	if err != nil {
		t.Fatalf("GenerateSingle failed: %v", err)
	}
	if strings.Contains(release.Version, "-next") {
		t.Errorf("GenerateSingle version %q must not contain -next", release.Version)
	}
	if release.Version != "unreleased" {
		t.Errorf("expected version unreleased, got %s", release.Version)
	}
	if release.From != "v1.0.1" || release.To != "HEAD" {
		t.Errorf("expected range v1.0.1->HEAD, got %s->%s", release.From, release.To)
	}
}

func TestGenerateSingle_NoTags_Initial(t *testing.T) {
	commits := map[string][]git.Commit{
		commitKey("", "HEAD"): {sampleCommit("feat: first commit")},
	}
	gen, _ := testSetup(nil, commits)

	release, err := gen.GenerateSingle(context.Background(), &config.GenerateOptions{})
	if err != nil {
		t.Fatalf("GenerateSingle failed: %v", err)
	}
	if release.Version != "initial" {
		t.Errorf("expected version initial, got %s", release.Version)
	}
}

func TestGenerateAll_LatestAndVersion_NoNext(t *testing.T) {
	tags, commits := twoTagFixture()
	gen, _ := testSetup(tags, commits)

	latest, err := gen.GenerateAll(context.Background(), &config.GenerateOptions{Latest: true})
	if err != nil {
		t.Fatalf("GenerateAll latest failed: %v", err)
	}
	if len(latest.Releases) != 1 {
		t.Fatalf("expected 1 release for latest, got %d", len(latest.Releases))
	}
	if latest.Releases[0].Version != "v1.0.1" {
		t.Errorf("expected latest v1.0.1, got %s", latest.Releases[0].Version)
	}

	ver, err := gen.GenerateAll(context.Background(), &config.GenerateOptions{Version: "v1.0.0"})
	if err != nil {
		t.Fatalf("GenerateAll version failed: %v", err)
	}
	if len(ver.Releases) != 1 {
		t.Fatalf("expected 1 release for version, got %d", len(ver.Releases))
	}
	if ver.Releases[0].Version != "v1.0.0" {
		t.Errorf("expected version v1.0.0, got %s", ver.Releases[0].Version)
	}

	assertNoNextSuffix(t, []string{latest.Releases[0].Version, ver.Releases[0].Version})
}
