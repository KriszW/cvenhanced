package filter

import (
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // The digest's time zones must not depend on the image having a zone database.
)

// Delivery modes (A-18 item 5): one Discord message per listing, one daily digest, or both.
const (
	ModeInstant = "instant"
	ModeDigest  = "digest"
	ModeBoth    = "both"
)

// Modes are the delivery modes a filter may name.
var Modes = []string{ModeInstant, ModeDigest, ModeBoth}

// Delivery is how matches reach Discord. The inbox gets every match whatever the mode.
type Delivery struct {
	Mode string `json:"mode"`
	// DigestTime is the local time of day of the digest, "HH:MM" (24-hour).
	DigestTime string `json:"digest_time"`
	// TimeZone is the IANA name DigestTime is in.
	TimeZone string `json:"time_zone"`
}

// DefaultDelivery is one message per listing; a digest, once chosen, at 08:00 in Budapest.
func DefaultDelivery() Delivery {
	return Delivery{Mode: ModeInstant, DigestTime: "08:00", TimeZone: "Europe/Budapest"}
}

// Instant reports whether each match gets its own Discord message.
func (d Delivery) Instant() bool { return d.Mode != ModeDigest }

// Digest reports whether matches are collected into the daily digest.
func (d Delivery) Digest() bool { return d.Mode == ModeDigest || d.Mode == ModeBoth }

// Clock is the digest's time of day.
func (d Delivery) Clock() (hour, minute int, ok bool) {
	t, err := time.Parse("15:04", d.DigestTime)
	if err != nil || len(d.DigestTime) != len("15:04") {
		return 0, 0, false
	}
	return t.Hour(), t.Minute(), true
}

// Location is the digest's time zone.
func (d Delivery) Location() (*time.Location, error) {
	return LoadZone(d.TimeZone)
}

// LoadZone loads an IANA time zone by name; "" and "Local" (the server's own zone) are refused.
func LoadZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" {
		return nil, &Problem{Field: "body.discord.time_zone", Kind: "unknown_time_zone"}
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, &Problem{Field: "body.discord.time_zone", Kind: "unknown_time_zone"}
	}
	return loc, nil
}

// NormalizeDelivery checks a delivery setting; an empty one is the default (a filter stored before
// the setting existed).
func NormalizeDelivery(d Delivery) (Delivery, error) {
	if d == (Delivery{}) {
		return DefaultDelivery(), nil
	}
	d.TimeZone = strings.TrimSpace(d.TimeZone)
	if !slices.Contains(Modes, d.Mode) {
		return Delivery{}, &Problem{Field: "body.discord.mode", Kind: "not_allowed"}
	}
	if _, _, ok := d.Clock(); !ok {
		return Delivery{}, &Problem{Field: "body.discord.digest_time", Kind: "not_allowed"}
	}
	if _, err := LoadZone(d.TimeZone); err != nil {
		return Delivery{}, err
	}
	return d, nil
}
