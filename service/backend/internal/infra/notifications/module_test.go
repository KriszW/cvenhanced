package notifications_test

import (
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/infra/database"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/jobs"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications"
	"github.com/KriszW/cvenhanced/service/backend/internal/infra/notifications/notificationstest"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// The module registers the migrations, the delivery job and the services, and picks up senders.
func TestModuleWiring(t *testing.T) {
	var (
		sources []database.MigrationSource
		jobList []jobs.Job
		inbox   *notifications.Inbox
	)
	app := fx.New(fx.NopLogger,
		notifications.Module(notifications.Options{Types: []notifications.Type{{Name: "dispenser.bottle_low"}}}),
		fx.Provide(
			func() *pgxpool.Pool { return nil },
			func() *zap.Logger { return zap.NewNop() },
			func() func() time.Time { return time.Now },
			notifications.AsSender(func() *notificationstest.Sender { return notificationstest.NewSender("email") }),
		),
		fx.Invoke(fx.Annotate(func(s []database.MigrationSource, j []jobs.Job, i *notifications.Inbox) {
			sources, jobList, inbox = s, j, i
		},
			fx.ParamTags(`group:"migrations"`, `group:"jobs"`, ``))),
	)
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Name != notifications.MigrationName || len(jobList) != 1 || jobList[0].Name != notifications.JobName || inbox == nil {
		t.Errorf("sources %+v, jobs %+v", sources, jobList)
	}
}
