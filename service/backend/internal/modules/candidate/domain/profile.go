package domain

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/contracts"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/money"
	"golang.org/x/text/language"
)

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// NormaliseProfile trims every text and makes missing lists empty.
func NormaliseProfile(p *contracts.ApplicationProfile) {
	c := &p.Contact
	trim(&c.GivenName, &c.FamilyName, &c.Email, &c.Phone)
	a := &c.Address
	trim(&a.Street, &a.PostalCode, &a.City, &a.Region, &a.CountryCode)
	a.CountryCode = strings.ToUpper(a.CountryCode)
	l := &p.Links
	trim(&l.LinkedIn, &l.GitHub, &l.Portfolio)
	l.Other = nonNil(l.Other)
	for i := range l.Other {
		trim(&l.Other[i].Label, &l.Other[i].URL)
	}
	w := &p.WorkAuthorisation
	w.AuthorisedRegions = trimAll(w.AuthorisedRegions)
	trim(&w.VisaStatus)
	if p.Salary != nil {
		p.Salary.Amount.Currency = strings.ToUpper(strings.TrimSpace(p.Salary.Amount.Currency))
	}
	trim(&p.NoticePeriodText, &p.EarliestStart)
	p.Relocation.Regions = trimAll(p.Relocation.Regions)
	if p.RemotePreference == "" {
		p.RemotePreference = contracts.RemoteAny
	}
	p.DrivingLicence.Categories = trimAll(p.DrivingLicence.Categories)
	p.References = nonNil(p.References)
	for i := range p.References {
		r := &p.References[i]
		trim(&r.Name, &r.Relation, &r.Contact)
	}
}

// ValidateProfile checks what the contract cannot (blank texts, real dates, known currencies);
// field errors point into the body. It never repeats a value.
func ValidateProfile(p *contracts.ApplicationProfile) []apierrors.FieldError {
	var errs []apierrors.FieldError
	add := func(field, reason string) {
		if len(errs) < cvdoc.MaxFieldErrors {
			errs = append(errs, apierrors.FieldError{Location: "body", Field: field, Reason: reason})
		}
	}
	length := func(field, s string, maxLen int) {
		if utf8.RuneCountInString(s) > maxLen {
			add(field, fmt.Sprintf("is longer than %d characters", maxLen))
		}
	}
	url := func(field, s string) {
		if s != "" && (!cvdoc.ValidURL(s) || utf8.RuneCountInString(s) > cvdoc.MaxURL) {
			add(field, "is not an http(s) address")
		}
	}
	c := p.Contact
	length("/contact/given_name", c.GivenName, 100)
	length("/contact/family_name", c.FamilyName, 100)
	length("/contact/email", c.Email, 254)
	if c.Email != "" && (strings.Count(c.Email, "@") != 1 || strings.HasPrefix(c.Email, "@") || strings.HasSuffix(c.Email, "@") || strings.ContainsAny(c.Email, " \t")) {
		add("/contact/email", "is not an e-mail address")
	}
	length("/contact/phone", c.Phone, 40)
	length("/contact/address/street", c.Address.Street, 200)
	length("/contact/address/postal_code", c.Address.PostalCode, 20)
	length("/contact/address/city", c.Address.City, 100)
	length("/contact/address/region", c.Address.Region, 100)
	if c.Address.CountryCode != "" && !countryCode.MatchString(c.Address.CountryCode) {
		add("/contact/address/country_code", "is not an ISO 3166-1 alpha-2 code")
	}
	url("/links/linkedin", p.Links.LinkedIn)
	url("/links/github", p.Links.GitHub)
	url("/links/portfolio", p.Links.Portfolio)
	for i, o := range p.Links.Other {
		if o.Label == "" {
			add(fmt.Sprintf("/links/other/%d/label", i), "must not be blank")
		}
		if o.URL == "" {
			add(fmt.Sprintf("/links/other/%d/url", i), "must not be blank")
		}
		url(fmt.Sprintf("/links/other/%d/url", i), o.URL)
	}
	for i, r := range p.WorkAuthorisation.AuthorisedRegions {
		if r == "" {
			add(fmt.Sprintf("/work_authorisation/authorised_regions/%d", i), "must not be blank")
		}
	}
	length("/work_authorisation/visa_status", p.WorkAuthorisation.VisaStatus, 500)
	if s := p.Salary; s != nil {
		if s.Amount.ValidateAmount() != nil {
			add("/salary/amount/amount_minor", "is negative")
		}
		if s.Amount.ValidateCurrency() != nil {
			add("/salary/amount/currency", money.ErrUnknownCurrency.Error())
		}
		if !slices.Contains([]contracts.SalaryPeriod{contracts.SalaryYear, contracts.SalaryMonth, contracts.SalaryHour}, s.Period) {
			add("/salary/period", "must be year, month or hour")
		}
	}
	if d := p.NoticePeriodDays; d != nil && (*d < 0 || *d > 365) {
		add("/notice_period_days", "must be 0-365")
	}
	length("/notice_period_text", p.NoticePeriodText, 200)
	if p.EarliestStart != "" {
		if _, err := time.Parse(time.DateOnly, p.EarliestStart); err != nil {
			add("/earliest_start", "is not a date (YYYY-MM-DD)")
		}
	}
	for i, r := range p.Relocation.Regions {
		if r == "" {
			add(fmt.Sprintf("/relocation/regions/%d", i), "must not be blank")
		}
	}
	if !slices.Contains([]contracts.RemotePreference{contracts.RemoteOnsite, contracts.RemoteHybrid, contracts.RemoteRemote, contracts.RemoteAny}, p.RemotePreference) {
		add("/remote_preference", "must be onsite, hybrid, remote or any")
	}
	for i, c := range p.DrivingLicence.Categories {
		if c == "" {
			add(fmt.Sprintf("/driving_licence/categories/%d", i), "must not be blank")
		}
	}
	for i, r := range p.References {
		if r.Name == "" {
			add(fmt.Sprintf("/references/%d/name", i), "must not be blank")
		}
	}
	return errs
}

