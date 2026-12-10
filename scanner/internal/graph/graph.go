// Package graph is the graph.json format read by the codeblocks viewer
// (see src/model/types.ts in the repository root).
package graph

type Graph struct {
	Version     int          `json:"version"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Defaults    *Params      `json:"defaults,omitempty"`
	Entrypoints []Entrypoint `json:"entrypoints"`
	Nodes       []*Node      `json:"nodes"`
	Edges       []*Edge      `json:"edges"` // never null: a project without links has []
	Scenarios   []Scenario   `json:"scenarios,omitempty"`
	// Who uses which data models (not data flow: these don't carry traffic).
	Refs []Ref `json:"refs,omitempty"`
}

type Field struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
}

// Ref: a function (or model) that depends on a model.
//
//	reads/writes: accesses these fields; creates: constructs it;
//	uses: takes it as a parameter/variable or queries it; has: a model field of this type.
type Ref struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Kind   string   `json:"kind"`
	Fields []string `json:"fields,omitempty"`
}

type Params struct {
	RpsMultiplier float64 `json:"rpsMultiplier,omitempty"`
	N             float64 `json:"n,omitempty"`
}

type Entrypoint struct {
	Name   string  `json:"name"`
	Target string  `json:"target"`
	Rps    float64 `json:"rps"` // average requests per second
	// What starts it: http, rpc, realtime, ui, schedule, background, queue, cli, custom.
	Kind string `json:"kind,omitempty"`
	// Why the scanner thinks it is an entrypoint ("@Scheduled(fixedRate = 5000)").
	Reason string `json:"reason,omitempty"`
	// How traffic arrives: steady (default), wave (daily cycle), bursts, or
	// interval (a batch every PeriodSec, for scheduled jobs).
	Pattern   string  `json:"pattern,omitempty"`
	PeriodSec float64 `json:"periodSec,omitempty"`
	Peak      float64 `json:"peak,omitempty"` // wave/bursts: the peak as a multiple of the rate
}

type Cost struct {
	Complexity    string  `json:"complexity"`
	Io            string  `json:"io,omitempty"`
	BaseMs        float64 `json:"baseMs,omitempty"`
	UnknownReason string  `json:"unknownReason,omitempty"`
	AssumedMs     float64 `json:"assumedMs,omitempty"`
}

type Node struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Parent      string  `json:"parent,omitempty"`
	Language    string  `json:"language,omitempty"`
	Description string  `json:"description,omitempty"`
	Src         string  `json:"src,omitempty"`
	Cost        *Cost   `json:"cost,omitempty"`
	Concurrency int     `json:"concurrency,omitempty"`
	Fields      []Field `json:"fields,omitempty"`
	// The order of a function's calls and which ones need another's result.
	Steps []Step `json:"steps,omitempty"`
}

// Step: a call to To. After: steps whose result it needs (so it doesn't run if
// they fail). Group: steps started together (they overlap in time).
type Step struct {
	To          string   `json:"to"`
	After       []string `json:"after,omitempty"`
	Group       string   `json:"group,omitempty"`
	Conditional bool     `json:"conditional,omitempty"`
}

type Edge struct {
	From            string `json:"from"`
	To              string `json:"to"`
	Kind            string `json:"kind"`
	Sync            *bool  `json:"sync,omitempty"`
	CallsPerRequest int    `json:"callsPerRequest,omitempty"`
	// Calls per request that grow with the input, e.g. "O(n)" for a call inside a loop.
	CallsComplexity string `json:"callsComplexity,omitempty"`
	TimeoutMs       int    `json:"timeoutMs,omitempty"`
	Retries         int    `json:"retries,omitempty"`
	Fallback        bool   `json:"fallback,omitempty"`
	// A circuit breaker guards the call (Polly, resilience4j, opossum, pybreaker, Hystrix).
	Breaker    bool   `json:"breaker,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	// Alternatives: of the links sharing Alt, only one runs (calls through an
	// interface with several implementations). AltDefault marks the one assumed.
	Alt        string `json:"alt,omitempty"`
	AltDefault bool   `json:"altDefault,omitempty"`
	// The environment this alternative is registered for: "Development",
	// "!Development" (all others), or empty (always / not known).
	AltWhen string `json:"altWhen,omitempty"`
	Note    string `json:"note,omitempty"`
}

type NodeOverride struct {
	Killed  bool    `json:"killed,omitempty"`
	ExtraMs float64 `json:"extraMs,omitempty"`
}

type Scenario struct {
	Name          string                  `json:"name"`
	Description   string                  `json:"description,omitempty"`
	Params        *Params                 `json:"params,omitempty"`
	NodeOverrides map[string]NodeOverride `json:"nodeOverrides,omitempty"`
}
