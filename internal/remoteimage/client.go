// Package remoteimage fetches previews from user-approved HTTPS hosts.
package remoteimage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/crittylabs/critty/v3/internal/imageinfo"
	"github.com/crittylabs/critty/v3/internal/xdg"
)

const (
	maxBytes = 5 << 20
	timeout  = 5 * time.Second
)

var hostname = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)*[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func ValidateHosts(hosts []string) error {
	for _, entry := range hosts {
		host := strings.TrimPrefix(entry, ".")
		sample := strings.ReplaceAll(host, "*", "a")
		if len(host) > 253 || !strings.Contains(entry, ".") || !hostname.MatchString(sample) || net.ParseIP(host) != nil {
			return fmt.Errorf("remote_image_hosts requires a DNS hostname, wildcard pattern, or dot-prefixed suffix, got %q", entry)
		}
	}
	return nil
}

type Client struct {
	hosts    map[string]bool
	patterns []*regexp.Regexp
	http     http.Client
	slots    chan struct{}
	cache    diskCache
	trimOnce sync.Once
	policy   [32]byte
	refresh  atomic.Int64
}

// Image contains the original response. Cache stores it only after the
// caller has successfully prepared a preview.
type Image struct {
	Data []byte
	SVG  bool
	save func(context.Context)
}

func (i Image) Cache(ctx context.Context) {
	if i.save != nil {
		i.save(ctx)
	}
}

// New creates a fetcher for validated hosts. A zero limit disables disk
// caching. A nil client denies every URL.
func New(hosts []string, cacheMaxBytes int64) *Client {
	if len(hosts) == 0 {
		return nil
	}
	c := &Client{
		hosts: make(map[string]bool, len(hosts)), slots: make(chan struct{}, 4),
		cache: diskCache{dir: filepath.Join(xdg.CacheHome(), "remote-images", "v1"), limit: cacheMaxBytes},
	}
	policy := make([]string, 0, len(hosts))
	for _, entry := range hosts {
		entry = strings.ToLower(entry)
		policy = append(policy, entry)
		if !strings.Contains(entry, "*") {
			c.hosts[entry] = true
			continue
		}
		host, suffix := strings.CutPrefix(entry, ".")
		pattern := strings.ReplaceAll(regexp.QuoteMeta(host), `\*`, `[a-z0-9-]*`)
		if suffix {
			pattern = `(?:[a-z0-9-]+\.)+` + pattern
		}
		c.patterns = append(c.patterns, regexp.MustCompile("^"+pattern+"$"))
	}
	slices.Sort(policy)
	c.policy = sha256.Sum256([]byte(strings.Join(slices.Compact(policy), "\n")))
	c.http = http.Client{
		Transport: &http.Transport{
			DialContext:            dialPublic,
			ForceAttemptHTTP2:      true,
			MaxIdleConns:           8,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 32 << 10,
		},
		CheckRedirect: c.checkRedirect,
	}
	return c
}

func (c *Client) Allows(rawURL string) bool {
	if c == nil {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	return err == nil && c.allows(u)
}

func (c *Client) allows(u *url.URL) bool {
	if c == nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return false
	}
	host := u.Hostname()
	if len(host) > 253 || !hostname.MatchString(host) || net.ParseIP(host) != nil || u.Host != host && u.Host != host+":443" {
		return false
	}
	host = strings.ToLower(host)
	if c.hosts[host] {
		return true
	}
	for i := range len(host) {
		if host[i] == '.' && c.hosts[host[i:]] {
			return true
		}
	}
	for _, pattern := range c.patterns {
		if pattern.MatchString(host) {
			return true
		}
	}
	return false
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if !c.allows(req.URL) {
		return errors.New("redirect target is outside the image allowlist")
	}
	if len(via) > 3 {
		return errors.New("too many image redirects")
	}
	req.Header.Del("Referer")
	return nil
}

// Refresh makes the next fetch for each URL bypass entries from before a
// manual reload. Other clients can still reuse those entries.
func (c *Client) Refresh() {
	if c != nil {
		c.refresh.Store(time.Now().UnixNano())
	}
}

// IsPreviewable checks an ordinary link without downloading its body.
func (c *Client) IsPreviewable(ctx context.Context, rawURL string) bool {
	contentType, size := c.probe(ctx, rawURL)
	if size > maxBytes {
		return false
	}
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml":
		return true
	}
	return false
}

// IsVideo checks whether an allowed URL serves video without reading its body.
func (c *Client) IsVideo(ctx context.Context, rawURL string) bool {
	contentType, _ := c.probe(ctx, rawURL)
	return strings.HasPrefix(contentType, "video/")
}

