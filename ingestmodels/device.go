package ingestmodels

type IngestDevice struct {
	BridgeIdentifier string                   `json:"bridgeIdentifier" required:"true"`
	Attributes       []IngestAttribute        `json:"attributes" required:"false"`
	Capabilities     []IngestDeviceCapability `json:"capabilities" required:"false"`
	// The AdapterId is set from the JWT token and is not expected from the client
	AdapterId int `json:"-"`
}
