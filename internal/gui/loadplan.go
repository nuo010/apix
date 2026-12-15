package gui

import (
	"sync"

	"github.com/apix/apix/internal/loadtest"
	"github.com/apix/apix/internal/storage"
)

// loadtestProgress carries the latest sample snapshot from a run goroutine
// back to the UI thread.
type loadtestProgress struct {
	mu     sync.Mutex
	report loadtest.Report
	ready  chan struct{}
}

func (p *loadtestProgress) publish(rep loadtest.Report) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.report = rep
	p.mu.Unlock()
	select {
	case p.ready <- struct{}{}:
	default:
	}
}

// ensureLoadTestGroups gives a plan one enabled thread group when an older
// plan only stored the legacy single-group fields.
func ensureLoadTestGroups(p *loadtest.Plan, groupName string) {
	if len(p.ThreadGroups) == 0 {
		g := p.ThreadGroup
		g.Enabled = true
		if g.Name == "" {
			g.Name = groupName
		}
		if g.ID == "" {
			g.ID = storage.NewID()
		}
		if len(g.Steps) == 0 {
			g.Steps = p.Steps
		}
		p.ThreadGroups = []loadtest.ThreadGroup{g}
	}
	for i := range p.ThreadGroups {
		if p.ThreadGroups[i].Name == "" {
			p.ThreadGroups[i].Name = groupName
		}
		if p.ThreadGroups[i].ID == "" {
			p.ThreadGroups[i].ID = storage.NewID()
		}
	}
	if len(p.ThreadGroups) == 1 && len(p.ThreadGroups[0].Steps) == 0 && len(p.Steps) > 0 {
		p.ThreadGroups[0].Steps = p.Steps
	}
	if len(p.ThreadGroups) > 0 {
		p.Steps = p.ThreadGroups[0].Steps
	}
}

// mirrorLoadTestLegacy copies the first thread group back onto the legacy
// plan fields the engine still reads.
func mirrorLoadTestLegacy(p *loadtest.Plan) {
	if p == nil || len(p.ThreadGroups) == 0 {
		return
	}
	g := p.ThreadGroups[0]
	steps := g.Steps
	g.Steps = nil
	p.ThreadGroup = g
	p.Steps = steps
}
