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
	"slices"
	"strings"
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
// Durations are milliseconds. The UI edits whole seconds and multiplies by 1000.
// Ramp, stairs and spike curves are the same integer-second formulas the preview draws.
type ThreadGroup struct {
	ID      string   `json:"id,omitempty"`
	Name    string   `json:"name,omitempty"`
	Enabled bool     `json:"enabled,omitempty"`
	Mode    LoadMode `json:"mode"`
	Steps   []Step   `json:"steps,omitempty"`

	Concurrency int `json:"concurrency"`          // fixed users, and the max users of ramp/stairs
	DurationMs  int `json:"durationMs,omitempty"` // time-based run length; 0 uses Iterations
	Iterations  int `json:"iterations,omitempty"` // per-VU loops when DurationMs == 0
	GraceMs     int `json:"graceMs,omitempty"`    // after DurationMs, wait this long for in-flight requests

	RampStart int `json:"rampStart,omitempty"` // ramp-up starting users; SpikeBase is the legacy alias
	RampUpMs  int `json:"rampUpMs,omitempty"`  // ramp-up length

	StairStart  int `json:"stairStart,omitempty"`  // stairs starting users; SpikeBase is the legacy alias
	StairSteps  int `json:"stairSteps,omitempty"`  // users added each hold (step size, not a step count)
	StairHoldMs int `json:"stairHoldMs,omitempty"` // how long each stair holds

	SpikeBase       int `json:"spikeBase,omitempty"`       // spike minimum users
	SpikePeak       int `json:"spikePeak,omitempty"`       // spike maximum users
	SpikeAtMs       int `json:"spikeAtMs,omitempty"`       // spike ramp-up length
	SpikeDurationMs int `json:"spikeDurationMs,omitempty"` // spike hold length
	SpikeRampDownMs int `json:"spikeRampDownMs,omitempty"` // spike ramp-down length
}

