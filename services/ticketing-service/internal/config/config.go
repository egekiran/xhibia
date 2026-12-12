package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv   string
	HTTPHost string
	HTTPPort int
	LogLevel string

	DBHost     string
	DBPort     int
	DBDatabase string
	DBUsername string
	DBPassword string
	DBSSLMode  string

	RedisHost     string
	RedisPort     int
	RedisPassword string
	RedisDB       int

	RabbitMQHost                string
	RabbitMQPort                int
	RabbitMQUser                string
	RabbitMQPassword            string
	RabbitMQVHost               string
	RabbitMQExchange            string
	RabbitMQDLX                 string
	RabbitMQExhibitorQueue      string
	RabbitMQExhibitorDLQ        string
	RabbitMQExhibitorRoutingKey string
	RabbitMQWebhookQueue        string
	RabbitMQWebhookDLQ          string

	WebhookAllowPrivateURLs bool

	PaymentGRPCAddr    string
	PaymentGRPCTimeout time.Duration

	JWTIssuer          string
	AuthPublicKeyURL   string
	JWTPublicKeyPEM    string
	JWTPublicKeyTTL    time.Duration
	JWTPublicKeyTimout time.Duration

	QRSigningSecret string
}

func Load() (*Config, error) {
	httpPort, err := getEnvInt("HTTP_PORT", 8003)
	if err != nil {
		return nil, err
	}
	dbPort, err := getEnvInt("DB_PORT", 5432)
	if err != nil {
		return nil, err
	}
	redisPort, err := getEnvInt("REDIS_PORT", 6379)
	if err != nil {
		return nil, err
	}
	redisDB, err := getEnvInt("REDIS_DB", 0)
	if err != nil {
		return nil, err
	}
	rmqPort, err := getEnvInt("RABBITMQ_PORT", 5672)
	if err != nil {
		return nil, err
	}
	grpcTimeoutSec, err := getEnvInt("PAYMENT_GRPC_TIMEOUT_SECONDS", 5)
	if err != nil {
		return nil, err
	}
	jwtTTLSec, err := getEnvInt("JWT_PUBLIC_KEY_CACHE_TTL_SECONDS", 3600)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		AppEnv:   getEnv("APP_ENV", "production"),
		HTTPHost: getEnv("HTTP_HOST", "0.0.0.0"),
		HTTPPort: httpPort,
		LogLevel: getEnv("LOG_LEVEL", "info"),

		DBHost:     getEnv("DB_HOST", "postgres"),
		DBPort:     dbPort,
		DBDatabase: getEnv("DB_DATABASE", "xhibia_ticketing"),
		DBUsername: getEnv("DB_USERNAME", "xhibia"),
		DBPassword: getEnv("DB_PASSWORD", ""),
		DBSSLMode:  getEnv("DB_SSLMODE", "disable"),

		RedisHost:     getEnv("REDIS_HOST", "redis"),
		RedisPort:     redisPort,
		RedisPassword: getEnv("REDIS_PASSWORD", ""),
		RedisDB:       redisDB,

		RabbitMQHost:                getEnv("RABBITMQ_HOST", "rabbitmq"),
		RabbitMQPort:                rmqPort,
		RabbitMQUser:                getEnv("RABBITMQ_USER", "xhibia"),
		RabbitMQPassword:            getEnv("RABBITMQ_PASSWORD", ""),
		RabbitMQVHost:               getEnv("RABBITMQ_VHOST", "/"),
		RabbitMQExchange:            getEnv("RABBITMQ_EXCHANGE", "xhibia.events"),
		RabbitMQDLX:                 getEnv("RABBITMQ_DLX", "xhibia.dlx"),
		RabbitMQExhibitorQueue:      getEnv("RABBITMQ_EXHIBITOR_QUEUE", "ticketing.exhibitor_passes"),
		RabbitMQExhibitorDLQ:        getEnv("RABBITMQ_EXHIBITOR_DLQ", "ticketing.exhibitor_passes.dlq"),
		RabbitMQExhibitorRoutingKey: getEnv("RABBITMQ_EXHIBITOR_ROUTING_KEY", "exhibitor.pass_requested"),
		RabbitMQWebhookQueue:        getEnv("RABBITMQ_WEBHOOK_QUEUE", "ticketing.webhooks"),
		RabbitMQWebhookDLQ:          getEnv("RABBITMQ_WEBHOOK_DLQ", "ticketing.webhooks.dlq"),

		WebhookAllowPrivateURLs: getEnvBool("WEBHOOK_ALLOW_PRIVATE_URLS", false),

		PaymentGRPCAddr:    getEnv("PAYMENT_GRPC_ADDR", "payment-service:50051"),
		PaymentGRPCTimeout: time.Duration(grpcTimeoutSec) * time.Second,

		JWTIssuer:          getEnv("JWT_ISSUER", "xhibia-auth"),
		AuthPublicKeyURL:   getEnv("AUTH_SERVICE_PUBLIC_KEY_URL", "http://auth-service:8001/api/v1/auth/public-key"),
		JWTPublicKeyPEM:    strings.ReplaceAll(getEnv("JWT_PUBLIC_KEY", ""), `\n`, "\n"),
		JWTPublicKeyTTL:    time.Duration(jwtTTLSec) * time.Second,
		JWTPublicKeyTimout: 5 * time.Second,

		QRSigningSecret: getEnv("QR_SIGNING_SECRET", ""),
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.DBHost) == "" || strings.TrimSpace(c.DBDatabase) == "" || strings.TrimSpace(c.DBUsername) == "" {
		return fmt.Errorf("database configuration (DB_HOST, DB_DATABASE, DB_USERNAME) is required")
	}
	if strings.TrimSpace(c.QRSigningSecret) == "" {
		return fmt.Errorf("QR_SIGNING_SECRET must be set")
	}
	return nil
}

func (c *Config) HTTPAddr() string {
	return fmt.Sprintf("%s:%d", c.HTTPHost, c.HTTPPort)
}

func (c *Config) PostgresDSN() string {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DBUsername, c.DBPassword),
		Host:   fmt.Sprintf("%s:%d", c.DBHost, c.DBPort),
		Path:   "/" + c.DBDatabase,
	}
	q := u.Query()
	q.Set("sslmode", c.DBSSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *Config) RedisAddr() string {
	return fmt.Sprintf("%s:%d", c.RedisHost, c.RedisPort)
}

func (c *Config) RabbitMQURL() string {
	vhost := strings.TrimPrefix(c.RabbitMQVHost, "/")
	u := &url.URL{
		Scheme: "amqp",
		User:   url.UserPassword(c.RabbitMQUser, c.RabbitMQPassword),
		Host:   fmt.Sprintf("%s:%d", c.RabbitMQHost, c.RabbitMQPort),
		Path:   "/" + vhost,
	}
	return u.String()
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok {
		return val
	}
	return fallback
}

func getEnvInt(key string, fallback int) (int, error) {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("invalid integer for %s: %w", key, err)
	}
	return parsed, nil
}

func getEnvBool(key string, fallback bool) bool {
	raw, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(raw) == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return parsed
}
