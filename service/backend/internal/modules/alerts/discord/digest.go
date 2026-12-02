package discord

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/notice"
)

// Discord's message limits and the digest's own.
const (
	// MaxEmbedsPerMessage and MaxMessageTotal: a message holds at most 10 embeds and 6000
	// characters over all of them.
	MaxEmbedsPerMessage = 10
	MaxMessageTotal     = 6000
	MaxDescription      = 4096
	// MaxDigestMessages bounds one digest (paced at 25 a minute, they go out well within a send's
	// time); listings beyond it are counted in a closing line.
	MaxDigestMessages = 10
	// A line's parts are shortened to these.
	digestTitleRunes   = 120
	digestCompanyRunes = 60
	digestPlaceRunes   = 80
	// Room kept in every message for the closing "and N more" embed.
	digestReserve = 200
)

// digestModes is the order of the groups.
var digestModes = []string{"remote", "hybrid", "onsite", "unknown"}

// DigestMessages renders a digest as one message or a few, within Discord's limits: a header
// (the count and the period), then the listings grouped by work mode with each group's count, one
// compact line per listing (title linking to its first source, company, place). A group too long
// for one embed goes on in the next; listings beyond MaxDigestMessages are counted at the end.
func DigestMessages(c messages.Catalogue, d notice.Digest) []Payload {
	b := digestBuilder{}
	b.add(digestHeader(c, d))

	groups := map[string][]notice.Snapshot{}
	for _, s := range d.Listings {
		mode := workMode(s.WorkMode)
		groups[mode] = append(groups[mode], s)
	}
	skipped := 0
	for _, mode := range digestModes {
		list := groups[mode]
		if len(list) == 0 {
			continue
		}
		name := c.Code(messages.WorkModePrefix, mode)
		title := c.Text(messages.DigestGroup, "mode", name, "count", strconv.Itoa(len(list)))
		more := c.Text(messages.DigestGroupContinued, "mode", name)
		var open *Embed
		for _, s := range list {
			if b.full {
				skipped++
				continue
			}
			line := digestLine(c, s)
			if open != nil && b.fits(open, line) {
				b.append(open, line)
				continue
			}
			t := title
			if open != nil {
				t = more
			}
			if open = b.open(t, line); open == nil {
				skipped++
			}
		}
	}
	if skipped > 0 {
		b.close(Embed{Description: c.Text(messages.DigestMore, "count", strconv.Itoa(skipped))})
	}
	return b.payloads()
}

func digestHeader(c messages.Catalogue, d notice.Digest) Embed {
	count := strconv.Itoa(len(d.Listings))
	e := Embed{Title: c.Text(messages.DigestTitle, "count", count), Footer: &Footer{Text: c.Text(messages.EmbedFooter)}}
	switch {
	case d.Test && len(d.Listings) == 0:
		e.Title, e.Description = c.Text(messages.TestTitle), c.Text(messages.DigestTestEmpty)
	case d.Test:
		e.Title, e.Description = c.Text(messages.DigestTestTitle, "count", count), c.Text(messages.DigestTestDescription)
	case !d.Since.IsZero() && !d.Until.IsZero():
		e.Description = c.Text(messages.DigestPeriod, "from", fmt.Sprintf("<t:%d:f>", d.Since.Unix()),
			"to", fmt.Sprintf("<t:%d:f>", d.Until.Unix()))
	}
	return fit(e)
}

// digestLine is one listing: its title (a link to its first source), company and place.
func digestLine(c messages.Catalogue, s notice.Snapshot) string {
	title := escapeLine(cut(strings.TrimSpace(s.Title), digestTitleRunes))
	if len(s.Sources) > 0 && webURL(s.Sources[0].URL) && len(s.Sources[0].URL) <= 512 {
		title = "[" + title + "](" + s.Sources[0].URL + ")"
	}
	place := locationText(c, s)
	if s.WorkMode == "remote" {
		place = scopeText(c, s.RemoteScope)
	}
	place = escapeLine(cut(place, digestPlaceRunes))
	company := escapeLine(cut(strings.TrimSpace(s.Company), digestCompanyRunes))
	if company == "" {
		return "• " + c.Text(messages.DigestLineNoCompany, "title", title, "place", place)
	}
	return "• " + c.Text(messages.DigestLine, "title", title, "company", company, "place", place)
}

// escapeLine keeps a listing's text from forming links or breaking the line.
func escapeLine(s string) string {
	return strings.NewReplacer("[", "(", "]", ")", "\n", " ", "\r", " ").Replace(s)
}

// digestBuilder packs embeds into messages: at most MaxEmbedsPerMessage and MaxMessageTotal
// characters each (less the reserve for the closing embed), at most MaxDigestMessages.
type digestBuilder struct {
	messages [][]*Embed
	used     []int
	full     bool
}

func runes(s string) int { return utf8.RuneCountInString(s) }

func (b *digestBuilder) budget() int { return MaxMessageTotal - digestReserve }

func (b *digestBuilder) last() int { return len(b.messages) - 1 }

// add puts a whole embed into the current message, or a new one.
func (b *digestBuilder) add(e Embed) {
	n := Total(e)
	if len(b.messages) == 0 || len(b.messages[b.last()]) >= MaxEmbedsPerMessage-1 || b.used[b.last()]+n > b.budget() {
		b.messages = append(b.messages, nil)
		b.used = append(b.used, 0)
	}
	b.messages[b.last()] = append(b.messages[b.last()], &e)
	b.used[b.last()] += n
}

// fits reports whether line can go on in the open embed (always the current message's last).
func (b *digestBuilder) fits(open *Embed, line string) bool {
	n := 1 + runes(line)
	return runes(open.Description)+n <= MaxDescription && b.used[b.last()]+n <= b.budget()
}

func (b *digestBuilder) append(open *Embed, line string) {
	open.Description += "\n" + line
	b.used[b.last()] += 1 + runes(line)
}

// open starts an embed with its title and first line, in a new message when the current one is
// full; nil (and full) when the digest has no message left.
func (b *digestBuilder) open(title, line string) *Embed {
	e := &Embed{Title: cut(title, MaxTitle), Description: line}
	n := Total(*e)
	if len(b.messages[b.last()]) >= MaxEmbedsPerMessage-1 || b.used[b.last()]+n > b.budget() {
		if len(b.messages) >= MaxDigestMessages {
			b.full = true
			return nil
		}
		b.messages = append(b.messages, nil)
		b.used = append(b.used, 0)
	}
	b.messages[b.last()] = append(b.messages[b.last()], e)
	b.used[b.last()] += n
	return e
}

// close adds the closing embed to the last message (its reserve keeps room for it).
func (b *digestBuilder) close(e Embed) {
	e = fit(e)
	e.Description = cut(e.Description, digestReserve)
	b.messages[b.last()] = append(b.messages[b.last()], &e)
}

func (b *digestBuilder) payloads() []Payload {
	out := make([]Payload, 0, len(b.messages))
	for _, embeds := range b.messages {
		p := Payload{AllowedMentions: AllowedMentions{Parse: []string{}}}
		for _, e := range embeds {
			p.Embeds = append(p.Embeds, *e)
		}
		out = append(out, p)
	}
	return out
}

// MessageTotal is the number of characters Discord counts towards a message's 6000.
func MessageTotal(p Payload) int {
	n := 0
	for _, e := range p.Embeds {
		n += Total(e)
	}
	return n
}
