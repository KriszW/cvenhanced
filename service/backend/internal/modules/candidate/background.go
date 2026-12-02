package candidate

import (
	"context"
	"sync"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/deleteimportfiles"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/processimport"
	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/commands/processsuggestions"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// How often the background work looks for leftovers (pending work of an earlier start, an expired
// lease) and for files past their retention.
const (
	WorkerInterval  = time.Minute
	CleanupInterval = time.Hour
	cleanupDelay    = time.Minute
)

// Background is the module's in-process background work (D-03: no separate workers): the import
// and the suggestion workers, woken at once when a command stores pending work and every
// WorkerInterval for leftovers, and the clean-up of uploaded files every CleanupInterval. Each run
// goes through the base's jobs.RunOnce (a span, cvenhanced_job_runs_total, a logged failure). All of
// it is safe to run twice and alongside another instance (see each command).
type Background struct {
	Imports     *processimport.Processor
	Suggestions *processsuggestions.Processor
	Files       *deleteimportfiles.Cleaner

	importKick  chan struct{}
	suggestKick chan struct{}
}

func newBackground(imports *processimport.Processor, suggestions *processsuggestions.Processor, files *deleteimportfiles.Cleaner) *Background {
	return &Background{Imports: imports, Suggestions: suggestions, Files: files,
		importKick: make(chan struct{}, 1), suggestKick: make(chan struct{}, 1)}
}

func kick(c chan struct{}) func() {
	return func() {
		select {
		case c <- struct{}{}:
		default: // a wake-up is pending already
		}
	}
}

// Start runs the loops until ctx ends; wg counts them.
func (b *Background) Start(ctx context.Context, wg *sync.WaitGroup, logger *zap.Logger) {
	run := func(job jobs.Job, wake <-chan struct{}) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loop(ctx, job, wake, logger)
		}()
	}
	run(jobs.Job{Name: "candidate.process_imports", Interval: WorkerInterval, Run: b.Imports.Run}, b.importKick)
	run(jobs.Job{Name: "candidate.process_suggestions", Interval: WorkerInterval, Run: b.Suggestions.Run}, b.suggestKick)
	run(jobs.Job{Name: "candidate.delete_import_files", Interval: CleanupInterval, Delay: cleanupDelay, Run: b.Files.Run}, nil)
}

// loop is the base's jobs.Loop that can also be woken.
func loop(ctx context.Context, job jobs.Job, wake <-chan struct{}, logger *zap.Logger) {
	timer := time.NewTimer(job.Delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-timer.C:
		}
		_ = jobs.RunOnce(ctx, job, logger)
		timer.Reset(job.Interval)
	}
}

// runBackground starts the background work with the app and stops it on shutdown (waiting at most
// for the stop deadline; work cut short gives its claim back).
func runBackground(lc fx.Lifecycle, w Wiring, logger *zap.Logger) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			w.Background.Start(ctx, &wg, logger.Named(Name))
			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()
			done := make(chan struct{})
			go func() { wg.Wait(); close(done) }()
			select {
			case <-done:
			case <-stop.Done():
			}
			return nil
		},
	})
}