// Plan is a saved load test configuration.
// ThreadGroups is the editable tree. ThreadGroup and Steps mirror the first
// group so older performance_config.json files and callers keep working.
type Plan struct {
	SchemaVersion int           `json:"schemaVersion"`
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	ThreadGroups  []ThreadGroup `json:"threadGroups,omitempty"`
	ThreadGroup   ThreadGroup   `json:"threadGroup"`
	Steps         []Step        `json:"steps"`
	Variables     []model.KV    `json:"variables,omitempty"`
	// Efficient keeps result-table rows to failures and slow requests.
	// Metrics still count every request.
	Efficient bool      `json:"efficient,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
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
			Concurrency:     20,
			DurationMs:      60000,
			Iterations:      1,
			RampUpMs:        2000,
			StairSteps:      3,
			StairHoldMs:     1500,
			SpikeBase:       1,
			SpikePeak:       10,
			SpikeAtMs:       1500,
			SpikeDurationMs: 2000,
			GraceMs:         5000,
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
	out.Steps = cloneSteps(p.Steps)
	out.ThreadGroups = make([]ThreadGroup, len(p.ThreadGroups))
	for i, g := range p.ThreadGroups {
		g.Steps = cloneSteps(g.Steps)
		out.ThreadGroups[i] = g
	}
	out.Variables = append([]model.KV(nil), p.Variables...)
	return out
}

func cloneSteps(steps []Step) []Step {
	out := make([]Step, len(steps))
	for i, s := range steps {
		s.Request = s.Request.Clone()
		s.Extractors = append([]Extractor(nil), s.Extractors...)
		out[i] = s
	}
	return out
}

// withGroups returns a plan whose ThreadGroups are the runnable set.
// A plan that only has the legacy ThreadGroup and Steps becomes one enabled group.
func (p Plan) withGroups() Plan {
	if len(p.ThreadGroups) > 0 {
		return p
	}
	g := p.ThreadGroup
	g.Enabled = true
	if g.Name == "" {
		g.Name = "Thread Group"
	}
	g.Steps = p.Steps
	p.ThreadGroups = []ThreadGroup{g}
	return p
}

// DispatchConcurrency is the number of virtual users a local or distributed run may start.
func (p Plan) DispatchConcurrency() int {
	prepared := p.withGroups()
	n := 0
	for _, g := range prepared.ThreadGroups {
		if g.Enabled {
			n += g.MaxConcurrency()
		}
	}
	if n < 1 {
		return 1
	}
	return n
}

// Validate checks that p has runnable parameters.
func (p Plan) Validate() error {
	prepared := p.withGroups()
	enabled := 0
	for _, tg := range prepared.ThreadGroups {
		if !tg.Enabled {
			continue
		}
		enabled++
		if err := tg.validate(); err != nil {
			return err
		}
	}
	if enabled == 0 {
		return errors.New("load plan requires an enabled thread group")
	}
	return nil
}

func (tg ThreadGroup) validate() error {
	if len(tg.Steps) == 0 {
		return errors.New("load plan requires at least one step")
	}
	for i, s := range tg.Steps {
		if strings.TrimSpace(s.Request.URL) == "" {
			return fmt.Errorf("step %d (%s) has empty URL", i+1, s.Name)
		}
	}
	if tg.Mode != "" && !slices.Contains(LoadModes, tg.Mode) {
		return fmt.Errorf("unsupported load mode %q", tg.Mode)
	}
	if tg.Mode == ModeSpike {
		minUsers := tg.SpikeBase
		if minUsers < 1 {
			minUsers = 1
		}
		if tg.SpikePeak < minUsers {
			return errors.New("spike peak is below the minimum")
		}
	} else if tg.Concurrency <= 0 {
		return errors.New("concurrency must be positive")
	}
	if tg.DurationMs < 0 || int64(tg.DurationMs) > math.MaxInt64/int64(time.Millisecond) {
		return errors.New("durationMs is outside the supported range")
	}
	if tg.Iterations < 0 || (tg.DurationMs == 0 && tg.Iterations == 0) {
		return errors.New("either durationMs or iterations must be positive")
	}
	return nil
}

// MaxConcurrency returns the maximum number of virtual users that tg may run.
func (tg ThreadGroup) MaxConcurrency() int {
	if tg.Mode == ModeSpike {
		if tg.SpikePeak > 0 {
			return tg.SpikePeak
		}
		return max(1, tg.Concurrency)
	}
	return max(1, tg.Concurrency)
}

func (tg ThreadGroup) rampStartUsers() int {
	start := tg.RampStart
	if start <= 0 {
		start = tg.SpikeBase
	}
	if start < 1 {
		return 1
	}
	return start
}

func (tg ThreadGroup) stairStartUsers() int {
	start := tg.StairStart
	if start <= 0 {
		start = tg.SpikeBase
	}
	if start < 1 {
		return 1
	}
	return start
}

// ComputeTargetVUs returns the desired active virtual user count at elapsed.
// Ramp, stairs and spike follow the integer-second scheduler: the preview and
// the runner both call this function.
func ComputeTargetVUs(tg ThreadGroup, elapsed time.Duration) int {
	if elapsed < 0 {
		elapsed = 0
	}
	sec := int(elapsed.Milliseconds() / 1000)
	if sec < 0 {
		sec = 0
	}
	switch tg.Mode {
	case ModeRampUp:
		return rampTarget(tg, sec)
	case ModeStairs:
		return stairsTarget(tg, sec)
	case ModeSpike:
		return spikeTarget(tg, sec)
	default:
		if tg.Concurrency < 1 {
			return 1
		}
		return tg.Concurrency
	}
}

func rampTarget(tg ThreadGroup, sec int) int {
	start := tg.rampStartUsers()
	end := tg.Concurrency
	if end < 1 {
		end = 1
	}
	if end < start {
		end = start
	}
	rampSec := tg.RampUpMs / 1000
	if rampSec <= 0 || sec >= rampSec {
		return end
	}
	add := int(float64(end-start) / float64(rampSec) * float64(sec))
	v := start + add
	if v > end {
		return end
	}
	if v < start {
		return start
	}
	return v
}

func stairsTarget(tg ThreadGroup, sec int) int {
	start := tg.stairStartUsers()
	end := tg.Concurrency
	if end < start {
		end = start
	}
	step := tg.StairSteps
	if step < 1 {
		step = 1
	}
	holdSec := tg.StairHoldMs / 1000
	if holdSec < 1 {
		holdSec = 1
	}
	span := end - start
	totalStairs := max(1, (span+step-1)/step)
	stair := sec / holdSec
	if stair > totalStairs {
		stair = totalStairs
	}
	v := start + stair*step
	if v > end {
		return end
	}
	if v < start {
		return start
	}
	return v
}

type spikePhases struct {
	rampUp int
	hold   int
	down   int
}

// resolveSpikePhases scales spike phase lengths to the whole request duration.
// Phase lengths are whole seconds. When they sum past the total they are compressed.
func resolveSpikePhases(rampUp, hold, rampDown, total int) spikePhases {
	safeTotal := total
	if safeTotal < 1 {
		safeTotal = 1
	}
	weights := []int{max(0, rampUp), max(0, hold), max(0, rampDown)}
	positive := 0
	totalWeight := 0
	for _, w := range weights {
		if w > 0 {
			positive++
			totalWeight += w
		}
	}
	if positive == 0 {
		return spikePhases{down: safeTotal}
	}
	if totalWeight <= safeTotal {
		return spikePhases{weights[0], weights[1], weights[2]}
	}
	seconds := []int{0, 0, 0}
	if safeTotal < positive {
		for i := 0; i < safeTotal; i++ {
			seconds[largestUnassigned(weights, seconds)] = 1
		}
		return spikePhases{seconds[0], seconds[1], seconds[2]}
	}
	remaining := safeTotal
	for i, w := range weights {
		if w > 0 {
			seconds[i] = 1
			remaining--
		}
	}
	if remaining <= 0 {
		return spikePhases{seconds[0], seconds[1], seconds[2]}
	}
	remainders := []int{0, 0, 0}
	assigned := 0
	for i, w := range weights {
		if w <= 0 {
			continue
		}
		scaled := remaining * w
		whole := scaled / totalWeight
		seconds[i] += whole
		assigned += whole
		remainders[i] = scaled % totalWeight
	}
	for assigned < remaining {
		idx := largestRemainder(remainders, weights)
		seconds[idx]++
		remainders[idx] = -1
		assigned++
	}
	return spikePhases{seconds[0], seconds[1], seconds[2]}
}

func largestUnassigned(weights, seconds []int) int {
	selected := 0
	best := math.MinInt
	for i, w := range weights {
		if seconds[i] == 0 && w > best {
			selected = i
			best = w
		}
	}
	return selected
}

func largestRemainder(remainders, weights []int) int {
	selected := 0
	bestRem := math.MinInt
	bestWeight := math.MinInt
	for i, rem := range remainders {
		if weights[i] <= 0 {
			continue
		}
		if rem > bestRem || (rem == bestRem && weights[i] > bestWeight) {
			selected = i
			bestRem = rem
			bestWeight = weights[i]
		}
	}
	return selected
}

func (p spikePhases) target(elapsed, minUsers, maxUsers int) int {
	if maxUsers < minUsers {
		maxUsers = minUsers
	}
	if p.rampUp > 0 && elapsed < p.rampUp {
		progress := float64(elapsed) / float64(p.rampUp)
		return minUsers + int(progress*float64(maxUsers-minUsers))
	}
	if p.hold > 0 && elapsed < p.rampUp+p.hold {
		return maxUsers
	}
	progress := 1.0
	if p.down > 0 {
		progress = float64(elapsed-p.rampUp-p.hold) / float64(p.down)
	}
	v := maxUsers - int(progress*float64(maxUsers-minUsers))
	if v < minUsers {
		return minUsers
	}
	return v
}

func spikeTarget(tg ThreadGroup, sec int) int {
	up := tg.SpikeAtMs / 1000
	hold := tg.SpikeDurationMs / 1000
	down := tg.SpikeRampDownMs / 1000
	total := tg.DurationMs / 1000
	if total < 1 {
		total = up + hold + down
	}
	phases := resolveSpikePhases(up, hold, down, total)
	minUsers := tg.SpikeBase
	if minUsers < 1 {
		minUsers = 1
	}
	maxUsers := tg.SpikePeak
	if maxUsers < 1 {
		maxUsers = max(minUsers, tg.Concurrency)
	}
	return phases.target(sec, minUsers, maxUsers)
}

// PreviewAxisMax is the preview chart's vertical headroom. The curve uses the
// real user count, while the axis is 1.5× that peak so a fixed line sits below the top.
func PreviewAxisMax(users int) int {
	if users < 1 {
		users = 1
	}
	v := int(math.Ceil(float64(users) * 1.5))
	if v <= users {
		return users + 1
	}
	return v
}

// PreviewPhaseSeconds returns the second marks where a ramp, stair or spike changes.
func PreviewPhaseSeconds(tg ThreadGroup) []int {
	total := tg.DurationMs / 1000
	if total < 1 {
		total = 60
	}
	switch tg.Mode {
	case ModeRampUp:
		sec := tg.RampUpMs / 1000
		if sec > 0 && sec < total {
			return []int{sec}
		}
	case ModeStairs:
		hold := tg.StairHoldMs / 1000
		if hold < 1 {
			hold = 1
		}
		var marks []int
		for t := hold; t < total && len(marks) < 12; t += hold {
			marks = append(marks, t)
		}
		return marks
	case ModeSpike:
		phases := resolveSpikePhases(tg.SpikeAtMs/1000, tg.SpikeDurationMs/1000, tg.SpikeRampDownMs/1000, total)
		var marks []int
		at := 0
		for _, sec := range []int{phases.rampUp, phases.hold, phases.down} {
			if sec <= 0 {
				continue
			}
			at += sec
			if at > 0 && at < total {
				marks = append(marks, at)
			}
		}
		return marks
	}
	return nil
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
