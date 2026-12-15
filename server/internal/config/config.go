package config

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

const (
	DefaultPlatformName = "AI自动化开发平台"
	BuildVersion        = "1.0.0-v1"
)

type Config struct {
	Server     ServerConfig     `yaml:"server"`
	Database   DatabaseConfig   `yaml:"database"`
	ClickHouse ClickHouseConfig `yaml:"clickhouse"`
	Auth       AuthConfig       `yaml:"auth"`
	Upload     UploadConfig     `yaml:"upload"`
	OAuth      OAuthConfig      `yaml:"oauth"`
}

type ServerConfig struct {
	Addr         string `yaml:"addr"`
	PlatformName string `yaml:"platform_name"`
	WebDistDir   string `yaml:"web_dist_dir"`
	AgentBinDir  string `yaml:"agent_bin_dir"`
	Mode         string `yaml:"mode"` // debug | release
	SeedDemo     bool   `yaml:"seed_demo"`
}

type DatabaseConfig struct {
	Driver string `yaml:"driver"` // sqlite | postgres | mysql
	DSN    string `yaml:"dsn"`
}

type ClickHouseConfig struct {
	Enabled   bool   `yaml:"enabled"`
	DSN       string `yaml:"dsn"`
	TTLMonths int    `yaml:"ttl_months"`
}

type AuthConfig struct {
	JWTSecret       string `yaml:"jwt_secret"`
	TokenExpireHrs  int    `yaml:"token_expire_hours"`
	RegisterEnabled bool   `yaml:"register_enabled"`
	CookieSecure    bool   `yaml:"cookie_secure"`
}

type UploadConfig struct {
	Dir        string `yaml:"dir"`
	FileMaxMB  int64  `yaml:"file_max_mb"`
	ImageMaxMB int64  `yaml:"image_max_mb"`
}

type OAuthConfig struct {
	Feishu   OAuthAppConfig `yaml:"feishu"`
	DingTalk OAuthAppConfig `yaml:"dingtalk"`
}

type OAuthAppConfig struct {
	Enabled     bool   `yaml:"enabled"`
	AppID       string `yaml:"app_id"`
	AppSecret   string `yaml:"app_secret"`
	RedirectURI string `yaml:"redirect_uri"`
}

func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Addr:         ":8080",
			PlatformName: DefaultPlatformName,
			WebDistDir:   "../web/dist",
			Mode:         "release",
			SeedDemo:     true,
		},
		Database: DatabaseConfig{
			Driver: "sqlite",
			DSN:    "./data/platform.db",
		},
		ClickHouse: ClickHouseConfig{
			Enabled:   false,
			TTLMonths: 6,
		},
		Auth: AuthConfig{
			JWTSecret:       "",
			TokenExpireHrs:  168, // 7 days
			RegisterEnabled: true,
			CookieSecure:    false,
		},
		Upload: UploadConfig{
			Dir:        "./data/uploads",
			FileMaxMB:  50,
			ImageMaxMB: 15,
		},
	}
}

func Load(path string) (*Config, error) {
	cfg := Default()
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if err := yaml.Unmarshal(b, cfg); err != nil {
				return nil, err
			}
		}
	}
	applyEnv(cfg)
	if cfg.Auth.JWTSecret == "" {
		cfg.Auth.JWTSecret = loadOrCreateSecret(filepath.Join(filepath.Dir(cfg.Database.DSN), ".jwt_secret"))
	}
	return cfg, nil
}

func applyEnv(cfg *Config) {
	if v := os.Getenv("AIDEV_ADDR"); v != "" {
		cfg.Server.Addr = v
	}
	if v := os.Getenv("AIDEV_DB_DRIVER"); v != "" {
		cfg.Database.Driver = v
	}
	if v := os.Getenv("AIDEV_DB_DSN"); v != "" {
		cfg.Database.DSN = v
	}
	if v := os.Getenv("AIDEV_JWT_SECRET"); v != "" {
		cfg.Auth.JWTSecret = v
	}
	if v := os.Getenv("AIDEV_WEB_DIST"); v != "" {
		cfg.Server.WebDistDir = v
	}
	if v := os.Getenv("AIDEV_AGENT_BIN_DIR"); v != "" {
		cfg.Server.AgentBinDir = v
	}
	if v := os.Getenv("AIDEV_UPLOAD_DIR"); v != "" {
		cfg.Upload.Dir = v
	}
	if v := os.Getenv("AIDEV_MODE"); v != "" {
		cfg.Server.Mode = v
	}
	if v := os.Getenv("AIDEV_SEED_DEMO"); v == "false" || v == "0" {
		cfg.Server.SeedDemo = false
	}
}

func loadOrCreateSecret(secretFile string) string {
	if b, err := os.ReadFile(secretFile); err == nil && len(b) >= 32 {
		return string(b)
	}
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	secret := hex.EncodeToString(buf)
	_ = os.MkdirAll(filepath.Dir(secretFile), 0o755)
	_ = os.WriteFile(secretFile, []byte(secret), 0o600)
	return secret
}
