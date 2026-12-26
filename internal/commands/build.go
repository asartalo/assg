// Package commands contain commands for the project
package commands

import (
	"path"
	"time"

	"codeberg.org/asartalo/assg/internal/config"
	"codeberg.org/asartalo/assg/internal/generator"
	"codeberg.org/asartalo/assg/internal/utils"
)

// Build is a command for building the site.
func Build(srcDir, outputDir string, includeDrafts bool, verbose bool, now time.Time) error {
	erfmt := utils.ErrorFormatter("build")

	config, err := config.Load(path.Join(srcDir, "config.toml"))
	if err != nil {
		return erfmt.WrapErr(err)
	}

	if outputDir != "" {
		config.OutputDirectory = outputDir
	}

	config.IncludeDrafts = includeDrafts

	gen, err := generator.New(config, verbose)
	if err != nil {
		return erfmt.WrapErr(err)
	}

	return erfmt.WrapIfErr(gen.Build(now))
}
