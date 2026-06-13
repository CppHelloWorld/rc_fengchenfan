package notification

import "time"

func ledgerKey(provider, deliveryKey string) string {
	return provider + "\x00" + deliveryKey
}

func newLedger(job *Job, now time.Time) *DeliveryLedger {
	return &DeliveryLedger{
		Provider:    job.Provider,
		DeliveryKey: job.DeliveryKey,
		JobID:       job.ID,
		Status:      LedgerPending,
		CreatedAt:   now.UTC(),
		UpdatedAt:   now.UTC(),
	}
}

func cloneLedger(ledger *DeliveryLedger) *DeliveryLedger {
	if ledger == nil {
		return nil
	}
	cp := *ledger
	if ledger.DeliveredAt != nil {
		deliveredAt := *ledger.DeliveredAt
		cp.DeliveredAt = &deliveredAt
	}
	return &cp
}
