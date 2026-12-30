package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	App       AppConfig       `yaml:"app"`
	Server    ServerConfig    `yaml:"server"`
	Database  DatabaseConfig  `yaml:"database"`
	Migration MigrationConfig `yaml:"migration"`
	Logging   LoggingConfig   `yaml:"logging"`
}

type AppConfig struct {
	Name        string `yaml:"name"`
	Environment string `yaml:"environment"`
	Version     string `yaml:"version"`
	Commit      string `yaml:"commit"`
}

type ServerConfig struct {
	Host            string        `yaml:"host"`
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"-"`
	WriteTimeout    time.Duration `yaml:"-"`
	IdleTimeout     time.Duration `yaml:"-"`
	ShutdownTimeout time.Duration `yaml:"-"`
}

type DatabaseConfig struct {
	Host            string        `yaml:"host"`
	Port            int           `yaml:"port"`
	User            string        `yaml:"user"`
	Password        string        `yaml:"password"`
	Name            string        `yaml:"name"`
	SSLMode         string        `yaml:"sslmode"`
	URL             string        `yaml:"-"`
	MaxOpenConns    int           `yaml:"max_open_conns"`
	MaxIdleConns    int           `yaml:"max_idle_conns"`
	ConnMaxLifetime time.Duration `yaml:"-"`
}

type MigrationConfig struct {
	Directory string `yaml:"directory"`
}

type LoggingConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"`
}

type serverYAML struct {
	Host            string `yaml:"host"`
	Port            int    `yaml:"port"`
	ReadTimeout     string `yaml:"read_timeout"`
	WriteTimeout    string `yaml:"write_timeout"`
	IdleTimeout     string `yaml:"idle_timeout"`
	ShutdownTimeout string `yaml:"shutdown_timeout"`
}

type databaseYAML struct {
	Host            string `yaml:"host"`
	Port            int    `yaml:"port"`
	User            string `yaml:"user"`
	Password        string `yaml:"password"`
	Name            string `yaml:"name"`
	SSLMode         string `yaml:"sslmode"`
	MaxOpenConns    int    `yaml:"max_open_conns"`
	MaxIdleConns    int    `yaml:"max_idle_conns"`
	ConnMaxLifetime string `yaml:"conn_max_lifetime"`
}

func (s *ServerConfig) UnmarshalYAML(node *yaml.Node) error {
	var raw serverYAML

	if err := node.Decode(&raw); err != nil {
		return err
	}

	if raw.Host != "" {
		s.Host = raw.Host
	}

	if raw.Port != 0 {
		s.Port = raw.Port
	}

	values := []struct {
		name  string
		value string
		dest  *time.Duration
	}{
		{"read_timeout", raw.ReadTimeout, &s.ReadTimeout},
		{"write_timeout", raw.WriteTimeout, &s.WriteTimeout},
		{"idle_timeout", raw.IdleTimeout, &s.IdleTimeout},
		{"shutdown_timeout", raw.ShutdownTimeout, &s.ShutdownTimeout},
	}

	for _, item := range values {
		if item.value == "" {
			continue
		}

		duration, err := time.ParseDuration(item.value)
		if err != nil {
			return fmt.Errorf("invalid %s: %w", item.name, err)
		}

		*item.dest = duration
	}

	return nil
}

func (d *DatabaseConfig) UnmarshalYAML(node *yaml.Node) error {
	var raw databaseYAML

	if err := node.Decode(&raw); err != nil {
		return err
	}

	if raw.Host != "" {
		d.Host = raw.Host
	}

	if raw.Port != 0 {
		d.Port = raw.Port
	}

	if raw.User != "" {
		d.User = raw.User
	}

	if raw.Password != "" {
		d.Password = raw.Password
	}

	if raw.Name != "" {
		d.Name = raw.Name
	}

	if raw.SSLMode != "" {
		d.SSLMode = raw.SSLMode
	}

	if raw.MaxOpenConns != 0 {
		d.MaxOpenConns = raw.MaxOpenConns
	}

	if raw.MaxIdleConns != 0 {
		d.MaxIdleConns = raw.MaxIdleConns
	}

	if raw.ConnMaxLifetime != "" {
		duration, err := time.ParseDuration(raw.ConnMaxLifetime)
		if err != nil {
			return fmt.Errorf("invalid conn_max_lifetime: %w", err)
		}

		d.ConnMaxLifetime = duration
	}

	return nil
}

