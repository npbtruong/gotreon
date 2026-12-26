package service

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// richText is the allow-list applied to everything typed in the rich editor.
var richText = func() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("div", "p", "br", "strong", "b", "em", "i", "del", "s", "u", "h1", "h2", "h3", "blockquote", "pre", "code", "ul", "ol", "li", "hr", "figure", "figcaption")
	p.AllowStandardURLs()
	p.AllowAttrs("href").OnElements("a")
	p.RequireNoFollowOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowAttrs("src", "alt", "width", "height").OnElements("img")
	return p
}()

var plainText = bluemonday.StrictPolicy()

// CleanHTML sanitises rich text.
func CleanHTML(s string) string { return strings.TrimSpace(richText.Sanitize(s)) }

var spaces = regexp.MustCompile(`\s+`)

// PlainText strips markup, for teasers and search.
func PlainText(html string) string {
	html = strings.NewReplacer("<br>", " ", "</p>", " ", "</div>", " ", "</li>", " ", "</h1>", ". ").Replace(html)
	s := plainText.Sanitize(html)
	s = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&#39;", "'", "&#34;", `"`, "&nbsp;", " ").Replace(s)
	return strings.TrimSpace(spaces.ReplaceAllString(s, " "))
}

var youtubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)

// EmbedURL converts a public video, audio or stream link to its embeddable form.
// Only known hosts are embedded; everything else stays a plain link.
func EmbedURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" {
		return ""
	}
	host := strings.TrimPrefix(u.Hostname(), "www.")
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch host {
	case "youtube.com", "m.youtube.com", "youtu.be":
		id := u.Query().Get("v")
		if host == "youtu.be" {
			id = parts[0]
		} else if len(parts) == 2 && (parts[0] == "live" || parts[0] == "shorts" || parts[0] == "embed") {
			id = parts[1]
		}
		if youtubeID.MatchString(id) {
			return "https://www.youtube-nocookie.com/embed/" + id
		}
	case "vimeo.com":
		if youtubeID.MatchString(parts[0]) {
			return "https://player.vimeo.com/video/" + parts[0]
		}
	case "open.spotify.com":
		if len(parts) == 2 && youtubeID.MatchString(parts[0]) || len(parts) == 2 && len(parts[1]) == 22 {
			return "https://open.spotify.com/embed/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1])
		}
	case "soundcloud.com":
		return "https://w.soundcloud.com/player/?url=" + url.QueryEscape("https://soundcloud.com"+u.EscapedPath())
	}
	return ""
}
