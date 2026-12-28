package text

import (
	"net/url"
	"strings"
	"testing"
)

func TestURL(t *testing.T) {
	for _, tt := range []struct{ in, address, url string }{
		{"https://example.com/a?b=c&d=%20#e", "=", "="},
		{"HTTP://Example.com", "http://Example.com", "http://Example.com"},
		{"https://example.com/日本 語", "https://example.com/%E6%97%A5%E6%9C%AC%20%E8%AA%9E", "https://example.com/%E6%97%A5%E6%9C%AC%20%E8%AA%9E"},
		{"https://例え.jp/a", "=", ""},
		{"https://a@example.com/a;b", "=", "="},
		{"mailto:a@example.com?subject=日", "mailto:a@example.com?subject=%E6%97%A5", "mailto:a@example.com?subject=%E6%97%A5"},
		{"https://example.com/\u202egnp", "https://example.com/%E2%80%AEgnp", "https://example.com/%E2%80%AEgnp"},
		{"https://example.com/\"<a>\\", "https://example.com/%22%3Ca%3E%5C", "https://example.com/%22%3Ca%3E%5C"},
		{"https://[::1]:80/", "=", "="},
		{"https://exa\u202emple.com/", "", ""},
		{"https://exa\u200bmple.com/", "", ""},
		{"https://example.com\\@other.com/", "", ""},
		{"https://example.com/\x1b]8;;", "", ""},
		{"https://example.com/\x9c", "", ""},
		{"https://example.com/\u009c", "https://example.com/%C2%9C", "https://example.com/%C2%9C"},
		{"https://example.com/" + strings.Repeat("a", maxURL), "=", ""},
		{"https:///a", "", ""}, {"https://:80/", "", ""}, {"https:a", "", ""}, {"mailto:", "", ""},
		{"javascript:alert(1)", "", ""}, {"file:///etc/passwd", "", ""}, {"data:text/html,a", "", ""},
		{"-a", "", ""}, {"//example.com", "", ""}, {"a.md", "", ""}, {"", "", ""}, {"%zz://a", "", ""},
	} {
		same := func(s string) string {
			if s == "=" {
				return tt.in
			}
			return s
		}
		if got, ok := Address(tt.in); got != same(tt.address) || ok != (got != "") {
			t.Errorf("Address(%.60q) = %.60q, %v", tt.in, got, ok)
		}
		if got, ok := NewURL(tt.in); got.String() != same(tt.url) || ok != (got != URL{}) {
			t.Errorf("NewURL(%.60q) = %.60q, %v", tt.in, got, ok)
		}
	}
}

func FuzzURL(f *testing.F) {
	for _, s := range []string{"https://example.com/日", "mailto:a@b", "http://a/\x1b\\", "HTTP://a;b", "http://例え:1/%", "http://http/http"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		address, ok := Address(s)
		if !ok {
			return
		}
		if !strings.HasPrefix(address, "http://") && !strings.HasPrefix(address, "https://") && !strings.HasPrefix(address, "mailto:") {
			t.Errorf("%q gives %q", s, address)
		}
		if strings.ContainsFunc(address, isInvisible) || strings.ContainsAny(address, " \"\\") {
			t.Errorf("%q gives %q", s, address)
		}
		was, _ := url.Parse(s)
		if is, err := url.Parse(address); err != nil || is.Host != was.Host || is.Path != was.Path {
			t.Errorf("%q gives %q, which is another: %v", s, address, err)
		}
		if u, ok := NewURL(s); ok && (!isPrintableASCII(u.String()) || u.String() != address) {
			t.Errorf("%q gives %q", s, u)
		}
	})
}
