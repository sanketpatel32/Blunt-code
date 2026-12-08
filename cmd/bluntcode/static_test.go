package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"bluntcode/internal/api"
)

// The embedded web bundle ships a real index.html; every assertion below
// depends on it, so fail loudly if the build step did not run.
func requireIndexAsset(t *testing.T) {
	t.Helper()
	content, err := fs.Sub(staticFiles, "static")
	if err != nil {
		t.Fatalf("static subtree: %v", err)
	}
	data, err := fs.ReadFile(content, "index.html")
	if err != nil || len(data) == 0 {
		t.Fatalf("embedded index.html missing or empty; run scripts/build.ps1 before testing")
	}
}

func requireMainJSAsset(t *testing.T) (string, []byte) {
	t.Helper()
	content, err := fs.Sub(staticFiles, "static")
	if err != nil {
		t.Fatalf("static subtree: %v", err)
	}
	html, err := fs.ReadFile(content, "index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	match := regexp.MustCompile(`src="/(assets/[^"]+\.js)"`).FindSubmatch(html)
	if match == nil {
		t.Fatal("index.html does not reference a main JavaScript bundle")
	}
	name := string(match[1])
	raw, err := fs.ReadFile(content, name)
	if err != nil || len(raw) == 0 {
		t.Fatalf("main JavaScript bundle %s missing or empty: %v", name, err)
	}
	return name, raw
}

func TestStaticHandlerServesAppShellAndFallsBackForClientRoutes(t *testing.T) {
	requireIndexAsset(t)
	handler := staticHandler()

	// The root serves the app shell.
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `<div id="root">`) {
		t.Fatalf("root must serve the app shell: %d", response.Code)
	}

	// Client-side routes fall back to the same shell instead of a 404.
	for _, route := range []string{"/workspaces", "/findings", "/tools", "/settings", "/scans/foo"} {
		request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+route, nil)
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `<div id="root">`) {
			t.Fatalf("client route %s must fall back to the app shell: %d", route, response.Code)
		}
	}
}

func TestStaticHandlerServesRealAssetsDirectly(t *testing.T) {
	requireIndexAsset(t)
	content, err := fs.Sub(staticFiles, "static")
	if err != nil {
		t.Fatalf("static subtree: %v", err)
	}
	entries, err := fs.ReadDir(content, "assets")
	if err != nil || len(entries) == 0 {
		t.Skip("no hashed assets present; skipping direct asset probe")
	}
	name := entries[0].Name()
	handler := staticHandler()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/assets/"+name, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Body.Len() == 0 {
		t.Fatalf("hashed asset %s must serve directly: %d (%d bytes)", name, response.Code, response.Body.Len())
	}
}

func TestStaticHandlerMissingAssetsReturn404(t *testing.T) {
	requireIndexAsset(t)
	handler := staticHandler()
	// Missing file-like paths must 404 instead of falling back to the shell:
	// index.html under a .js URL fails the module MIME check and gets cached.
	for _, path := range []string{"/assets/missing-bundle.js", "/assets/stale-abc123.css", "/missing-icon.svg", "/favicon.ico", "/robots.txt"} {
		request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Fatalf("missing asset %s must 404, got %d", path, response.Code)
		}
		if strings.Contains(response.Body.String(), `<div id="root">`) {
			t.Fatalf("missing asset %s must not serve the app shell", path)
		}
	}
}

func TestStaticHandlerCacheHeaders(t *testing.T) {
	requireIndexAsset(t)
	// Exercise the production wrapping: StaticGuard seeds API-safe no-store
	// headers, and the static handler must replace them for cacheable assets.
	handler := api.StaticGuard(staticHandler())
	content, err := fs.Sub(staticFiles, "static")
	if err != nil {
		t.Fatalf("static subtree: %v", err)
	}
	entries, err := fs.ReadDir(content, "assets")
	if err != nil || len(entries) == 0 {
		t.Skip("no hashed assets present; skipping cache header probe")
	}
	// Content-hashed bundles are immutable.
	name := entries[0].Name()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/assets/"+name, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if got := response.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("hashed asset %s must be immutable, got Cache-Control %q", name, got)
	}

	// The shell and everything else must always be revalidated.
	for _, path := range []string{"/", "/workspaces", "/scans/foo", "/llms.txt"} {
		request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s must serve: %d", path, response.Code)
		}
		if got := response.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s must be no-cache, got Cache-Control %q", path, got)
		}
	}

	// /index.html canonicalizes to / with a redirect; that redirect must not
	// be cached either.
	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1/index.html", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusMovedPermanently {
		t.Fatalf("/index.html must redirect to /: %d", response.Code)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("/index.html redirect must be no-cache, got Cache-Control %q", got)
	}
}

func gunzipBody(t *testing.T, body []byte) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("gzip decode: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return decoded
}

func TestStaticHandlerContentEncodingNegotiation(t *testing.T) {
	requireIndexAsset(t)
	name, raw := requireMainJSAsset(t)
	handler := staticHandler()
	cases := []struct {
		acceptEncoding string
		wantGzip       bool
	}{
		{"br, gzip", true},
		{"GZip", true},
		{"*", true},
		{"gzip;q=0.5", true},
		{"", false},
		{"br", false},
		{"x-gzip", false},
		{"gzip;q=0", false},
		{"gzip;q", false},
		{"gzip;q=banana", false},
		{"gzip;q=0, *;q=1", false},
	}
	for _, tc := range cases {
		request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/"+name, nil)
		if tc.acceptEncoding != "" {
			request.Header.Set("Accept-Encoding", tc.acceptEncoding)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("Accept-Encoding %q: status %d", tc.acceptEncoding, response.Code)
		}
		if got := response.Header().Get("Vary"); got != "Accept-Encoding" {
			t.Fatalf("Accept-Encoding %q: Vary = %q, want Accept-Encoding", tc.acceptEncoding, got)
		}
		gotGzip := response.Header().Get("Content-Encoding") == "gzip"
		if gotGzip != tc.wantGzip {
			t.Fatalf("Accept-Encoding %q: gzip = %v, want %v", tc.acceptEncoding, gotGzip, tc.wantGzip)
		}
		if tc.wantGzip {
			if response.Body.Len() >= len(raw) {
				t.Fatalf("Accept-Encoding %q: gzip body = %d bytes, raw = %d", tc.acceptEncoding, response.Body.Len(), len(raw))
			}
		} else if response.Body.Len() != len(raw) {
			t.Fatalf("Accept-Encoding %q: identity body = %d bytes, raw = %d", tc.acceptEncoding, response.Body.Len(), len(raw))
		}
	}

	// Multiple header lines are one comma-separated header semantically.
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/"+name, nil)
	request.Header.Add("Accept-Encoding", "br")
	request.Header.Add("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if got := response.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("split Accept-Encoding headers: Content-Encoding = %q, want gzip", got)
	}
}

func TestStaticHandlerGzipResponseIsOriginalAsset(t *testing.T) {
	requireIndexAsset(t)
	name, raw := requireMainJSAsset(t)
	handler := staticHandler()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/"+name, nil)
	request.Header.Set("Accept-Encoding", "gzip")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("gzip asset status = %d", response.Code)
	}
	if got := response.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := response.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q, want immutable asset policy", got)
	}
	if contentType := response.Header().Get("Content-Type"); !strings.Contains(strings.ToLower(contentType), "javascript") {
		t.Fatalf("Content-Type = %q, want JavaScript", contentType)
	}
	length, err := strconv.Atoi(response.Header().Get("Content-Length"))
	if err != nil || length != response.Body.Len() {
		t.Fatalf("Content-Length = %q, encoded body = %d bytes", response.Header().Get("Content-Length"), response.Body.Len())
	}
	if decoded := gunzipBody(t, response.Body.Bytes()); !bytes.Equal(decoded, raw) {
		t.Fatalf("gzip body decoded to %d bytes, want original %d bytes", len(decoded), len(raw))
	}
}

func TestStaticHandlerGzipRangeRequestsUseEncodedRepresentation(t *testing.T) {
	requireIndexAsset(t)
	name, _ := requireMainJSAsset(t)
	handler := staticHandler()
	fullRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/"+name, nil)
	fullRequest.Header.Set("Accept-Encoding", "gzip")
	full := httptest.NewRecorder()
	handler.ServeHTTP(full, fullRequest)
	if full.Code != http.StatusOK || full.Body.Len() < 100 {
		t.Fatalf("gzip fixture status/body = %d/%d", full.Code, full.Body.Len())
	}

	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/"+name, nil)
	request.Header.Set("Accept-Encoding", "gzip")
	request.Header.Set("Range", "bytes=0-99")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusPartialContent {
		t.Fatalf("gzip range status = %d, want 206", response.Code)
	}
	wantRange := "bytes 0-99/" + strconv.Itoa(full.Body.Len())
	if got := response.Header().Get("Content-Range"); got != wantRange {
		t.Fatalf("Content-Range = %q, want %q", got, wantRange)
	}
	if got := response.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("gzip range Content-Encoding = %q", got)
	}
	if !bytes.Equal(response.Body.Bytes(), full.Body.Bytes()[:100]) {
		t.Fatal("gzip range body is not the first 100 encoded bytes")
	}
}

func TestStaticHandlerCompressesShellAndClientFallback(t *testing.T) {
	requireIndexAsset(t)
	handler := staticHandler()
	for _, path := range []string{"/", "/workspaces", "/scans/foo"} {
		request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		request.Header.Set("Accept-Encoding", "gzip")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s status = %d", path, response.Code)
		}
		if got := response.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("%s Content-Encoding = %q, want gzip", path, got)
		}
		if got := response.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("%s Cache-Control = %q, want no-cache", path, got)
		}
		if decoded := gunzipBody(t, response.Body.Bytes()); !strings.Contains(string(decoded), `<div id="root">`) {
			t.Fatalf("%s gzip body did not decode to the app shell", path)
		}
	}
}

func TestStaticHandlerSetsUICSP(t *testing.T) {
	requireIndexAsset(t)
	handler := staticHandler()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	csp := response.Header().Get("Content-Security-Policy")
	// The hash must pin the inline theme-bootstrap script byte-for-byte, and
	// the baseline guarantees (default-src, frame-ancestors) must survive.
	for _, want := range []string{
		"default-src 'self'",
		"script-src 'self' 'sha256-gMFUVisKoRJ8huq/bU22WXwXuGkvf3qxmHf5PFpFc/I='",
		"style-src 'self' 'unsafe-inline'",
		"frame-ancestors 'none'",
	} {
		if !strings.Contains(csp, want) {
			t.Fatalf("UI Content-Security-Policy must contain %q, got %q", want, csp)
		}
	}
}

// TestStaticCSPPinsEveryInlineScript recomputes the SHA-256 of each inline
// <script> in the embedded index.html and requires staticCSP to allow it.
// Without it, editing the theme bootstrap silently made the browser block it
// (the UI then painted in the wrong theme and logged a CSP violation).
func TestStaticCSPPinsEveryInlineScript(t *testing.T) {
	requireIndexAsset(t)
	content, err := fs.Sub(staticFiles, "static")
	if err != nil {
		t.Fatalf("static subtree: %v", err)
	}
	html, err := fs.ReadFile(content, "index.html")
	if err != nil {
		t.Fatalf("read index.html: %v", err)
	}
	inline := regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>(.*?)</script>`)
	found := 0
	for _, match := range inline.FindAllSubmatch(html, -1) {
		if regexp.MustCompile(`<script[^>]*\ssrc=`).Match(match[0]) {
			continue
		}
		found++
		sum := sha256.Sum256(match[1])
		want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !strings.Contains(staticCSP, want) {
			t.Fatalf("staticCSP does not allow inline script %d; add %s", found, want)
		}
	}
	if found == 0 {
		t.Fatal("expected the inline theme-bootstrap script in index.html")
	}
}
