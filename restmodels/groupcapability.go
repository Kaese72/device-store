package restmodels

import "time"

type GroupCapability struct {
	Name          string         `json:"name"`
	ArgumentSpecs []ArgumentSpec `json:"argumentSpecs"`
	Updated       time.Time      `json:"updated"`
}

type GroupCapabilityArgs map[string]any
