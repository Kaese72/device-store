package ingestmodels

type IngestDevice struct {
	BridgeIdentifier string                   `json:"bridge-identifier" required:"true"`
	Attributes       []IngestAttribute        `json:"attributes" required:"false"`
	Capabilities     []IngestDeviceCapability `json:"capabilities" required:"false"`
	// The AdapterId is set from the JWT token and is not expected from the client
	AdapterId int `json:"-"`
	// Deprecated: ignored. Membership is posted on the group as
	// device-bridge-identifiers. Still accepted so adapters built against
	// device-store <= v0.0.63, which always send "group-ids": null, keep
	// ingesting. Remove once every adapter has been rebuilt.
	GroupIds []int `json:"group-ids,omitempty" required:"false" deprecated:"true" doc:"Deprecated and ignored. Post group membership on the group as device-bridge-identifiers."`
}
