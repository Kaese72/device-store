package ingestmodels

type IngestDeviceCapability struct {
	Name          string               `json:"name"`
	ArgumentSpecs []IngestArgumentSpec `json:"argumentSpecs"`
}

type IngestDeviceCapabilityArgs map[string]any
