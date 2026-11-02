// Package e2e is for end to end tests
package e2e

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"

	"codeberg.org/asartalo/assg/internal/utils"
	"github.com/amit7itz/goset"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var knownTextFileExtensions = []string{".html", ".css", ".js", ".txt", ".xml"}

func contains(slice []string, item string) bool {
	return slices.Contains(slice, item)
}

func gatherFilesAndDirectoriesInDir(dir string) (*goset.Set[string], *goset.Set[string], error) {
	files := goset.NewSet[string]()
	directories := goset.NewSet[string]()

	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			directories.Add(path)
		} else {
			files.Add(path)
		}

		return nil
	})

	return files, directories, utils.WrapIfErr("gatherFilesAndDirectoriesInDir()", err)
}

func writeToFile(path string, content []byte) error {
	ef := utils.ErrorFormatter("writeToFile()")

	fullPath, err := filepath.Abs(path)
	if err != nil {
		return ef.WrapErr(err)
	}

	file, err := os.OpenFile(fullPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return ef.WrapErr(err)
	}

	_, err = file.Write(content)

	return ef.WrapErr(err)
}

var tmpDir string

func initializeDirs() error {
	ef := utils.ErrorFormatter("initializeDirs()")

	if tmpDir == "" {
		currentDir, err := filepath.Abs("../")
		if err != nil {
			return ef.WrapErr(err)
		}

		tmpDir = path.Join(currentDir, "tmp")

		return ef.WrapIfErr(os.RemoveAll(path.Join(tmpDir, "diff")))
	}

	return nil
}

func writeDiffableFiles(expectedDir string, relPath string, expectedContent []byte, actualContent []byte) error {
	ef := utils.ErrorFormatter("writeDiffableFiles()")

	err := initializeDirs()
	if err != nil {
		return ef.WrapErr(err)
	}

	namespace := path.Base(path.Dir(expectedDir))
	nsDir := path.Join(tmpDir, "diff", namespace)
	expect := path.Join(nsDir, "expected", path.Dir(relPath))
	actual := path.Join(nsDir, "actual", path.Dir(relPath))

	err = os.MkdirAll(expect, 0755)
	if err != nil {
		return ef.WrapErr(err)
	}

	err = os.MkdirAll(actual, 0755)
	if err != nil {
		return ef.WrapErr(err)
	}

	err = writeToFile(path.Join(expect, path.Base(relPath)), expectedContent)
	if err != nil {
		return ef.WrapErr(err)
	}

	return utils.PassErr(writeToFile(path.Join(actual, path.Base(relPath)), actualContent))
}

func compareExpectedDirContentsToActual(t *testing.T, expectedDir, actualDir string) error {
	t.Helper()

	ef := utils.ErrorFormatter("compareExpectedDirContentsToActual()")

	return utils.PassErr(filepath.WalkDir(expectedDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return ef.WrapErr(err)
		}

		if !d.IsDir() {
			relPath, err := filepath.Rel(expectedDir, path) // Get path relative to expectedDir
			if err != nil {
				return ef.WrapErr(err)
			}

			actualFilePath := filepath.Join(actualDir, relPath)

			// Assert file existence in actualDir
			assert.FileExists(
				t,
				actualFilePath,
				"Expected file ./%s missing in output directory",
				relPath,
			)

			// Assert file content equality
			expectedContent, err := os.ReadFile(path)
			if err != nil {
				return ef.WrapErr(err)
			}

			actualContent, err := os.ReadFile(actualFilePath)
			if err != nil {
				return ef.WrapErr(err)
			}

			if contains(knownTextFileExtensions, filepath.Ext(path)) {
				expectedStr := string(expectedContent)

				actualStr := string(actualContent)
				if expectedStr != actualStr {
					err := writeDiffableFiles(
						expectedDir,
						relPath,
						expectedContent,
						actualContent,
					)
					if err != nil {
						fmt.Println(err)
					}
				}

				assert.Equal(
					t,
					expectedStr,
					actualStr,
					"Content mismatch for file %s",
					relPath,
				)
			} else {
				assert.Equal(t, expectedContent, actualContent, "Content mismatch for file %s", relPath)
			}
		}

		return nil
	}))
}

func AssertDirContents(t *testing.T, expectedDir, actualDir string) {
	t.Helper()
	r := require.New(t)

	filesInExpectedDir, directoriesInExpectedDir, err := gatherFilesAndDirectoriesInDir(expectedDir)
	r.NoError(err, "Error comparinng expected directory with actual")

	err = compareExpectedDirContentsToActual(t, expectedDir, actualDir)
	r.NoError(err, "Error tallying expected directory")

	filesInActualDir, directoriesInActualDir, err := gatherFilesAndDirectoriesInDir(actualDir)
	r.NoError(err, "Error tallying output directory")

	if directoriesInActualDir.Len() > directoriesInExpectedDir.Len() {
		t.Errorf(
			"Extra directories in output directory: %v",
			directoriesInActualDir.Difference(directoriesInExpectedDir),
		)
	}

	if filesInActualDir.Len() > filesInExpectedDir.Len() {
		t.Errorf(
			"Extra files in output directory: %v",
			filesInActualDir.Difference(filesInExpectedDir),
		)
	}
}
