package domain

import (
	"slices"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

func validProfile() contracts.ApplicationProfile {
	days := 30
	p := contracts.ApplicationProfile{
		Contact:          contracts.ProfileContact{GivenName: "Kim", FamilyName: "Example", Email: "kim@example.com", Address: contracts.PostalAddress{CountryCode: "hu"}},
		Links:            contracts.ProfileLinks{LinkedIn: "https://www.example.com/in/kim", Other: []contracts.ProfileLink{{Label: "Blog", URL: "https://blog.example.com"}}},
		Salary:           &contracts.SalaryExpectation{Period: contracts.SalaryMonth},
		NoticePeriodDays: &days,
		EarliestStart:    "2027-02-01",
		RemotePreference: contracts.RemoteHybrid,
		DrivingLicence:   contracts.DrivingLicence{Has: true, Categories: []string{"B"}},
		References:       []contracts.ProfileReference{{Name: "Sam", Relation: "Lead", Contact: "sam@example.com"}},
	}
	p.Salary.Amount.AmountMinor, p.Salary.Amount.Currency = 120000000, " huf "
	return p
}

func TestValidateProfile(t *testing.T) {
	tests := []struct {
		name   string
		change func(*contracts.ApplicationProfile)
		want   string
	}{
		{"valid", func(*contracts.ApplicationProfile) {}, ""},
		{"empty", func(p *contracts.ApplicationProfile) { *p = contracts.ApplicationProfile{} }, ""},
		{"e-mail", func(p *contracts.ApplicationProfile) { p.Contact.Email = "kim@" }, "/contact/email"},
		{"country", func(p *contracts.ApplicationProfile) { p.Contact.Address.CountryCode = "HUN" }, "/contact/address/country_code"},
		{"link", func(p *contracts.ApplicationProfile) { p.Links.GitHub = "github" }, "/links/github"},
		{"other link label", func(p *contracts.ApplicationProfile) { p.Links.Other[0].Label = " " }, "/links/other/0/label"},
		{"negative money", func(p *contracts.ApplicationProfile) { p.Salary.Amount.AmountMinor = -1 }, "/salary/amount/amount_minor"},
		{"unknown currency", func(p *contracts.ApplicationProfile) { p.Salary.Amount.Currency = "ABC" }, "/salary/amount/currency"},
		{"period", func(p *contracts.ApplicationProfile) { p.Salary.Period = "week" }, "/salary/period"},
		{"notice", func(p *contracts.ApplicationProfile) { d := 400; p.NoticePeriodDays = &d }, "/notice_period_days"},
		{"start", func(p *contracts.ApplicationProfile) { p.EarliestStart = "2027-02-30" }, "/earliest_start"},
		{"remote", func(p *contracts.ApplicationProfile) { p.RemotePreference = "moon" }, "/remote_preference"},
		{"blank licence category", func(p *contracts.ApplicationProfile) { p.DrivingLicence.Categories = []string{""} }, "/driving_licence/categories/0"},
		{"reference without a name", func(p *contracts.ApplicationProfile) { p.References[0].Name = " " }, "/references/0/name"},
		{"blank region", func(p *contracts.ApplicationProfile) { p.WorkAuthorisation.AuthorisedRegions = []string{"EU", ""} }, "/work_authorisation/authorised_regions/1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validProfile()
			tt.change(&p)
			NormaliseProfile(&p)
			errs := ValidateProfile(&p)
			if tt.want == "" {
				if len(errs) != 0 {
					t.Errorf("errors %+v", errs)
				}
				return
			}
			if len(errs) == 0 || errs[0].Field != tt.want {
				t.Errorf("errors %+v, want %s", errs, tt.want)
			}
		})
	}
}

func TestNormaliseProfile(t *testing.T) {
	p := validProfile()
	p.Contact.GivenName = "  Kim "
	NormaliseProfile(&p)
	if p.Contact.GivenName != "Kim" || p.Contact.Address.CountryCode != "HU" || p.Salary.Amount.Currency != "HUF" {
		t.Errorf("got %+v", p)
	}
	var empty contracts.ApplicationProfile
	NormaliseProfile(&empty)
	if empty.References == nil || empty.Links.Other == nil || empty.WorkAuthorisation.AuthorisedRegions == nil ||
		empty.Relocation.Regions == nil || empty.DrivingLicence.Categories == nil || empty.RemotePreference != contracts.RemoteAny {
		t.Errorf("lists and defaults %+v", empty)
	}
}

func TestDefaultProfile(t *testing.T) {
	cv := cvdoc.Sample()
	p := DefaultProfile(&cv)
	if p.Contact.GivenName != "Jordan" || p.Contact.FamilyName != "Sample" || p.Contact.Email != cv.Basics.Email ||
		p.Contact.Address.City != "Budapest" || p.Contact.Address.CountryCode != "HU" || p.Links.Portfolio != cv.Basics.Website {
		t.Errorf("from the sample: %+v", p)
	}
	cv.Basics.Name, cv.Layout.Language = "Minta Dóra Anna", "hu"
	if p := DefaultProfile(&cv); p.Contact.FamilyName != "Minta" || p.Contact.GivenName != "Dóra Anna" {
		t.Errorf("Hungarian order: %+v", p.Contact)
	}
	cv.Basics.Name = "Cher"
	if p := DefaultProfile(&cv); p.Contact.GivenName != "Cher" || p.Contact.FamilyName != "" {
		t.Errorf("one name: %+v", p.Contact)
	}
	if p := DefaultProfile(nil); p.Contact.Email != "" || p.References == nil {
		t.Errorf("without a CV: %+v", p)
	}
}

func TestChangedProfileFields(t *testing.T) {
	a := validProfile()
	b := validProfile()
	if got := ChangedProfileFields(a, b); len(got) != 0 {
		t.Errorf("same: %v", got)
	}
	b.References = nil
	b.Salary = nil
	b.Contact.Phone = "+36"
	got := ChangedProfileFields(a, b)
	if !slices.Equal(got, []string{"contact", "references", "salary"}) {
		t.Errorf("changed %v", got)
	}
	if strings.Contains(strings.Join(got, ","), "Sam") {
		t.Error("values leaked")
	}
}

// A reference never prints its content: fmt, %#v and zap see it redacted.
func TestReferencesAreRedactedInOutput(t *testing.T) {
	r := contracts.ProfileReference{Name: "Sam Referee", Contact: "sam@example.com"}
	for _, s := range []string{r.String(), r.GoString()} {
		if strings.Contains(s, "Sam") || strings.Contains(s, "example") {
			t.Errorf("printed %q", s)
		}
	}
}
