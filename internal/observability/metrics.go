package observability

import (
	"strconv"
	"sync"
	"time"
)

type Metrics struct {
	mu sync.RWMutex

	accepted       map[submitLabels]uint64
	delivery       map[deliveryLabels]uint64
	retried        map[outcomeLabels]uint64
	deadLetter     map[outcomeLabels]uint64
	skipped        map[skipLabels]uint64
	circuitBlocked map[string]uint64

	deliveryLatency map[string]durationStats
	jobLag          map[string]durationStats
	rateLimitWait   map[string]durationStats

	inflight     map[string]int64
	circuitState map[string]string
}

type submitLabels struct {
	Provider  string
	EventType string
}

type deliveryLabels struct {
	Provider   string
	Result     string
	ErrorType  string
	StatusCode string
}

type outcomeLabels struct {
	Provider  string
	EventType string
	ErrorType string
}

type skipLabels struct {
	Provider  string
	ErrorType string
}

type durationStats struct {
	Count uint64
	Sum   float64
	Max   float64
}

func NewMetrics() *Metrics {
	return &Metrics{
		accepted:        map[submitLabels]uint64{},
		delivery:        map[deliveryLabels]uint64{},
		retried:         map[outcomeLabels]uint64{},
		deadLetter:      map[outcomeLabels]uint64{},
		skipped:         map[skipLabels]uint64{},
		circuitBlocked:  map[string]uint64{},
		deliveryLatency: map[string]durationStats{},
		jobLag:          map[string]durationStats{},
		rateLimitWait:   map[string]durationStats{},
		inflight:        map[string]int64{},
		circuitState:    map[string]string{},
	}
}

func (m *Metrics) IncAccepted(provider, eventType string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accepted[submitLabels{Provider: provider, EventType: eventType}]++
}

func (m *Metrics) ObserveDelivery(provider string, success bool, statusCode int, errorType string, duration time.Duration) {
	result := "failure"
	if success {
		result = "success"
	}
	status := ""
	if statusCode > 0 {
		status = strconv.Itoa(statusCode)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.delivery[deliveryLabels{Provider: provider, Result: result, ErrorType: errorType, StatusCode: status}]++
	observeDuration(m.deliveryLatency, provider, duration)
}

func (m *Metrics) IncRetried(provider, eventType, errorType string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retried[outcomeLabels{Provider: provider, EventType: eventType, ErrorType: errorType}]++
}

func (m *Metrics) IncDeadLetter(provider, eventType, errorType string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deadLetter[outcomeLabels{Provider: provider, EventType: eventType, ErrorType: errorType}]++
}

func (m *Metrics) IncSkipped(provider, errorType string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.skipped[skipLabels{Provider: provider, ErrorType: errorType}]++
}

func (m *Metrics) IncCircuitBlocked(provider string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.circuitBlocked[provider]++
}

func (m *Metrics) ObserveJobLag(provider string, lag time.Duration) {
	if lag < 0 {
		lag = 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	observeDuration(m.jobLag, provider, lag)
}

func (m *Metrics) ObserveRateLimitWait(provider string, wait time.Duration) {
	if wait <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	observeDuration(m.rateLimitWait, provider, wait)
}

func (m *Metrics) AddInflight(provider string, delta int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inflight[provider] += delta
	if m.inflight[provider] < 0 {
		m.inflight[provider] = 0
	}
}

func (m *Metrics) SetCircuitState(provider, state string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.circuitState[provider] = state
}

func observeDuration(stats map[string]durationStats, provider string, duration time.Duration) {
	seconds := duration.Seconds()
	item := stats[provider]
	item.Count++
	item.Sum += seconds
	if seconds > item.Max {
		item.Max = seconds
	}
	stats[provider] = item
}
