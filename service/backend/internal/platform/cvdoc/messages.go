package cvdoc

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"sync"

	"golang.org/x/text/language"
)

// The words of the rendered CV (headings, "present", language levels) come from these files, one
// per language, in the CV's language (layout.language). A language without a file, and a key a
// file lacks, take English; a document's labels override the headings.
//
//go:embed messages/*.json
var messageFiles embed.FS

// FallbackLanguage is the language of words a CV's language has no message file for.
const FallbackLanguage = "en"

var (
	loadMessages sync.Once
	messages     map[string]map[string]string
	messagesErr  error
)

// MessageLanguages lists the languages with a message file.
func MessageLanguages() []string {
	all := allMessages()
	out := make([]string, 0, len(all))
	for lang := range all {
		out = append(out, lang)
	}
	return out
}

func allMessages() map[string]map[string]string {
	loadMessages.Do(func() {
		messages = map[string]map[string]string{}
		entries, err := messageFiles.ReadDir("messages")
		if err != nil {
			messagesErr = err
			return
		}
		for _, e := range entries {
			data, err := messageFiles.ReadFile(path.Join("messages", e.Name()))
			if err != nil {
				messagesErr = err
				return
			}
			var tree map[string]any
			if err := json.Unmarshal(data, &tree); err != nil {
				messagesErr = fmt.Errorf("cvdoc messages %s: %w", e.Name(), err)
				return
			}
			flat := map[string]string{}
			flatten("", tree, flat)
			messages[strings.TrimSuffix(e.Name(), ".json")] = flat
		}
	})
	if messagesErr != nil {
		panic(messagesErr) // embedded files: a broken one is a build defect, caught by the tests
	}
	return messages
}

func flatten(prefix string, tree map[string]any, out map[string]string) {
	for k, v := range tree {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch x := v.(type) {
		case string:
			out[key] = x
		case map[string]any:
			flatten(key, x, out)
		}
	}
}

// Words looks up the rendered CV's words in one language.
type Words struct {
	lang   string
	labels *Labels
}

// WordsFor returns the words for a BCP 47 tag: its base language when it has a message file,
// else English; labels (may be nil) override headings and "present".
func WordsFor(tag string, labels *Labels) Words {
	return Words{lang: messageLanguage(tag), labels: labels}
}

// messageLanguage is the message file for a tag: its base language, or the fallback.
func messageLanguage(tag string) string {
	t, err := language.Parse(tag)
	if err != nil {
		return FallbackLanguage
	}
	base, _ := t.Base()
	if _, ok := allMessages()[base.String()]; ok {
		return base.String()
	}
	return FallbackLanguage
}

// Get returns the text for key with {placeholders} filled from args (name, value pairs).
func (w Words) Get(key string, args ...string) string {
	text, ok := allMessages()[w.lang][key]
	if !ok {
		text = allMessages()[FallbackLanguage][key]
	}
	for i := 0; i+1 < len(args); i += 2 {
		text = strings.ReplaceAll(text, "{"+args[i]+"}", args[i+1])
	}
	return text
}

// Heading is the heading of a standard section, or the word "contact": the label when the
// document has one, else the message.
func (w Words) Heading(key string) string {
	if l := w.label(key); l != "" {
		return l
	}
	if key == "contact" {
		return w.Get("contact")
	}
	return w.Get("sections." + key)
}

// Present is the word for an ongoing period's end.
func (w Words) Present() string {
	if l := w.label("present"); l != "" {
		return l
	}
	return w.Get("present")
}

func (w Words) label(key string) string {
	l := w.labels
	if l == nil {
		return ""
	}
	return map[string]string{
		"summary": l.Summary, "work": l.Work, "education": l.Education, "skills": l.Skills,
		"projects": l.Projects, "certifications": l.Certifications, "languages": l.Languages,
		"awards": l.Awards, "publications": l.Publications, "volunteer": l.Volunteer,
		"interests": l.Interests, "contact": l.Contact, "present": l.Present,
	}[key]
}
