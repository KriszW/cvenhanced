package cvdoc

import "slices"

// Accent names a colour of the rendered CV. Documents carry names only; this file is the one
// place with the colours (the document's theme: the HTML templates and the DOCX take them from
// here).
type Accent string

// The accents, in display order.
const (
	AccentSlate    Accent = "slate"
	AccentBlue     Accent = "blue"
	AccentTeal     Accent = "teal"
	AccentGreen    Accent = "green"
	AccentBurgundy Accent = "burgundy"
	AccentPlum     Accent = "plum"
)

// Accents lists every accent in display order.
var Accents = []Accent{AccentSlate, AccentBlue, AccentTeal, AccentGreen, AccentBurgundy, AccentPlum}

// Valid reports whether a is a known accent.
func (a Accent) Valid() bool { return slices.Contains(Accents, a) }

// Palette is the set of colours a template uses, as CSS hex values (#rrggbb).
type Palette struct {
	// Accent colours headings and rules; at least 4.5:1 against white, so it may carry text.
	Accent string
	// AccentDark is the sidebar's background in the two-column template; white text on it.
	AccentDark string
	// AccentTint is a light background (tags, the sidebar's dividers).
	AccentTint string
	// OnAccentDark is text on AccentDark.
	OnAccentDark string
	// Text is body text; Muted is secondary text (dates, locations); Rule is a thin line.
	Text  string
	Muted string
	Rule  string
	// Paper is the page; Desk is around the page in the on-screen preview; Shadow is the page's
	// shadow there (#rrggbbaa).
	Paper  string
	Desk   string
	Shadow string
}

var neutral = Palette{
	Text:         "#1f2328",
	Muted:        "#57606a",
	Rule:         "#d0d7de",
	Paper:        "#ffffff",
	Desk:         "#e6e8eb",
	Shadow:       "#0000003d",
	OnAccentDark: "#ffffff",
}

var accents = map[Accent]struct{ accent, dark, tint string }{
	AccentSlate:    {"#3b4a5c", "#2b3644", "#e8ecf1"},
	AccentBlue:     {"#1f5fae", "#17467f", "#e5eefa"},
	AccentTeal:     {"#0b6e66", "#08524c", "#e2f3f1"},
	AccentGreen:    {"#2f6b2f", "#234f23", "#e7f2e5"},
	AccentBurgundy: {"#8a1f3d", "#66172d", "#f6e6ea"},
	AccentPlum:     {"#6b3478", "#4f2659", "#f1e8f4"},
}

// PaletteFor returns the colours of an accent; an unknown accent gets slate.
func PaletteFor(a Accent) Palette {
	c, ok := accents[a]
	if !ok {
		c = accents[AccentSlate]
	}
	p := neutral
	p.Accent, p.AccentDark, p.AccentTint = c.accent, c.dark, c.tint
	return p
}
