package generator

import (
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"codeberg.org/asartalo/assg/internal/config"
	"codeberg.org/asartalo/assg/internal/content"
	"codeberg.org/asartalo/assg/internal/utils"
)

type FeedGenerator struct {
	XMLName xml.Name `xml:"generator"`
	URI     string   `xml:"uri,attr"`
	Name    string   `xml:",chardata"`
}

type FeedDateTime time.Time

func (t FeedDateTime) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	orig := time.Time(t)

	return utils.WrapIfErr("FeedDateTime.MarshalXML()", e.EncodeElement(orig.Format(time.RFC3339), start))
}

type FeedLink struct {
	XMLName xml.Name `xml:"link"`
	Rel     string   `xml:"rel,attr"`
	Type    string   `xml:"type,attr"`
	Href    string   `xml:"href,attr"`
}

type Feed struct {
	Xmlns     string   `xml:"xmlns,attr"`
	Lang      string   `xml:"xml:lang,attr"`
	XMLName   xml.Name `xml:"feed"`
	Title     string   `xml:"title"`
	Subtitle  string   `xml:"subtitle"`
	ID        string   `xml:"id"`
	Links     []*FeedLink
	Generator *FeedGenerator
	Updated   FeedDateTime `xml:"updated"`
	Entries   []*FeedEntry
}

type FeedEntry struct {
	XMLName   xml.Name          `xml:"entry"`
	Lang      string            `xml:"xml:lang,attr"`
	Title     string            `xml:"title"`
	Id        string            `xml:"id"`
	Published FeedDateTime      `xml:"published"`
	Updated   FeedDateTime      `xml:"updated"`
	Content   *FeedContent      `xml:"content,omitempty"`
	Summary   *FeedEntrySummary `xml:"summary,omitempty"`
	Authors   []*FeedAuthor
	Links     []*FeedLink
}

type FeedContent struct {
	XMLName xml.Name `xml:"content"`
	Type    string   `xml:"type,attr"`
	Src     string   `xml:"src,attr,omitempty"`
	Content string   `xml:",chardata"`
}

type FeedEntrySummary struct {
	XMLName xml.Name `xml:"summary"`
	Type    string   `xml:"type,attr"`
	Content string   `xml:",chardata"`
}

type FeedAuthor struct {
	XMLName xml.Name `xml:"author"`
	Name    string   `xml:"name"`
	Email   string   `xml:"email,omitempty"`
	Uri     string   `xml:"uri,omitempty"`
}

var LinkEndRegexp = regexp.MustCompile(`></link>`)

func formatEmptyElements(xmlBytes []byte) []byte {
	return LinkEndRegexp.ReplaceAll(xmlBytes, []byte("/>"))
}

func (f *Feed) WriteXML(atomFile io.Writer) error {
	ef := utils.ErrorFormatter("Feed.WriteXML()")

	output, err := xml.MarshalIndent(f, "", "  ")
	if err != nil {
		return ef.WrapErr(err)
	}

	_, err = atomFile.Write([]byte(xml.Header))
	if err != nil {
		return ef.WrapErr(err)
	}

	_, err = atomFile.Write(formatEmptyElements(output))
	if err != nil {
		return ef.WrapErr(err)
	}

	_, err = atomFile.Write([]byte("\n"))

	return ef.WrapIfErr(err)
}

type AtomGenerator struct {
	mg     *Generator
	Config *config.Config
}

func (ag *AtomGenerator) Printf(format string, args ...any) {
	ag.mg.Printf(format, args...)
}

func (ag *AtomGenerator) defaultFeedAuthor() *FeedAuthor {
	mg := ag.mg
	if mg.feedAuthor == nil {
		mg.feedAuthor = &FeedAuthor{
			Name: mg.Config.Author,
		}
	}

	return mg.feedAuthor
}

type configAndFeed struct {
	config config.ContentFeed
	feed   *Feed
}

func (ag *AtomGenerator) createContentAndFeed(now time.Time, conf config.ContentFeed) configAndFeed {
	mg := ag.mg
	atomURL := ag.feedURL(conf)

	title := conf.Title
	if title == "" {
		title = mg.Config.Title
	}

	return configAndFeed{
		config: conf,
		feed: &Feed{
			Xmlns:     "http://www.w3.org/2005/Atom",
			Lang:      "en",
			Title:     title,
			Subtitle:  mg.Config.Description,
			ID:        atomURL,
			Generator: &FeedGenerator{URI: "https://codeberg.org/asartalo/assg", Name: "ASSG"},
			Updated:   FeedDateTime(now),
			Links: []*FeedLink{
				{
					Rel:  "self",
					Type: "application/atom+xml",
					Href: atomURL,
				},
				{
					Rel:  "alternate",
					Type: "text/html",
					Href: mg.SiteUrlNoTrailingslash(),
				},
			},
		},
	}
}

