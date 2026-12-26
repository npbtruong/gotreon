package web

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

// file checks the signature and loads a media row.
func (h *Handler) file(c *httpx.Context) (*domain.Media, error) {
	// htmx would put the content into our own page, where an uploaded HTML file
	// could act for the reader. Files are only ever loaded by the browser itself.
	if c.GetHeader("HX-Request") != "" {
		return nil, domain.ErrForbidden
	}
	m, err := h.Media.Get(c.Ctx(), c.Param("id"))
	if err != nil {
		return nil, err
	}
	if !m.IsPublic && !h.Media.Verify(m.ID, c.Query("sig")) {
		return nil, domain.ErrForbidden
	}
	return m, nil
}

func (h *Handler) media(c *httpx.Context) error {
	m, err := h.file(c)
	if err != nil {
		return err
	}
	return h.serve(c, m, false)
}

func (h *Handler) poster(c *httpx.Context) error {
	m, err := h.file(c)
	if err != nil {
		return err
	}
	return h.serve(c, m, true)
}

// serve supports range requests, which players need to seek.
func (h *Handler) serve(c *httpx.Context, m *domain.Media, poster bool) error {
	f, mime, err := h.Media.Open(m, poster)
	if err != nil {
		return err
	}
	defer f.Close()
	if m.Kind == "file" && !poster {
		mime = "application/octet-stream" // never a page, whatever was uploaded
	}
	c.Header("Content-Type", mime)
	if m.Kind == "file" && !poster || c.Query("download") != "" {
		c.Header("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(m.Name)))
	}
	if m.IsPublic {
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		c.Header("Cache-Control", "private, max-age=3600")
	}
	// A stored file never runs as a page, even if a browser misreads its type.
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; media-src 'self'; img-src 'self'; sandbox")
	http.ServeContent(c.Writer, c.Request, "", m.CreatedAt, f)
	return nil
}

func (h *Handler) captions(c *httpx.Context) error {
	m, err := h.file(c)
	if err != nil {
		return err
	}
	if m.CaptionsPath == "" {
		return domain.ErrNotFound
	}
	f, err := h.Files.Open(m.CaptionsPath)
	if err != nil {
		return domain.ErrNotFound
	}
	defer f.Close()
	c.Header("Content-Type", "text/vtt; charset=utf-8")
	http.ServeContent(c.Writer, c.Request, "", m.CreatedAt, f)
	return nil
}

// --- Podcast feeds -----------------------------------------------------------------------------

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length int64  `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}
type rssGUID struct {
	Permalink bool   `xml:"isPermaLink,attr"`
	Value     string `xml:",chardata"`
}
type rssItem struct {
	Title       string        `xml:"title"`
	Description string        `xml:"description"`
	Link        string        `xml:"link"`
	GUID        rssGUID       `xml:"guid"`
	PubDate     string        `xml:"pubDate"`
	Enclosure   *rssEnclosure `xml:"enclosure"`
	Duration    int           `xml:"itunes:duration,omitempty"`
	Season      int           `xml:"itunes:season,omitempty"`
	Episode     int           `xml:"itunes:episode,omitempty"`
}
type rssImage struct {
	Href string `xml:"href,attr"`
}
type rssDoc struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	ITunes  string   `xml:"xmlns:itunes,attr"`
	Channel struct {
		Title       string    `xml:"title"`
		Link        string    `xml:"link"`
		Description string    `xml:"description"`
		Language    string    `xml:"language"`
		Author      string    `xml:"itunes:author"`
		Block       string    `xml:"itunes:block,omitempty"`
		Image       *rssImage `xml:"itunes:image,omitempty"`
		Items       []rssItem `xml:"item"`
	} `xml:"channel"`
}

// listener resolves the personal token of a feed; guests get public episodes.
func (h *Handler) listener(c *httpx.Context) (*domain.Creator, *domain.User, error) {
	page, err := h.Creators.BySlug(c.Ctx(), c.Param("slug"))
	if err != nil || !page.IsPublished() {
		return nil, nil, domain.ErrNotFound
	}
	token := c.Q("auth")
	if token == "" {
		return page, nil, nil
	}
	t, err := h.Store.FeedTokens.First(c.Ctx(), repository.Where("token = ? AND creator_id = ?", token, page.ID))
	if err != nil {
		return nil, nil, domain.ErrNotFound
	}
	u, err := h.Store.Users.First(c.Ctx(), repository.Where("id = ? AND status = ?", t.UserID, domain.UserActive))
	return page, u, err
}

func (h *Handler) rss(c *httpx.Context) error {
	page, u, err := h.listener(c)
	if err != nil {
		return err
	}
	feed, err := h.Posts.Feed(c.Ctx(), u, repository.PostFilter{Scope: repository.FeedCreator, CreatorID: page.ID, Kind: domain.PostAudio, PerPage: 300, ShowAdult: true, Sort: "newest"})
	if err != nil {
		return err
	}
	doc := rssDoc{Version: "2.0", ITunes: "http://www.itunes.com/dtds/podcast-1.0.dtd"}
	ch := &doc.Channel
	ch.Title, ch.Link, ch.Description, ch.Language, ch.Author = page.Name, h.Config.BaseURL+page.URL(), page.Tagline, "vi", page.Name
	if u != nil {
		ch.Block = "Yes" // private feeds must not be indexed by podcast directories
	}
	if page.AvatarURL != "" {
		ch.Image = &rssImage{h.absolute(page.AvatarURL)}
	}
	for _, v := range feed.Items {
		if !v.CanView {
			continue
		}
		for _, pm := range v.Gallery() {
			if pm.Media.Kind != "audio" {
				continue
			}
			link := fmt.Sprintf("%s/rss/%s/episode/%d", h.Config.BaseURL, page.Slug, v.ID)
			if t := c.Q("auth"); t != "" {
				link += "?auth=" + t
			}
			item := rssItem{Title: v.Title, Description: v.Teaser, Link: h.Config.BaseURL + "/p/" + strconv.FormatInt(v.ID, 10), GUID: rssGUID{Value: "gotreon-" + strconv.FormatInt(v.ID, 10)},
				Enclosure: &rssEnclosure{link, pm.Media.Size, pm.Media.Mime}, Duration: v.Duration, Season: v.Season, Episode: v.Episode}
			if v.PublishedAt != nil {
				item.PubDate = v.PublishedAt.Format(time.RFC1123Z)
			}
			ch.Items = append(ch.Items, item)
			break
		}
	}
	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	c.Header("Cache-Control", "private, max-age=300")
	c.Data(http.StatusOK, "application/rss+xml; charset=utf-8", append([]byte(xml.Header), out...))
	return nil
}

// episode streams the audio after checking the membership again, so a feed stops
// working as soon as the member leaves.
func (h *Handler) episode(c *httpx.Context) error {
	page, u, err := h.listener(c)
	if err != nil {
		return err
	}
	v, err := h.Posts.View(c.Ctx(), u, c.ID("id"))
	if err != nil {
		return err
	}
	if v.CreatorID != page.ID || !v.CanView {
		return domain.ErrForbidden
	}
	for _, pm := range v.Gallery() {
		if pm.Media.Kind == "audio" {
			return h.serve(c, pm.Media, false)
		}
	}
	return domain.ErrNotFound
}

func (h *Handler) absolute(p string) string {
	if strings.HasPrefix(p, "/") {
		return h.Config.BaseURL + p
	}
	return p
}

// --- Machines -------------------------------------------------------------------------------------

func (h *Handler) widget(c *httpx.Context) error {
	page, err := h.Creators.BySlug(c.Ctx(), c.Param("slug"))
	if err != nil {
		return err
	}
	if !page.IsPublished() {
		return domain.ErrNotFound
	}
	return c.Render("bare/widget", httpx.Data{"Title": page.Name, "Creator": page})
}

type siteURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (h *Handler) sitemap(c *httpx.Context) error {
	out := struct {
		XMLName xml.Name  `xml:"urlset"`
		NS      string    `xml:"xmlns,attr"`
		URLs    []siteURL `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, p := range []string{"/", "/explore", "/pricing", "/help", "/news", "/about", "/terms", "/privacy", "/guidelines"} {
		out.URLs = append(out.URLs, siteURL{Loc: h.Config.BaseURL + p})
	}
	pages, err := h.Store.Creators.List(c.Ctx(), repository.Where("status = ? AND allow_discovery = ?", domain.CreatorPublished, true), repository.Limit(20000))
	if err != nil {
		return err
	}
	for _, p := range pages {
		out.URLs = append(out.URLs, siteURL{h.Config.BaseURL + p.URL(), p.UpdatedAt.Format(time.DateOnly)})
	}
	posts, err := h.Store.Posts.List(c.Ctx(), repository.Where("status = ? AND access = ? AND is_adult = ? AND creator_id IN (SELECT id FROM creators WHERE status = 'published' AND allow_discovery = 1)", domain.PostPublished, domain.AccessPublic, false), repository.Order("id DESC"), repository.Limit(20000))
	if err != nil {
		return err
	}
	for _, p := range posts {
		out.URLs = append(out.URLs, siteURL{h.Config.BaseURL + "/p/" + strconv.FormatInt(p.ID, 10), p.UpdatedAt.Format(time.DateOnly)})
	}
	raw, err := xml.Marshal(out)
	if err != nil {
		return err
	}
	c.Data(http.StatusOK, "application/xml; charset=utf-8", append([]byte(xml.Header), raw...))
	return nil
}

func (h *Handler) robots(c *httpx.Context) error {
	if h.Config.Demo { // the front page stays readable for the previews of shared links
		c.String(http.StatusOK, "User-agent: *\nAllow: /$\nAllow: /static/\nDisallow: /\n")
		return nil
	}
	c.String(http.StatusOK, "User-agent: *\nDisallow: /admin\nDisallow: /studio\nDisallow: /settings\nDisallow: /messages\nDisallow: /checkout\nDisallow: /rss\nDisallow: /api\nSitemap: "+h.Config.BaseURL+"/sitemap.xml\n")
	return nil
}

func (h *Handler) manifest(c *httpx.Context) error {
	name := h.Platform.Setting(c.Ctx(), "site_name")
	c.Header("Content-Type", "application/manifest+json")
	c.JSON(http.StatusOK, map[string]any{"name": name, "short_name": name, "start_url": "/home", "display": "standalone", "background_color": "#F7F8F4", "theme_color": "#176B55",
		"icons": []map[string]string{{"src": "/static/img/logo.svg", "sizes": "any", "type": "image/svg+xml"}}})
	return nil
}
