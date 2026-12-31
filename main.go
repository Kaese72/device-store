package main

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/Kaese72/authentication/usertoken"
	"github.com/Kaese72/device-store/eventmodels"
	"github.com/Kaese72/device-store/internal/adapterattendant"
	"github.com/Kaese72/device-store/internal/config"
	"github.com/Kaese72/device-store/internal/events"
	"github.com/Kaese72/device-store/internal/ingestwebapp"
	"github.com/Kaese72/device-store/internal/logging"
	"github.com/Kaese72/device-store/internal/persistence/mariadb"
	"github.com/Kaese72/device-store/internal/restwebapp"
	"github.com/Kaese72/huemie-lib/health"
	"github.com/Kaese72/huemie-lib/telemetry"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humamux"
	"github.com/danielgtaylor/huma/v2/sse"
	"github.com/gorilla/mux"

	_ "github.com/go-sql-driver/mysql"
)

func main() {
	shutdownTelemetry := telemetry.Setup(context.Background(), "device-store")
	defer shutdownTelemetry(context.Background())

	if err := config.Loaded.Validate(); err != nil {
		logging.Error(err.Error(), context.TODO())
		os.Exit(1)
	}
	// # Viper configuration
	dbPersistence, err := mariadb.NewMariadbPersistence(config.Loaded.Database)
	if err != nil {
		logging.Error(err.Error(), context.Background())
		os.Exit(1)
	}

	// Probes on their own port: /livez never looks at MariaDB (a restart
	// would not bring it back), /readyz does, so the pod leaves its Service
	// while MariaDB is unreachable and returns once it is.
	health.Serve(health.DefaultAddr, map[string]health.Check{"mariadb": dbPersistence.Ping})
	eventsHandler, err := events.NewEventsConsumer(config.Loaded.Event)
	if err != nil {
		logging.Error(err.Error(), context.Background())
		os.Exit(1)
	}
	defer eventsHandler.Close()
	deviceUpdates, err := eventsHandler.DeviceUpdates(context.Background())
	if err != nil {
		logging.Error(err.Error(), context.Background())
		os.Exit(1)
	}

	eventsProducer, err := events.NewEventsProducer(config.Loaded.Event)
	if err != nil {
		logging.Error(err.Error(), context.Background())
		os.Exit(1)
	}
	defer eventsProducer.Close()
	deviceUpdateChan, err := eventsProducer.ProduceDeviceUpdates()
	if err != nil {
		logging.Error(err.Error(), context.Background())
		os.Exit(1)
	}

	adapterTrigger := adapterattendant.NewAdapterTrigger(config.Loaded.AdapterAttendant)
	restWebapp := restwebapp.NewWebApp(dbPersistence, adapterTrigger, deviceUpdates)
	ingestWebapp := ingestwebapp.NewWebApp(dbPersistence, deviceUpdateChan)

	pubKey, err := usertoken.LoadPublicKeyFromFile(config.Loaded.Auth.RSAPublicKeyPath)
	if err != nil {
		logging.Error(err.Error(), context.Background())
		os.Exit(1)
	}

	// Public router (device-store)
	publicRouter := mux.NewRouter()
	// API tokens are accepted (looked up in the authentication service) only
	// when its internal URL is configured; use tokens always are.
	authOptions := []usertoken.MiddlewareOption{usertoken.SkipPrefixes("/service/device-store/openapi", "/service/device-store/docs")}
	if config.Loaded.Auth.InternalURL != "" {
		authOptions = append(authOptions, usertoken.AcceptAPITokens(usertoken.NewIntrospector(config.Loaded.Auth.InternalURL, config.Loaded.Auth.ServiceAccountTokenPath)))
	}
	publicRouter.Use(usertoken.NewMiddleware(pubKey, authOptions...))
	publicHumaConfig := huma.DefaultConfig("device-store", "1.0.0")
	publicHumaConfig.OpenAPIPath = "/service/device-store/openapi"
	publicHumaConfig.DocsPath = "/service/device-store/docs"
	publicAPI := humamux.New(publicRouter, publicHumaConfig)

	huma.Get(publicAPI, "/service/device-store/v0/devices", restWebapp.GetDevices)
	huma.Get(publicAPI, "/service/device-store/v0/devices/{storeDeviceIdentifier:[0-9]+}", restWebapp.GetDevice)
	huma.Delete(publicAPI, "/service/device-store/v0/devices/{storeDeviceIdentifier:[0-9]+}", restWebapp.DeleteDevice)
	huma.Patch(publicAPI, "/service/device-store/v0/devices/{storeDeviceIdentifier:[0-9]+}", restWebapp.PatchDevice)
	huma.Post(publicAPI, "/service/device-store/v0/devices/{storeDeviceIdentifier:[0-9]+}/capabilities/{capabilityId}", restWebapp.TriggerDeviceCapability)

	sse.Register(publicAPI, huma.Operation{
		OperationID: "device_updates",
		Method:      http.MethodGet,
		Path:        "/service/device-store/v0/devices/events",
		Summary:     "Server sent events for devices",
	}, map[string]any{
		"update": eventmodels.DeviceAttributeUpdate{},
	}, restWebapp.StreamDeviceUpdates)

	huma.Get(publicAPI, "/service/device-store/v0/audits/attributes", restWebapp.GetAttributeAudits)
	huma.Get(publicAPI, "/service/device-store/v0/attributes/statistics", restWebapp.GetAttributeStatistics)
	huma.Get(publicAPI, "/service/device-store/v0/devices/{storeDeviceIdentifier:[0-9]+}/capability-trigger-audits", restWebapp.GetDeviceCapabilityTriggerAudits)

	huma.Get(publicAPI, "/service/device-store/v0/groups", restWebapp.GetGroups)
	huma.Get(publicAPI, "/service/device-store/v0/groups/search", restWebapp.SearchGroups)
	huma.Get(publicAPI, "/service/device-store/v0/groups/{storeGroupIdentifier:[0-9]+}", restWebapp.GetGroup)
	huma.Delete(publicAPI, "/service/device-store/v0/groups/{storeGroupIdentifier:[0-9]+}", restWebapp.DeleteGroup)
	huma.Post(publicAPI, "/service/device-store/v0/groups/{storeGroupIdentifier:[0-9]+}/capabilities/{capabilityId}", restWebapp.TriggerGroupCapability)
	huma.Get(publicAPI, "/service/device-store/v0/groups/{storeGroupIdentifier:[0-9]+}/capability-trigger-audits", restWebapp.GetGroupCapabilityTriggerAudits)

	// Ingest router (device-store-ingest) — adapters reporting their devices
	// and groups, authenticated with the adapter token adapter-attendant
	// issues. Its own port, never routed through the ingress.
	ingestRouter := mux.NewRouter()
	ingestRouter.Use(ingestwebapp.DeviceIngestJWTMiddleware(config.Loaded.DeviceIngest.JWTSecret))
	ingestHumaConfig := huma.DefaultConfig("device-store-ingest", "1.0.0")
	ingestHumaConfig.OpenAPIPath = "/service/device-store-ingest/openapi"
	ingestHumaConfig.DocsPath = ""
	ingestAPI := humamux.New(ingestRouter, ingestHumaConfig)

	huma.Post(ingestAPI, "/service/device-store-ingest/v0/devices", ingestWebapp.PostDevice)
	huma.Post(ingestAPI, "/service/device-store-ingest/v0/groups", ingestWebapp.PostGroup)

	// Internal router (device-store-internal) — no auth, restrict via NetworkPolicy
	internalRouter := mux.NewRouter()
	internalHumaConfig := huma.DefaultConfig("device-store-internal", "1.0.0")
	internalHumaConfig.OpenAPIPath = "/service/device-store-internal/openapi"
	internalHumaConfig.DocsPath = ""
	internalAPI := humamux.New(internalRouter, internalHumaConfig)

	huma.Get(internalAPI, "/service/device-store-internal/v0/devices/{storeDeviceIdentifier:[0-9]+}", restWebapp.GetDevice)
	huma.Post(internalAPI, "/service/device-store-internal/v0/devices/{storeDeviceIdentifier:[0-9]+}/capabilities/{capabilityId}", restWebapp.TriggerDeviceCapability)
	huma.Post(internalAPI, "/service/device-store-internal/v0/groups/{storeGroupIdentifier:[0-9]+}/capabilities/{capabilityId}", restWebapp.TriggerGroupCapability)

	go func() {
		if err := http.ListenAndServe(fmt.Sprintf(":%d", config.Loaded.IngestPort), telemetry.Router(ingestRouter)); err != nil {
			logging.Error(err.Error(), context.TODO())
			os.Exit(1)
		}
	}()

	go func() {
		if err := http.ListenAndServe(fmt.Sprintf(":%d", config.Loaded.InternalPort), telemetry.Router(internalRouter)); err != nil {
			logging.Error(err.Error(), context.TODO())
			os.Exit(1)
		}
	}()

	if err := http.ListenAndServe(fmt.Sprintf(":%d", config.Loaded.PublicPort), telemetry.Router(publicRouter)); err != nil {
		logging.Error(err.Error(), context.TODO())
	}
}
