package restmodels

import "time"

type DeviceCapability struct {
	Name          string         `json:"name"`
	ArgumentSpecs []ArgumentSpec `json:"argumentSpecs"`
	Updated       time.Time      `json:"updated"`
}

type DeviceCapabilityArgs map[string]any
