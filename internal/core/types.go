package core

import "encoding/json"

// Grade denotes independent verification quality levels V0 through V4.
type Grade string

const (
	GradeV0 Grade = "V0"
	GradeV1 Grade = "V1"
	GradeV2 Grade = "V2"
	GradeV3 Grade = "V3"
	GradeV4 Grade = "V4"
)

// Disposition denotes publication eligibility computed by verification and policy gates.
type Disposition string

const (
	DispositionReady   Disposition = "ready"
	DispositionDraft   Disposition = "draft"
	DispositionBlocked Disposition = "blocked"
)

// TaskState captures durable task lifecycle states (§18).
type TaskState string

const (
	TaskReceived      TaskState = "received"
	TaskInvestigating TaskState = "investigating"
	TaskWaiting       TaskState = "waiting"
	TaskAuthorized    TaskState = "authorized"
	TaskImplementing  TaskState = "implementing"
	TaskVerifying     TaskState = "verifying"
	TaskPublishing    TaskState = "publishing"
	TaskInReview      TaskState = "in-review"
	TaskBlocked       TaskState = "blocked"
	TaskPaused        TaskState = "paused"
	TaskTerminal      TaskState = "terminal"
)

// ExecutionState captures disposable worker execution states (§18).
type ExecutionState string

const (
	ExecutionQueued     ExecutionState = "queued"
	ExecutionLeased     ExecutionState = "leased"
	ExecutionRunning    ExecutionState = "running"
	ExecutionCollecting ExecutionState = "collecting"
	ExecutionFinished   ExecutionState = "finished"
)

// ExecutionOutcome records the terminal outcome of an execution.
type ExecutionOutcome string

const (
	OutcomeSuccess   ExecutionOutcome = "success"
	OutcomeError     ExecutionOutcome = "error"
	OutcomeLost      ExecutionOutcome = "lost"
	OutcomeTimeout   ExecutionOutcome = "timeout"
	OutcomeCancelled ExecutionOutcome = "cancelled"
)

// GrantValidity reflects the current authorization state of a grant.
type GrantValidity string

const (
	GrantActive    GrantValidity = "active"
	GrantSuspended GrantValidity = "suspended"
	GrantExpired   GrantValidity = "expired"
	GrantRevoked   GrantValidity = "revoked"
)

// Manifest models the portable `.maintainer/maintainer.yaml` declaration.
type Manifest struct {
	APIVersion string       `json:"apiVersion" yaml:"apiVersion"`
	Kind       string       `json:"kind" yaml:"kind"`
	Metadata   Metadata     `json:"metadata" yaml:"metadata"`
	Spec       ManifestSpec `json:"spec" yaml:"spec"`
}

// Metadata contains repository-level manifest metadata.
type Metadata struct {
	Name string `json:"name" yaml:"name"`
}

// ManifestSpec defines runtime mode, intake source, agents, verification, and memory settings.
type ManifestSpec struct {
	Mode         string           `json:"mode" yaml:"mode"`
	Source       string           `json:"source" yaml:"source"`
	Agents       []AgentSpec      `json:"agents" yaml:"agents"`
	Verification VerificationSpec `json:"verification" yaml:"verification"`
	Memory       MemorySpec       `json:"memory" yaml:"memory"`
}

// AgentSpec defines one named maintainer configuration.
type AgentSpec struct {
	Name          string      `json:"name" yaml:"name"`
	Engine        string      `json:"engine" yaml:"engine"`
	Instructions  string      `json:"instructions" yaml:"instructions"`
	WritePaths    []string    `json:"writePaths" yaml:"writePaths"`
	Triggers      []string    `json:"triggers" yaml:"triggers"`
	ScheduleUTC   string      `json:"scheduleUTC,omitempty" yaml:"scheduleUTC,omitempty"`
	Authorization string      `json:"authorization" yaml:"authorization"`
	Checks        []string    `json:"checks" yaml:"checks"`
	Limits        AgentLimits `json:"limits" yaml:"limits"`
}

// AgentLimits specifies positive execution and revision ceilings.
type AgentLimits struct {
	TaskSeconds  int `json:"taskSeconds" yaml:"taskSeconds"`
	MaxAttempts  int `json:"maxAttempts" yaml:"maxAttempts"`
	MaxRevisions int `json:"maxRevisions" yaml:"maxRevisions"`
	MaxParallel  int `json:"maxParallel" yaml:"maxParallel"`
}

