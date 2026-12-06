package config

import (
	"log"
	"os"
	"time"
)

type Config struct {
	ServerPort         string
	DatabaseURL        string
	JWKSUrl            string
	AllowedOrigins     string
	InspectServiceURL  string
	KafkaBrokers       string
	KafkaConsumerGroup string
	KafkaInspectTopic  string
	KafkaReviewTopic   string
	OutboxPollInterval time.Duration
	RedisAddr          string
	RedisPassword      string
}

func Load() *Config {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	return &Config{
		ServerPort:         getEnv("SERVER_PORT", "8080"),
		DatabaseURL:        dbURL,
		JWKSUrl:            getEnv("JWKS_URL", "http://localhost:8180/realms/appraisal/protocol/openid-connect/certs"),
		AllowedOrigins:     getEnv("ALLOWED_ORIGINS", "*"),
		InspectServiceURL:  getEnv("INSPECT_SERVICE_URL", "http://localhost:8082"),
		KafkaBrokers:       getEnv("KAFKA_BROKERS", "localhost:9092"),
		KafkaConsumerGroup: getEnv("KAFKA_CONSUMER_GROUP", "request-service"),
		KafkaInspectTopic:  getEnv("KAFKA_INSPECT_TOPIC", "inspect.events"),
		KafkaReviewTopic:   getEnv("KAFKA_REVIEW_TOPIC", "review.events"),
		OutboxPollInterval: getDurationEnv("OUTBOX_POLL_INTERVAL", time.Second),
		RedisAddr:          getEnv("REDIS_ADDR", "localhost:6380"),
		RedisPassword:      getEnv("REDIS_PASSWORD", "appraisal"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getDurationEnv(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			log.Fatalf("invalid %s: %v", key, err)
		}
		return d
	}
	return fallback
}
