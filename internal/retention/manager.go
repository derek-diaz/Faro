package retention

import (
	"context"
	"log"
	"time"

	"github.com/derek/faro/internal/db"
)

type Manager struct {
	Store        *db.Store
	Interval     time.Duration
	sampleTime   time.Time
	sampleSize   int64
	blockedSince time.Time
}

func NewManager(s *db.Store) *Manager { return &Manager{Store: s, Interval: 6 * time.Hour} }

// The monitor is independent of the maintenance writer. Even a slow archive
// volume or a backlog of expired history must not delay emergency protection.
func (m *Manager) Run(ctx context.Context) {
	interval := m.Interval
	if interval <= 0 {
		interval = 6 * time.Hour
	}
	m.inspect(ctx)
	done := make(chan time.Duration, 1)
	running := false
	defer func() {
		if running {
			<-done
		}
	}()
	ticker := time.NewTicker(min(interval, time.Minute))
	defer ticker.Stop()
	next := time.Now()
	var lastPressure time.Time
	for {
		now := time.Now()
		current := m.Store.Monitor()
		level := current.Level
		urgent := (level == "critical" || level == "emergency" || current.Paused == "Database storage budget reached") && now.Sub(lastPressure) >= 30*time.Minute
		if !running && (!now.Before(next) || urgent) {
			running = true
			if urgent {
				lastPressure = now
			}
			next = now.Add(interval)
			m.Store.UpdateMonitor(func(v *db.Monitor) { v.NextRun = next.UTC().Format(time.RFC3339) })
			go func() { done <- m.prune(ctx) }()
		}
		select {
		case <-ctx.Done():
			return
		case retry := <-done:
			running = false
			if retry > 0 {
				next = time.Now().Add(min(interval, retry))
			}
			m.Store.UpdateMonitor(func(v *db.Monitor) { v.NextRun = next.UTC().Format(time.RFC3339) })
		case <-ticker.C:
			m.inspect(ctx)
		}
	}
}

func (m *Manager) prune(ctx context.Context) time.Duration {
	r, err := SafeCleanup(ctx, m.Store, true)
	if ctx.Err() != nil {
		return 0
	}
	message := ""
	if err != nil {
		message = err.Error()
	} else if r.Partial {
		message = "More expired records remain"
	}
	if err != nil && m.Store.Monitor().Error != message {
		log.Printf("maintenance deferred: %v", err)
	}
	m.Store.UpdateMonitor(func(v *db.Monitor) {
		v.Error = message
		if err == nil {
			v.LastRun = r.CompletedAt
		}
	})
	if err != nil {
		return 30 * time.Minute
	}
	if r.Partial {
		return time.Minute
	}
	return 0
}

func (m *Manager) inspect(ctx context.Context) {
	s := m.Store
	space, err := db.DiskSpace(s.Directory())
	if err != nil || space.Total <= 0 {
		s.UpdateMonitor(func(v *db.Monitor) { v.Level = "unknown" })
		return
	}
	p, err := s.StoragePolicy(ctx)
	if err != nil {
		// Invalid settings must not silently select a shorter retention period.
		p = db.DefaultStoragePolicy()
	}
	size, e := s.DatabaseSize(ctx)
	free, e2 := reusable(ctx, s)
	if e != nil || e2 != nil {
		if space.Free <= p.ReserveMiB*db.MiB || 100*float64(space.Total-space.Free) >= float64(p.Emergency)*float64(space.Total) {
			s.UpdateMonitor(func(v *db.Monitor) { v.Level = "emergency"; v.Paused = "Low filesystem space" })
		}
		return
	}
	frames, pending, err := s.Checkpoint(ctx, false)
	wal := db.FileSize(s.Path + "-wal")
	if pending == 0 && err == nil && wal >= 32*db.MiB {
		_, _, err = s.Checkpoint(ctx, true)
	}
	m.observe(time.Now(), p, space, size-free, wal, frames, pending, err)
}
func (m *Manager) observe(now time.Time, p db.StoragePolicy, space db.Space, used, wal int64, frames, pending int, checkpointErr error) {
	if space.Total <= 0 {
		return
	}
	percent := 100 * float64(space.Total-space.Free) / float64(space.Total)
	reserve := p.ReserveMiB * db.MiB
	level := "normal"
	switch {
	case percent >= float64(p.Emergency) || space.Free <= reserve:
		level = "emergency"
	case percent >= float64(p.Critical) || space.Free <= 2*reserve:
		level = "critical"
	case percent >= float64(p.Warning) || space.Free <= 4*reserve:
		level = "warning"
	}
	if pending > 0 || checkpointErr != nil {
		if m.blockedSince.IsZero() {
			m.blockedSince = now
		}
	} else {
		m.blockedSince = time.Time{}
	}
	prev := m.Store.Monitor()
	stalled := !m.blockedSince.IsZero() && now.Sub(m.blockedSince) >= time.Minute
	reason := ""
	switch {
	case level == "emergency" || (prev.Paused == "Low filesystem space" && (percent > float64(p.Emergency)-1 || space.Free < reserve+reserve/4)):
		reason = "Low filesystem space"
	case p.DatabaseMiB > 0 && used >= p.DatabaseMiB*db.MiB:
		reason = "Database storage budget reached"
	case stalled && wal >= 128*db.MiB:
		reason = "WAL checkpoint blocked"
	}
	if prev.Level != level && level != "normal" {
		log.Printf("storage %s: %d MiB free", level, space.Free/db.MiB)
	}
	if prev.Paused != reason {
		if reason != "" {
			log.Printf("history paused (%s); rotated requests may be lost", reason)
		} else {
			log.Print("history storage resumed")
		}
	}
	m.Store.UpdateMonitor(func(v *db.Monitor) {
		v.Level = level
		v.Paused = reason
		v.Frames = frames
		v.Pending = pending
		v.Stalled = stalled
		if reason != "" && prev.Paused != reason {
			v.LastPause = now.UTC().Format(time.RFC3339)
		}
		if m.sampleTime.IsZero() {
			m.sampleTime = now
			m.sampleSize = used
		}
		if elapsed := now.Sub(m.sampleTime); elapsed >= time.Hour {
			daily := int64(float64(used-m.sampleSize) * 24 / elapsed.Hours())
			v.DailyBytes = &daily
			v.DaysLeft = nil
			if daily > 0 {
				days := float64(space.Free) / float64(daily)
				v.DaysLeft = &days
			}
			if elapsed >= 24*time.Hour {
				m.sampleTime = now
				m.sampleSize = used
			}
		}
	})
}
