package sanitizer

import (
	htmlstd "html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var (
	// Elements whose entire inner text/markup body should be discarded.
	// Note: <svg>, <math>, <form> tags themselves are disallowed (dropped by allowedTags),
	// so unclosed <svg> cannot swallow subsequent valid HTML, while any nested
	// <script>/<style>/<title> inside them is still stripped cleanly.
	blockedContainers = map[string]bool{
		"script": true, "style": true, "iframe": true, "object": true,
		"embed": true, "applet": true, "noscript": true, "template": true,
		"textarea": true, "title": true,
	}

	allowedTags = map[string]bool{
		"p": true, "br": true, "hr": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
		"strong": true, "b": true, "em": true, "i": true, "u": true, "s": true,
		"ul": true, "ol": true, "li": true, "blockquote": true, "pre": true, "code": true,
		"a": true, "img": true, "div": true, "span": true,
		"table": true, "thead": true, "tbody": true, "tfoot": true,
		"tr": true, "th": true, "td": true, "caption": true,
	}

	voidTags = map[string]bool{
		"br": true, "hr": true, "img": true,
	}

	safeStyleRe     = regexp.MustCompile(`(?i)(?:expression\s*\(|javascript\s*:|vbscript\s*:|behavior\s*:|-moz-binding\s*:|url\s*\(|@import|\\)`)
	cssCommentRe    = regexp.MustCompile(`(?s)/\*.*?\*/`)
	safeRasterData  = regexp.MustCompile(`(?i)^data:image/(?:png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=]+$`)
	safeDimensionRe = regexp.MustCompile(`^[0-9]+(?:%|px)?$`)
)

// SanitizeHTML parses HTML with an HTML5 tokenizer (golang.org/x/net/html) and
// enforces a strict tag, attribute, URL-scheme, and CSS allowlist.
//
// Safe formatting tags (p, headings, lists, links, raster images, tables, etc.)
// are preserved, while scripts, SVGs, forms, event handlers (on*), javascript:,
// obfuscated entities (e.g. &#106;avascript:), and data:image/svg+xml URLs are stripped.
//
// The function is idempotent: SanitizeHTML(SanitizeHTML(input)) == SanitizeHTML(input).
func SanitizeHTML(input string) string {
	if strings.TrimSpace(input) == "" {
		return ""
	}

	z := html.NewTokenizer(strings.NewReader(input))
	var b strings.Builder
	var skipStack []string

	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return strings.TrimSpace(b.String())

		case html.CommentToken, html.DoctypeToken:
			continue

		case html.TextToken:
			if len(skipStack) > 0 {
				continue
			}
			txt := string(z.Text())
			b.WriteString(escapeTextNode(txt))

		case html.StartTagToken, html.SelfClosingTagToken:
			nameBytes, hasAttr := z.TagName()
			tag := strings.ToLower(string(nameBytes))

			if len(skipStack) > 0 {
				if blockedContainers[tag] && tt == html.StartTagToken {
					skipStack = append(skipStack, tag)
				}
				continue
			}

			if blockedContainers[tag] {
				if tt == html.StartTagToken && !voidTags[tag] {
					skipStack = append(skipStack, tag)
				}
				continue
			}

			if !allowedTags[tag] {
				continue
			}

			type attrKV struct{ key, val string }
			var attrs []attrKV
			for hasAttr {
				var kBytes, vBytes []byte
				kBytes, vBytes, hasAttr = z.TagAttr()
				key := strings.ToLower(strings.TrimSpace(string(kBytes)))
				rawVal := string(vBytes)
				cleanVal, keep := sanitizeAttr(tag, key, rawVal)
				if keep {
					attrs = append(attrs, attrKV{key: key, val: cleanVal})
				}
			}

			b.WriteByte('<')
			b.WriteString(tag)
			for _, a := range attrs {
				b.WriteByte(' ')
				b.WriteString(a.key)
				b.WriteString(`="`)
				b.WriteString(htmlstd.EscapeString(a.val))
				b.WriteByte('"')
			}
			if tt == html.SelfClosingTagToken && voidTags[tag] {
				b.WriteString(" />")
			} else {
				b.WriteByte('>')
			}

		case html.EndTagToken:
			nameBytes, _ := z.TagName()
			tag := strings.ToLower(string(nameBytes))
			if len(skipStack) > 0 {
				if skipStack[len(skipStack)-1] == tag {
					skipStack = skipStack[:len(skipStack)-1]
				}
				continue
			}
			if !allowedTags[tag] || voidTags[tag] {
				continue
			}
			b.WriteString("</")
			b.WriteString(tag)
			b.WriteByte('>')
		}
	}
}

func escapeTextNode(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sanitizeAttr(tag, key, val string) (string, bool) {
	if key == "" || strings.HasPrefix(key, "on") {
		return "", false
	}

	switch key {
	case "class", "id", "title":
		return val, true
	case "style":
		clean, ok := sanitizeStyle(val)
		return clean, ok
	}

	switch tag {
	case "a":
		switch key {
		case "href":
			clean, ok := sanitizeURL(val, true)
			if !ok {
				return "#", true
			}
			return clean, true
		case "target":
			if val == "_blank" || val == "_self" {
				return val, true
			}
		case "rel":
			return sanitizeRel(val)
		}
	case "img":
		switch key {
		case "src":
			clean, ok := sanitizeURL(val, false)
			return clean, ok
		case "alt":
			return val, true
		case "width", "height":
			if safeDimensionRe.MatchString(strings.TrimSpace(val)) {
				return strings.TrimSpace(val), true
			}
		}
	case "td", "th":
		if key == "colspan" || key == "rowspan" {
			if n, err := strconv.Atoi(strings.TrimSpace(val)); err == nil && n >= 1 && n <= 100 {
				return strconv.Itoa(n), true
			}
		}
	}
	return "", false
}

func sanitizeURL(raw string, allowMailto bool) (string, bool) {
	decoded := htmlstd.UnescapeString(strings.TrimSpace(raw))
	// Remove ASCII control chars / whitespace that browsers strip before scheme parsing
	normalized := strings.Map(func(r rune) rune {
		if r <= 0x20 || unicode.IsControl(r) {
			return -1
		}
		return r
	}, decoded)
	if normalized == "" || strings.HasPrefix(normalized, "#") {
		return normalized, normalized != ""
	}
	if strings.HasPrefix(normalized, "/") && !strings.HasPrefix(normalized, "//") {
		return decoded, true
	}

	lower := strings.ToLower(normalized)
	if strings.HasPrefix(lower, "data:") {
		if !allowMailto && safeRasterData.MatchString(normalized) {
			return normalized, true
		}
		return "", false
	}

	u, err := url.Parse(normalized)
	if err != nil || u.Scheme == "" {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return decoded, true
	case "mailto":
		if allowMailto {
			return decoded, true
		}
	}
	return "", false
}

func sanitizeRel(val string) (string, bool) {
	var parts []string
	for _, p := range strings.Fields(strings.ToLower(val)) {
		switch p {
		case "nofollow", "noopener", "noreferrer":
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, " "), true
}

func sanitizeStyle(val string) (string, bool) {
	clean := cssCommentRe.ReplaceAllString(htmlstd.UnescapeString(val), "")
	// Strip ASCII control characters so CSS obfuscations cannot slip past.
	clean = strings.Map(func(r rune) rune {
		if r < 0x20 && r != ' ' {
			return -1
		}
		return r
	}, clean)
	if strings.TrimSpace(clean) == "" || safeStyleRe.MatchString(clean) {
		return "", false
	}
	return strings.TrimSpace(clean), true
}
