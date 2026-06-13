package notification

import "strings"

func DeliveryKeyFor(provider, eventType, businessKey string) string {
	return strings.Join([]string{
		strings.TrimSpace(provider),
		strings.TrimSpace(eventType),
		strings.TrimSpace(businessKey),
	}, ":")
}
