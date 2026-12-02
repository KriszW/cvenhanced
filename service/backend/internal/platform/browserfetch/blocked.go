package browserfetch

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Block codes for what a blocked page showed, whatever its HTTP status (a sign-in wall usually
// answers 200). A refusing status is http_403, http_429 or http_999 instead.
const (
	BlockLoginWall = "login_wall" // a sign-in page in place of the content
	BlockChallenge = "challenge"  // a browser check ("just a moment", a checkpoint)
	BlockCaptcha   = "captcha"    // a captcha to solve
	BlockPage      = "block_page" // the site's own block or access-denied page
)

// Block says whether a rendered page counts as blocked, and how: code is http_403, http_429 or
// http_999 for a status a site uses to refuse, otherwise one of the Block* codes for a redirect to
// a sign-in or challenge page or a known block, challenge or captcha page; reason is a short
// explanation. Both are empty when the page is not blocked.
func Block(p Page) (code, reason string) {
	switch p.Status {
	case 403, 429, 999:
		return "http_" + strconv.Itoa(p.Status), "HTTP status " + strconv.Itoa(p.Status)
	}
	if u, err := url.Parse(p.FinalURL); err == nil {
		path := strings.ToLower(u.Path)
		for _, wall := range signInPaths {
			if strings.Contains(path, wall.path) {
				return wall.code, "redirected to a sign-in or challenge page"
			}
		}
	}
	head := p.HTML
	if len(head) > 256<<10 {
		head = head[:256<<10]
	}
	lower := strings.ToLower(head)
	for _, m := range blockMarkers {
		if strings.Contains(lower, m.text) {
			return m.code, m.reason
		}
	}
	if t := titleRe.FindStringSubmatch(head); t != nil {
		title := strings.ToLower(strings.TrimSpace(t[1]))
		for _, m := range blockTitles {
			if strings.Contains(title, m.text) {
				return m.code, "block or captcha page (title)"
			}
		}
	}
	return "", ""
}

// BlockReason says why a rendered page counts as blocked ("" when it does not); Block also gives
// its code. Adapters may call it on pages from other fetchers too.
func BlockReason(p Page) string {
	_, reason := Block(p)
	return reason
}

// signInPaths are path parts of the pages a site sends a refused guest to.
var signInPaths = []struct{ path, code string }{
	{"/authwall", BlockLoginWall},
	{"/uas/login", BlockLoginWall},
	{"/checkpoint/", BlockChallenge},
	{"/captcha", BlockCaptcha},
}

var blockMarkers = []struct{ text, code, reason string }{
	// The block page profession.hu sends to plain HTTP clients (measured 2026-11-28).
	{"the url you requested has been blocked", BlockPage, "site block page"},
	{"/cdn-cgi/challenge-platform/", BlockChallenge, "browser challenge page"},
	{"challenges.cloudflare.com/turnstile", BlockCaptcha, "captcha page"},
	{"www.google.com/recaptcha/api2/anchor", BlockCaptcha, "captcha page"},
}

var blockTitles = []struct{ text, code string }{
	{"just a moment", BlockChallenge},
	{"attention required", BlockChallenge},
	{"security check", BlockChallenge},
	{"access denied", BlockPage},
	{"captcha", BlockCaptcha},
	{"are you a robot", BlockCaptcha},
	// LinkedIn's sign-in wall: a refused guest ends on its home page (measured 2026-11-28).
	{"log in or sign up", BlockLoginWall},
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
