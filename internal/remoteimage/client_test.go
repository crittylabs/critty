package remoteimage

import (
	"context"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestAllowedImageURL(t *testing.T) {
	client := New([]string{"Images.Example.org", ".CDN.Example.org", "ASSET-*.example.org", ".media-*.example.net", "*.files.example.com"}, DefaultCacheMaxBytes)
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"https://images.example.org/photo.png", true},
		{"https://IMAGES.EXAMPLE.ORG:443/photo.png", true},
		{"http://images.example.org/photo.png", false},
		{"//images.example.org/photo.png", false},
		{"https://images.example.org:8443/photo.png", false},
		{"https://login@images.example.org/photo.png", false},
		{"https://images.example.org@other.example.org/photo.png", false},
		{"https://sub.images.example.org/photo.png", false},
		{"https://images.example.org.other.example.org/photo.png", false},
		{"https://media.cdn.example.org/photo.png", true},
		{"https://A.MEDIA.CDN.EXAMPLE.ORG:443/photo.png", true},
		{"https://cdn.example.org/photo.png", false},
		{"https://othercdn.example.org/photo.png", false},
		{"https://media.cdn.example.org.other.example.org/photo.png", false},
		{"https://asset-new.example.org/photo.png", true},
		{"https://asset-new.sub.example.org/photo.png", false},
		{"https://asset-new.example.org.other.example.org/photo.png", false},
		{"https://x.media-new.example.net/photo.png", true},
		{"https://media-new.example.net/photo.png", false},
		{"https://one.files.example.com/photo.png", true},
		{"https://two.one.files.example.com/photo.png", false},
	} {
		t.Run(tc.url, func(t *testing.T) {
			if got := client.Allows(tc.url); got != tc.want {
				t.Errorf("Allows = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPublicImageAddresses(t *testing.T) {
	for _, tc := range []struct {
		address string
		want    bool
	}{
		{"1.1.1.1", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"172.16.0.1", false},
		{"169.254.169.254", false},
		{"100.64.0.1", false},
		{"::1", false},
		{"::ffff:192.168.0.1", false},
		{"fc00::1", false},
		{"64:ff9b::a00:1", false},
	} {
		t.Run(tc.address, func(t *testing.T) {
			if got := publicIP(netip.MustParseAddr(tc.address)); got != tc.want {
				t.Errorf("publicIP = %v, want %v", got, tc.want)
			}
		})
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestFetchRedirects(t *testing.T) {
	for _, tc := range []struct {
		name, location, wantError string
		wantHosts                 []string
	}{
		{"permitted", "https://media.cdn.example.org/badge", "", []string{"images.example.org", "media.cdn.example.org"}},
		{"wildcard", "https://asset-1.example.org/badge", "", []string{"images.example.org", "asset-1.example.org"}},
		{"wildcard cannot span labels", "https://asset-1.other.example.org/badge", "outside the image allowlist", []string{"images.example.org"}},
		{"different host", "https://other.example.org/badge", "outside the image allowlist", []string{"images.example.org"}},
		{"downgrade", "http://media.cdn.example.org/badge", "outside the image allowlist", []string{"images.example.org"}},
		{"loop", "/start", "too many image redirects", []string{"images.example.org", "images.example.org", "images.example.org", "images.example.org"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := New([]string{"images.example.org", ".cdn.example.org", "asset-*.example.org"}, DefaultCacheMaxBytes)
			var hosts []string
			client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
				if ref := req.Referer(); ref != "" {
					t.Error("redirect sent a Referer")
				}
				hosts = append(hosts, req.URL.Hostname())
				resp := &http.Response{Request: req, Header: make(http.Header), Body: http.NoBody}
				if req.URL.Path == "/start" {
					resp.StatusCode = http.StatusFound
					resp.Header.Set("Location", tc.location)
				} else {
					resp.StatusCode = http.StatusOK
					resp.Header.Set("Content-Type", "image/svg+xml; charset=utf-8")
					resp.Body = io.NopCloser(strings.NewReader("<svg/>"))
				}
				return resp, nil
			})
			image, err := client.Fetch(t.Context(), "https://images.example.org/start?token=test")
			if tc.wantError == "" {
				if err != nil || !image.SVG || string(image.Data) != "<svg/>" {
					t.Fatalf("Fetch = %q, SVG %v, error %v", image.Data, image.SVG, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), "token=") {
				t.Fatalf("Fetch error = %v, want %q without request query", err, tc.wantError)
			}
			if !slices.Equal(hosts, tc.wantHosts) {
				t.Fatalf("contacted hosts %v, want %v", hosts, tc.wantHosts)
			}
		})
	}
}

func TestIsPreviewable(t *testing.T) {
	for _, tc := range []struct {
		name, contentType, redirect string
		status                      int
		size                        int64
		want                        bool
	}{
		{"extensionless", "image/png", "", 200, -1, true},
		{"allowed redirect", "image/svg+xml; charset=utf-8", "https://cdn.example.org/asset", 200, 512, true},
		{"blocked redirect", "image/jpeg", "https://other.example.org/asset", 200, 0, false},
		{"web page", "text/html", "", 200, 100, false},
		{"unsupported image", "image/avif", "", 200, 100, false},
		{"no type", "", "", 200, 0, false},
		{"not found", "image/png", "", 404, 0, false},
		{"oversized", "image/gif", "", 200, maxBytes + 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := New([]string{"images.example.org", "cdn.example.org"}, 0)
			client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodHead || !client.allows(req.URL) {
					t.Fatalf("unexpected request %s %s", req.Method, req.URL)
				}
				resp := &http.Response{Request: req, Header: make(http.Header), Body: http.NoBody,
					StatusCode: tc.status, ContentLength: tc.size}
				if req.URL.Path == "/start" && tc.redirect != "" {
					resp.StatusCode = http.StatusFound
					resp.Header.Set("Location", tc.redirect)
				}
				resp.Header.Set("Content-Type", tc.contentType)
				return resp, nil
			})
			if got := client.IsPreviewable(t.Context(), "https://images.example.org/start"); got != tc.want {
				t.Fatalf("IsPreviewable = %v, want %v", got, tc.want)
			}
			if client.IsPreviewable(t.Context(), "https://other.example.org/start") {
				t.Fatal("blocked host reported as previewable")
			}
		})
	}
}

func TestIsVideoUsesRangeFallbackForLargeVideo(t *testing.T) {
	client := New([]string{"media.example.org"}, 0)
	var methods []string
	client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		methods = append(methods, req.Method)
		resp := &http.Response{Request: req, Header: make(http.Header), Body: http.NoBody}
		if req.Method == http.MethodHead {
			resp.StatusCode = http.StatusMethodNotAllowed
			return resp, nil
		}
		if got := req.Header.Get("Range"); got != "bytes=0-0" {
			t.Fatalf("unexpected Range: %q", got)
		}
		resp.StatusCode = http.StatusPartialContent
		resp.Header.Set("Content-Type", "video/mp4")
		resp.Header.Set("Content-Range", "bytes 0-0/90000000")
		return resp, nil
	})
	if !client.IsVideo(t.Context(), "https://media.example.org/opaque") ||
		!slices.Equal(methods, []string{http.MethodHead, http.MethodGet}) {
		t.Fatalf("extensionless video not detected: %v", methods)
	}
}

