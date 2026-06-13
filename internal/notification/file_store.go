package notification

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

type FileStore struct {
	mu    sync.Mutex
	path  string
	state fileState
}

type fileState struct {
	Jobs     map[string]*Job            `json:"jobs"`
	Attempts map[string][]Attempt       `json:"attempts"`
	Ledgers  map[string]*DeliveryLedger `json:"ledgers"`
}

func NewFileStore(path string) (*FileStore, error) {
	if path == "" {
		return nil, errors.New("file store path is required")
	}
	store := &FileStore{path: path}
	if err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *FileStore) load() error {
	s.state = fileState{
		Jobs:     map[string]*Job{},
		Attempts: map[string][]Attempt{},
		Ledgers:  map[string]*DeliveryLedger{},
	}

	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return os.MkdirAll(filepath.Dir(s.path), 0o755)
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, &s.state); err != nil {
		return err
	}
	if s.state.Jobs == nil {
		s.state.Jobs = map[string]*Job{}
	}
	if s.state.Attempts == nil {
		s.state.Attempts = map[string][]Attempt{}
	}
	if s.state.Ledgers == nil {
		s.state.Ledgers = map[string]*DeliveryLedger{}
	}
	for _, job := range s.state.Jobs {
		if job.DeliveryKey == "" {
			job.DeliveryKey = DeliveryKeyFor(job.Provider, job.EventType, job.BusinessKey)
		}
		key := ledgerKey(job.Provider, job.DeliveryKey)
		if _, ok := s.state.Ledgers[key]; !ok {
			s.state.Ledgers[key] = newLedger(job, job.CreatedAt)
		}
	}
	return nil
}

