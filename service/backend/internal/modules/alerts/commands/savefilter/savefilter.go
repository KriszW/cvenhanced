// Package savefilter is the command slice behind PUT /api/v1/alerts/filter: replace the alert
// filter. Exclusions are trimmed and deduped, every area's city is resolved through the gazetteer
// in its country (ALERT_AREA_CITY_UNKNOWN), every country checked (ALERT_COUNTRY_UNKNOWN). One
// transaction with its audit record (alerts.filter.save, before and after). The change applies to
// listings discovered after it (D-11). The Discord delivery setting (A-18 item 5) is stored with
// it, kept when the body has none, and sets the base's per-type Discord switches in the same
// transaction (D-29); an unknown time zone is ALERT_TIME_ZONE_UNKNOWN. Answers the stored filter.
// Guarded by alerts.manage.
package savefilter

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/audit"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/cqrs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/telemetry"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/api"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/filter"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/listing"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/store"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/alerts/views"
	"github.com/jackc/pgx/v5"
)

// Action is the audit action.
const Action = "alerts.filter.save"

type saved struct {
	filter filter.Filter
	at     time.Time
}

// Handler implements the saveAlertFilter operation.
type Handler struct {
	command         cqrs.Handler[api.AlertFilterUpdate, saved]
	profile         func(ctx context.Context) ([]listing.Term, error)
	availableSkills func() []string
}

// Preferences sets the Discord switches of a delivery setting in tx.
type Preferences func(ctx context.Context, tx pgx.Tx, d filter.Delivery) error

// New builds the slice on w; profile reads the search profile for the answer, availableSkills and
// canonicalSkill expose the tech dictionary, and prefs sets the Discord switches.
func New(w store.Writer, profile func(ctx context.Context) ([]listing.Term, error),
	availableSkills func() []string, canonicalSkill func(string) (string, bool), prefs Preferences) Handler {
	return Handler{profile: profile, availableSkills: availableSkills, command: cqrs.Command("alerts.savefilter", func(ctx context.Context, body api.AlertFilterUpdate) (saved, error) {
		in := views.FilterInput(body)
		if canonicalSkill != nil && len(in.Skills) > 0 {
			canon := make([]string, 0, len(in.Skills))
			for _, s := range in.Skills {
				if name, ok := canonicalSkill(s); ok {
					canon = append(canon, name)
				} else {
					canon = append(canon, s)
				}
			}
			in.Skills = canon
		}
		f, err := filter.Normalize(in)
		var problem *filter.Problem
		if errors.As(err, &problem) {
			return saved{}, views.Problem(problem)
		}
		if err != nil {
			return saved{}, err
		}
		out := saved{filter: f}
		err = w.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			before, at, err := store.LockFilter(ctx, tx)
			if err != nil {
				return err
			}
			if body.Skills == nil {
				f.Skills = before.Skills
				out.filter = f
			}
			if body.AllowedLanguages == nil {
				f.AllowedLanguages = before.AllowedLanguages
				out.filter = f
			}
			if body.Discord == nil {
				f.Delivery = before.Delivery
				out.filter = f
			}
			if reflect.DeepEqual(before, f) {
				out.at = at
				return nil
			}
			out.at = w.Now()
			if err := store.SaveFilter(ctx, tx, f, out.at); err != nil {
				return err
			}
			if err := prefs(ctx, tx, f.Delivery); err != nil {
				return err
			}
			return w.Record(ctx, tx, audit.Entry{Action: Action, TargetType: "alert_filter", TargetID: "1",
				Before: snapshot(before), After: snapshot(f)})
		})
		return out, err
	})}
}

type area struct {
	Label    string `json:"label"`
	City     string `json:"city"`
	Country  string `json:"country"`
	RadiusKm int    `json:"radius_km"`
}

type record struct {
	Skills           []string        `json:"skills"`
	MinSkillOverlap  int             `json:"min_skill_overlap"`
	Exclusions       []string        `json:"exclusions"`
	AllowedLanguages []string        `json:"allowed_languages"`
	Seniorities      []string        `json:"seniorities"`
	WorkModes        []string        `json:"work_modes"`
	Areas            []area          `json:"areas"`
	RemoteCountries  []string        `json:"remote_countries"`
	Delivery         filter.Delivery `json:"delivery"`
}

// snapshot is the filter as the audit record keeps it (without the resolved points).
func snapshot(f filter.Filter) record {
	r := record{Skills: f.Skills, MinSkillOverlap: f.MinSkillOverlap, Exclusions: f.Exclusions,
		AllowedLanguages: f.AllowedLanguages, Seniorities: f.Seniorities, WorkModes: f.WorkModes,
		RemoteCountries: f.RemoteCountries, Areas: []area{}, Delivery: f.Delivery}
	for _, a := range f.Areas {
		r.Areas = append(r.Areas, area{Label: a.Label, City: a.City, Country: a.Country, RadiusKm: a.RadiusKm})
	}
	return r
}

// SaveAlertFilter answers the operation.
func (h Handler) SaveAlertFilter(ctx context.Context, req api.SaveAlertFilterRequestObject) (api.SaveAlertFilterResponseObject, error) {
	telemetry.SetTool(ctx, "alerts")
	out, err := h.command(ctx, *req.Body)
	if err != nil {
		return nil, err
	}
	terms, err := h.profile(ctx)
	if err != nil {
		return nil, err
	}
	return api.SaveAlertFilter200JSONResponse(views.Filter(out.filter, out.at, terms, h.availableSkills())), nil
}