func TestPreviewRangeFallback(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		head, get                     int
		location, media, contentRange string
		want                          bool
	}{
		{"signed image", 403, 206, "https://cdn.example.org/image", "image/png", "bytes 0-0/200", true},
		{"range ignored", 405, 200, "", "image/jpeg", "", true},
		{"not implemented", 501, 206, "", "image/webp", "bytes 0-0/*", true},
		{"too large", 403, 206, "", "image/png", "bytes 0-0/9999999", false},
		{"web page", 403, 206, "", "text/html", "bytes 0-0/500", false},
		{"still forbidden", 403, 403, "", "image/png", "", false},
		{"blocked GET redirect", 405, 206, "https://other.example.org/image", "image/png", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := New([]string{"images.example.org", "cdn.example.org"}, 0)
			const start = "https://images.example.org/asset"
			var calls []string
			client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
				calls = append(calls, req.Method+" "+req.URL.String())
				if !client.allows(req.URL) {
					t.Fatalf("contacted blocked URL %s", req.URL)
				}
				resp := &http.Response{Request: req, Header: make(http.Header), Body: http.NoBody}
				switch req.Method {
				case http.MethodHead:
					if req.URL.String() == start {
						resp.StatusCode = http.StatusFound
						resp.Header.Set("Location", "https://cdn.example.org/head")
					} else {
						resp.StatusCode = tc.head
					}
				case http.MethodGet:
					if req.Header.Get("Range") != "bytes=0-0" {
						t.Fatalf("unexpected Range header %q", req.Header.Get("Range"))
					}
					if req.URL.String() == start && tc.location != "" {
						resp.StatusCode = http.StatusFound
						resp.Header.Set("Location", tc.location)
					} else {
						resp.StatusCode = tc.get
						resp.Header.Set("Content-Range", tc.contentRange)
						resp.Header.Set("Content-Type", tc.media)
					}
				}
				return resp, nil
			})
			if got := client.IsPreviewable(t.Context(), start); got != tc.want {
				t.Fatalf("IsPreviewable = %v, want %v", got, tc.want)
			}
			wantCalls := []string{"HEAD " + start, "HEAD https://cdn.example.org/head", "GET " + start}
			if tc.location != "" && client.Allows(tc.location) {
				wantCalls = append(wantCalls, "GET "+tc.location)
			}
			if !slices.Equal(calls, wantCalls) {
				t.Fatalf("requests = %v, want %v", calls, wantCalls)
			}
		})
	}
}

func TestFetchResponseLimits(t *testing.T) {
	for _, tc := range []struct {
		name, want    string
		status        int
		contentLength int64
		bodySize      int
	}{
		{"non-success", "HTTP 404", http.StatusNotFound, 0, 0},
		{"declared limit", "exceeds 5 MiB", http.StatusOK, maxBytes + 1, 0},
		{"streamed limit", "exceeds 5 MiB", http.StatusOK, -1, maxBytes + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := New([]string{"images.example.org"}, DefaultCacheMaxBytes)
			client.http.Transport = transportFunc(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					Request: req, StatusCode: tc.status, ContentLength: tc.contentLength,
					Body: io.NopCloser(strings.NewReader(strings.Repeat("x", tc.bodySize))),
				}, nil
			})
			if _, err := client.Fetch(t.Context(), "https://images.example.org/pic.png"); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Fetch error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestFetchWithEmptyAllowlist(t *testing.T) {
	client := New(nil, DefaultCacheMaxBytes)
	const url = "https://images.example.org/pic.png"
	if client.Allows(url) {
		t.Fatal("empty allowlist allowed URL")
	}
	if _, err := client.Fetch(context.Background(), url); err == nil {
		t.Fatal("empty allowlist accepted fetch")
	}
}
