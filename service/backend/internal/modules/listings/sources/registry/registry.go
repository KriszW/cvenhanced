// Package registry lists every source adapter. Adding a source is its folder under sources/ and
// one line here.
package registry

import (
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/arbeitnow"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/cvonline"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/devjobsat"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/himalayas"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/jobicy"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/karriereat"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/linkedin"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/nofluffjobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/profession"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/remoteok"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/remotive"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/weworkremotely"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/listings/sources/workingnomads"
)

// Options are the per-source settings from config; zero values take each adapter's defaults.
type Options struct {
	LinkedIn linkedin.Options
}

// Adapters returns a new instance of every registered adapter with its defaults, in display order.
func Adapters() []sources.Adapter { return With(Options{}) }

// With returns a new instance of every registered adapter with o, in display order.
func With(o Options) []sources.Adapter {
	return []sources.Adapter{
		remoteok.New(),
		remotive.New(),
		arbeitnow.New(),
		linkedin.NewWith(o.LinkedIn),
		weworkremotely.New(),
		workingnomads.New(),
		himalayas.New(),
		jobicy.New(),
		nofluffjobs.New(),
		profession.New(),
		devjobsat.New(),
		karriereat.New(),
		cvonline.New(),
	}
}
