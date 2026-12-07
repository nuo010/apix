// Package loadtest implements apix's JMeter-style performance and load testing
// engine, including load profile scheduling, chained extractors, real-time
// metrics aggregation, report export, and distributed Master/Worker execution.
package loadtest

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/apix/apix/internal/model"
	"github.com/apix/apix/internal/storage"
)

// ConfigFile is the persisted filename inside apix's data directory.
const ConfigFile = "performance_config.json"

// LoadMode selects how virtual users (threads) scale over time.
type LoadMode string

const (
	ModeFixed  LoadMode = "fixed"
	ModeRampUp LoadMode = "ramp-up"
	ModeStairs LoadMode = "stairs"
	ModeSpike  LoadMode = "spike"
)

// LoadModes lists all supported thread-group modes in display order.
var LoadModes = []LoadMode{ModeFixed, ModeRampUp, ModeStairs, ModeSpike}

// ExtractorKind selects where a variable value is extracted from a response.
type ExtractorKind string

const (
	ExtractJSON   ExtractorKind = "json"
	ExtractHeader ExtractorKind = "header"
)

// Extractor pulls a value from a step's HTTP response into a per-VU variable
// so subsequent steps in the same iteration can reference {{name}}.
type Extractor struct {
	Name   string        `json:"name"`
	Kind   ExtractorKind `json:"kind"`
	Source string        `json:"source"` // JSON path (e.g. "data.token" or "$.items[0].id") or header name
}

// Step is one HTTP request in a load test scenario with optional think time
// and response extractors.
type Step struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Request     model.Request `json:"request"`
	ThinkTimeMs int           `json:"thinkTimeMs,omitempty"`
	Extractors  []Extractor   `json:"extractors,omitempty"`
}

// ThreadGroup configures how virtual users are scheduled.
type ThreadGroup struct {
	Mode            LoadMode `json:"mode"`
	Concurrency     int      `json:"concurrency"`               // target/max virtual users
	DurationMs      int      `json:"durationMs,omitempty"`      // total duration in ms (0 => use Iterations)
	Iterations      int      `json:"iterations,omitempty"`      // per-VU iteration limit when DurationMs == 0
	RampUpMs        int      `json:"rampUpMs,omitempty"`        // ModeRampUp: time to reach Concurrency
	StairSteps      int      `json:"stairSteps,omitempty"`      // ModeStairs: number of step increments
	StairHoldMs     int      `json:"stairHoldMs,omitempty"`     // ModeStairs: hold duration per step
	SpikeBase       int      `json:"spikeBase,omitempty"`       // ModeSpike: baseline VUs outside spike
	SpikePeak       int      `json:"spikePeak,omitempty"`       // ModeSpike: peak VUs during spike
	SpikeAtMs       int      `json:"spikeAtMs,omitempty"`       // ModeSpike: offset when spike begins
	SpikeDurationMs int      `json:"spikeDurationMs,omitempty"` // ModeSpike: how long the spike lasts
}

// Plan is a saved load test configuration.
type Plan struct {
	SchemaVersion int         `json:"schemaVersion"`
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	ThreadGroup   ThreadGroup `json:"threadGroup"`
	Steps         []Step      `json:"steps"`
	Variables     []model.KV  `json:"variables,omitempty"`
	UpdatedAt     time.Time   `json:"updatedAt,omitempty"`
}

// ConfigDocument is the on-disk wrapper for performance_config.json.
type ConfigDocument struct {
	SchemaVersion int    `json:"schemaVersion"`
	Plans         []Plan `json:"plans"`
}

// DefaultPlan creates a starter load test plan.
func DefaultPlan(name string) Plan {
	req := model.NewRequest(storage.NewID())
	req.Name = "Step 1"
	req.Method = model.MethodGet
	return Plan{
		SchemaVersion: model.SchemaVersion,
		ID:            storage.NewID(),
		Name:          name,
		ThreadGroup: ThreadGroup{
			Mode:            ModeFixed,
			Concurrency:     5,
			DurationMs:      5000,
			RampUpMs:        2000,
			StairSteps:      3,
			StairHoldMs:     1500,
			SpikeBase:       2,
			SpikePeak:       10,
			SpikeAtMs:       1500,
			SpikeDurationMs: 2000,
		},
		Steps: []Step{{
			ID:      storage.NewID(),
			Name:    "Step 1",
			Request: req,
		}},
		UpdatedAt: time.Now().UTC(),
	}
}

