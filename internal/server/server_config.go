package server

import (
	"fmt"
	"os"
	"path"

	"codeberg.org/asartalo/assg/internal/config"
	"codeberg.org/asartalo/assg/internal/utils"
)

func LoadServeConfiguration(srcDir string, includeDrafts bool) (*config.Config, error) {
	ef := utils.ErrorFormatter("loading server config error")

	serveDirectory, err := os.MkdirTemp("", "public-assg")
	if err != nil {
		return nil, ef.WrapErr(err)
	}

	conf, err := config.Load(path.Join(srcDir, "config.toml"))
	if err != nil {
		return nil, ef.WrapErr(err)
	}

	conf.DevMode = true
	conf.OutputDirectory = serveDirectory
	conf.IncludeDrafts = includeDrafts
	conf.BaseURL = fmt.Sprintf("http://localhost:%d", conf.ServerConfig.Port)

	return conf, nil
}
