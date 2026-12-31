package restmodels

import "time"

type Device struct {
	ID               int                `json:"id"`
	Name             string             `json:"name"`
	BridgeIdentifier string             `json:"bridgeIdentifier"`
	AdapterId        int                `json:"adapterId"`
	Updated          time.Time          `json:"updated"`
	Attributes       []Attribute        `json:"attributes"`
	Capabilities     []DeviceCapability `json:"capabilities"`
	GroupIds         []int              `json:"groupIds"`
}
