package notification

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

type Service struct {
	store       Store
	maxAttempts int
	now         func() time.Time
}

func NewService(store Store, maxAttempts int) *Service {
	if maxAttempts <= 0 {
		maxAttempts = 6
	}
	return &Service{
		store:       store,
		maxAttempts: maxAttempts,
		now:         time.Now,
	}
}

func (s *Service) Submit(ctx context.Context, req SubmitRequest, idempotencyKey string) (SubmitResult, error) {
	req.Provider = strings.TrimSpace(req.Provider)
	req.EventType = strings.TrimSpace(req.EventType)
	req.BusinessKey = strings.TrimSpace(req.BusinessKey)
	idempotencyKey = strings.TrimSpace(idempotencyKey)

	if req.Provider == "" || req.EventType == "" || req.BusinessKey == "" || idempotencyKey == "" {
		return SubmitResult{}, ErrInvalidRequest
	}
	if req.Payload == nil {
		req.Payload = map[string]any{}
	}

	now := s.now().UTC()
	job := &Job{
		ID:             newNotificationID(),
		Provider:       req.Provider,
		EventType:      req.EventType,
		BusinessKey:    req.BusinessKey,
		IdempotencyKey: idempotencyKey,
		DeliveryKey:    DeliveryKeyFor(req.Provider, req.EventType, req.BusinessKey),
		Payload:        req.Payload,
		Status:         StatusPending,
		MaxAttempts:    s.maxAttempts,
		NextAttemptAt:  now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	created, duplicate, err := s.store.CreateJob(ctx, job)
	if err != nil {
		return SubmitResult{}, err
	}
	return SubmitResult{Job: created, Duplicate: duplicate}, nil
}

func (s *Service) Get(ctx context.Context, id string) (*Job, error) {
	return s.store.GetJob(ctx, strings.TrimSpace(id))
}

func (s *Service) Attempts(ctx context.Context, id string) ([]Attempt, error) {
	return s.store.ListAttempts(ctx, strings.TrimSpace(id))
}

func (s *Service) Ledger(ctx context.Context, id string) (*DeliveryLedger, error) {
	job, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.store.GetLedger(ctx, job.Provider, job.DeliveryKey)
}

func (s *Service) Replay(ctx context.Context, id string) (*Job, error) {
	return s.store.ReplayJob(ctx, strings.TrimSpace(id), s.now().UTC())
}

func (s *Service) Stats(ctx context.Context) (Stats, error) {
	return s.store.Stats(ctx, s.now().UTC())
}

func newNotificationID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "ntf_" + hex.EncodeToString([]byte(time.Now().UTC().Format("20060102150405.000000000")))
	}
	return "ntf_" + hex.EncodeToString(b[:])
}
