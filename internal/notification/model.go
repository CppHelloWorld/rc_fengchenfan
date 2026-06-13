package notification

import (
	"context"
	"errors"
	"time"
)

type Status string

const (
	StatusPending    Status = "pending"
	StatusDelivering Status = "delivering"
	StatusRetrying   Status = "retrying"
	StatusAmbiguous  Status = "ambiguous"
	StatusDelivered  Status = "delivered"
	StatusDeadLetter Status = "dead_letter"
)

var (
	ErrNotFound        = errors.New("notification not found")
	ErrInvalidRequest  = errors.New("invalid notification request")
	ErrInvalidState    = errors.New("invalid notification state")
	ErrDuplicateReplay = errors.New("only dead letter jobs can be replayed")
	ErrLeaseLost       = errors.New("notification lease was lost")
)

type SubmitRequest struct {
	Provider    string         `json:"provider"`
	EventType   string         `json:"event_type"`
	BusinessKey string         `json:"business_key"`
	Payload     map[string]any `json:"payload"`
}

type SubmitResult struct {
	Job       *Job
	Duplicate bool
}

type Job struct {
	ID             string         `json:"id"`
	Provider       string         `json:"provider"`
	EventType      string         `json:"event_type"`
	BusinessKey    string         `json:"business_key"`
	IdempotencyKey string         `json:"idempotency_key"`
	DeliveryKey    string         `json:"delivery_key"`
	Payload        map[string]any `json:"payload"`
	Status         Status         `json:"status"`
	Attempts       int            `json:"attempts"`
	MaxAttempts    int            `json:"max_attempts"`
	NextAttemptAt  time.Time      `json:"next_attempt_at"`
	LockedUntil    *time.Time     `json:"locked_until,omitempty"`
	LeaseToken     string         `json:"lease_token,omitempty"`
	LastError      string         `json:"last_error,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeliveredAt    *time.Time     `json:"delivered_at,omitempty"`
}

type Attempt struct {
	JobID          string    `json:"job_id"`
	AttemptNo      int       `json:"attempt_no"`
	Skipped        bool      `json:"skipped,omitempty"`
	Success        bool      `json:"success"`
	Ambiguous      bool      `json:"ambiguous,omitempty"`
	StatusCode     int       `json:"status_code,omitempty"`
	ErrorType      string    `json:"error_type,omitempty"`
	Error          string    `json:"error,omitempty"`
	DurationMillis int64     `json:"duration_ms"`
	CreatedAt      time.Time `json:"created_at"`
}

type Stats struct {
	Total      int            `json:"total"`
	ByStatus   map[Status]int `json:"by_status"`
	DueNow     int            `json:"due_now"`
	DeadLetter int            `json:"dead_letter"`
}

type DeliveryLedgerStatus string

const (
	LedgerPending   DeliveryLedgerStatus = "pending"
	LedgerInFlight  DeliveryLedgerStatus = "in_flight"
	LedgerDelivered DeliveryLedgerStatus = "delivered"
	LedgerAmbiguous DeliveryLedgerStatus = "ambiguous"
	LedgerFailed    DeliveryLedgerStatus = "failed"
)

type DeliveryLedger struct {
	Provider       string               `json:"provider"`
	DeliveryKey    string               `json:"delivery_key"`
	JobID          string               `json:"job_id"`
	Status         DeliveryLedgerStatus `json:"status"`
	Attempts       int                  `json:"attempts"`
	LastStatusCode int                  `json:"last_status_code,omitempty"`
	LastError      string               `json:"last_error,omitempty"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
	DeliveredAt    *time.Time           `json:"delivered_at,omitempty"`
}

type Store interface {
	CreateJob(ctx context.Context, job *Job) (*Job, bool, error)
	GetJob(ctx context.Context, id string) (*Job, error)
	ListDueJobs(ctx context.Context, now time.Time, limit int, lockFor time.Duration) ([]*Job, error)
	ListDueJobsByProvider(ctx context.Context, provider string, now time.Time, limit int, lockFor time.Duration) ([]*Job, error)
	SaveAttempt(ctx context.Context, job *Job, attempt Attempt) error
	ReplayJob(ctx context.Context, id string, now time.Time) (*Job, error)
	ListAttempts(ctx context.Context, jobID string) ([]Attempt, error)
	GetLedger(ctx context.Context, provider string, deliveryKey string) (*DeliveryLedger, error)
	Stats(ctx context.Context, now time.Time) (Stats, error)
}
