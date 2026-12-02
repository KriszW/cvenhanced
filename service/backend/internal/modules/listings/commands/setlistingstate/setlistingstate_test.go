package setlistingstate

import (
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/store"
)

func TestApply(t *testing.T) {
	earlier := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)
	now := time.Date(2026, 11, 28, 18, 0, 0, 0, time.UTC)
	saved := store.Mark{State: store.StateSaved, Note: "call them", SetAt: &earlier, Seen: true}

	for _, tc := range []struct {
		name        string
		before      store.Mark
		state, note string
		wantState   string
		wantNote    string
		wantSetAt   *time.Time
		wantChanged bool
	}{
		{"unmarked to saved", store.Mark{State: store.StateNone}, store.StateSaved, "", store.StateSaved, "", &now, true},
		{"saved to applied keeps the note given", saved, store.StateApplied, "call them", store.StateApplied, "call them", &now, true},
		{"only the note changes: the state's time stays", saved, store.StateSaved, "  sent CV  ", store.StateSaved, "sent CV", &earlier, true},
		{"the same again changes nothing", saved, store.StateSaved, "call them ", store.StateSaved, "call them", &earlier, false},
		{"undo to none clears the time, the note may stay", saved, store.StateNone, "call them", store.StateNone, "call them", nil, true},
		{"dismissed", store.Mark{State: store.StateNone}, store.StateDismissed, "", store.StateDismissed, "", &now, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			after, changed := Apply(tc.before, tc.state, tc.note, now)
			if after.State != tc.wantState || after.Note != tc.wantNote || changed != tc.wantChanged {
				t.Errorf("Apply = %+v changed %v, want state %s note %q changed %v", after, changed, tc.wantState, tc.wantNote, tc.wantChanged)
			}
			if (after.SetAt == nil) != (tc.wantSetAt == nil) || (after.SetAt != nil && !after.SetAt.Equal(*tc.wantSetAt)) {
				t.Errorf("set at %v, want %v", after.SetAt, tc.wantSetAt)
			}
			if after.Seen != tc.before.Seen {
				t.Error("a state change must not touch seen")
			}
		})
	}
}
