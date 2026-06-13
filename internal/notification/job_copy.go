package notification

import "encoding/json"

func cloneJob(job *Job) *Job {
	if job == nil {
		return nil
	}
	cp := *job
	if job.LockedUntil != nil {
		v := *job.LockedUntil
		cp.LockedUntil = &v
	}
	if job.DeliveredAt != nil {
		v := *job.DeliveredAt
		cp.DeliveredAt = &v
	}
	cp.Payload = clonePayload(job.Payload)
	return &cp
}

func clonePayload(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	data, err := json.Marshal(in)
	if err != nil {
		out := make(map[string]any, len(in))
		for k, v := range in {
			out[k] = v
		}
		return out
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return map[string]any{}
	}
	return out
}
