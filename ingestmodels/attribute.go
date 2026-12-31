package ingestmodels

import "time"

type IngestAttribute struct {
	Name    string    `json:"name"`
	Boolean *bool     `json:"booleanState,omitempty"`
	Numeric *float32  `json:"numericState,omitempty"`
	Text    *string   `json:"stringState,omitempty"`
	Updated time.Time `json:"updated,omitempty"`
}
