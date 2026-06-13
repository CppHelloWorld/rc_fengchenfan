package notification

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStoreCreateDuplicateAndDueJobs(t *testing.T) {
	ctx := context.Background()
	store, err := NewFileStore(filepath.Join(t.TempDir(), "notifications.json"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	now := time.Now().UTC()
	job := &Job{
		ID:             "ntf_1",
		Provider:       "crm",
		EventType:      "subscription_paid",
		BusinessKey:    "sub_1",
		IdempotencyKey: "idem_1",
		Payload:        map[string]any{"user_id": "u_1"},
		Status:         StatusPending,
		MaxAttempts:    3,
		NextAttemptAt:  now,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	created, duplicate, err := store.CreateJob(ctx, job)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if duplicate || created.ID != "ntf_1" {
		t.Fatalf("unexpected create result: duplicate=%v job=%#v", duplicate, created)
	}

	duplicateJob := *job
	duplicateJob.ID = "ntf_2"
	created, duplicate, err = store.CreateJob(ctx, &duplicateJob)
	if err != nil {
		t.Fatalf("create duplicate: %v", err)
	}
	if !duplicate || created.ID != "ntf_1" {
		t.Fatalf("expected idempotent existing job, duplicate=%v job=%#v", duplicate, created)
	}

	sameDeliveryJob := *job
	sameDeliveryJob.ID = "ntf_3"
	sameDeliveryJob.IdempotencyKey = "idem_2"
	created, duplicate, err = store.CreateJob(ctx, &sameDeliveryJob)
	if err != nil {
		t.Fatalf("create same delivery key: %v", err)
	}
	if !duplicate || created.ID != "ntf_1" {
		t.Fatalf("expected delivery-key dedupe, duplicate=%v job=%#v", duplicate, created)
	}

	due, err := store.ListDueJobs(ctx, now.Add(time.Second), 10, time.Minute)
	if err != nil {
		t.Fatalf("list due: %v", err)
	}
	if len(due) != 1 || due[0].Status != StatusDelivering {
		t.Fatalf("unexpected due jobs: %#v", due)
	}

	due[0].Status = StatusDelivered
	due[0].Attempts = 1
	due[0].UpdatedAt = now.Add(2 * time.Second)
	deliveredAt := now.Add(2 * time.Second)
	due[0].DeliveredAt = &deliveredAt
	if err := store.SaveAttempt(ctx, due[0], Attempt{JobID: due[0].ID, AttemptNo: 1, Success: true, CreatedAt: deliveredAt}); err != nil {
		t.Fatalf("save attempt: %v", err)
	}

	loaded, err := store.GetJob(ctx, "ntf_1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if loaded.Status != StatusDelivered || loaded.Attempts != 1 {
		t.Fatalf("unexpected loaded job: %#v", loaded)
	}

	ledger, err := store.GetLedger(ctx, loaded.Provider, loaded.DeliveryKey)
	if err != nil {
		t.Fatalf("get ledger: %v", err)
	}
	if ledger.Status != LedgerDelivered || ledger.Attempts != 1 {
		t.Fatalf("unexpected ledger: %#v", ledger)
	}
}

func TestFileStoreListDueJobsByProvider(t *testing.T) {
	ctx := context.Background()
	store, err := NewFileStore(filepath.Join(t.TempDir(), "notifications.json"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	now := time.Now().UTC()

	jobs := []*Job{
		{
			ID:             "ntf_crm",
			Provider:       "crm",
			EventType:      "subscription_paid",
			BusinessKey:    "sub_1",
			IdempotencyKey: "idem_crm",
			Payload:        map[string]any{},
			Status:         StatusPending,
			MaxAttempts:    3,
			NextAttemptAt:  now,
			CreatedAt:      now,
			UpdatedAt:      now,
		},
		{
			ID:             "ntf_ads",
			Provider:       "ads",
			EventType:      "registered",
			BusinessKey:    "user_1",
			IdempotencyKey: "idem_ads",
			Payload:        map[string]any{},
			Status:         StatusPending,
			MaxAttempts:    3,
			NextAttemptAt:  now,
			CreatedAt:      now,
			UpdatedAt:      now,
		},
	}
	for _, job := range jobs {
		if _, _, err := store.CreateJob(ctx, job); err != nil {
			t.Fatalf("create %s: %v", job.ID, err)
		}
	}

	crmJobs, err := store.ListDueJobsByProvider(ctx, "crm", now.Add(time.Second), 10, time.Minute)
	if err != nil {
		t.Fatalf("list crm jobs: %v", err)
	}
	if len(crmJobs) != 1 || crmJobs[0].ID != "ntf_crm" {
		t.Fatalf("unexpected crm jobs: %#v", crmJobs)
	}

	adsJobs, err := store.ListDueJobsByProvider(ctx, "ads", now.Add(time.Second), 10, time.Minute)
	if err != nil {
		t.Fatalf("list ads jobs: %v", err)
	}
	if len(adsJobs) != 1 || adsJobs[0].ID != "ntf_ads" {
		t.Fatalf("unexpected ads jobs: %#v", adsJobs)
	}
}
