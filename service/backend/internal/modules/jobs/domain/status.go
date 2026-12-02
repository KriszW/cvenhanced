package domain

import (
	"errors"
	"slices"
	"time"
)

// ErrArchived refuses to move an archived listing to another status without a restore.
var ErrArchived = errors.New("the listing is archived: restore it to change its status")

// ErrFutureTime refuses a status change dated in the future.
var ErrFutureTime = errors.New("a status change cannot happen in the future")

// ClockSkew is how far in the future a status change may be dated (the client's clock may run
// ahead).
const ClockSkew = 5 * time.Minute

// Transition moves a listing to a status at a time. Any status may follow any other, except that
// an archived listing leaves archived only with restore. Moving to applied sets AppliedAt. The
// same status again is no change (changed false). The caller records the history entry and the
// timestamps.
func Transition(l Listing, to Status, at, now time.Time, restore bool) (Listing, bool, error) {
	if at.After(now.Add(ClockSkew)) {
		return l, false, ErrFutureTime
	}
	if l.Status == to {
		return l, false, nil
	}
	if l.Status == StatusArchived && !restore {
		return l, false, ErrArchived
	}
	out := l
	out.Status = to
	if to == StatusApplied {
		t := at
		out.AppliedAt = &t
	}
	return out, true, nil
}

// Edit is a change the owner makes to a listing (PATCH); nil = unchanged, "" clears a text.
type Edit struct {
	Title            *string
	Company          *string
	Location         *string
	EmploymentType   *string
	WorkplaceType    *string
	SalaryText       *string
	DescriptionText  *string
	Requirements     *[]string
	NiceToHave       *[]string
	Responsibilities *[]string
	Benefits         *[]string
	ExtraInfo        *[]ExtraInfo
	Language         *string
	URL              *string
	ApplyURL         *string
	Notes            *string
	Deadline         *string
}

// ApplyEdit checks and applies an edit. It returns the listing and the names of the fields that
// changed, which also join EditedFields (except notes and the deadline, which a capture never
// touches anyway). The error is Problems or *TextTooLong.
func ApplyEdit(l Listing, e Edit) (Listing, []string, error) {
	c := &checker{}
	out := l
	var changed []string
	set := func(field string, dst *string, value string) {
		if *dst != value {
			*dst = value
			changed = append(changed, field)
		}
	}
	lineField := func(field string, dst *string, value *string) {
		if value != nil {
			set(field, dst, CleanLine(*value, MaxField))
		}
	}
	listField := func(field string, dst *[]string, value *[]string) {
		if value == nil {
			return
		}
		items := c.list(field, *value)
		if !slices.Equal(*dst, items) {
			*dst = items
			changed = append(changed, field)
		}
	}

	if e.Title != nil {
		title := CleanLine(*e.Title, MaxField)
		if title == "" {
			c.fail(FieldTitle, "must not be blank")
		}
		set(FieldTitle, &out.Title, title)
	}
	lineField(FieldCompany, &out.Company, e.Company)
	lineField(FieldLocation, &out.Location, e.Location)
	lineField(FieldEmploymentType, &out.EmploymentType, e.EmploymentType)
	lineField(FieldSalaryText, &out.SalaryText, e.SalaryText)
	if e.WorkplaceType != nil {
		workplace := *e.WorkplaceType
		if workplace != "" {
			workplace = c.oneOf(FieldWorkplaceType, workplace, Workplaces)
		}
		set(FieldWorkplaceType, &out.WorkplaceType, workplace)
	}
	if e.DescriptionText != nil {
		text, err := Description("/"+FieldDescriptionText, *e.DescriptionText)
		if err != nil {
			return l, nil, err
		}
		set(FieldDescriptionText, &out.DescriptionText, text)
	}
	listField(FieldRequirements, &out.Requirements, e.Requirements)
	listField(FieldNiceToHave, &out.NiceToHave, e.NiceToHave)
	listField(FieldResponsibilities, &out.Responsibilities, e.Responsibilities)
	listField(FieldBenefits, &out.Benefits, e.Benefits)
	if e.ExtraInfo != nil {
		items := c.extraInfo(FieldExtraInfo, *e.ExtraInfo)
		if !slices.Equal(out.ExtraInfo, items) {
			out.ExtraInfo = items
			changed = append(changed, FieldExtraInfo)
		}
	}
	if e.Language != nil {
		set(FieldLanguage, &out.Language, c.language(FieldLanguage, *e.Language))
	}
	if e.URL != nil {
		set(FieldURL, &out.URL, c.url(FieldURL, *e.URL, true))
	}
	if e.ApplyURL != nil {
		set(FieldApplyURL, &out.ApplyURL, c.url(FieldApplyURL, *e.ApplyURL, false))
	}
	if e.Notes != nil {
		notes := UncappedText(*e.Notes)
		if Len(notes) > MaxNotes {
			c.fail(FieldNotes, "is longer than 20000 characters")
		}
		set(FieldNotes, &out.Notes, notes)
	}
	if e.Deadline != nil {
		changedDeadline, err := setDeadline(&out, *e.Deadline)
		if err != nil {
			c.fail(FieldDeadline, err.Error())
		} else if changedDeadline {
			changed = append(changed, FieldDeadline)
		}
	}
	if len(c.problems) > 0 {
		return l, nil, c.problems
	}
	for _, field := range changed {
		if field != FieldNotes && field != FieldDeadline && !slices.Contains(out.EditedFields, field) {
			out.EditedFields = append(slices.Clone(out.EditedFields), field)
		}
	}
	return out, changed, nil
}

var errNotADate = errors.New("is not a date (YYYY-MM-DD)")

func setDeadline(l *Listing, value string) (bool, error) {
	if value == "" {
		if l.Deadline == nil {
			return false, nil
		}
		l.Deadline = nil
		return true, nil
	}
	d, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return false, errNotADate
	}
	if l.Deadline != nil && l.Deadline.Equal(d) {
		return false, nil
	}
	l.Deadline = &d
	return true, nil
}
