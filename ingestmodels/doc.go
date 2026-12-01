// Package ingestmodels holds the request bodies adapters post to the device
// store's ingest API (/device-ingest/v0/devices and /device-ingest/v0/groups).
//
// It is imported by other modules: sdup-lib (adapter/interface.go pushes the
// updates) and every sdup-converter-* adapter (sdup-converter-hue,
// sdup-converter-dirigera), which build these structs. After changing a model
// here, tag a device-store release and bump github.com/Kaese72/device-store in
// each adapter's go.mod.
//
// Removing or renaming a JSON field is a breaking change for adapters that are
// already deployed: huma rejects unknown fields, so an adapter built against
// the old model gets a 422 on every post. Keep the old field as deprecated and
// ignored (see IngestDevice.GroupIds and IngestGroup.DeviceIds) until every
// adapter has been rebuilt.
package ingestmodels
