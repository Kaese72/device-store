package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/Kaese72/device-store/internal/logging"
	"github.com/Kaese72/device-store/restmodels"
	"github.com/danielgtaylor/huma/v2"
	"golang.org/x/net/context/ctxhttp"
)

var tracingClient = http.DefaultClient

// adapterAPIPrefix is where every adapter serves its API (sdup-lib's
// adapter.APIPrefix; device-store does not import sdup-lib).
const adapterAPIPrefix = "/service/adapter/v0"

func TriggerDeviceCapability(ctx context.Context, adapterAddress string, bridgeDeviceIdentifier string, capabilityID string, capArg restmodels.DeviceCapabilityArgs) error {
	jsonEncoded, err := json.Marshal(capArg)
	if err != nil {
		return huma.Error400BadRequest(err.Error())
	}

	adapterURL, err := url.Parse(adapterAddress)
	if err != nil {
		return err
	}

	adapterURL.Path = fmt.Sprintf(adapterAPIPrefix+"/devices/%s/capabilities/%s", bridgeDeviceIdentifier, capabilityID)
	logging.Info("Triggering capability", ctx, map[string]interface{}{"capUri": adapterURL.String()})
	resp, err := ctxhttp.Post(ctx, tracingClient, adapterURL.String(), "application/json", bytes.NewBuffer(jsonEncoded))
	if err != nil {
		// FIXME What if there is interesting debug information in the response?
		// We should log it or incorporate it in the response message or something
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		logging.Info("Capability failed to trigger", ctx, map[string]interface{}{"rCode": strconv.Itoa(resp.StatusCode)})
		return huma.Error500InternalServerError(fmt.Sprintf("not HTTP/200, %d", resp.StatusCode))
	}
	// It is the callers responsibility to Close the body reader
	// But there should not be anything of interest here at the moment
	logging.Info("Capability triggered", ctx, map[string]interface{}{"rCode": strconv.Itoa(resp.StatusCode)})
	return nil
}

func TriggerGroupCapability(ctx context.Context, adapterAddress string, groupId string, capabilityId string, capArg restmodels.DeviceCapabilityArgs) error {
	jsonEncoded, err := json.Marshal(capArg)
	if err != nil {
		return huma.Error400BadRequest(err.Error())
	}

	adapterURL, err := url.Parse(adapterAddress)
	if err != nil {
		return err
	}

	adapterURL.Path = fmt.Sprintf(adapterAPIPrefix+"/groups/%s/capabilities/%s", groupId, capabilityId)
	logging.Info("Triggering capability", ctx, map[string]interface{}{"capUri": adapterURL.String()})
	resp, err := ctxhttp.Post(ctx, tracingClient, adapterURL.String(), "application/json", bytes.NewBuffer(jsonEncoded))
	if err != nil {
		// FIXME What if there is interesting debug information in the response?
		// We should log it or incorporate it in the response message or something
		return err
	}
	// It is the callers responsibility to Close the body reader
	// But there should not be anything of interest here at the moment
	defer resp.Body.Close()
	logging.Info("Capability triggered", ctx, map[string]interface{}{"rCode": strconv.Itoa(resp.StatusCode)})
	return nil
}
