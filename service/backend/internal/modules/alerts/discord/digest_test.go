package discord_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/discord"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/geo"
	"github.com/google/uuid"
)

// digestOf is a digest of n listings with long, realistic texts, spread over the work modes.
func digestOf(n int) notice.Digest {
	d := notice.Digest{Day: "2026-11-29", Since: time.Date(2026, 11, 28, 7, 0, 0, 0, time.UTC),
		Until: time.Date(2026, 11, 29, 7, 0, 0, 0, time.UTC)}
	modes := []string{"remote", "hybrid", "onsite", ""}
	for i := range n {
		s := snapshot()
		s.ListingID = uuid.Must(uuid.NewV7())
		s.Title = fmt.Sprintf("Senior Backend Engineer (Go, Kubernetes, PostgreSQL) for our platform team, listing number %d", i)
		s.Company = "A Company With A Rather Long Registered Name Kft."
		s.WorkMode = modes[i%len(modes)]
		if s.WorkMode == "remote" {
			s.RemoteScope = geo.Scope{Kind: geo.ScopeCountries, Countries: []string{"HU", "AT", "DE"}}
		}
		s.Sources[0].URL = fmt.Sprintf("https://www.arbeitnow.com/jobs/companies/a-company/senior-backend-engineer-go-kubernetes-%d", i)
		d.Listings = append(d.Listings, s)
	}
	return d
}

func lines(p []discord.Payload) []string {
	var out []string
	for _, m := range p {
		for _, e := range m.Embeds {
			for _, l := range strings.Split(e.Description, "\n") {
				if strings.HasPrefix(l, "• ") {
					out = append(out, l)
				}
			}
		}
	}
	return out
}

func withinLimits(t *testing.T, p []discord.Payload) {
	t.Helper()
	if len(p) == 0 || len(p) > discord.MaxDigestMessages {
		t.Fatalf("%d messages, want 1 to %d", len(p), discord.MaxDigestMessages)
	}
	for i, m := range p {
		if len(m.Embeds) == 0 || len(m.Embeds) > discord.MaxEmbedsPerMessage {
			t.Errorf("message %d: %d embeds", i, len(m.Embeds))
		}
		if n := discord.MessageTotal(m); n > discord.MaxMessageTotal {
			t.Errorf("message %d: %d characters, over %d", i, n, discord.MaxMessageTotal)
		}
		for _, e := range m.Embeds {
			if len([]rune(e.Description)) > discord.MaxDescription || len([]rune(e.Title)) > discord.MaxTitle {
				t.Errorf("message %d: an embed over its limits: title %d, description %d", i, len([]rune(e.Title)), len([]rune(e.Description)))
			}
			if e.Title == "" && e.Description == "" {
				t.Errorf("message %d: an empty embed", i)
			}
		}
		if m.AllowedMentions.Parse == nil || len(m.AllowedMentions.Parse) != 0 {
			t.Errorf("message %d may ping someone", i)
		}
	}
}

// 100 matches in a day: a few messages, every listing on its own line, each message within
// Discord's limits (10 embeds, 6000 characters).
func TestADigestOf100ListingsStaysWithinDiscordsLimits(t *testing.T) {
	d := digestOf(100)
	p := discord.DigestMessages(messages.English(), d)
	withinLimits(t, p)
	if len(p) < 2 {
		t.Errorf("%d message for 100 long lines, want a few", len(p))
	}
	got := lines(p)
	if len(got) != 100 {
		t.Fatalf("%d lines, want 100", len(got))
	}
	for _, s := range d.Listings {
		found := false
		for _, l := range got {
			if strings.Contains(l, "]("+s.Sources[0].URL+")") {
				found = true
			}
		}
		if !found {
			t.Errorf("no line links %s", s.Sources[0].URL)
		}
	}
	head := p[0].Embeds[0]
	if head.Title != "CVEnhanced daily digest: 100 new listings" || !strings.Contains(head.Description, fmt.Sprintf("<t:%d:f>", d.Since.Unix())) {
		t.Errorf("header %q / %q", head.Title, head.Description)
	}
	if strings.Contains(fmt.Sprint(p), "more. All of them") {
		t.Error("100 listings were cut")
	}
}

// Grouped by work mode with each group's count; a line holds the title (linked), company and place.
func TestADigestGroupsByWorkMode(t *testing.T) {
	d := digestOf(0)
	remote, hybrid := snapshot(), snapshot()
	remote.Title, remote.WorkMode, remote.RemoteScope = "Go Developer", "remote", geo.Scope{Kind: geo.ScopeWorldwide}
	hybrid.Title = "DevOps [Lead]"
	d.Listings = []notice.Snapshot{hybrid, remote, hybrid}
	p := discord.DigestMessages(messages.English(), d)
	withinLimits(t, p)
	if len(p) != 1 || len(p[0].Embeds) != 3 {
		t.Fatalf("%+v, want one message: the header and two groups", p)
	}
	if e := p[0].Embeds[1]; e.Title != "Remote (1)" ||
		e.Description != "• [Go Developer](https://www.arbeitnow.com/jobs/seed-6) · Seed Zeta · Anywhere" {
		t.Errorf("remote group %q: %q", e.Title, e.Description)
	}
	want := "• [DevOps (Lead)](https://www.arbeitnow.com/jobs/seed-6) · Seed Zeta · Eisenstadt, Austria (near Sopron)"
	if e := p[0].Embeds[2]; e.Title != "Hybrid (2)" || e.Description != want+"\n"+want {
		t.Errorf("hybrid group %q: %q", e.Title, e.Description)
	}
}

// A day with far more matches than fit: the digest stops at MaxDigestMessages and counts the rest.
func TestAHugeDigestIsCutWithACount(t *testing.T) {
	p := discord.DigestMessages(messages.English(), digestOf(1000))
	withinLimits(t, p)
	if len(p) != discord.MaxDigestMessages {
		t.Errorf("%d messages, want %d", len(p), discord.MaxDigestMessages)
	}
	shown := len(lines(p))
	last := p[len(p)-1].Embeds[len(p[len(p)-1].Embeds)-1]
	if want := fmt.Sprintf("…and %d more. All of them are in the CVEnhanced alert inbox.", 1000-shown); last.Description != want {
		t.Errorf("closing line %q, want %q", last.Description, want)
	}
}

// The sender posts every message of a digest delivery, in order.
func TestADigestDeliveryPostsEachMessage(t *testing.T) {
	fake := newFake(t, nil)
	s := sender(secrets(t, fake.URL), 6000, nil)
	d := digestOf(100)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Send(t.Context(), notifications.Delivery{ID: 2, Channel: notice.Channel, Type: notice.DigestType, Data: raw, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	want := discord.DigestMessages(messages.English(), d)
	if fake.count() != len(want) {
		t.Fatalf("%d posts, want %d", fake.count(), len(want))
	}
	if got := fake.bodies[0].Embeds[0].Title; got != want[0].Embeds[0].Title {
		t.Errorf("first post %q", got)
	}
	if code := s.SendTestDigest(t.Context(), notice.Digest{}); code != discord.ResultOK {
		t.Errorf("test digest: %s", code)
	}
	if last := fake.bodies[len(fake.bodies)-1].Embeds[0]; last.Title != "CVEnhanced test message" || !strings.Contains(last.Description, "no listing has matched yet") {
		t.Errorf("empty test digest %+v", last)
	}
}
