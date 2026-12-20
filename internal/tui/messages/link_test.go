package messages

import "testing"

func TestFirstURL(t *testing.T) {
	cases := map[string]string{
		// Instagram bridge body: markdown link, the second copy has the query.
		"[https://www.instagram.com/reel/AbCdEfGhIjK/](https://www.instagram.com/reel/AbCdEfGhIjK/?id=394)": "https://www.instagram.com/reel/AbCdEfGhIjK/",
		"look at this https://example.com/a?b=c nice":                                                       "https://example.com/a?b=c",
		"line one\nhttps://example.com/x\nline three":                                                       "https://example.com/x",
		"no link here": "",
		// Not web addresses: the system opener would run them.
		`http\..\..\Windows\System32\calc.exe`:  "",
		"httpfoo.exe then https://ok.example/x": "https://ok.example/x",
		"http:/no-host and http:///etc/passwd":  "",
		`https://evil\..\x.exe`:                 "",
		"httpd.conf is in /etc":                 "",
	}
	for body, want := range cases {
		if got := FirstURL(body); got != want {
			t.Errorf("FirstURL(%q) = %q, want %q", body, got, want)
		}
	}
}

func TestShortLink(t *testing.T) {
	got := shortLink("https://www.instagram.com/reel/AbCdEfGhIjK/?id=1000000000000000000_10000000000")
	if want := "instagram.com/reel/AbCdEfGhIjK"; got != want {
		t.Errorf("shortLink = %q, want %q", got, want)
	}
}

func TestIsWebURL(t *testing.T) {
	for s, want := range map[string]bool{
		"https://example.com/a?b=c": true,
		"http://example.com":        true,
		"file:///etc/passwd":        false,
		"https:///nohost":           false,
		"javascript:alert(1)":       false,
		`http\\server\share\x.exe`:  false,
		"C:\\Windows\\calc.exe":     false,
		"":                          false,
	} {
		if got := IsWebURL(s); got != want {
			t.Errorf("IsWebURL(%q) = %v, want %v", s, got, want)
		}
	}
}
