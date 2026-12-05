package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"legos-factory/backend/internal/model"
)

func LoadConfig() (*model.Config, error) {
	return loadConfig("./data", env("FACTORY_AUTH_MODE", "dev"))
}

func LoadDesktopConfig() (*model.Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	cfg, err := loadConfig(filepath.Join(home, ".legos-factory"), "dev")
	if err != nil {
		return nil, err
	}
	if _, explicit := os.LookupEnv("FACTORY_HARNESS"); !explicit {
		cfg.Harness = "acp"
	}
	return cfg, nil
}

func loadConfig(dataDir, authMode string) (*model.Config, error) {
	c := &model.Config{
		Addr:              env("FACTORY_ADDR", "127.0.0.1:8080"),
		DataDir:           env("FACTORY_DATA_DIR", dataDir),
		AuthMode:          strings.ToLower(authMode),
		DevUserID:         env("FACTORY_DEV_USER_ID", "usr-dev"),
		DevUserName:       env("FACTORY_DEV_USER_NAME", "Local Developer"),
		OIDCIssuer:        env("FACTORY_OIDC_ISSUER", ""),
		OIDCClientID:      env("FACTORY_OIDC_CLIENT_ID", ""),
		OIDCClientSecret:  env("FACTORY_OIDC_CLIENT_SECRET", ""),
		SessionTTL:        envInt("FACTORY_SESSION_TTL", 60*60*24*7),
		OpenCodeURL:       env("FACTORY_OPENCODE_URL", ""),
		OpenCodeUser:      env("FACTORY_OPENCODE_USER", "opencode"),
		OpenCodePass:      env("FACTORY_OPENCODE_PASSWORD", ""),
		Harness:           strings.ToLower(env("FACTORY_HARNESS", "")),
		ACPCommand:        strings.Fields(env("FACTORY_ACP_COMMAND", "opencode acp")),
		MaxConcurrentRuns: envInt("FACTORY_MAX_CONCURRENT_RUNS", 2),
		SecretKey:         env("FACTORY_SECRET_KEY", ""),
		FrontendOrigin:    env("FACTORY_FRONTEND_ORIGIN", "http://localhost:5173"),
		TypeSafeKey:       env("TYPESAFE_API_KEY", ""),
		TypeSafeModel:     env("TYPESAFE_MODEL", "jev-1.14.0"),
	}
	if c.AuthMode != "dev" && c.AuthMode != "oidc" {
		return nil, fmt.Errorf("FACTORY_AUTH_MODE must be dev or oidc, got %q", c.AuthMode)
	}
	if c.AuthMode == "oidc" && (c.OIDCIssuer == "" || c.OIDCClientID == "") {
		return nil, fmt.Errorf("oidc auth requires FACTORY_OIDC_ISSUER and FACTORY_OIDC_CLIENT_ID")
	}
	if c.Harness != "" && c.Harness != "acp" {
		return nil, fmt.Errorf("FACTORY_HARNESS must be acp or empty, got %q", c.Harness)
	}
	if strings.EqualFold(strings.TrimSpace(c.TypeSafeModel), "jev-latest") {
		return nil, fmt.Errorf("TYPESAFE_MODEL must be a pinned version such as jev-1.14.0, not jev-latest")
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return nil, fmt.Errorf("FACTORY_DATA_DIR: %w", err)
	}
	c.DataDir = abs
	return c, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := os.Getenv(k); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}