func Load() (*Config, error) {
	cfg := defaultConfig()

	configPath := strings.TrimSpace(os.Getenv("CONFIG_FILE"))

	if configPath == "" {
		configPath = strings.TrimSpace(os.Getenv("CONFIG_PATH"))
	}

	if configPath == "" {
		configPath = "configs/config.yaml"
	}

	data, err := os.ReadFile(configPath)

	if err == nil {
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse config file: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read config file: %w", err)
	}

	if err := applyEnvironment(cfg); err != nil {
		return nil, err
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func defaultConfig() *Config {
	return &Config{
		App: AppConfig{
			Name:        "xiagaoxiagmu",
			Environment: "development",
			Version:     "0.1.0",
			Commit:      "development",
		},
		Server: ServerConfig{
			Host:            "0.0.0.0",
			Port:            8080,
			ReadTimeout:     15 * time.Second,
			WriteTimeout:    30 * time.Second,
			IdleTimeout:     60 * time.Second,
			ShutdownTimeout: 15 * time.Second,
		},
		Database: DatabaseConfig{
			Host:            "127.0.0.1",
			Port:            5432,
			User:            "management",
			Password:        "",
			Name:            "management",
			SSLMode:         "disable",
			MaxOpenConns:    50,
			MaxIdleConns:    10,
			ConnMaxLifetime: 30 * time.Minute,
		},
		Migration: MigrationConfig{
			Directory: "./migrations",
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "json",
		},
	}
}

func applyEnvironment(cfg *Config) error {
	setString := func(key string, target *string) {
		if value, exists := os.LookupEnv(key); exists {
			*target = value
		}
	}

	setInt := func(key string, target *int) error {
		value, exists := os.LookupEnv(key)
		if !exists {
			return nil
		}

		parsed, err := strconv.Atoi(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}

		*target = parsed
		return nil
	}

	setDuration := func(key string, target *time.Duration) error {
		value, exists := os.LookupEnv(key)
		if !exists {
			return nil
		}

		parsed, err := time.ParseDuration(value)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}

		*target = parsed
		return nil
	}

	setString("APP_NAME", &cfg.App.Name)
	setString("APP_ENV", &cfg.App.Environment)
	setString("APP_VERSION", &cfg.App.Version)
	setString("APP_COMMIT", &cfg.App.Commit)

	setString("SERVER_HOST", &cfg.Server.Host)

	if err := setInt("SERVER_PORT", &cfg.Server.Port); err != nil {
		return err
	}

	if err := setDuration("SERVER_READ_TIMEOUT", &cfg.Server.ReadTimeout); err != nil {
		return err
	}

	if err := setDuration("SERVER_WRITE_TIMEOUT", &cfg.Server.WriteTimeout); err != nil {
		return err
	}

	if err := setDuration("SERVER_IDLE_TIMEOUT", &cfg.Server.IdleTimeout); err != nil {
		return err
	}

	if err := setDuration("SERVER_SHUTDOWN_TIMEOUT", &cfg.Server.ShutdownTimeout); err != nil {
		return err
	}

	setString("DATABASE_HOST", &cfg.Database.Host)
	setString("DATABASE_USER", &cfg.Database.User)
	setString("DATABASE_PASSWORD", &cfg.Database.Password)
	setString("DATABASE_NAME", &cfg.Database.Name)
	setString("DATABASE_SSLMODE", &cfg.Database.SSLMode)
	setString("DATABASE_URL", &cfg.Database.URL)

	if err := setInt("DATABASE_PORT", &cfg.Database.Port); err != nil {
		return err
	}

	if err := setInt("DATABASE_MAX_OPEN_CONNS", &cfg.Database.MaxOpenConns); err != nil {
		return err
	}

	if err := setInt("DATABASE_MAX_IDLE_CONNS", &cfg.Database.MaxIdleConns); err != nil {
		return err
	}

	if err := setDuration(
		"DATABASE_CONN_MAX_LIFETIME",
		&cfg.Database.ConnMaxLifetime,
	); err != nil {
		return err
	}

	setString("MIGRATION_DIR", &cfg.Migration.Directory)
	setString("LOG_LEVEL", &cfg.Logging.Level)
	setString("LOG_FORMAT", &cfg.Logging.Format)

	return nil
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.App.Name) == "" {
		return errors.New("app.name cannot be empty")
	}

	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return errors.New("server.port must be between 1 and 65535")
	}

	if c.Server.ReadTimeout <= 0 ||
		c.Server.WriteTimeout <= 0 ||
		c.Server.IdleTimeout <= 0 ||
		c.Server.ShutdownTimeout <= 0 {
		return errors.New("server timeouts must be positive")
	}

	if c.Database.URL == "" {
		if c.Database.Host == "" ||
			c.Database.User == "" ||
			c.Database.Name == "" {
			return errors.New("database host, user and name are required")
		}

		if c.Database.Port < 1 || c.Database.Port > 65535 {
			return errors.New("database.port must be between 1 and 65535")
		}

		if c.Database.Password == "" {
			return errors.New("database.password cannot be empty")
		}

		switch c.Database.SSLMode {
		case "disable", "require", "verify-ca", "verify-full", "prefer", "allow":
		default:
			return errors.New("invalid database.sslmode")
		}
	}

	if c.Database.MaxOpenConns < 1 {
		return errors.New("database.max_open_conns must be positive")
	}

	if c.Database.MaxIdleConns < 0 ||
		c.Database.MaxIdleConns > c.Database.MaxOpenConns {
		return errors.New("database.max_idle_conns is invalid")
	}

	if c.Database.ConnMaxLifetime <= 0 {
		return errors.New("database.conn_max_lifetime must be positive")
	}

	if strings.TrimSpace(c.Migration.Directory) == "" {
		return errors.New("migration.directory cannot be empty")
	}

	if c.Logging.Format != "json" && c.Logging.Format != "text" {
		return errors.New("logging.format must be json or text")
	}

	switch strings.ToLower(c.Logging.Level) {
	case "debug", "info", "warn", "error":
	default:
		return errors.New("invalid logging.level")
	}

	return nil
}

func (c *Config) Address() string {
	return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port)
}
