package discord_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/discord"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
)

// fakeDiscord is a local stand-in for a Discord webhook: it records each request and answers with
// what respond says (never the user's real webhook).
type fakeDiscord struct {
	*httptest.Server
	mu       sync.Mutex
	bodies   []discord.Payload
	times    []time.Time
	respond  func(n int, w http.ResponseWriter)
	received int
}

func newFake(t *testing.T, respond func(n int, w http.ResponseWriter)) *fakeDiscord {
	t.Helper()
	f := &fakeDiscord{respond: respond}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var p discord.Payload
		_ = json.Unmarshal(raw, &p)
		f.mu.Lock()
		f.received++
		n := f.received
		f.bodies = append(f.bodies, p)
		f.times = append(f.times, time.Now())
		f.mu.Unlock()
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.respond == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		f.respond(n, w)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeDiscord) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received
}

// secrets writes a secrets folder holding the fake's address as the webhook file.
func secrets(t *testing.T, address string) string {
	t.Helper()
	dir := t.TempDir()
	if address != "" {
		if err := os.WriteFile(filepath.Join(dir, discord.WebhookKey), []byte(address+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func i64(v int64) *int64 { return &v }

func snapshot() notice.Snapshot {
	return notice.Snapshot{
		ListingID: uuid.MustParse("019ac000-0000-7000-8000-000000000006"), Title: "DevOps Engineer", Company: "Seed Zeta",
		WorkMode: "hybrid", Cities: []notice.City{{Name: "Eisenstadt", Country: "AT"}}, Countries: []string{"AT"},
		RemoteScope: geo.Scope{Kind: geo.ScopeUnknown}, Area: "Sopron", Tech: []string{"Go", "Terraform", "Kubernetes"},
		Seniority: "lead", Salary: &notice.Salary{Min: i64(6000000), Max: i64(8000000), Currency: "EUR", Period: "year"},
		PostedAt: time.Date(2026, 11, 27, 9, 30, 0, 0, time.UTC), PostedAtEstimated: true,
		Sources: []notice.Source{
			{Key: "arbeitnow", Name: "Arbeitnow", URL: "https://www.arbeitnow.com/jobs/seed-6"},
			{Key: "remotive", Name: "Remotive", URL: "https://remotive.com/remote-jobs/seed-6"},
		},
		MatchedBy: "title_skill",
	}
}

func delivery(t *testing.T, s notice.Snapshot) notifications.Delivery {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return notifications.Delivery{ID: 1, Channel: notice.Channel, Type: notice.Type, Title: s.Title, Data: raw, Attempt: 1}
}

func sender(dir string, perMinute int, record discord.Recorder) *discord.Sender {
	return discord.New(discord.Config{SecretsDir: dir, MessagesPerMinute: perMinute, RequestTimeout: 2 * time.Second},
		messages.English(), record)
}

func code(t *testing.T, err error) (string, bool) {
	t.Helper()
	var e *notifications.Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v is not a notifications.Error", err)
	}
	return e.Code, e.Permanent
}

func field(t *testing.T, e discord.Embed, name string) string {
	t.Helper()
	for _, f := range e.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	t.Fatalf("no field %q in %+v", name, e.Fields)
	return ""
}

func TestOneMessagePerListingWithOneEmbed(t *testing.T) {
	fake := newFake(t, nil)
	var recorded []string
	s := sender(secrets(t, fake.URL+"/api/webhooks/1/token"), 600, func(_ context.Context, _ time.Time, result string) error {
		recorded = append(recorded, result)
		return nil
	})
	if err := s.Send(context.Background(), delivery(t, snapshot())); err != nil {
		t.Fatal(err)
	}
	if fake.count() != 1 || len(fake.bodies[0].Embeds) != 1 {
		t.Fatalf("%d requests, want 1 with one embed", fake.count())
	}
	p := fake.bodies[0]
	if raw, err := json.MarshalIndent(p, "", "  "); err == nil {
		t.Logf("the fake webhook received:\n%s", raw)
	}
	if p.AllowedMentions.Parse == nil || len(p.AllowedMentions.Parse) != 0 {
		t.Error("a listing's text could ping someone: allowed_mentions.parse is not empty")
	}
	e := p.Embeds[0]
	if e.Title != "DevOps Engineer" || e.URL != "https://www.arbeitnow.com/jobs/seed-6" {
		t.Errorf("title %q url %q", e.Title, e.URL)
	}
	for name, want := range map[string]string{
		"Company":    "Seed Zeta",
		"Work mode":  "Hybrid",
		"Location":   "Eisenstadt, Austria (near Sopron)",
		"Tech stack": "Go, Terraform, Kubernetes",
		"Salary":     "60,000 to 80,000 EUR per year",
		"Posted":     "<t:1795771800:f> (<t:1795771800:R>) (estimated: first seen then)",
		"Sources":    "[Arbeitnow](https://www.arbeitnow.com/jobs/seed-6)\n[Remotive](https://remotive.com/remote-jobs/seed-6)",
	} {
		if got := field(t, e, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if e.Footer == nil || e.Footer.Text != "CVEnhanced" {
		t.Errorf("footer %+v", e.Footer)
	}
	if len(recorded) != 1 || recorded[0] != discord.ResultOK {
		t.Errorf("recorded %v", recorded)
	}
}

func TestTheLocationAndScopeTexts(t *testing.T) {
	c := messages.English()
	unclear := snapshot()
	unclear.Cities, unclear.Countries, unclear.Area, unclear.LocationUnclear = nil, []string{"HU"}, "", true
	if got := field(t, discord.ListingMessage(c, unclear).Embeds[0], "Location"); got != "Hungary (location unclear)" {
		t.Errorf("unclear location: %q", got)
	}

	for _, tc := range []struct {
		scope geo.Scope
		want  string
	}{
		{geo.Scope{Kind: geo.ScopeRegions, Regions: []string{"EU"}, Text: "Remote (Europe)"}, "Remote (Europe)"},
		{geo.Scope{Kind: geo.ScopeWorldwide}, "Anywhere"},
		{geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"HU", "AT"}}, "Hungary, Austria"},
		{geo.Scope{Kind: geo.ScopeTimezones, Timezone: &geo.TimezoneRange{FromMinutes: -60, ToMinutes: 180}}, "UTC-01:00 to UTC+03:00"},
		{geo.Scope{Kind: geo.ScopeUnknown}, "Not stated"},
	} {
		s := snapshot()
		s.WorkMode, s.RemoteScope, s.Salary = "remote", tc.scope, &notice.Salary{Max: i64(1200000000), Currency: "HUF", Period: "month"}
		e := discord.ListingMessage(c, s).Embeds[0]
		if got := field(t, e, "Remote from"); got != tc.want {
			t.Errorf("scope %+v: %q, want %q", tc.scope, got, tc.want)
		}
		if got := field(t, e, "Salary"); got != "Up to 12,000,000 HUF per month" {
			t.Errorf("salary %q", got)
		}
	}
}

// Discord's limits: title 256, field values 1024, at most 25 fields, 6000 in total.
func TestTheEmbedStaysWithinDiscordsLimits(t *testing.T) {
	s := snapshot()
	s.Title = strings.Repeat("Very long title ", 40)
	s.Company = strings.Repeat("Company ", 300)
	for i := range 400 {
		s.Tech = append(s.Tech, "Technology"+strings.Repeat("x", i%7))
	}
	for i := range 200 {
		s.Sources = append(s.Sources, notice.Source{Name: "Board", URL: "https://jobs.example/" + strings.Repeat("p", i%30)})
	}
	e := discord.ListingMessage(messages.English(), s).Embeds[0]
	if n := utf8.RuneCountInString(e.Title); n > discord.MaxTitle {
		t.Errorf("title has %d characters", n)
	}
	if len(e.Fields) > discord.MaxFields {
		t.Errorf("%d fields", len(e.Fields))
	}
	for _, f := range e.Fields {
		if n := utf8.RuneCountInString(f.Value); n > discord.MaxFieldValue || n == 0 {
			t.Errorf("field %s has %d characters", f.Name, n)
		}
	}
	if n := discord.Total(e); n > discord.MaxEmbedTotal {
		t.Errorf("embed has %d characters in total", n)
	}
	if !strings.HasSuffix(field(t, e, "Sources"), ")") {
		t.Error("the sources were cut inside a link")
	}
}

func TestA429IsWaitedOutAndRetried(t *testing.T) {
	fake := newFake(t, func(n int, w http.ResponseWriter) {
		if n == 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message": "You are being rate limited.", "retry_after": 0.3, "global": false}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	s := sender(secrets(t, fake.URL), 600, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.Send(ctx, delivery(t, snapshot())); err != nil {
		t.Fatal(err)
	}
	if fake.count() != 2 {
		t.Fatalf("%d requests, want 2", fake.count())
	}
	if gap := fake.times[1].Sub(fake.times[0]); gap < 300*time.Millisecond {
		t.Errorf("retried after %v, Discord asked for 300ms", gap)
	}
}

// A wait longer than the send may take (half the base's lease) leaves the delivery pending.
func TestALongRetryAfterLeavesTheDeliveryPending(t *testing.T) {
	fake := newFake(t, func(_ int, w http.ResponseWriter) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	s := sender(secrets(t, fake.URL), 600, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	err := s.Send(ctx, delivery(t, snapshot()))
	if c, permanent := code(t, err); c != discord.ResultRateLimited || permanent {
		t.Fatalf("code %s permanent %v, want temporary rate_limited", c, permanent)
	}
	if time.Since(start) > 2*time.Second || fake.count() != 1 {
		t.Errorf("waited %v and sent %d requests: it should give up at once", time.Since(start), fake.count())
	}
}

// At most MessagesPerMinute; an exhausted bucket (X-RateLimit-Remaining 0) holds the next send.
func TestPacing(t *testing.T) {
	fake := newFake(t, func(n int, w http.ResponseWriter) {
		if n == 3 {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset-After", "0.5")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	s := sender(secrets(t, fake.URL), 600, nil) // one per 100ms
	for range 5 {
		if err := s.Send(context.Background(), delivery(t, snapshot())); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i < len(fake.times); i++ {
		gap := fake.times[i].Sub(fake.times[i-1])
		t.Logf("send %d came %v after the one before", i+1, gap.Round(time.Millisecond))
		// One per 100ms, with room for the timing of the requests themselves.
		want := 80 * time.Millisecond
		if i == 3 {
			want = 450 * time.Millisecond
		}
		if gap < want {
			t.Errorf("send %d came %v after the one before, want at least %v", i+1, gap, want)
		}
	}
}

func TestNotConfiguredIsTemporaryAndAFileLaterIsUsed(t *testing.T) {
	fake := newFake(t, nil)
	dir := secrets(t, "")
	for _, tc := range []struct {
		name  string
		setup func()
		want  string
	}{
		{"no file", func() {}, discord.ResultNotConfigured},
		{"an empty file", func() { _ = os.WriteFile(filepath.Join(dir, discord.WebhookKey), []byte(" \n"), 0o600) }, discord.ResultNotConfigured},
		{"not a web address", func() { _ = os.WriteFile(filepath.Join(dir, discord.WebhookKey), []byte("hello"), 0o600) }, discord.ResultWebhookInvalid},
	} {
		tc.setup()
		s := sender(dir, 600, nil)
		if s.Configured() {
			t.Errorf("%s: configured", tc.name)
		}
		c, permanent := code(t, s.Send(context.Background(), delivery(t, snapshot())))
		if c != tc.want || permanent {
			t.Errorf("%s: %s permanent %v, want temporary %s", tc.name, c, permanent, tc.want)
		}
	}
	if code, _ := code(t, sender("", 600, nil).Send(context.Background(), delivery(t, snapshot()))); code != discord.ResultNotConfigured {
		t.Errorf("no secrets folder: %s", code)
	}

	// The same sender picks the file up at the next send: no restart.
	s := sender(dir, 600, nil)
	if err := os.WriteFile(filepath.Join(dir, discord.WebhookKey), []byte(fake.URL), 0o600); err != nil {
		t.Fatal(err)
	}
	if !s.Configured() {
		t.Error("not configured after the file was written")
	}
	if err := s.Send(context.Background(), delivery(t, snapshot())); err != nil || fake.count() != 1 {
		t.Fatalf("after the file was written: %v, %d requests", err, fake.count())
	}
	if fake.count() != 1 {
		t.Errorf("%d requests before the file existed", fake.count()-1)
	}
}

func TestDiscordsAnswers(t *testing.T) {
	for _, tc := range []struct {
		status    int
		code      string
		permanent bool
	}{
		{http.StatusBadRequest, discord.ResultInvalidPayload, true},
		{http.StatusUnauthorized, discord.ResultWebhookUnauthorized, true},
		{http.StatusForbidden, discord.ResultWebhookUnauthorized, true},
		{http.StatusNotFound, discord.ResultWebhookNotFound, true},
		{http.StatusRequestEntityTooLarge, discord.ResultInvalidPayload, true},
		{http.StatusConflict, discord.ResultDiscordRejected, true},
		{http.StatusInternalServerError, discord.ResultDiscordUnavailable, false},
		{http.StatusBadGateway, discord.ResultDiscordUnavailable, false},
	} {
		fake := newFake(t, func(_ int, w http.ResponseWriter) { w.WriteHeader(tc.status) })
		var recorded string
		s := sender(secrets(t, fake.URL), 600, func(_ context.Context, _ time.Time, result string) error {
			recorded = result
			return nil
		})
		c, permanent := code(t, s.Send(context.Background(), delivery(t, snapshot())))
		if c != tc.code || permanent != tc.permanent || recorded != tc.code {
			t.Errorf("HTTP %d: %s permanent %v (recorded %s), want %s permanent %v", tc.status, c, permanent, recorded, tc.code, tc.permanent)
		}
	}
}

// The webhook's address is its secret: no error may carry it.
func TestErrorsNeverCarryTheAddress(t *testing.T) {
	fake := newFake(t, nil)
	address := fake.URL + "/api/webhooks/123/secret-token"
	fake.Close()
	err := sender(secrets(t, address), 600, nil).Send(context.Background(), delivery(t, snapshot()))
	c, permanent := code(t, err)
	if c != discord.ResultNetwork || permanent {
		t.Errorf("%s permanent %v, want temporary network", c, permanent)
	}
	if strings.Contains(err.Error(), "secret-token") || strings.Contains(err.Error(), fake.Listener.Addr().String()) {
		t.Errorf("the error names the webhook: %q", err.Error())
	}
}

func TestTheTestMessage(t *testing.T) {
	fake := newFake(t, nil)
	s := sender(secrets(t, fake.URL), 600, nil)
	if got := s.SendTest(context.Background()); got != discord.ResultOK {
		t.Fatalf("SendTest = %s", got)
	}
	if e := fake.bodies[0].Embeds[0]; e.Title != "CVEnhanced test message" || e.Description == "" {
		t.Errorf("embed %+v", e)
	}
	if got := sender(secrets(t, ""), 600, nil).SendTest(context.Background()); got != discord.ResultNotConfigured {
		t.Errorf("without a file: %s", got)
	}
}
