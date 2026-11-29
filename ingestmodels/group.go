package ingestmodels

type IngestGroup struct {
	Name             string                  `json:"name" required:"true"`
	AdapterId        int                     `json:"adapter-id" readonly:"true"`
	BridgeIdentifier string                  `json:"bridge-identifier" required:"true"`
	Capabilities     []IngestGroupCapability `json:"capabilities" required:"false"`
	// DeviceBridgeIdentifiers lists the group's member devices by the bridge
	// identifiers the same adapter uses when ingesting those devices. The
	// device store maps them to its own devices (scoped to the posting
	// adapter) and replaces the group's membership with the result.
	//
	// Membership is informational only: it shows which devices belong to a
	// group, and must never be used to trigger capabilities. A group
	// capability always goes to the adapter as a group trigger.
	DeviceBridgeIdentifiers []string `json:"device-bridge-identifiers" required:"false"`
	// Deprecated: ignored, replaced by DeviceBridgeIdentifiers. Still accepted
	// so adapters built against device-store <= v0.0.63, which always send
	// "device-ids": null, keep ingesting. Remove once every adapter has been
	// rebuilt.
	DeviceIds []int `json:"device-ids,omitempty" required:"false" deprecated:"true" doc:"Deprecated and ignored. Use device-bridge-identifiers."`
}
