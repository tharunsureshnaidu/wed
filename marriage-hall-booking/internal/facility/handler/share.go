package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/facility/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

const defaultAndroidPackage = "com.venu"

var venueShareTmpl = template.Must(template.New("venueShare").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>{{.Title}}</title>
  <meta name="description" content="{{.Description}}" />
  <meta property="og:type" content="website" />
  <meta property="og:title" content="{{.Title}}" />
  <meta property="og:description" content="{{.Description}}" />
  <meta property="og:url" content="{{.ShareURL}}" />
  {{if .ImageURL}}<meta property="og:image" content="{{.ImageURL}}" />{{end}}
  <meta name="twitter:card" content="{{if .ImageURL}}summary_large_image{{else}}summary{{end}}" />
  <meta name="twitter:title" content="{{.Title}}" />
  <meta name="twitter:description" content="{{.Description}}" />
  {{if .ImageURL}}<meta name="twitter:image" content="{{.ImageURL}}" />{{end}}
  <style>
    * { box-sizing: border-box; }
    body {
      margin: 0;
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
      background: #f8f9fa;
      color: #171725;
      min-height: 100vh;
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 20px;
    }
    .card {
      width: 100%;
      max-width: 420px;
      background: #ffffff;
      border-radius: 20px;
      overflow: hidden;
      border: 1px solid #e5e7eb;
      box-shadow: 0 12px 32px rgba(23, 23, 37, 0.08);
    }
    .hero {
      width: 100%;
      height: 220px;
      object-fit: cover;
      display: block;
      background: #f3f4f6;
    }
    .body { padding: 20px; }
    .badge {
      display: inline-block;
      padding: 4px 10px;
      border-radius: 999px;
      font-size: 12px;
      font-weight: 600;
      color: #d61355;
      background: rgba(214, 19, 85, 0.1);
      margin-bottom: 10px;
    }
    h1 {
      margin: 0 0 6px;
      font-size: 22px;
      line-height: 1.25;
    }
    .meta {
      margin: 0 0 12px;
      font-size: 14px;
      color: #6b7280;
    }
    .price {
      margin: 0 0 18px;
      font-size: 18px;
      font-weight: 700;
      color: #171725;
    }
    .price span {
      font-size: 13px;
      font-weight: 500;
      color: #6b7280;
    }
    .btn {
      display: block;
      width: 100%;
      text-align: center;
      padding: 13px 16px;
      border-radius: 12px;
      font-size: 15px;
      font-weight: 700;
      text-decoration: none;
      margin-top: 10px;
    }
    .btn-primary {
      background: #d61355;
      color: #ffffff;
    }
    .btn-secondary {
      background: #ffffff;
      color: #d61355;
      border: 1.5px solid #d61355;
    }
    .hint {
      margin: 14px 0 0;
      text-align: center;
      font-size: 12px;
      color: #78828a;
    }
  </style>
</head>
<body>
  <main class="card">
    {{if .ImageURL}}<img class="hero" src="{{.ImageURL}}" alt="{{.Name}}" />{{end}}
    <div class="body">
      <div class="badge">{{.TypeLabel}}</div>
      <h1>{{.Name}}</h1>
      {{if .Location}}<p class="meta">{{.Location}}{{if .RatingText}} &bull; &#9733; {{.RatingText}}{{end}}</p>{{else if .RatingText}}<p class="meta">&#9733; {{.RatingText}}</p>{{end}}
      {{if .PriceText}}<p class="price">{{.PriceText}} <span>/ {{.PriceUnit}}</span></p>{{end}}
      <a class="btn btn-primary" href="{{.DeepLink}}">Open in Venu App</a>
      {{if .PlayStoreURL}}<a class="btn btn-secondary" href="{{.PlayStoreURL}}">Get the App</a>{{end}}
      <p class="hint">Shared via Venu</p>
    </div>
  </main>
</body>
</html>
`))

type venueShareView struct {
	Name         string
	Title        string
	Description  string
	TypeLabel    string
	Location     string
	RatingText   string
	PriceText    string
	PriceUnit    string
	ImageURL     string
	ShareURL     string
	DeepLink     template.URL
	PlayStoreURL string
}

// RegisterShare mounts the public share preview page and Android App Links file.
func (h *Handler) RegisterShare(mux *http.ServeMux) {
	mux.HandleFunc("GET /venues/{id}", h.venueSharePage)
	mux.HandleFunc("GET /.well-known/assetlinks.json", h.assetLinks)
}

func (h *Handler) resolveShareBaseURL(r *http.Request) string {
	if configured := normalizeHTTPBase(h.ShareBaseURL); configured != "" {
		return configured
	}
	if r == nil || strings.TrimSpace(r.Host) == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if fwd := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])); fwd == "https" || fwd == "http" {
		scheme = fwd
	}
	return normalizeHTTPBase(scheme + "://" + strings.TrimSpace(r.Host))
}

func (h *Handler) resolveShareURL(r *http.Request, id string) string {
	base := h.resolveShareBaseURL(r)
	if base == "" || strings.TrimSpace(id) == "" {
		return ""
	}
	return base + "/venues/" + url.PathEscape(strings.TrimSpace(id))
}

func normalizeHTTPBase(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/")
}

func sanitizeImageURL(raw *string) string {
	if raw == nil {
		return ""
	}
	trimmed := strings.TrimSpace(*raw)
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" {
		return ""
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return trimmed
}

func formatINRWhole(value float64) string {
	if value <= 0 {
		return ""
	}
	n := int64(value + 0.5)
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return "₹" + s
	}
	last3 := s[len(s)-3:]
	rest := s[:len(s)-3]
	var parts []string
	for len(rest) > 2 {
		parts = append([]string{rest[len(rest)-2:]}, parts...)
		rest = rest[:len(rest)-2]
	}
	if rest != "" {
		parts = append([]string{rest}, parts...)
	}
	return "₹" + strings.Join(parts, ",") + "," + last3
}

func (h *Handler) venueSharePage(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if !httpx.ValidUUID(id) {
		response.Error(w, http.StatusBadRequest, "Invalid venue id", "VALIDATION_ERROR")
		return
	}
	if h.repo == nil {
		response.Error(w, http.StatusServiceUnavailable, "Service unavailable", "SERVICE_UNAVAILABLE")
		return
	}
	f, err := h.repo.Get(r.Context(), id)
	if errors.Is(err, repository.ErrNotFound) || (err == nil && !venuetype.Live(f.Status)) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	isHotel := f.Type == venuetype.Hotel
	typeLabel := "Marriage Hall"
	priceUnit := "Event"
	if isHotel {
		typeLabel = "Hotel"
		priceUnit = "Night"
	}

	locParts := make([]string, 0, 2)
	if f.FullAddress != nil && strings.TrimSpace(*f.FullAddress) != "" {
		locParts = append(locParts, strings.TrimSpace(*f.FullAddress))
	}
	if f.City != nil && strings.TrimSpace(*f.City) != "" {
		city := strings.TrimSpace(*f.City)
		if len(locParts) == 0 || !strings.Contains(strings.ToLower(locParts[0]), strings.ToLower(city)) {
			locParts = append(locParts, city)
		}
	}
	location := strings.Join(locParts, ", ")

	var priceVal float64
	if f.DiscountedPrice != nil && *f.DiscountedPrice > 0 {
		priceVal = *f.DiscountedPrice
	} else if f.StartingPrice != nil && *f.StartingPrice > 0 {
		priceVal = *f.StartingPrice
	} else if f.BasePricePerDay != nil && *f.BasePricePerDay > 0 {
		priceVal = *f.BasePricePerDay
	}
	priceText := formatINRWhole(priceVal)

	ratingText := ""
	if f.AvgRating > 0 {
		ratingText = fmt.Sprintf("%.1f", f.AvgRating)
	}

	imageURL := sanitizeImageURL(f.CoverImage)
	if imageURL == "" && len(f.Images) > 0 {
		for _, img := range f.Images {
			u := img.URL
			if candidate := sanitizeImageURL(&u); candidate != "" {
				imageURL = candidate
				break
			}
		}
	}

	title := f.Name + " | " + typeLabel + " on Venu"
	descParts := []string{}
	if location != "" {
		descParts = append(descParts, location)
	}
	if priceText != "" {
		descParts = append(descParts, priceText+" / "+priceUnit)
	}
	if ratingText != "" {
		descParts = append(descParts, "Rated "+ratingText)
	}
	description := strings.Join(descParts, " • ")
	if description == "" {
		description = "View details and book " + f.Name + " on Venu."
	}

	playURL := ""
	if trimmed := strings.TrimSpace(h.PlayStoreURL); trimmed != "" {
		if parsed, err := url.Parse(trimmed); err == nil && (strings.EqualFold(parsed.Scheme, "https") || strings.EqualFold(parsed.Scheme, "http")) && parsed.Host != "" {
			playURL = trimmed
		}
	}

	view := venueShareView{
		Name:         f.Name,
		Title:        title,
		Description:  description,
		TypeLabel:    typeLabel,
		Location:     location,
		RatingText:   ratingText,
		PriceText:    priceText,
		PriceUnit:    priceUnit,
		ImageURL:     imageURL,
		ShareURL:     h.resolveShareURL(r, f.ID),
		DeepLink:     template.URL("venu://venues/" + url.PathEscape(f.ID)),
		PlayStoreURL: playURL,
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	if err := venueShareTmpl.Execute(w, view); err != nil {
		http.Error(w, "Failed to render venue page", http.StatusInternalServerError)
	}
}

func parseSHA256Fingerprints(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		fp := strings.ToUpper(strings.TrimSpace(p))
		if fp != "" {
			out = append(out, fp)
		}
	}
	return out
}

func (h *Handler) assetLinks(w http.ResponseWriter, r *http.Request) {
	fingerprints := parseSHA256Fingerprints(h.AndroidAppSHA256)
	if len(fingerprints) == 0 {
		http.NotFound(w, r)
		return
	}
	pkg := strings.TrimSpace(h.AndroidAppPackage)
	if pkg == "" {
		pkg = defaultAndroidPackage
	}
	payload := []map[string]any{
		{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target": map[string]any{
				"namespace":                "android_app",
				"package_name":             pkg,
				"sha256_cert_fingerprints": fingerprints,
			},
		},
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_ = json.NewEncoder(w).Encode(payload)
}
