package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"time"
)

// ProviderConfig holds platform-level OAuth application credentials for each
// calendar provider. These are the app credentials registered in the Google
// and Microsoft developer consoles; per-tenant overrides live in the database
// (tenant_oauth_configs) and are resolved at request time.
type ProviderConfig struct {
	GoogleClientID      string
	GoogleClientSecret  string
	OutlookClientID     string
	OutlookClientSecret string
	OAuthRedirectURL    string
}

// Config holds all configuration for the application.
type Config struct {
	// Server
	Port        string
	MetricsPort string

	// Database
	DatabaseURL       string
	DBMaxOpenConns    int
	DBMaxIdleConns    int
	DBConnMaxLifetime time.Duration

	// Redis
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// Cadence
	CadenceServiceAddr string
	CadenceDomain      string
	CadenceTaskList    string

	// Encryption
	MasterKeySeed string

	// Providers contains the platform-level OAuth credentials for each
	// calendar provider. Tenant-specific overrides are stored separately in
	// the database and resolved by auth.ResolveOAuthCredentials.
	Providers ProviderConfig

	// Logging
	LogLevel string

	// Environment
	Environment string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() *Config {
	return &Config{
		Port:                getEnv("PORT", "8080"),
		MetricsPort:         getEnv("METRICS_PORT", "9090"),
		DatabaseURL:         getEnv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/syncal?sslmode=disable"),
		DBMaxOpenConns:      getEnvInt("DB_MAX_OPEN_CONNS", 25),
		DBMaxIdleConns:      getEnvInt("DB_MAX_IDLE_CONNS", 10),
		DBConnMaxLifetime:   getEnvDuration("DB_CONN_MAX_LIFETIME", 5*time.Minute),
		RedisAddr:           getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:       getEnv("REDIS_PASSWORD", ""),
		RedisDB:             getEnvInt("REDIS_DB", 0),
		CadenceServiceAddr:  getEnv("CADENCE_SERVICE_ADDR", "dev-cadence.auenkr.com:7933"),
		CadenceDomain:       getEnv("CADENCE_DOMAIN", "karthik-appointy-com"),
		CadenceTaskList:     getEnv("CADENCE_TASK_LIST", "syncal-task-list"),
		MasterKeySeed: getEnv("MASTER_KEY_SEED", "syncal-production-32-byte-seed!"),
		Providers: ProviderConfig{
			GoogleClientID:      getEnv("GOOGLE_CLIENT_ID", ""),
			GoogleClientSecret:  getEnv("GOOGLE_CLIENT_SECRET", ""),
			OutlookClientID:     getEnv("OUTLOOK_CLIENT_ID", ""),
			OutlookClientSecret: getEnv("OUTLOOK_CLIENT_SECRET", ""),
			OAuthRedirectURL:    getEnv("OAUTH_REDIRECT_URL", "http://localhost:3000/v1/oauth/callback"),
		},
		LogLevel: getEnv("LOG_LEVEL", "info"),
		Environment:         getEnv("ENVIRONMENT", "development"),
	}
}

// Validate checks for critical configuration values.
func (c *Config) Validate() error {
	if c.Port == "" {
		return fmt.Errorf("config: PORT is required")
	}
	if _, err := url.Parse(c.DatabaseURL); err != nil {
		return fmt.Errorf("config: DATABASE_URL is invalid: %w", err)
	}
	if c.RedisAddr == "" {
		return fmt.Errorf("config: REDIS_ADDR is required")
	}
	return nil
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvInt(key string, defaultVal int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return defaultVal
}

func getEnvDuration(key string, defaultVal time.Duration) time.Duration {
	if val := os.Getenv(key); val != "" {
		if d, err := time.ParseDuration(val); err == nil {
			return d
		}
	}
	return defaultVal
}
