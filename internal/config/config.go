package config

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	AppName string
	AppEnv  string
	// FakeNow: ora simulată pentru monitoarele de depășiri și de zile uitate (T72); ignorată în
	// producție. Exemplu: FAKE_NOW=2026-11-16T17:30.
	FakeNow string

	ServerHost   string
	ServerPort   string
	ClientOrigin string

	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	LogLevel string

	JWTSecret       string
	AccessTokenTTL  string
	RefreshTokenTTL string

	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// Cache-ul Redis pentru rutele de citire
	CacheEnabled bool
	CacheTTL     string

	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string

	PublicURL         string
	OpenWeatherAPIKey string

	// Cheia pentru analiza AI (T24). Goală: SDK-ul caută profilul din `ant auth login`.
	AnthropicAPIKey string

	// Intervalul la care se verifică operațiunile pe teren care au depășit timpul estimat de lucru
	FieldOperationOverdueCheckInterval string

	// Intervalul la care se salvează observațiile meteo pentru terenuri ("0" dezactivează)
	WeatherSnapshotInterval string
	// Intervalul la care se preiau prețurile de piață și cursul BNM ("0" dezactivează)
	MarketPricesInterval string

	// Contul de administrator creat la pornire dacă instalarea nu are niciunul (T23).
	AdminEmail    string
	AdminPassword string
}

func LoadConfig() *Config {
	err := godotenv.Load()
	if err != nil {
		log.Println(".env file not found, using system env")
	}

	return &Config{
		AdminEmail:        getEnv("ADMIN_EMAIL", ""),
		AdminPassword:     getEnv("ADMIN_PASSWORD", ""),
		AppName:           getEnv("APP_NAME", "agri-api"),
		AppEnv:            getEnv("APP_ENV", "development"),
		FakeNow:           getEnv("FAKE_NOW", ""),
		ServerHost:        getEnv("SERVER_HOST", "0.0.0.0"),
		ServerPort:        getEnv("SERVER_PORT", "8090"),
		ClientOrigin:      getEnv("CLIENT_ORIGIN", "http://localhost:3000"),
		DBHost:            getEnv("DB_HOST", "localhost"),
		DBPort:            getEnv("DB_PORT", "5432"),
		DBUser:            getEnv("DB_USER", "agri"),
		DBPassword:        getEnv("DB_PASSWORD", "agri123"),
		DBName:            getEnv("DB_NAME", "agri_db"),
		DBSSLMode:         getEnv("DB_SSLMODE", "disable"),
		LogLevel:          getEnv("LOG_LEVEL", "info"),
		JWTSecret:         getEnv("JWT_SECRET", "super-secret-key"),
		AccessTokenTTL:    getEnv("ACCESS_TOKEN_TTL", "15m"),
		RefreshTokenTTL:   getEnv("REFRESH_TOKEN_TTL", "7d"),
		RedisAddr:         getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:     getEnv("REDIS_PASSWORD", ""),
		RedisDB:           getEnvInt("REDIS_DB", 0),
		CacheEnabled:      getEnv("CACHE_ENABLED", "true") != "false",
		CacheTTL:          getEnv("CACHE_TTL", "5m"),
		SMTPHost:          getEnv("SMTP_HOST", "localhost"),
		SMTPPort:          getEnvInt("SMTP_PORT", 1025),
		SMTPUser:          getEnv("SMTP_USER", ""),
		SMTPPassword:      getEnv("SMTP_PASSWORD", ""),
		SMTPFrom:          getEnv("SMTP_FROM", "noreply@agri-manager.local"),
		PublicURL:         getEnv("PUBLIC_URL", "http://localhost:8090"),
		OpenWeatherAPIKey: getEnv("OPENWEATHER_API_KEY", ""),
		AnthropicAPIKey:   getEnv("ANTHROPIC_API_KEY", ""),

		FieldOperationOverdueCheckInterval: getEnv("FIELD_OPERATION_OVERDUE_CHECK_INTERVAL", "1m"),
		WeatherSnapshotInterval:            getEnv("WEATHER_SNAPSHOT_INTERVAL", "1h"),
		MarketPricesInterval:               getEnv("MARKET_PRICES_INTERVAL", "12h"),
	}
}

func getEnv(key, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

func getEnvInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return n
}
