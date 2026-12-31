package ingestmodels

type IngestGroupCapability struct {
	Name          string               `json:"name"`
	ArgumentSpecs []IngestArgumentSpec `json:"argumentSpecs"`
}

type IngestGroupCapabilityArgs map[string]any
