// Package generator provides custom generators for assg
package generator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	htmltpl "html/template"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"codeberg.org/asartalo/assg/internal/config"
	"codeberg.org/asartalo/assg/internal/content"
	"codeberg.org/asartalo/assg/internal/template"
	"codeberg.org/asartalo/assg/internal/utils"
)

type TermTTC map[string]*TaxonomyTermContent

type Generator struct {
	Config        *config.Config
	Tmpl          *template.Engine
	hierarchy     *ContentHierarchy
	feedAuthor    *FeedAuthor
	taxonomyCache map[string]TermTTC
	verbose       bool
	renderedPaths []string
	ag            *AtomGenerator
	pg            *PageGenerator
}

func defineFuncs(generator *Generator) htmltpl.FuncMap {
	funcMap := make(htmltpl.FuncMap)
	funcMap["sectionPages"] = func(indexPath string, maximum, offset int) []TemplateContent {
		return generator.pg.GetSectionPages(indexPath, maximum, offset)
	}

	funcMap["sectionIndex"] = func(indexPath string) IndexTemplateContent {
		page := generator.hierarchy.GetPage(indexPath)
		if page == nil {
			fmt.Printf("Unable to find page \"%s\"\n", indexPath)
		}

		templateContent := generator.pg.PageToTemplateContent(page)

		return IndexTemplateContent{
			TemplateContent: templateContent,
		}
	}

	funcMap["taxonomyTerms"] = func(taxonomy string) []*TaxonomyTermContent {
		return generator.GetAllTaxonomyTerms(taxonomy)
	}

	funcMap["pageTaxonomy"] = func(path, taxonomy string) []*TaxonomyTermContent {
		return generator.GetTaxonomyTermsForPage(path, taxonomy)
	}

	funcMap["atomUrl"] = func() string {
		return generator.FullUrl("atom.xml")
	}

	funcMap["atomLink"] = func() htmltpl.HTML {
		return htmltpl.HTML(generator.ag.AtomLinks())
	}

	funcMap["devScripts"] = func() htmltpl.HTML {
		if generator.Config.DevMode {
			return htmltpl.HTML(`
				<script src="http://localhost:35729/livereload.js"></script>
			`)
		}

		return htmltpl.HTML("")
	}

	return funcMap
}

func New(cfg *config.Config, verbose bool) (*Generator, error) {
	srcDir := cfg.RootDirectory()

	generator := &Generator{
		Config:  cfg,
		verbose: verbose,
	}

	err := generator.ClearOutputDirectory()
	if err != nil {
		return nil, err
	}

	generator.hierarchy = NewPageHierarchy(ContentHierarchyOptions{
		IncludeDrafts: cfg.IncludeDrafts,
		Verbose:       verbose,
	})

	funcMap := defineFuncs(generator)
	templates := template.New(funcMap)

	err = templates.LoadTemplates(path.Join(srcDir, "templates"))
	if err != nil {
		return nil, utils.PassErr(err)
	}

	generator.Tmpl = templates
	generator.taxonomyCache = make(map[string]TermTTC)

	generator.ag = &AtomGenerator{
		mg:     generator,
		Config: generator.Config,
	}
	generator.pg = &PageGenerator{
		mg:        generator,
		Config:    cfg,
		hierarchy: generator.hierarchy,
	}

	return generator, utils.PassErr(err)
}

func (g *Generator) Println(args ...any) {
	if g.verbose {
		fmt.Println(args...)
	}
}

func (g *Generator) Printf(format string, args ...any) {
	if g.verbose {
		fmt.Printf(format, args...)
	}
}

func (g *Generator) ClearOutputDirectory() error {
	ef := utils.ErrorFormatter("generator clearing output directory problem")

	dir, err := os.ReadDir(g.Config.OutputDirectoryAbsolute())
	if err != nil {
		return ef.WrapErr(err)
	}

	for _, d := range dir {
		err = os.RemoveAll(path.Join(g.Config.OutputDirectoryAbsolute(), d.Name()))
		if err != nil {
			return ef.WrapErr(err)
		}
	}

	return nil
}

func (g *Generator) shouldRunPreBuild() bool {
	return g.Config.PreBuildCmd != "" && !g.Config.DevMode
}

func (g *Generator) runPreBuild(ctx context.Context) error {
	g.Println("Running pre-build command...")

	return g.runBuildCommand(ctx, g.Config.PreBuildCmd)
}

