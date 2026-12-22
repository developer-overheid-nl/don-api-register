package jobs

import (
	"context"
	"sync"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/developer-overheid-nl/don-api-register/pkg/api_client/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingHarvester struct {
	mu      sync.Mutex
	calls   []string
	called  chan bool // ontvangt per aanroep of de context een deadline heeft
	panicOn int       // panikeer bij deze aanroep (1-based); 0 = nooit
}

func (h *recordingHarvester) RunOnce(ctx context.Context, src models.HarvestSource) (models.HarvestResult, error) {
	h.mu.Lock()
	h.calls = append(h.calls, src.Name)
	n := len(h.calls)
	h.mu.Unlock()

	_, hasDeadline := ctx.Deadline()
	h.called <- hasDeadline
	if n == h.panicOn {
		panic("boom")
	}
	return models.HarvestResult{}, nil
}

// fakeClock laat de loop wachten op een kanaal dat de test zelf laat afgaan en
// legt vast hoe lang de loop wilde wachten.
type fakeClock struct {
	now    time.Time
	waits  chan time.Duration
	fireCh chan time.Time
}

func (c *fakeClock) after(d time.Duration) <-chan time.Time {
	c.waits <- d
	return c.fireCh
}

func newTestHarvestJob(h Harvester, clock *fakeClock, loc *time.Location, sources ...string) *HarvestJob {
	srcs := make([]models.HarvestSource, 0, len(sources))
	for _, name := range sources {
		srcs = append(srcs, models.HarvestSource{Name: name})
	}
	return &HarvestJob{
		svc:      h,
		sources:  srcs,
		location: loc,
		now:      func() time.Time { return clock.now },
		after:    clock.after,
	}
}

func waitFor[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
		var zero T
		return zero
	}
}

func TestHarvestJobLoopRunsDailyAtSix(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Amsterdam")
	require.NoError(t, err)

	h := &recordingHarvester{called: make(chan bool, 4)}
	clock := &fakeClock{
		now:    time.Date(2026, 12, 22, 13, 30, 0, 0, loc),
		waits:  make(chan time.Duration, 4),
		fireCh: make(chan time.Time),
	}
	job := newTestHarvestJob(h, clock, loc, "source-a", "source-b")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go job.loop(ctx)

	// Om 13:30 wacht de loop tot morgen 06:00.
	assert.Equal(t, 16*time.Hour+30*time.Minute, waitFor(t, clock.waits))

	clock.fireCh <- time.Time{}
	assert.True(t, waitFor(t, h.called), "geplande run moet een timeout hebben")
	assert.True(t, waitFor(t, h.called))
	waitFor(t, clock.waits) // volgende run is gepland

	assert.Equal(t, []string{"source-a", "source-b"}, h.calls)
}

func TestHarvestJobLoopStopsOnCancel(t *testing.T) {
	h := &recordingHarvester{called: make(chan bool, 1)}
	clock := &fakeClock{now: time.Now(), waits: make(chan time.Duration, 1), fireCh: make(chan time.Time)}
	job := newTestHarvestJob(h, clock, time.UTC, "source-a")

	ctx, cancel := context.WithCancel(context.Background())
	job.cancel = cancel
	done := make(chan struct{})
	go func() {
		job.loop(ctx)
		close(done)
	}()
	waitFor(t, clock.waits)

	job.Stop()
	waitFor(t, done)
	assert.Empty(t, h.calls)
}

func TestHarvestJobLoopRecoversFromPanic(t *testing.T) {
	h := &recordingHarvester{called: make(chan bool, 2), panicOn: 1}
	clock := &fakeClock{now: time.Now(), waits: make(chan time.Duration, 2), fireCh: make(chan time.Time)}
	job := newTestHarvestJob(h, clock, time.UTC, "source-a")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go job.loop(ctx)

	waitFor(t, clock.waits)
	clock.fireCh <- time.Time{}
	waitFor(t, h.called)

	// Na de panic plant de loop gewoon de volgende run en voert die uit.
	waitFor(t, clock.waits)
	clock.fireCh <- time.Time{}
	waitFor(t, h.called)
	assert.Len(t, h.calls, 2)
}

func TestNextRunAtKeepsWallClockAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Amsterdam")
	require.NoError(t, err)

	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{
			name: "zomertijd begint (dag van 23 uur)",
			now:  time.Date(2026, 3, 28, 7, 0, 0, 0, loc),
			want: time.Date(2026, 3, 29, 6, 0, 0, 0, loc),
		},
		{
			name: "wintertijd begint (dag van 25 uur)",
			now:  time.Date(2026, 10, 24, 7, 0, 0, 0, loc),
			want: time.Date(2026, 10, 25, 6, 0, 0, 0, loc),
		},
		{
			name: "precies op het tijdstip: volgende dag",
			now:  time.Date(2026, 12, 22, 6, 0, 0, 0, loc),
			want: time.Date(2026, 12, 23, 6, 0, 0, 0, loc),
		},
		{
			name: "jaarwisseling",
			now:  time.Date(2026, 12, 31, 23, 0, 0, 0, loc),
			want: time.Date(2027, 1, 1, 6, 0, 0, 0, loc),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := nextRunAt(tt.now, harvestHour, harvestMinute)
			assert.True(t, tt.want.Equal(got), "want %s, got %s", tt.want, got)
			assert.Equal(t, 6, got.Hour())
		})
	}
}
