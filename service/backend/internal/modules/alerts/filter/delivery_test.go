package filter_test

import (
	"errors"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
)

func TestNormalizeDelivery(t *testing.T) {
	if d, err := filter.NormalizeDelivery(filter.Delivery{}); err != nil || d != filter.DefaultDelivery() {
		t.Errorf("an empty setting (a filter stored before it existed): %+v %v, want the default", d, err)
	}
	ok := filter.Delivery{Mode: filter.ModeBoth, DigestTime: "23:59", TimeZone: " Asia/Tokyo "}
	if d, err := filter.NormalizeDelivery(ok); err != nil || d.TimeZone != "Asia/Tokyo" {
		t.Errorf("%+v %v", d, err)
	}
	for _, c := range []struct {
		in    filter.Delivery
		field string
		kind  string
	}{
		{filter.Delivery{Mode: "weekly", DigestTime: "08:00", TimeZone: "UTC"}, "body.discord.mode", "not_allowed"},
		{filter.Delivery{Mode: filter.ModeDigest, DigestTime: "24:00", TimeZone: "UTC"}, "body.discord.digest_time", "not_allowed"},
		{filter.Delivery{Mode: filter.ModeDigest, DigestTime: "8:00", TimeZone: "UTC"}, "body.discord.digest_time", "not_allowed"},
		{filter.Delivery{Mode: filter.ModeDigest, DigestTime: "08:00", TimeZone: "Mars/Olympus"}, "body.discord.time_zone", "unknown_time_zone"},
		{filter.Delivery{Mode: filter.ModeDigest, DigestTime: "08:00", TimeZone: "Local"}, "body.discord.time_zone", "unknown_time_zone"},
	} {
		_, err := filter.NormalizeDelivery(c.in)
		var p *filter.Problem
		if !errors.As(err, &p) || p.Field != c.field || p.Kind != c.kind {
			t.Errorf("%+v: %v, want %s %s", c.in, err, c.field, c.kind)
		}
	}
}

func TestTheModesSwitchTheTwoMessages(t *testing.T) {
	for mode, want := range map[string][2]bool{
		filter.ModeInstant: {true, false}, filter.ModeDigest: {false, true}, filter.ModeBoth: {true, true},
	} {
		d := filter.Delivery{Mode: mode}
		if d.Instant() != want[0] || d.Digest() != want[1] {
			t.Errorf("%s: instant %v, digest %v", mode, d.Instant(), d.Digest())
		}
	}
}
