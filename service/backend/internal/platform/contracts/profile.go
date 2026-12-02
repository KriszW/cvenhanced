package contracts

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/money"
	"go.uber.org/zap/zapcore"
)

// ApplicationProfile is what application forms ask besides the CV (D-18). It is the contract's
// schema `ApplicationProfile` (oapi-codegen's x-go-type). Spoken languages are not here: they are
// the main CV's `languages` (one source of truth). Absent optional fields mean "not given".
type ApplicationProfile struct {
	Contact           ProfileContact     `json:"contact"`
	Links             ProfileLinks       `json:"links"`
	WorkAuthorisation WorkAuthorisation  `json:"work_authorisation"`
	Salary            *SalaryExpectation `json:"salary,omitempty"`
	NoticePeriodDays  *int               `json:"notice_period_days,omitempty"`
	NoticePeriodText  string             `json:"notice_period_text"`
	// EarliestStart is a day, YYYY-MM-DD.
	EarliestStart    string             `json:"earliest_start,omitempty"`
	Relocation       Relocation         `json:"relocation"`
	RemotePreference RemotePreference   `json:"remote_preference"`
	DrivingLicence   DrivingLicence     `json:"driving_licence"`
	References       []ProfileReference `json:"references"`
}

// ProfileContact is the contact for applications; it may differ from the CV's.
type ProfileContact struct {
	GivenName  string        `json:"given_name"`
	FamilyName string        `json:"family_name"`
	Email      string        `json:"email"`
	Phone      string        `json:"phone"`
	Address    PostalAddress `json:"address"`
}

// PostalAddress is a postal address; every part is optional.
type PostalAddress struct {
	Street      string `json:"street,omitempty"`
	PostalCode  string `json:"postal_code,omitempty"`
	City        string `json:"city,omitempty"`
	Region      string `json:"region,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
}

// ProfileLinks are the links forms ask for.
type ProfileLinks struct {
	LinkedIn  string        `json:"linkedin,omitempty"`
	GitHub    string        `json:"github,omitempty"`
	Portfolio string        `json:"portfolio,omitempty"`
	Other     []ProfileLink `json:"other"`
}

// ProfileLink is another link with its label.
type ProfileLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// WorkAuthorisation says where the owner may work and whether they need a sponsor.
type WorkAuthorisation struct {
	AuthorisedRegions []string `json:"authorised_regions"`
	NeedsSponsorship  bool     `json:"needs_sponsorship"`
	VisaStatus        string   `json:"visa_status"`
}

// SalaryPeriod is what a salary amount is for.
type SalaryPeriod string

// The salary periods.
const (
	SalaryYear  SalaryPeriod = "year"
	SalaryMonth SalaryPeriod = "month"
	SalaryHour  SalaryPeriod = "hour"
)

// SalaryExpectation is the expected salary.
type SalaryExpectation struct {
	Amount     money.Money  `json:"amount"`
	Period     SalaryPeriod `json:"period"`
	Negotiable bool         `json:"negotiable"`
}

// Relocation says whether and where the owner would move.
type Relocation struct {
	Willing bool     `json:"willing"`
	Regions []string `json:"regions"`
}

// RemotePreference is where the owner wants to work.
type RemotePreference string

// The remote preferences.
const (
	RemoteOnsite RemotePreference = "onsite"
	RemoteHybrid RemotePreference = "hybrid"
	RemoteRemote RemotePreference = "remote"
	RemoteAny    RemotePreference = "any"
)

// DrivingLicence is the driving licence and its categories.
type DrivingLicence struct {
	Has        bool     `json:"has"`
	Categories []string `json:"categories"`
}

// ProfileReference is a person who gives a reference: personal data of someone else. It is
// stored and answered to the owner, but never logged: fmt and zap print it redacted.
type ProfileReference struct {
	Name     string `json:"name"`
	Relation string `json:"relation"`
	Contact  string `json:"contact"`
}

const redacted = "[reference redacted]"

// String keeps a reference out of fmt output.
func (ProfileReference) String() string { return redacted }

// GoString keeps a reference out of %#v.
func (ProfileReference) GoString() string { return redacted }

// MarshalLogObject keeps a reference out of zap's output.
func (ProfileReference) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("reference", "redacted")
	return nil
}