// DefaultProfile is the profile before the owner saves one: the contact taken from the main CV
// (when one is saved), everything else empty. The name is split at the last space, family name
// first for a Hungarian CV.
func DefaultProfile(cv *cvdoc.Document) contracts.ApplicationProfile {
	p := contracts.ApplicationProfile{RemotePreference: contracts.RemoteAny}
	if cv != nil {
		b := cv.Basics
		p.Contact.GivenName, p.Contact.FamilyName = splitName(b.Name, cv.Layout.Language)
		p.Contact.Email, p.Contact.Phone = b.Email, b.Phone
		p.Contact.Address = contracts.PostalAddress{Street: b.Location.Address, PostalCode: b.Location.PostalCode,
			City: b.Location.City, Region: b.Location.Region, CountryCode: b.Location.CountryCode}
		if b.Website != "" {
			p.Links.Portfolio = b.Website
		}
	}
	NormaliseProfile(&p)
	return p
}

func splitName(name, lang string) (given, family string) {
	name = strings.TrimSpace(name)
	i := strings.LastIndexByte(name, ' ')
	if i < 0 {
		return name, ""
	}
	if t, err := language.Parse(lang); err == nil {
		if base, _ := t.Base(); base.String() == "hu" {
			j := strings.IndexByte(name, ' ')
			return strings.TrimSpace(name[j+1:]), name[:j]
		}
	}
	return strings.TrimSpace(name[:i]), name[i+1:]
}

// ChangedProfileFields names the top-level fields that differ between two profiles (for the
// audit record, which never holds the values).
func ChangedProfileFields(before, after contracts.ApplicationProfile) []string {
	var b, a map[string]json.RawMessage
	bj, _ := json.Marshal(before)
	aj, _ := json.Marshal(after)
	_ = json.Unmarshal(bj, &b)
	_ = json.Unmarshal(aj, &a)
	var out []string
	for k, v := range a {
		if string(b[k]) != string(v) {
			out = append(out, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func trim(fields ...*string) {
	for _, f := range fields {
		*f = strings.TrimSpace(*f)
	}
}

func trimAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	return out
}

func nonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}
