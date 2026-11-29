package ingestwebapp

import (
	"context"
	"fmt"
	"net/http"

	"github.com/Kaese72/device-store/eventmodels"
	"github.com/Kaese72/device-store/ingestmodels"
	"github.com/Kaese72/device-store/internal/logging"
	"github.com/Kaese72/device-store/internal/persistence"
	"github.com/danielgtaylor/huma/v2"
)

type webApp struct {
	persistence       persistence.IngestPersistenceDB
	deviceUpdatesChan chan eventmodels.DeviceAttributeUpdate
}

func NewWebApp(persistence persistence.IngestPersistenceDB, deviceUpdatesChan chan eventmodels.DeviceAttributeUpdate) webApp {
	return webApp{
		persistence:       persistence,
		deviceUpdatesChan: deviceUpdatesChan,
	}
}

func (app webApp) PostDevice(ctx context.Context, input *struct {
	Body ingestmodels.IngestDevice `body:""`
}) (*struct{}, error) {
	device := input.Body
	device.AdapterId = ctx.Value(adapterIDContextKey{}).(int)
	deviceId, updates, err := app.persistence.PostDevice(ctx, device)
	if err != nil {
		return nil, err
	}
	if len(updates) != 0 {
		deviceUpdateEvent := eventmodels.DeviceAttributeUpdate{
			DeviceID:   deviceId,
			Attributes: []eventmodels.UpdatedAttribute{},
		}
		for _, update := range updates {
			deviceUpdateEvent.Attributes = append(deviceUpdateEvent.Attributes, eventmodels.UpdatedAttribute{
				Name:    update.Name,
				Boolean: update.Boolean,
				Text:    update.Text,
				Numeric: update.Numeric,
				Updated: update.Updated,
			})
		}
		app.deviceUpdatesChan <- deviceUpdateEvent
	}
	return &struct{}{}, nil
}

func (app webApp) PostGroup(ctx context.Context, input *struct {
	Body ingestmodels.IngestGroup `body:""`
}) (*struct{}, error) {
	group := input.Body
	group.AdapterId = ctx.Value(adapterIDContextKey{}).(int)
	unmapped, err := app.persistence.PostGroup(ctx, group)
	if err != nil {
		return nil, err
	}
	if len(unmapped) != 0 {
		// The group and every mappable membership have already been
		// committed. 424 tells the adapter that the membership depends on
		// devices the store does not know yet (typically not ingested yet).
		logging.Warn("Group posted with device bridge identifiers that could not be mapped", ctx, map[string]interface{}{
			"adapter-id":                  group.AdapterId,
			"group-bridge-identifier":     group.BridgeIdentifier,
			"unmapped-bridge-identifiers": unmapped,
		})
		details := make([]error, 0, len(unmapped))
		for _, bridgeIdentifier := range unmapped {
			details = append(details, &huma.ErrorDetail{
				Message:  "no device with this bridge identifier exists for this adapter",
				Location: "body.device-bridge-identifiers",
				Value:    bridgeIdentifier,
			})
		}
		return nil, huma.NewError(http.StatusFailedDependency, fmt.Sprintf("group %q updated, but %d device bridge identifier(s) could not be mapped", group.BridgeIdentifier, len(unmapped)), details...)
	}
	return &struct{}{}, nil
}
