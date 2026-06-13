package delivery

func providerBatchSize(globalBatchSize int, maxConcurrency int) int {
	if globalBatchSize <= 0 {
		globalBatchSize = 10
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 1
	}
	limit := maxConcurrency * 2
	if limit < 1 {
		limit = 1
	}
	if limit > globalBatchSize {
		return globalBatchSize
	}
	return limit
}
