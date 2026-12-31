// Package relay reads personal usage from a New API relay. It never submits a
// model request, follows a redirect, or includes server messages in errors.
package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tokenyear/internal/report"
)

const (
	daySeconds = 24 * 60 * 60
	maxBytes   = 32 << 20
)

var (
	errSite   = errors.New("Enter the HTTPS address of your New API site, for example https://relay.example.com or its /v1 URL.")
	errKey    = errors.New("Enter a New API dashboard token or an sk- key from this site.")
	errFormat = errors.New("This site did not return valid New API usage data. Check the site address or import a usage CSV.")
	errRange  = errors.New("The site limits usage queries. Try importing a usage CSV.")
	errAuth   = errors.New("The site rejected this request. Check your key and usage permissions or import a usage CSV.")
	// Older New API servers use unprefixed 28- or 32-character personal access tokens.
	legacyPAT    = regexp.MustCompile("^(?:[A-Za-z0-9+/]{28}|[A-Za-z0-9+/]{30}==|[A-Za-z0-9+/]{31}=|[A-Za-z0-9+/]{32})$")
	unknownModel = regexp.MustCompile("(?i)^((unknown|unidentified|unspecified)([ _-]model)?|undefined|null|n/a|未识别.*|未标明.*|未知.*|<synthetic>|-|—)$")
)

// Fetch returns UTC daily totals for the selected calendar year. Dashboard
// tokens cover retained account history. An sk- key only covers its own recent
// logs since New API's /api/log/token endpoint has a server cap and no paging.
func Fetch(ctx context.Context, site, key string, year int, progress func(done, total int)) (report.Source, error) {
	return fetch(ctx, site, key, year, progress, time.Now().UTC())
}

func endpoint(site string) (string, error) {
	site = strings.TrimSpace(site)
	if site == "" || len(site) > 2048 || strings.ContainsAny(site, "\\?#%") || strings.IndexFunc(site, unicode.IsSpace) >= 0 {
		return "", errSite
	}
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.HasSuffix(u.Host, ":") {
		return "", errSite
	}
	if path := strings.TrimSuffix(u.Path, "/"); path != "" && path != "/v1" {
		return "", errSite
	}
	if u.Scheme != "https" {
		local := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
		if !local || u.Scheme != "http" {
			return "", errSite
		}
	}
	return u.Scheme + "://" + u.Host, nil
}

func credential(raw string) (key string, recent bool, err error) {
	key = strings.TrimSpace(raw)
	if len(key) > 7 && strings.EqualFold(key[:7], "Bearer ") {
		key = strings.TrimSpace(key[7:])
	}
	for _, ch := range key {
		if ch < 33 || ch > 126 {
			return "", false, errKey
		}
	}
	if len(key) > 512 {
		return "", false, errKey
	}
	switch {
	case strings.HasPrefix(key, "nap_") && len(key) > 4, legacyPAT.MatchString(key):
		return key, false, nil
	case strings.HasPrefix(key, "sk-") && len(key) > 3:
		return key, true, nil
	default:
		return "", false, errKey
	}
}

type row struct {
	CreatedAt json.Number `json:"created_at"`
	Model     string      `json:"model_name"`
	Tokens    json.Number `json:"token_used"`
	Type      json.Number `json:"type"`
	Input     json.Number `json:"prompt_tokens"`
	Output    json.Number `json:"completion_tokens"`
	ID        string      `json:"request_id"`
}

type group struct{ date, model string }

// Keep response metadata out of the report, including any value that could
// cause the CSV exporter to write a formula or the UI to echo a credential.
func validModel(model, key string) bool {
	first, _ := utf8.DecodeRuneInString(model)
	return model != "" && len(model) <= 200 && !strings.Contains(model, key) &&
		!strings.ContainsRune("=+@-＝＋＠－", first) && !unknownModel.MatchString(model) &&
		!strings.ContainsAny(model, "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069") &&
		strings.IndexFunc(model, unicode.IsControl) < 0
}