func (s *FileStore) CreateJob(ctx context.Context, job *Job) (*Job, bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if job.DeliveryKey == "" {
		job.DeliveryKey = DeliveryKeyFor(job.Provider, job.EventType, job.BusinessKey)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.state.Jobs {
		if existing.IdempotencyKey == job.IdempotencyKey || existing.DeliveryKey == job.DeliveryKey {
			return cloneJob(existing), true, nil
		}
	}

	s.state.Jobs[job.ID] = cloneJob(job)
	s.state.Ledgers[ledgerKey(job.Provider, job.DeliveryKey)] = newLedger(job, job.CreatedAt)
	if err := s.saveLocked(); err != nil {
		return nil, false, err
	}
	return cloneJob(job), false, nil
}

func (s *FileStore) GetJob(ctx context.Context, id string) (*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.state.Jobs[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneJob(job), nil
}

func (s *FileStore) ListDueJobs(ctx context.Context, now time.Time, limit int, lockFor time.Duration) ([]*Job, error) {
	return s.listDueJobs(ctx, "", now, limit, lockFor)
}

func (s *FileStore) ListDueJobsByProvider(ctx context.Context, provider string, now time.Time, limit int, lockFor time.Duration) ([]*Job, error) {
	return s.listDueJobs(ctx, provider, now, limit, lockFor)
}

func (s *FileStore) listDueJobs(ctx context.Context, provider string, now time.Time, limit int, lockFor time.Duration) ([]*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 10
	}
	if lockFor <= 0 {
		lockFor = time.Minute
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var due []*Job
	for _, job := range s.state.Jobs {
		if provider != "" && job.Provider != provider {
			continue
		}
		if !job.NextAttemptAt.After(now) && isRunnable(job, now) {
			due = append(due, job)
		}
	}
	sort.Slice(due, func(i, j int) bool {
		return due[i].NextAttemptAt.Before(due[j].NextAttemptAt)
	})
	if len(due) > limit {
		due = due[:limit]
	}

	lockedUntil := now.Add(lockFor)
	out := make([]*Job, 0, len(due))
	for _, job := range due {
		job.Status = StatusDelivering
		job.LockedUntil = &lockedUntil
		job.LeaseToken = newLeaseToken()
		job.UpdatedAt = now
		s.markLedgerInFlight(job, now)
		out = append(out, cloneJob(job))
	}
	if len(due) > 0 {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *FileStore) SaveAttempt(ctx context.Context, job *Job, attempt Attempt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, ok := s.state.Jobs[job.ID]
	if !ok {
		return ErrNotFound
	}
	if existing.LeaseToken != "" && job.LeaseToken != existing.LeaseToken {
		return ErrLeaseLost
	}

	attempt.CreatedAt = attempt.CreatedAt.UTC()
	s.state.Attempts[job.ID] = append(s.state.Attempts[job.ID], attempt)

	existing.Status = job.Status
	existing.Attempts = job.Attempts
	existing.NextAttemptAt = job.NextAttemptAt.UTC()
	existing.LockedUntil = nil
	existing.LeaseToken = ""
	existing.LastError = job.LastError
	existing.UpdatedAt = job.UpdatedAt.UTC()
	existing.DeliveredAt = job.DeliveredAt
	s.updateLedgerFromAttempt(existing, attempt)
	return s.saveLocked()
}

func (s *FileStore) ReplayJob(ctx context.Context, id string, now time.Time) (*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.state.Jobs[id]
	if !ok {
		return nil, ErrNotFound
	}
	if job.Status != StatusDeadLetter {
		return nil, ErrDuplicateReplay
	}

	job.Status = StatusPending
	job.Attempts = 0
	job.NextAttemptAt = now.UTC()
	job.LockedUntil = nil
	job.LeaseToken = ""
	job.LastError = ""
	job.DeliveredAt = nil
	job.UpdatedAt = now.UTC()
	s.resetLedger(job, now)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return cloneJob(job), nil
}

func (s *FileStore) ListAttempts(ctx context.Context, jobID string) ([]Attempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.state.Jobs[jobID]; !ok {
		return nil, ErrNotFound
	}
	attempts := s.state.Attempts[jobID]
	out := make([]Attempt, len(attempts))
	copy(out, attempts)
	return out, nil
}

func (s *FileStore) GetLedger(ctx context.Context, provider string, deliveryKey string) (*DeliveryLedger, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	ledger, ok := s.state.Ledgers[ledgerKey(provider, deliveryKey)]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneLedger(ledger), nil
}

func (s *FileStore) Stats(ctx context.Context, now time.Time) (Stats, error) {
	if err := ctx.Err(); err != nil {
		return Stats{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := Stats{ByStatus: map[Status]int{}}
	for _, job := range s.state.Jobs {
		stats.Total++
		stats.ByStatus[job.Status]++
		if job.Status == StatusDeadLetter {
			stats.DeadLetter++
		}
		if !job.NextAttemptAt.After(now) && isRunnable(job, now) {
			stats.DueNow++
		}
	}
	return stats, nil
}

func (s *FileStore) markLedgerInFlight(job *Job, now time.Time) {
	ledger := s.ensureLedger(job, now)
	ledger.Status = LedgerInFlight
	ledger.UpdatedAt = now.UTC()
}

func (s *FileStore) updateLedgerFromAttempt(job *Job, attempt Attempt) {
	ledger := s.ensureLedger(job, job.CreatedAt)
	ledger.Attempts = job.Attempts
	ledger.LastStatusCode = attempt.StatusCode
	ledger.LastError = attempt.Error
	ledger.UpdatedAt = job.UpdatedAt.UTC()

	switch job.Status {
	case StatusDelivered:
		ledger.Status = LedgerDelivered
		ledger.DeliveredAt = job.DeliveredAt
	case StatusAmbiguous:
		ledger.Status = LedgerAmbiguous
	case StatusDeadLetter:
		ledger.Status = LedgerFailed
	default:
		ledger.Status = LedgerPending
	}
}

func (s *FileStore) resetLedger(job *Job, now time.Time) {
	ledger := s.ensureLedger(job, now)
	ledger.Status = LedgerPending
	ledger.Attempts = 0
	ledger.LastStatusCode = 0
	ledger.LastError = ""
	ledger.DeliveredAt = nil
	ledger.UpdatedAt = now.UTC()
}

func (s *FileStore) ensureLedger(job *Job, now time.Time) *DeliveryLedger {
	key := ledgerKey(job.Provider, job.DeliveryKey)
	ledger, ok := s.state.Ledgers[key]
	if !ok {
		ledger = newLedger(job, now)
		s.state.Ledgers[key] = ledger
	}
	return ledger
}

func (s *FileStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
