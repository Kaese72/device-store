package ingestmodels

type IngestGroup struct {
	Name             string                  `json:"name" required:"true"`
	AdapterId        int                     `json:"adapterId" readonly:"true"`
	BridgeIdentifier string                  `json:"bridgeIdentifier" required:"true"`
	Capabilities     []IngestGroupCapability `json:"capabilities" required:"false"`
	// DeviceBridgeIdentifiers lists the group's member devices by the bridge
	// identifiers the same adapter uses when ingesting those devices. The
	// device store maps them to its own devices (scoped to the posting
	// adapter) and replaces the group's membership with the result.
	//
	// Membership is informational only: it shows which devices belong to a
	// group, and must never be used to trigger capabilities. A group
	// capability always goes to the adapter as a group trigger.
	DeviceBridgeIdentifiers []string `json:"deviceBridgeIdentifiers" required:"false"`
}
