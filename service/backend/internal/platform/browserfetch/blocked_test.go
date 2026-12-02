package browserfetch_test

import (
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
)

// A block says what happened: a refusing status as http_<status>, a page answered with 200 (or
// any status) by what it showed.
func TestBlock(t *testing.T) {
	cases := []struct {
		name string
		page browserfetch.Page
		code string // "": not blocked
	}{
		{"a job list", browserfetch.Page{Status: 200, FinalURL: "https://jobs.example/list", HTML: "<title>Golang jobs</title><ul><li>job</li></ul>"}, ""},
		{"a 404 is not a block", browserfetch.Page{Status: 404, FinalURL: "https://jobs.example/x", HTML: "<title>Not found</title>"}, ""},
		{"a page that mentions a captcha in its text", browserfetch.Page{Status: 200, FinalURL: "https://jobs.example/", HTML: "<title>Jobs</title><p>No captcha needed to apply.</p>"}, ""},
		{"HTTP 403", browserfetch.Page{Status: 403}, "http_403"},
		{"HTTP 429", browserfetch.Page{Status: 429}, "http_429"},
		{"HTTP 999", browserfetch.Page{Status: 999}, "http_999"},
		{"the site's block page", browserfetch.Page{Status: 500, HTML: "<html><head><title> The URL you requested has been blocked </title>"}, browserfetch.BlockPage},
		{"access denied", browserfetch.Page{Status: 200, HTML: "<title>Access Denied</title>"}, browserfetch.BlockPage},
		{"auth wall redirect", browserfetch.Page{Status: 200, FinalURL: "https://www.linkedin.com/authwall?trk=x"}, browserfetch.BlockLoginWall},
		{"challenge redirect", browserfetch.Page{Status: 200, FinalURL: "https://www.linkedin.com/checkpoint/challenge/abc"}, browserfetch.BlockChallenge},
		{"sign-in wall on the home page", browserfetch.Page{Status: 200, FinalURL: "https://www.linkedin.com/", HTML: "<title>LinkedIn: Log In or Sign Up</title>"}, browserfetch.BlockLoginWall},
		{"browser challenge", browserfetch.Page{Status: 200, HTML: "<title>Just a moment...</title>"}, browserfetch.BlockChallenge},
		{"challenge script", browserfetch.Page{Status: 200, HTML: `<script src="/cdn-cgi/challenge-platform/h/b/orchestrate/x.js"></script>`}, browserfetch.BlockChallenge},
		{"captcha widget", browserfetch.Page{Status: 200, HTML: `<iframe src="https://challenges.cloudflare.com/turnstile/v0/x"></iframe>`}, browserfetch.BlockCaptcha},
		{"captcha title", browserfetch.Page{Status: 200, HTML: "<title>Are you a robot?</title>"}, browserfetch.BlockCaptcha},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, reason := browserfetch.Block(tc.page)
			if code != tc.code || (reason != "") != (tc.code != "") {
				t.Errorf("Block = %q, %q; want %q", code, reason, tc.code)
			}
			if browserfetch.BlockReason(tc.page) != reason {
				t.Error("BlockReason differs from Block's reason")
			}
		})
	}
}
