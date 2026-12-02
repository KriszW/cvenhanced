//go:build live

// Live feasibility checks against the real job boards (A-10, D-25). Opt-in, never in the default
// suite: run service/browser/scripts/live-check.sh, which starts a sidecar on loopback and runs
//
//	CVE_BROWSER_URL=http://127.0.0.1:<port> go test -tags live -run TestLive -v ./internal/platform/browserfetch/
//
// Each page is fetched once, a few seconds apart, without signing in. The HTML goes to
// CVE_LIVE_OUT (default test-results/browser-live under the repository) for the adapter sessions.
package browserfetch_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/browserfetch"
)

func liveRender(t *testing.T, f browserfetch.Fetcher, name string, req browserfetch.Request) (browserfetch.Page, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	start := time.Now()
	page, err := f.Render(ctx, req)
	found := "-"
	if page.SelectorFound != nil {
		found = map[bool]string{true: "yes", false: "no"}[*page.SelectorFound]
	}
	t.Logf("%s: result=%s status=%d final=%s selector=%s bytes=%d took=%s (sidecar: queue %s, navigation %s, render %s) err=%v",
		name, browserfetch.Result(err), page.Status, page.FinalURL, found, len(page.HTML), time.Since(start).Round(time.Millisecond),
		page.Timings.Queue, page.Timings.Navigation, page.Timings.Render, err)
	out := os.Getenv("CVE_LIVE_OUT")
	if out == "" {
		out = filepath.Join("..", "..", "..", "..", "..", "test-results", "browser-live")
	}
	if page.HTML != "" {
		if mkErr := os.MkdirAll(out, 0o755); mkErr == nil {
			_ = os.WriteFile(filepath.Join(out, name+".html"), []byte(page.HTML), 0o644)
		}
	}
	time.Sleep(4 * time.Second) // be slow (D-08)
	return page, err
}

func TestLive(t *testing.T) {
	base := os.Getenv("CVE_BROWSER_URL")
	if base == "" {
		t.Skip("CVE_BROWSER_URL is not set")
	}
	f := browserfetch.New(base, nil)
	block := []browserfetch.Resource{browserfetch.ResourceImage, browserfetch.ResourceFont, browserfetch.ResourceMedia}

	// LinkedIn (D-08, A-10): guest pages only.
	api, _ := liveRender(t, f, "linkedin-guest-api", browserfetch.Request{
		URL:            "https://www.linkedin.com/jobs-guest/jobs/api/seeMoreJobPostings/search?keywords=golang&location=Hungary&f_TPR=r259200&start=0",
		BlockResources: block,
	})
	_, _ = liveRender(t, f, "linkedin-search", browserfetch.Request{
		URL:             "https://www.linkedin.com/jobs/search?keywords=golang&location=Hungary&f_TPR=r259200",
		WaitForSelector: "ul.jobs-search__results-list li",
		BlockResources:  block,
	})
	_, _ = liveRender(t, f, "linkedin-search-remote", browserfetch.Request{
		URL:             "https://www.linkedin.com/jobs/search?keywords=golang&location=Hungary&f_TPR=r259200&f_WT=2",
		WaitForSelector: "ul.jobs-search__results-list li",
		BlockResources:  block,
	})
	if m := regexp.MustCompile(`urn:li:jobPosting:(\d+)`).FindStringSubmatch(api.HTML); m != nil {
		_, _ = liveRender(t, f, "linkedin-job", browserfetch.Request{
			URL:             "https://www.linkedin.com/jobs/view/" + m[1],
			WaitForSelector: ".description__text",
			BlockResources:  block,
		})
	} else {
		t.Log("linkedin-job: no job id in the guest API answer")
	}

	// profession.hu (D-24, D-25): plain HTTP gets a block page.
	list, err := liveRender(t, f, "profession-list", browserfetch.Request{
		URL:                "https://www.profession.hu/allasok/1,0,0,golang",
		WaitForNetworkIdle: true,
		BlockResources:     block,
	})
	if errors.Is(err, browserfetch.ErrBlocked) {
		t.Log("profession-list: blocked")
	}
	if m := regexp.MustCompile(`https://www\.profession\.hu/allas/[^"'#?\s]+`).FindString(list.HTML); m != "" {
		_, _ = liveRender(t, f, "profession-job", browserfetch.Request{URL: m, WaitForNetworkIdle: true, BlockResources: block})
	} else {
		t.Log("profession-job: no job link in the list page")
	}
}
