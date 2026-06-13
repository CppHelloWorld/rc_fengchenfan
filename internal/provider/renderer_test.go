package provider

import (
	"strings"
	"testing"
	"time"

	"github.com/CppHelloWorld/rc_fengchenfan/internal/notification"
)

func TestRenderProviderRequest(t *testing.T) {
	job := &notification.Job{
		ID:             "ntf_test",
		Provider:       "crm",
		EventType:      "subscription_paid",
		BusinessKey:    "sub_1",
		IdempotencyKey: "idem_1",
		DeliveryKey:    "crm:subscription_paid:sub_1",
		Payload: map[string]any{
			"user_id": "u_1",
			"amount":  99,
		},
		CreatedAt: time.Now(),
	}
	cfg := Config{
		Name:         "crm",
		Method:       "POST",
		URL:          "https://example.com/{{ .Job.Provider }}/events",
		Headers:      map[string]string{"X-Notification-ID": "{{ .Job.ID }}"},
		BodyTemplate: "{\"event\":\"{{ .Job.EventType }}\",\"payload\":{{ toJSON .Job.Payload }}}",
		Idempotency: IdempotencyConfig{
			Enabled: true,
			Header:  "X-Idempotency-Key",
		},
	}

	rendered, err := Render(cfg, job)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if rendered.URL != "https://example.com/crm/events" {
		t.Fatalf("unexpected url: %s", rendered.URL)
	}
	if rendered.Headers["X-Notification-ID"] != "ntf_test" {
		t.Fatalf("unexpected header: %#v", rendered.Headers)
	}
	if rendered.Headers["X-Idempotency-Key"] != job.DeliveryKey {
		t.Fatalf("expected delivery key idempotency header, got %#v", rendered.Headers)
	}
	body := string(rendered.Body)
	if !strings.Contains(body, `"event":"subscription_paid"`) || !strings.Contains(body, `"user_id":"u_1"`) {
		t.Fatalf("unexpected body: %s", body)
	}
}
