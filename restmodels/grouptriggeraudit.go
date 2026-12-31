package restmodels

import "time"

type GroupCapabilityTriggerAudit struct {
	ID           int       `json:"id"`
	GroupID      int       `json:"groupId"`
	Name         string    `json:"name"`
	Success      bool      `json:"success"`
	ErrorMessage *string   `json:"errorMessage,omitempty"`
	Timestamp    time.Time `json:"timestamp"`
	Arguments    string    `json:"arguments"`
}