func commandAndArgs(cmd string) (string, []string) {
	parts := strings.Split(cmd, " ")

	return parts[0], parts[1:]
}

func runFuncsUntilErr(fns ...func() error) error {
	var err error
	for _, fn := range fns {
		err = fn()
		if err != nil {
			return utils.PassErr(err)
		}
	}

	return nil
}

func (g *Generator) runBuildCommand(ctx context.Context, cmd string) error {
	command, args := commandAndArgs(cmd)
	cm := exec.CommandContext(ctx, command, args...)
	cm.Env = os.Environ()
	cm.Dir = g.Config.RootDirectory()
	g.Printf("Running command: %s %v\n", command, args)
	cm.Env = append(cm.Env, "ASSG_ROOT="+g.Config.RootDirectory())
	cm.Env = append(cm.Env, "ASSG_CONTENT="+g.Config.ContentDirectoryAbsolute())
	cm.Env = append(cm.Env, "ASSG_OUTPUT="+g.Config.OutputDirectoryAbsolute())
	cm.Stdout = os.Stdout
	cm.Stderr = os.Stderr

	return utils.WrapIfErr("running build command problem", cm.Run())
}

func (g *Generator) generatePages(ctx context.Context, pages PageMap, now time.Time) error {
	for _, node := range pages {
		select {
		case <-ctx.Done():
			return utils.PassErr(ctx.Err())
		default:
		}

		err := g.pg.GeneratePage(node.Page, now)
		if err != nil {
			return utils.PassErr(err)
		}
	}

	return nil
}

func (g *Generator) Build(ctx context.Context, now time.Time) error {
	ef := utils.ErrorFormatter("Build()")

	if g.shouldRunPreBuild() {
		err := g.runPreBuild(ctx)
		if err != nil {
			return ef.WrapErr(err)
		}
	}

	err := g.hierarchy.GatherContent(ctx, g.Config.ContentDirectoryAbsolute())
	if err != nil {
		return ef.WrapErr(err)
	}

	g.Println("\nBuilding site...")

	err = g.generatePages(ctx, g.hierarchy.Pages, now)
	if err != nil {
		return ef.WrapErr(err)
	}

	g.Println("\nCopying static files...")

	err = runFuncsUntilErr(
		g.CopyStaticFiles,
		func() error {
			return utils.PassErr(g.ag.GenerateFeeds(now))
		},
		func() error {
			if g.Config.Sitemap {
				err := g.GenerateSitemap()
				if err != nil {
					return utils.PassErr(err)
				}
			}

			return nil
		},
		func() error {
			if g.shouldRunPostBuild() {
				err := g.runPostBuild(ctx)
				if err != nil {
					return utils.PassErr(err)
				}
			}

			return nil
		},
	)

	return ef.WrapIfErr(err)
}

func (g *Generator) CopyStaticFiles() error {
	ef := utils.ErrorFormatter("generator copy static files problem")

	for relPath, fullPath := range g.hierarchy.StaticFiles {
		destinationPath := g.OutputPath(relPath)

		err := os.MkdirAll(filepath.Dir(destinationPath), 0755)
		if err != nil {
			return ef.WrapErr(err)
		}

		g.Printf("  Copying %s to %s\n", fullPath, destinationPath)

		err = copyFile(fullPath, destinationPath)
		if err != nil {
			return ef.WrapErr(err)
		}
	}

	return nil
}

func (g *Generator) shouldRunPostBuild() bool {
	return g.Config.PostBuildCmd != "" && !g.Config.DevMode
}

func (g *Generator) runPostBuild(ctx context.Context) error {
	g.Println("Running post-build command...")

	return g.runBuildCommand(ctx, g.Config.PostBuildCmd)
}

var compareAlpha = func(a, b string) int {
	return cmp.Compare(a, b)
}

func (g *Generator) GenerateSitemap() error {
	ef := utils.ErrorFormatter("sitemap generation error")
	sitemap := Sitemap{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		Urls:  make([]*SitemapUrl, 0),
	}

	// Gather URLs
	slices.SortStableFunc(g.renderedPaths, compareAlpha)

	for _, path := range g.renderedPaths {
		sitemap.Urls = append(sitemap.Urls, &SitemapUrl{
			Loc: g.FullUrl(path),
		})
	}

	sitemapFilePath := g.OutputPath("sitemap.xml")

	sitemapFile, err := os.OpenFile(sitemapFilePath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return ef.WrapErr(err)
	}

	err = sitemap.WriteXML(sitemapFile)
	if err != nil {
		return ef.WrapErr(err)
	}

	return ef.WrapIfErr(sitemapFile.Close())
}