// Clone returns a deep copy of p.
func (p Plan) Clone() Plan {
	out := p
	out.Steps = make([]Step, len(p.Steps))
	for i, s := range p.Steps {
		s.Request = s.Request.Clone()
		s.Extractors = append([]Extractor(nil), s.Extractors...)
		out.Steps[i] = s
	}
	out.Variables = append([]model.KV(nil), p.Variables...)
	return out
}

// Validate checks that p has runnable parameters.
func (p Plan) Validate() error {
	if len(p.Steps) == 0 {
		return errors.New("load plan requires at least one step")
	}
	for i, s := range p.Steps {
		if s.Request.URL == "" {
			return fmt.Errorf("step %d (%s) has empty URL", i+1, s.Name)
		}
	}
	if p.ThreadGroup.Concurrency <= 0 && p.ThreadGroup.Mode != ModeSpike {
		return errors.New("concurrency must be positive")
	}
	if p.ThreadGroup.Mode == ModeSpike && p.ThreadGroup.SpikePeak <= 0 && p.ThreadGroup.Concurrency <= 0 {
		return errors.New("spike peak concurrency must be positive")
	}
	if p.ThreadGroup.DurationMs <= 0 && p.ThreadGroup.Iterations <= 0 {
		return errors.New("either durationMs or iterations must be positive")
	}
	return nil
}

// MaxConcurrency returns the maximum number of virtual users that tg may run.
func (tg ThreadGroup) MaxConcurrency() int {
	n := tg.Concurrency
	if tg.Mode == ModeSpike {
		if tg.SpikePeak > n {
			n = tg.SpikePeak
		}
		if tg.SpikeBase > n {
			n = tg.SpikeBase
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

// ComputeTargetVUs returns the desired active virtual user count at elapsed
// time for all 4 JMeter-style load modes.
func ComputeTargetVUs(tg ThreadGroup, elapsed time.Duration) int {
	if elapsed < 0 {
		elapsed = 0
	}
	target := tg.Concurrency
	if target < 1 {
		target = 1
	}
	switch tg.Mode {
	case ModeRampUp:
		if tg.RampUpMs <= 0 {
			return target
		}
		ratio := float64(elapsed.Milliseconds()) / float64(tg.RampUpMs)
		if ratio >= 1 {
			return target
		}
		v := int(math.Ceil(ratio * float64(target)))
		if v < 1 {
			return 1
		}
		return v
	case ModeStairs:
		steps := tg.StairSteps
		if steps <= 1 {
			return target
		}
		hold := tg.StairHoldMs
		if hold <= 0 {
			if tg.DurationMs > 0 {
				hold = tg.DurationMs / steps
			}
			if hold <= 0 {
				hold = 1000
			}
		}
		stage := int(elapsed.Milliseconds())/hold + 1
		if stage > steps {
			stage = steps
		}
		v := int(math.Ceil(float64(stage) / float64(steps) * float64(target)))
		if v < 1 {
			return 1
		}
		if v > target {
			return target
		}
		return v
	case ModeSpike:
		base := tg.SpikeBase
		if base < 1 {
			base = 1
		}
		peak := tg.SpikePeak
		if peak < base {
			peak = target
		}
		if peak < base {
			peak = base
		}
		ms := elapsed.Milliseconds()
		start := int64(tg.SpikeAtMs)
		dur := int64(tg.SpikeDurationMs)
		if dur <= 0 {
			dur = 1000
		}
		if ms >= start && ms < start+dur {
			return peak
		}
		return base
	default: // ModeFixed
		return target
	}
}

// LoadConfig reads performance_config.json from dir. Missing file returns empty slice.
func LoadConfig(dir string) ([]Plan, error) {
	if dir == "" {
		var err error
		dir, err = storage.Dir()
		if err != nil {
			return nil, err
		}
	}
	path := filepath.Join(dir, ConfigFile)
	var doc ConfigDocument
	if err := storage.ReadJSON(path, &doc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return doc.Plans, nil
}

// SaveConfig writes plans atomically to performance_config.json in dir.
func SaveConfig(dir string, plans []Plan) error {
	if dir == "" {
		var err error
		dir, err = storage.Dir()
		if err != nil {
			return err
		}
	}
	doc := ConfigDocument{
		SchemaVersion: model.SchemaVersion,
		Plans:         plans,
	}
	return storage.WriteJSON(filepath.Join(dir, ConfigFile), doc)
}
