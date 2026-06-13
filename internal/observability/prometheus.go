package observability

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

func (m *Metrics) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		m.writePrometheus(w)
	})
}

func (m *Metrics) writePrometheus(w http.ResponseWriter) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	_, _ = fmt.Fprintln(w, "# HELP notification_accepted_total Notifications accepted by the API.")
	_, _ = fmt.Fprintln(w, "# TYPE notification_accepted_total counter")
	for _, key := range sortedSubmitKeys(m.accepted) {
		_, _ = fmt.Fprintf(w, "notification_accepted_total{provider=%q,event_type=%q} %d\n", label(key.Provider), label(key.EventType), m.accepted[key])
	}

	_, _ = fmt.Fprintln(w, "# HELP notification_delivery_attempt_total Delivery attempts by provider, result, status code and error type.")
	_, _ = fmt.Fprintln(w, "# TYPE notification_delivery_attempt_total counter")
	for _, key := range sortedDeliveryKeys(m.delivery) {
		_, _ = fmt.Fprintf(w, "notification_delivery_attempt_total{provider=%q,result=%q,status_code=%q,error_type=%q} %d\n",
			label(key.Provider), label(key.Result), label(key.StatusCode), label(key.ErrorType), m.delivery[key])
	}

	writeOutcomeCounter(w, "notification_retry_scheduled_total", "Retry decisions scheduled by provider and event type.", m.retried)
	writeOutcomeCounter(w, "notification_dead_letter_total", "Notifications moved to dead letter by provider and event type.", m.deadLetter)

	_, _ = fmt.Fprintln(w, "# HELP notification_delivery_skipped_total Delivery attempts skipped before HTTP call.")
	_, _ = fmt.Fprintln(w, "# TYPE notification_delivery_skipped_total counter")
	for _, key := range sortedSkipKeys(m.skipped) {
		_, _ = fmt.Fprintf(w, "notification_delivery_skipped_total{provider=%q,error_type=%q} %d\n", label(key.Provider), label(key.ErrorType), m.skipped[key])
	}

	_, _ = fmt.Fprintln(w, "# HELP notification_provider_circuit_blocked_total Deliveries blocked by open circuit.")
	_, _ = fmt.Fprintln(w, "# TYPE notification_provider_circuit_blocked_total counter")
	for _, provider := range sortedStringKeys(m.circuitBlocked) {
		_, _ = fmt.Fprintf(w, "notification_provider_circuit_blocked_total{provider=%q} %d\n", label(provider), m.circuitBlocked[provider])
	}

	writeDurationStats(w, "notification_delivery_latency_seconds", "HTTP delivery latency by provider.", m.deliveryLatency)
	writeDurationStats(w, "notification_job_lag_seconds", "Time between scheduled attempt and actual processing.", m.jobLag)
	writeDurationStats(w, "notification_rate_limit_wait_seconds", "Time spent waiting for provider rate limiter.", m.rateLimitWait)

	_, _ = fmt.Fprintln(w, "# HELP notification_worker_inflight_jobs In-flight delivery jobs by provider.")
	_, _ = fmt.Fprintln(w, "# TYPE notification_worker_inflight_jobs gauge")
	for _, provider := range sortedStringKeys(m.inflight) {
		_, _ = fmt.Fprintf(w, "notification_worker_inflight_jobs{provider=%q} %d\n", label(provider), m.inflight[provider])
	}

	_, _ = fmt.Fprintln(w, "# HELP notification_provider_circuit_state Circuit breaker state, exposed as one-hot gauges.")
	_, _ = fmt.Fprintln(w, "# TYPE notification_provider_circuit_state gauge")
	for _, provider := range sortedStringKeys(m.circuitState) {
		current := m.circuitState[provider]
		for _, state := range []string{"closed", "open", "half_open"} {
			value := 0
			if current == state {
				value = 1
			}
			_, _ = fmt.Fprintf(w, "notification_provider_circuit_state{provider=%q,state=%q} %d\n", label(provider), state, value)
		}
	}
}

func writeOutcomeCounter(w http.ResponseWriter, name, help string, values map[outcomeLabels]uint64) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n", name, help)
	_, _ = fmt.Fprintf(w, "# TYPE %s counter\n", name)
	for _, key := range sortedOutcomeKeys(values) {
		_, _ = fmt.Fprintf(w, "%s{provider=%q,event_type=%q,error_type=%q} %d\n",
			name, label(key.Provider), label(key.EventType), label(key.ErrorType), values[key])
	}
}

func writeDurationStats(w http.ResponseWriter, name, help string, values map[string]durationStats) {
	_, _ = fmt.Fprintf(w, "# HELP %s %s\n", name, help)
	_, _ = fmt.Fprintf(w, "# TYPE %s summary\n", name)
	for _, provider := range sortedStringKeys(values) {
		stats := values[provider]
		_, _ = fmt.Fprintf(w, "%s_count{provider=%q} %d\n", name, label(provider), stats.Count)
		_, _ = fmt.Fprintf(w, "%s_sum{provider=%q} %.6f\n", name, label(provider), stats.Sum)
		_, _ = fmt.Fprintf(w, "%s_max{provider=%q} %.6f\n", name, label(provider), stats.Max)
	}
}

func label(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "\n", "\\n")
	value = strings.ReplaceAll(value, "\"", "\\\"")
	return value
}

func sortedSubmitKeys(values map[submitLabels]uint64) []submitLabels {
	keys := make([]submitLabels, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Provider == keys[j].Provider {
			return keys[i].EventType < keys[j].EventType
		}
		return keys[i].Provider < keys[j].Provider
	})
	return keys
}

func sortedDeliveryKeys(values map[deliveryLabels]uint64) []deliveryLabels {
	keys := make([]deliveryLabels, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left := keys[i].Provider + keys[i].Result + keys[i].StatusCode + keys[i].ErrorType
		right := keys[j].Provider + keys[j].Result + keys[j].StatusCode + keys[j].ErrorType
		return left < right
	})
	return keys
}

func sortedOutcomeKeys(values map[outcomeLabels]uint64) []outcomeLabels {
	keys := make([]outcomeLabels, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left := keys[i].Provider + keys[i].EventType + keys[i].ErrorType
		right := keys[j].Provider + keys[j].EventType + keys[j].ErrorType
		return left < right
	})
	return keys
}

func sortedSkipKeys(values map[skipLabels]uint64) []skipLabels {
	keys := make([]skipLabels, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left := keys[i].Provider + keys[i].ErrorType
		right := keys[j].Provider + keys[j].ErrorType
		return left < right
	})
	return keys
}

func sortedStringKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