func (c *Client) probe(ctx context.Context, rawURL string) (contentType string, size int64) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodHead, rawURL)
	if err != nil {
		return "", 0
	}
	defer func() { <-c.slots }()
	resp, err := c.http.Do(req)
	if err != nil {
		return "", 0
	}
	switch resp.StatusCode {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		resp.Body.Close()
		// Start at the original URL so redirects can issue a URL signed for GET.
		req = req.Clone(ctx)
		req.Method = http.MethodGet
		req.Header.Set("Range", "bytes=0-0")
		resp, err = c.http.Do(req)
		if err != nil {
			return "", 0
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && !(req.Method == http.MethodGet && resp.StatusCode == http.StatusPartialContent) {
		return "", 0
	}
	size = resp.ContentLength
	if resp.StatusCode == http.StatusPartialContent {
		_, total, _ := strings.Cut(resp.Header.Get("Content-Range"), "/")
		if n, err := strconv.ParseInt(total, 10, 64); err == nil {
			size = n
		}
	}
	contentType, _, err = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return "", size
	}
	return contentType, size
}

// request validates the URL and reserves a slot until the caller is done.
func (c *Client) request(ctx context.Context, method, rawURL string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSpace(rawURL), nil)
	if err != nil || !c.allows(req.URL) {
		return nil, errors.New("URL is outside the image allowlist")
	}
	req.URL.Fragment, req.URL.RawFragment = "", ""
	select {
	case c.slots <- struct{}{}:
		return req, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Fetch reads an image from the disk cache or directly from the remote host.
func (c *Client) Fetch(ctx context.Context, rawURL string) (Image, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := c.request(ctx, http.MethodGet, rawURL)
	if err != nil {
		return Image{}, err
	}
	defer func() { <-c.slots }()
	c.trimOnce.Do(func() { _ = c.cache.trim(ctx) })
	// A hit is valid only under the same policy that allowed every redirect.
	// Keep signed URLs and their query strings out of filenames and metadata.
	key := fmt.Sprintf("%x.image", sha256.Sum256(append(c.policy[:], req.URL.String()...)))
	started := time.Now()
	if entry, ok := c.cache.get(ctx, key, started, c.refresh.Load()); ok {
		return entry, nil
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			// Request errors otherwise expose the full URL, including query parameters.
			err = requestErr.Err
		}
		return Image{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Image{}, fmt.Errorf("image server returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxBytes {
		return Image{}, errors.New("image exceeds 5 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return Image{}, err
	}
	if len(data) > maxBytes {
		return Image{}, errors.New("image exceeds 5 MiB")
	}
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	svg := contentType == "image/svg+xml" || imageinfo.SVGPath(resp.Request.URL.Path)
	image := Image{Data: data, SVG: svg}
	if expires, ok := cacheExpiry(resp.Header, time.Now()); ok {
		header := cacheHeader{fetched: started.UnixNano(), expires: expires, svg: svg}
		image.save = func(ctx context.Context) {
			// A cache on a read-only or busy filesystem is optional.
			_ = c.cache.put(ctx, key, header, data)
		}
	}
	return image, nil
}

func cacheExpiry(header http.Header, now time.Time) (int64, bool) {
	var ageSeconds int64
	var hasMaxAge bool
	for directive := range strings.SplitSeq(strings.Join(header.Values("Cache-Control"), ","), ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(directive), "=")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "no-store", "no-cache":
			return 0, false
		case "max-age":
			seconds, err := strconv.ParseInt(strings.Trim(strings.TrimSpace(value), "\""), 10, 32)
			if err != nil || seconds <= 0 || hasMaxAge {
				return 0, false
			}
			ageSeconds, hasMaxAge = seconds, true
		}
	}
	if hasMaxAge {
		age, _ := strconv.ParseInt(header.Get("Age"), 10, 32)
		remaining := ageSeconds - max(0, age)
		if remaining <= 0 {
			return 0, false
		}
		return now.Add(time.Duration(remaining) * time.Second).UnixNano(), true
	}
	if expires, err := http.ParseTime(header.Get("Expires")); err == nil {
		return expires.UnixNano(), expires.After(now)
	}
	return 0, true
}

// dialPublic connects to the resolved address that passed the policy check.
// The transport still uses the original hostname for TLS verification.
func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
	if err != nil {
		return nil, err
	}
	err = errors.New("image host has no public address")
	dialer := net.Dialer{Timeout: 1500 * time.Millisecond}
	for _, ip := range addresses {
		if !publicIP(ip) {
			continue
		}
		conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if dialErr == nil {
			return conn, nil
		}
		err = dialErr
	}
	return nil, err
}

var specialUsePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !globalIPv6.Contains(ip) {
		return false
	}
	for _, prefix := range specialUsePrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
