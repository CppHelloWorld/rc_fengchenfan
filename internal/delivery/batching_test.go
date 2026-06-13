package delivery

import "testing"

func TestProviderBatchSize(t *testing.T) {
	if got := providerBatchSize(100, 3); got != 6 {
		t.Fatalf("expected twice max concurrency, got %d", got)
	}
	if got := providerBatchSize(4, 10); got != 4 {
		t.Fatalf("expected global batch cap, got %d", got)
	}
	if got := providerBatchSize(0, 0); got != 2 {
		t.Fatalf("expected default max concurrency cap, got %d", got)
	}
}
