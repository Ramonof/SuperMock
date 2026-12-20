package config

import (
	"flag"
	"os"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type Config struct {
	LogRetentionDays int        `yaml:"log_retention_days" env:"LOG_RETENTION_DAYS"`
	Env              string     `yaml:"env" env:"ENV" env-default:"local"`
	DB               DBConfig   `yaml:"db"`
	GRPC             GRPCConfig `yaml:"grpc" env-prefix:"GRPC_"`
	Auth             AuthConfig `yaml:"auth" env-prefix:"AUTH_"`
	CORS             CORSConfig `yaml:"cors" env-prefix:"CORS_"`
}

type CORSConfig struct {
	AllowedOrigins []string `yaml:"allowed_origins" env:"ALLOWED_ORIGINS" env-separator:"," env-default:"http://localhost:5173,http://127.0.0.1:5173"`
}

type AuthConfig struct {
	User      string `yaml:"user" env:"USER"`
	Password  string `yaml:"password" env:"PASSWORD"`
	JWTSecret string `yaml:"jwt_secret" env:"JWT_SECRET"`
}

type GRPCConfig struct {
	Port    int           `yaml:"port" env:"PORT"`
	Timeout time.Duration `yaml:"timeout" env:"TIMEOUT"`
}

type DBConfig struct {
	Host     string `yaml:"host" env:"DB_HOST" env-default:"localhost"`
	Port     int    `yaml:"port" env:"DB_PORT" env-default:"5432"`
	User     string `yaml:"user" env:"DB_USER" env-default:"postgres_user"`
	Password string `yaml:"password" env:"DB_PASSWORD" env-default:"postgres_password"`
	Dbname   string `yaml:"dbname" env:"DB_NAME" env-default:"postgres_db"`
}

func MustLoad() *Config {
	cfg := readEnv()
	if cfg.Env != "local" {
		return &cfg
	}
	configPath := fetchConfigPath()
	if configPath == "" {
		panic("config path is empty")
	}

	// check if file exists
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		panic("config file does not exist: " + configPath)
	}

	if err := cleanenv.ReadConfig(configPath, &cfg); err != nil {
		panic("config path is empty: " + err.Error())
	}

	return &cfg
}

func readEnv() Config {
	var cfg Config

	err := cleanenv.ReadEnv(&cfg)
	if err != nil {
		panic(err)
	}
	return cfg
}

func MustLoadPath(configPath string) *Config {
	// check if file exists
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		panic("config file does not exist: " + configPath)
	}

	var cfg Config

	if err := cleanenv.ReadConfig(configPath, &cfg); err != nil {
		panic("cannot read config: " + err.Error())
	}

	return &cfg
}

// fetchConfigPath fetches config path from command line flag or environment variable.
// Priority: flag > env > default.
// Default value is empty string.
func fetchConfigPath() string {
	var res string

	flag.StringVar(&res, "config", "", "path to config file")
	flag.Parse()

	if res == "" {
		res = os.Getenv("CONFIG_PATH")
	}

	return res
}