// VerificationSpec declares readiness threshold and draft policy.
type VerificationSpec struct {
	ReadyMinimum Grade `json:"readyMinimum" yaml:"readyMinimum"`
	AllowDraft   bool  `json:"allowDraft" yaml:"allowDraft"`
}

// MemorySpec declares scoped observation and skill policy.
type MemorySpec struct {
	Observations string `json:"observations" yaml:"observations"`
	Skills       string `json:"skills" yaml:"skills"`
}

// AdapterMode specifies the bounded adapter execution mode.
type AdapterMode string

const (
	ModeInvestigate AdapterMode = "investigate"
	ModeImplement   AdapterMode = "implement"
	ModeRevise      AdapterMode = "revise"
)

// AdapterRequest matches `contracts/request.schema.json`.
type AdapterRequest struct {
	Version     int           `json:"version"`
	TaskID      string        `json:"taskId"`
	RunID       string        `json:"runId"`
	Base        string        `json:"base"`
	Mode        AdapterMode   `json:"mode"`
	WritePaths  []string      `json:"writePaths"`
	Objective   string        `json:"objective"`
	ContextRefs []string      `json:"contextRefs"`
	Limits      AdapterLimits `json:"limits"`
}

// AdapterLimits constrains a single adapter run.
type AdapterLimits struct {
	RemainingSeconds  int `json:"remainingSeconds"`
	RemainingAttempts int `json:"remainingAttempts"`
	MaxOutputBytes    int `json:"maxOutputBytes"`
}

// AdapterEvent matches `contracts/event.schema.json`.
type AdapterEvent struct {
	Version  int             `json:"version"`
	TaskID   string          `json:"taskId"`
	RunID    string          `json:"runId"`
	Sequence int             `json:"sequence"`
	Type     string          `json:"type"`
	Data     json.RawMessage `json:"data"`
}

// ProgressData is emitted for `type: "progress"`.
type ProgressData struct {
	Message string `json:"message"`
}

// UsageData is emitted for `type: "usage"`. CostMicrosUSD is nil when unknown.
type UsageData struct {
	InputTokens   int    `json:"inputTokens"`
	OutputTokens  int    `json:"outputTokens"`
	CostMicrosUSD *int64 `json:"costMicrosUSD"`
}

// ResultData is emitted for terminal `type: "result"`.
type ResultData struct {
	Outcome string `json:"outcome"`
	Summary string `json:"summary"`
}

// ErrorData is emitted for terminal `type: "error"`.
type ErrorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// BaseWitness classifies witness behavior on pinned base commit B.
type BaseWitness string

const (
	BaseExpectedFailure BaseWitness = "expected-failure"
	BasePass            BaseWitness = "pass"
	BaseInconclusive    BaseWitness = "inconclusive"
	BaseMissing         BaseWitness = "missing"
)

// CandidateWitness classifies witness behavior on candidate tree B+P+T.
type CandidateWitness string

const (
	CandidatePass         CandidateWitness = "pass"
	CandidateFail         CandidateWitness = "fail"
	CandidateInconclusive CandidateWitness = "inconclusive"
	CandidateMissing      CandidateWitness = "missing"
)

// VerificationEvidence matches `contracts/evidence.schema.json`.
type VerificationEvidence struct {
	Version              int              `json:"version"`
	TaskID               string           `json:"taskId"`
	RunID                string           `json:"runId"`
	Base                 string           `json:"base"`
	CandidateTree        string           `json:"candidateTree"`
	EnvironmentRef       string           `json:"environmentRef"`
	WitnessRef           string           `json:"witnessRef"`
	BaseWitness          BaseWitness      `json:"baseWitness"`
	CandidateWitness     CandidateWitness `json:"candidateWitness"`
	ExistingFailures     []string         `json:"existingFailures"`
	NewFailures          []string         `json:"newFailures"`
	SuiteIntact          bool             `json:"suiteIntact"`
	RequiredChecksPassed bool             `json:"requiredChecksPassed"`
	IntegrationPassed    bool             `json:"integrationPassed"`
	Grade                Grade            `json:"grade"`
	Disposition          Disposition      `json:"disposition"`
	Gaps                 []string         `json:"gaps"`
}