const DefaultTemplate = "default.html"

func (g *Generator) OutputPath(endPath string) string {
	return path.Join(g.Config.OutputDirectoryAbsolute(), endPath)
}

func (g *Generator) ensurePopulatedTaxonomyCache(taxonomy string) TermTTC {
	if cached, ok := g.taxonomyCache[taxonomy]; ok {
		return cached
	}

	ttcCache := make(TermTTC)
	g.taxonomyCache[taxonomy] = ttcCache

	mapTerms := g.hierarchy.GetTaxonomyTerms(taxonomy)
	taxonomyIndexPage := g.hierarchy.GetTaxonomyPage(taxonomy)

	for term, pages := range mapTerms {
		if _, ok := ttcCache[term]; !ok {
			rootPath := content.RootPath(
				filepath.ToSlash(path.Join(taxonomyIndexPage.RenderedPath(), dashSpaces(term))),
			)
			ttc := &TaxonomyTermContent{
				Term:      term,
				PageCount: len(pages),
				RootPath:  rootPath,
				Permalink: g.FullUrl(rootPath),
			}
			ttcCache[term] = ttc
		}
	}

	g.taxonomyCache[taxonomy] = ttcCache

	return ttcCache
}

func (g *Generator) GetAllTaxonomyTerms(taxonomy string) (termTemplates []*TaxonomyTermContent) {
	ttcCache := g.ensurePopulatedTaxonomyCache(taxonomy)

	for _, cached := range ttcCache {
		termTemplates = append(termTemplates, cached)
	}

	slices.SortStableFunc(termTemplates, func(a, b *TaxonomyTermContent) int {
		return cmp.Compare(a.Term, b.Term)
	})

	return termTemplates
}

func (g *Generator) GetTaxonomyTermsForPage(rootPath string, taxonomy string) (termTemplates []*TaxonomyTermContent) {
	ofPage := g.hierarchy.GetPage(rootPath)
	ttcCache := g.ensurePopulatedTaxonomyCache(taxonomy)
	terms := ofPage.FrontMatter.Taxonomies[taxonomy]

	for _, term := range terms {
		ttc := ttcCache[term]
		termTemplates = append(termTemplates, ttc)
	}

	slices.SortStableFunc(termTemplates, func(a, b *TaxonomyTermContent) int {
		return cmp.Compare(a.Term, b.Term)
	})

	return termTemplates
}

func (g *Generator) pathValue(templateData any) string {
	switch v := templateData.(type) {
	case string:
		return v
	case TemplateContent:
		return v.Path
	default:
		return ""
	}
}

func (g *Generator) FullUrl(path string) string {
	return g.SiteUrlWithTrailingSlash() + strings.TrimLeft(filepath.ToSlash(path), "/")
}

func (g *Generator) SiteUrlNoTrailingslash() string {
	return strings.TrimRight(g.Config.BaseURL, "/")
}

func (g *Generator) SiteUrlWithTrailingSlash() string {
	return g.SiteUrlNoTrailingslash() + "/"
}

func copyFile(from, to string) error {
	// open source file for reading
	source, err := os.OpenFile(from, os.O_RDONLY, 0600)
	if err != nil {
		return utils.PassErr(err)
	}
	defer func() {
		err = errors.Join(source.Close(), err)
	}()

	// open destinationPath for writing
	destination, err := os.OpenFile(to, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return utils.PassErr(err)
	}
	defer func() {
		err = errors.Join(destination.Close(), err)
	}()

	// copy file
	_, err = destination.ReadFrom(source)

	return utils.PassErr(err)
}

func slashPath(path string) string {
	tmp := filepath.ToSlash(path)

	length := len(tmp)
	if length > 0 && tmp[length-1] != '/' {
		return tmp + "/"
	}

	return tmp
}

func dashSpaces(str string) string {
	return strings.ReplaceAll(str, " ", "-")
}

func isMarkdown(info fs.DirEntry) bool {
	return filepath.Ext(info.Name()) == ".md"
}