func (ag *AtomGenerator) createAndDistributeFeedEntry(cNFs []configAndFeed, page *content.WebPage) error {
	ag.Printf("Creating entry for '%s'\n", page.RootPath())

	entry, err := ag.createFeedEntry(page)
	if err != nil {
		return utils.PassErr(err)
	}

	for _, cNF := range cNFs {
		if ag.includedInFeed(cNF.config, page) {
			ag.Printf("Include page in %s\n", cNF.config.Title)
			cNF.feed.Entries = append(cNF.feed.Entries, entry)
		}
	}

	return nil
}

func (ag *AtomGenerator) writeFeedsToFile(atomFilePath string, cNF configAndFeed) error {
	atomFile, err := os.OpenFile(atomFilePath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return utils.PassErr(err)
	}

	ag.Printf("Writing \"%s\" feed to %s\n", cNF.config.Title, atomFilePath)

	err = cNF.feed.WriteXML(atomFile)
	if err != nil {
		return utils.PassErr(err)
	}

	err = atomFile.Close()

	return utils.PassErr(err)
}

func (ag *AtomGenerator) GenerateFeeds(now time.Time) error {
	ef := utils.ErrorFormatter("GenerateFeeds()")

	ag.Printf("==============\nGenerating atom feeds...\n")

	mg := ag.mg
	if !mg.Config.GenerateFeed {
		return nil
	}

	cNFs := []configAndFeed{}

	for _, conf := range ag.Config.FeedsForContent {
		cNFs = append(cNFs, ag.createContentAndFeed(now, conf))
	}

	for _, page := range mg.hierarchy.SortedPages() {
		if page.IsTaxonomy() || page.IsIndex() {
			continue
		}

		err := ag.createAndDistributeFeedEntry(cNFs, page)
		if err != nil {
			return ef.WrapErr(err)
		}
	}

	for _, cNF := range cNFs {
		atomFilePath := mg.OutputPath(ag.feedFileName(cNF.config))

		err := ag.writeFeedsToFile(atomFilePath, cNF)
		if err != nil {
			return ef.WrapErr(err)
		}
	}

	return nil
}

func (ag *AtomGenerator) createFeedEntry(page *content.WebPage) (*FeedEntry, error) {
	ef := utils.ErrorFormatter("createFeedEntry()")
	g := ag.mg
	pageURL := g.FullUrl(page.RootPath())

	item := &FeedEntry{
		Lang:  "en",
		Title: page.FrontMatter.Title,
		Links: []*FeedLink{
			{Rel: "alternate", Type: "text/html", Href: pageURL},
		},
		Published: FeedDateTime(page.FrontMatter.Date),
		Updated:   FeedDateTime(page.FrontMatter.Date),
		Id:        pageURL,
		Authors:   []*FeedAuthor{ag.defaultFeedAuthor()},
	}

	contentLength := page.Content.Len()
	// If the content is too long, or empty, use the summary
	if contentLength > 500 || contentLength == 0 {
		summary, err := page.Summary()
		if err != nil {
			return nil, ef.WrapErr(err)
		}

		item.Summary = &FeedEntrySummary{
			Type:    "html",
			Content: summary,
		}
		// If the content is too short, use that instead
	} else {
		item.Content = &FeedContent{
			Type:    "html",
			Content: strings.TrimSpace(page.Content.String()),
		}
	}

	return item, nil
}

func (ag *AtomGenerator) AtomLinks() string {
	var sb strings.Builder

	for _, feed := range ag.Config.FeedsForContent {
		fmt.Fprintf(&sb,
			`<link rel="alternate" title="%s" type="application/atom+xml" href="%s">`,
			ag.feedTitle(feed),
			ag.feedURL(feed),
		)
	}

	return sb.String()
}

func (ag *AtomGenerator) feedTitle(feedConfig config.ContentFeed) string {
	if feedConfig.Title == "" {
		return ag.Config.Title + " Feed"
	}

	return feedConfig.Title
}

func (ag *AtomGenerator) feedURL(feedConfig config.ContentFeed) string {
	return ag.mg.FullUrl(ag.feedFileName(feedConfig))
}

func (ag *AtomGenerator) feedFileName(feedConfig config.ContentFeed) string {
	var name string
	if feedConfig.Name == "all" {
		name = "atom"
	} else {
		name = feedConfig.Name
	}

	return name + ".xml"
}

func (ag *AtomGenerator) includedInFeed(feedConfig config.ContentFeed, page *content.WebPage) bool {
	path := page.RenderedPath()

	if feedConfig.IncludeAllInitially() {
		for _, exPrefix := range feedConfig.Exclusions() {
			if exPrefix != "" && strings.HasPrefix(path, exPrefix) {
				return false
			}
		}

		return true
	}

	for _, inPrefix := range feedConfig.Inclusions() {
		if strings.HasPrefix(path, inPrefix) {
			return true
		}
	}

	return false
}
