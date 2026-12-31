package eventmodels

import "time"

type UpdatedAttribute struct {
	Name    string   `json:"name"`
	Boolean *bool    `json:"booleanState,omitempty"`
	Numeric *float32 `json:"numericState,omitempty"`
	Text    *string  `json:"stringState,omitempty"`
	Updated time.Time `json:"updated,omitempty"`
}

type DeviceAttributeUpdate struct {
	DeviceID   int                `json:"deviceId"`
	Attributes []UpdatedAttribute `json:"attributes"`
}
