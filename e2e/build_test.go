package e2e_test

import (
	"context"
	"os"
	"path"
	"testing"
	"time"

	"codeberg.org/asartalo/assg/e2e"
	"codeberg.org/asartalo/assg/internal/commands"
	"github.com/stretchr/testify/require"
)

func TestBasicSite(t *testing.T) {
	RunBuildTest(t, "basic", false)
}

func TestSiteHomeOnly(t *testing.T) {
	RunBuildTest(t, "site-home-only", false)
}

func TestStaticFiles(t *testing.T) {
	RunBuildTest(t, "static-files", false)
}

func TestBlogExample(t *testing.T) {
	RunBuildTest(t, "blog-posts", false)
}

func TestExtraData(t *testing.T) {
	RunBuildTest(t, "extra-data", false)
}

func TestPreAndPostBuild(t *testing.T) {
	RunBuildTest(t, "pre-and-post-build", false)
}

func TestFeeds(t *testing.T) {
	RunBuildTest(t, "feeds", false)
}

func RunBuildTest(t *testing.T, fixture string, verbose bool) {
	t.Helper()
	t.Parallel()
	r := require.New(t)

	cwd, err := os.Getwd()
	fixtureDirectory := path.Join(cwd, "fixtures")

	r.NoError(err, "Unable to get working directory")

	publicDir := t.TempDir()

	siteDir := path.Join(fixtureDirectory, fixture)
	expectedDir := path.Join(siteDir, "public-expected")
	now, err := time.Parse(time.RFC3339, "2024-03-01T10:00:00Z")
	r.NoError(err)

	ctx := context.Background()
	err = commands.Build(ctx, siteDir, publicDir, false, verbose, now)
	r.NoError(err)

	e2e.AssertDirContents(t, expectedDir, publicDir)
}
