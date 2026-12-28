package mcp

type TaskTestResultInput struct {
	Passed   int      `json:"passed"`
	Failed   int      `json:"failed"`
	Skipped  int      `json:"skipped"`
	Reruns   int      `json:"reruns,omitempty"`
	Category string   `json:"category,omitempty"`
	Commit   string   `json:"commit,omitempty"`
	Manifest string   `json:"manifest,omitempty"`
	Failures []string `json:"failures,omitempty"`
}

type TaskSubmitRequest struct {
	Title         string   `json:"title"`
	Repo          string   `json:"repo,omitempty"`
	Weight        string   `json:"weight,omitempty"`
	NeedSlots     int      `json:"needSlots,omitempty"`
	NeedMemGB     float64  `json:"needMemGb,omitempty"`
	NeedOS        string   `json:"needOs,omitempty"`
	NeedTools     []string `json:"needTools,omitempty"`
	PreferredHost string   `json:"preferredHost,omitempty"`
	Cmd           string   `json:"cmd,omitempty"`
	Cwd           string   `json:"cwd,omitempty"`
	Priority      int      `json:"priority,omitempty"`
	TTLSec        int      `json:"ttlSec,omitempty"`
	SubmittedBy   string   `json:"submittedBy,omitempty"`
	AutoClaim     bool     `json:"autoClaim,omitempty"`
}

type TaskClaimRequest struct {
	TaskID  string   `json:"taskId,omitempty"`
	AgentID string   `json:"agentId,omitempty"`
	Host    string   `json:"host,omitempty"`
	OS      string   `json:"os,omitempty"`
	Tools   []string `json:"tools,omitempty"`
	Repo    string   `json:"repo,omitempty"`
	TTLSec  int      `json:"ttlSec,omitempty"`
}

type TaskHeartbeatRequest struct {
	TaskID    string `json:"taskId"`
	LeaseID   string `json:"leaseId"`
	AgentID   string `json:"agentId,omitempty"`
	Progress  string `json:"progress,omitempty"`
	JobID     string `json:"jobId,omitempty"`
	ExtendSec int    `json:"extendSec,omitempty"`
}

type TaskCompleteRequest struct {
	TaskID       string               `json:"taskId"`
	LeaseID      string               `json:"leaseId,omitempty"`
	Status       string               `json:"status"`
	ExitCode     *int                 `json:"exitCode,omitempty"`
	Summary      string               `json:"summary,omitempty"`
	TestResult   *TaskTestResultInput `json:"testResult,omitempty"`
	EvidencePath string               `json:"evidencePath,omitempty"`
}