func fetch(ctx context.Context, site, rawKey string, year int, progress func(int, int), now time.Time) (report.Source, error) {
	var empty report.Source
	base, err := endpoint(site)
	if err != nil {
		return empty, err
	}
	key, recent, err := credential(rawKey)
	if err != nil {
		return empty, err
	}
	if year < 2000 || year > now.UTC().Year() {
		return empty, errors.New("Choose a year that has already started.")
	}
	start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
	stop := min(start.AddDate(1, 0, 0).Unix(), now.Unix()+1)
	if progress == nil {
		progress = func(int, int) {}
	}
	// The token is sent only in this site's Authorization header. A clean
	// transport avoids shared cookies, ambient proxy settings and client state.
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout:    10 * time.Second,
			MaxResponseHeaderBytes: 128 << 10,
			IdleConnTimeout:        30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	source := report.Source{Name: "New API"}
	totals := make(map[group]int64)
	// GetUserQuotaDates permits at most 30 days per query in older releases.
	// Newer installations can configure smaller spans. Ranges are inclusive on
	// the wire and half-open everywhere else.
	days := int((stop - start.Unix() + daySeconds - 1) / daySeconds)
	span := int64(30)
	if recent {
		source.Name = "New API · recent key logs"
		days = 1
	}
	progress(0, days)
	for cursor := start.Unix(); cursor < stop; {
		end := min(cursor+span*daySeconds, stop)
		target := base + "/api/data/self?start_timestamp=" + strconv.FormatInt(cursor, 10) + "&end_timestamp=" + strconv.FormatInt(end-1, 10)
		if recent {
			end = stop
			target = base + "/api/log/token"
		}
		rows, err := request(ctx, client, target, key)
		if !recent && errors.Is(err, errRange) && end-cursor > daySeconds {
			if span > 7 {
				span = 7
			} else {
				span = 1
			}
			continue
		}
		if err != nil {
			return empty, err
		}
		seen := make(map[string]bool)
		for _, r := range rows {
			if ctx.Err() != nil {
				return empty, ctx.Err()
			}
			if recent {
				typ, err := r.Type.Int64()
				if err != nil {
					return empty, errFormat
				}
				if typ != 2 { // Only LogTypeConsume, excluding errors, refunds and top-ups.
					continue
				}
			}
			ts, err := r.CreatedAt.Int64()
			if err != nil || ts <= 0 {
				return empty, errFormat
			}
			if ts < cursor || ts >= end {
				continue
			}
			var amount int64
			if recent {
				in, a := r.Input.Int64()
				out, b := r.Output.Int64()
				if a != nil || b != nil || in < 0 || out < 0 || in > math.MaxInt64-out {
					return empty, errFormat
				}
				amount = in + out
			} else {
				amount, err = r.Tokens.Int64()
				if err != nil || amount < 0 {
					return empty, errFormat
				}
			}
			if amount == 0 {
				continue
			}
			model := strings.TrimSpace(r.Model)
			if !validModel(model, key) {
				source.Skipped++
				continue
			}
			if recent && r.ID != "" && r.ID != "-" {
				sig := r.ID + "\x00" + model + "\x00" + strconv.FormatInt(amount, 10)
				if seen[sig] {
					continue
				}
				seen[sig] = true
			}
			g := group{time.Unix(ts, 0).UTC().Format(time.DateOnly), model}
			if totals[g] > math.MaxInt64-amount {
				return empty, errFormat
			}
			totals[g] += amount
		}
		cursor = end
		done := int((cursor - start.Unix() + daySeconds - 1) / daySeconds)
		progress(min(done, days), days)
	}
	if len(totals) == 0 {
		if recent {
			return empty, errors.New("No usage for this year in the key's recent logs. Use a dashboard token or import a usage CSV for more history.")
		}
		return empty, errors.New("No relay usage found for this year. Check the site's usage history or import a usage CSV.")
	}
	for g, n := range totals {
		source.Rows = append(source.Rows, report.Row{Date: g.date, Model: g.model, Tokens: strconv.FormatInt(n, 10)})
	}
	sort.Slice(source.Rows, func(i, j int) bool {
		a, b := source.Rows[i], source.Rows[j]
		if a.Date != b.Date {
			return a.Date < b.Date
		}
		return a.Model < b.Model
	})
	return source, nil
}

func request(ctx context.Context, client *http.Client, target, key string) ([]row, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errSite
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en")
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Could not connect to the relay. Check the site address and its HTTPS certificate.")
	}
	defer response.Body.Close()
	switch code := response.StatusCode; {
	case code == http.StatusOK:
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, errAuth
	case code == http.StatusTooManyRequests:
		return nil, errors.New("The relay is rate limiting requests. Please try again later.")
	case code >= 300 && code < 400:
		return nil, errors.New("The relay redirected the request. Enter the final New API site address directly.")
	case code == http.StatusNotFound:
		return nil, errors.New("The relay does not expose this New API endpoint. Check the site or import a usage CSV.")
	default:
		return nil, errors.New("The relay could not return usage data. Please try again later.")
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("The relay response was interrupted. Please retry.")
	}
	if len(raw) > maxBytes {
		return nil, errRange
	}
	var envelope struct {
		Success *bool
		Message string
		Data    json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil || envelope.Success == nil {
		return nil, errFormat
	}
	if !*envelope.Success {
		msg := strings.ToLower(envelope.Message)
		if strings.Contains(msg, "time range") || strings.Contains(msg, "date range") || strings.Contains(msg, "时间跨度") || strings.Contains(msg, "时间范围") {
			return nil, errRange
		}
		return nil, errAuth
	}
	var rows []row
	if json.Unmarshal(envelope.Data, &rows) != nil {
		return nil, errFormat
	}
	return rows, nil
}
