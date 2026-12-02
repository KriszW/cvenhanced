package messages_test

import (
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/messages"
	"golang.org/x/text/language"
)

// Every language file holds exactly the keys the code uses: a missing one fails here, not in a
// message on the user's Discord.
func TestEveryLanguageHasExactlyTheKeys(t *testing.T) {
	want := map[string]bool{}
	for _, k := range messages.Keys {
		want[string(k)] = true
	}
	for _, m := range messages.WorkModes {
		want[messages.WorkModePrefix+m] = true
	}
	for _, p := range messages.Periods {
		want[messages.PeriodPrefix+p] = true
	}
	files, err := fs.Glob(os.DirFS("."), "*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no message files: %v", err)
	}
	for _, f := range files {
		c, err := messages.Load(language.Make(strings.TrimSuffix(f, ".json")))
		if err != nil {
			t.Fatal(err)
		}
		for k := range want {
			if !c.Has(k) {
				t.Errorf("%s lacks %s", f, k)
			}
		}
		if c.Len() != len(want) {
			t.Errorf("%s has %d messages, the code uses %d", f, c.Len(), len(want))
		}
	}
}

func TestText(t *testing.T) {
	c := messages.English()
	if got := c.Text(messages.LocationCity, "city", "Sopron", "country", "Hungary"); got != "Sopron, Hungary" {
		t.Errorf("got %q", got)
	}
	if got := c.Code(messages.WorkModePrefix, "onsite"); got != "On-site" {
		t.Errorf("got %q", got)
	}
}
