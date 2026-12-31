package config

import (
	"context"
	"os"
	"strings"

	"github.com/pkg/errors"

	"github.com/Kaese72/device-store/internal/logging"
	"github.com/spf13/viper"
)

type DatabaseConfig struct {
	Host     string `json:"host" mapstructure:"host" `
	Port     int    `json:"port" mapstructure:"port"`
	User     string `json:"user" mapstructure:"user"`
	Password string `json:"password" mapstructure:"password"`
	Database string `json:"database" mapstructure:"database"`
}

func (conf DatabaseConfig) Validate() error {
	if conf.Host == "" {
		return errors.New("must supply database host")
	}
	return nil
}

type EventConfig struct {
	DeviceUpdatesTopic string `json:"device-updates" mapstructure:"device-updates"`
	ConnectionString   string `json:"connectionString" mapstructure:"connectionString"`
}

func (conf EventConfig) Validate() error {
	if conf.DeviceUpdatesTopic == "" {
		return errors.New("must supply event device updates topic")
	}
	if conf.ConnectionString == "" {
		return errors.New("must supply event connection string")
	}
	return nil
}

type AdapterAttendantConfig struct {
	URL string `json:"url" mapstructure:"url"`
}

func (conf AdapterAttendantConfig) Validate() error {
	if conf.URL == "" {
		return errors.New("must supply adapter base URL")
	}
	return nil
}

type DeviceIngestConfig struct {
	JWTSecret string `json:"jwt-secret" mapstructure:"jwt-secret"`
}

func (conf DeviceIngestConfig) Validate() error {
	if conf.JWTSecret == "" {
		return errors.New("must supply device ingest JWT secret")
	}
	return nil
}

type AuthConfig struct {
	RSAPublicKeyPath string `json:"rsa-public-key-path" mapstructure:"rsa-public-key-path"`
	// InternalURL is the authentication service's internal listener, e.g.
	// http://authentication:8081. When set, API tokens are accepted and
	// looked up there; when empty, only use tokens are.
	InternalURL string `json:"internal-url" mapstructure:"internal-url"`
	// ServiceAccountTokenPath is this pod's projected, audience-bound
	// ServiceAccount token, presented to the authentication service when
	// looking an API token up.
	ServiceAccountTokenPath string `json:"service-account-token-path" mapstructure:"service-account-token-path"`
}

func (conf AuthConfig) Validate() error {
	if conf.RSAPublicKeyPath == "" {
		return errors.New("must supply auth RSA public key path")
	}
	return nil
}

type Config struct {
	Database         DatabaseConfig         `json:"database" mapstructure:"database"`
	AdapterAttendant AdapterAttendantConfig `json:"adapter-attendant" mapstructure:"adapter-attendant"`
	DeviceIngest     DeviceIngestConfig     `json:"device-ingest" mapstructure:"device-ingest"`
	Auth             AuthConfig             `json:"auth" mapstructure:"auth"`
	Event            EventConfig            `json:"event" mapstructure:"event"`
	PublicPort       int                    `json:"public-port" mapstructure:"public-port"`
	InternalPort     int                    `json:"internal-port" mapstructure:"internal-port"`
	IngestPort       int                    `json:"ingest-port" mapstructure:"ingest-port"`
}

func (conf Config) Validate() error {
	if err := conf.Database.Validate(); err != nil {
		return err
	}
	if err := conf.AdapterAttendant.Validate(); err != nil {
		return err
	}
	if err := conf.DeviceIngest.Validate(); err != nil {
		return err
	}
	if err := conf.Auth.Validate(); err != nil {
		return err
	}
	if err := conf.Event.Validate(); err != nil {
		return err
	}
	return nil
}

var Loaded Config

func init() {
	// We have elected to no use AutomaticEnv() because of https://github.com/spf13/viper/issues/584
	// myVip.AutomaticEnv()
	// Set replaces to allow keys like "database.mongodb.connection-string"
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_", "-", "_"))
	// # Database configuration, if left out.
	viper.BindEnv("database.host")
	viper.BindEnv("database.port")
	viper.BindEnv("database.user")
	viper.BindEnv("database.password")
	viper.BindEnv("database.database")
	viper.SetDefault("database.port", 3306)
	viper.SetDefault("database.database", "devicestore")

	// # Device attendant
	viper.BindEnv("adapter-attendant.url")
	viper.SetDefault("adapter-attendant.url", "http://adapter-attendant-internal:8081")

	// # Device ingest auth
	viper.BindEnv("device-ingest.jwt-secret")

	// # Authentication service public key (RS256 use-token verification)
	viper.BindEnv("auth.rsa-public-key-path")
	// API token introspection (optional; see AuthConfig.InternalURL)
	viper.BindEnv("auth.internal-url")
	viper.BindEnv("auth.service-account-token-path")
	viper.SetDefault("auth.service-account-token-path", "/var/run/secrets/tokens/authentication-internal")

	// # Logging
	viper.BindEnv("logging.stdout")
	viper.SetDefault("logging.stdout", true)
	viper.BindEnv("logging.http.url")

	// # Ports
	viper.BindEnv("public-port")
	viper.SetDefault("public-port", 8080)
	viper.BindEnv("internal-port")
	viper.SetDefault("internal-port", 8081)
	viper.BindEnv("ingest-port")
	viper.SetDefault("ingest-port", 8082)

	// Event
	viper.BindEnv("event.device-updates")
	viper.SetDefault("event.device-updates", "deviceUpdates")
	viper.BindEnv("event.connectionstring")

	err := viper.Unmarshal(&Loaded)
	if err != nil {
		logging.Error(err.Error(), context.TODO())
		os.Exit(1)
	}
}
