package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
)

const (
	harvestHour    = 6
	harvestMinute  = 0
	harvestTimeout = 5 * time.Minute
)

type Harvester interface {
	RunOnce(ctx context.Context, src models.HarvestSource) (models.HarvestResult, error)
}

// HarvestJob harvest de opgegeven bronnen direct bij het opstarten en daarna
// dagelijks om 06:00 lokale tijd.
type HarvestJob struct {
	svc      Harvester
	sources  []models.HarvestSource
	location *time.Location
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	cancel   context.CancelFunc
}

// ScheduleHarvest start de dagelijkse harvest van de opgegeven bronnen en doet
// direct een eerste run. De job stopt als ctx sluit of Stop wordt aangeroepen.
func ScheduleHarvest(ctx context.Context, svc Harvester, sources []models.HarvestSource) *HarvestJob {
	if ctx == nil {
		ctx = context.Background()
	}

	loopCtx, cancel := context.WithCancel(ctx)
	job := &HarvestJob{
		svc:      svc,
		sources:  sources,
		location: time.Local,
		now:      time.Now,
		after:    time.After,
		cancel:   cancel,
	}
	go job.loop(loopCtx)

	// directe run bij opstart
	go func() {
		jobCtx, cancel := context.WithTimeout(ctx, harvestTimeout)
		defer cancel()
		job.harvest(jobCtx)
	}()

	return job
}

// Stop beëindigt de dagelijkse planning; een lopende run maakt zijn werk af.
func (j *HarvestJob) Stop() {
	if j == nil || j.cancel == nil {
		return
	}
	j.cancel()
}

// loop draait de geplande runs na elkaar. Omdat de volgende run pas na afloop
// van de vorige wordt gepland, lopen runs nooit tegelijk.
func (j *HarvestJob) loop(ctx context.Context) {
	for {
		next := nextRunAt(j.now().In(j.location), harvestHour, harvestMinute)
		select {
		case <-ctx.Done():
			return
		case <-j.after(next.Sub(j.now())):
			j.runScheduled()
		}
	}
}

func (j *HarvestJob) runScheduled() {
	defer func() {
		if r := recover(); r != nil {
			err, ok := r.(error)
			if !ok {
				err = fmt.Errorf("%v", r)
			}
			slog.Error(
				"panic",
				"component", "harvest",
				"operation", "scheduler",
				"error", err,
				"stack", "...\n"+string(debug.Stack()),
			)
		}
	}()

	jobCtx, cancel := context.WithTimeout(context.Background(), harvestTimeout)
	defer cancel()
	j.harvest(jobCtx)
}

func (j *HarvestJob) harvest(ctx context.Context) {
	for _, src := range j.sources {
		_, _ = j.svc.RunOnce(ctx, src)
	}
}

// SchedulePDOKHarvest bouwt een standaard PDOK-bron en plant de harvest
func SchedulePDOKHarvest(ctx context.Context, svc Harvester) *HarvestJob {
	src := models.HarvestSource{
		Name:            "pdok",
		IndexURL:        "https://api.pdok.nl/index.json",
		OrganisationUri: "https://www.pdok.nl",
		Contact: models.Contact{
			Name:  "PDOK Support",
			URL:   "https://www.pdok.nl/support1",
			Email: "support@pdok.nl",
		},
		UISuffix: "ui/",
		OASPath:  "openapi.json",
	}
	return ScheduleHarvest(ctx, svc, []models.HarvestSource{src})
}
