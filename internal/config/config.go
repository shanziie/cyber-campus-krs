package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	AppAddr             string
	DatabaseURL         string
	RedisAddr           string
	RabbitMQURL         string
	JWTSecret           string
	JWTIssuer           string
	JWTAccessTTLMinutes int
	DemoPassword        string
	DBMaxConns          int32
}

func Load() (Config, error) {
	maxConns := int32(12)
	if v := os.Getenv("DB_MAX_CONNS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, errors.New("DB_MAX_CONNS harus bilangan bulat positif")
		}
		maxConns = int32(n)
	}

	ttlMinutes := 15
	if v := os.Getenv("JWT_ACCESS_TTL_MINUTES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, errors.New("JWT_ACCESS_TTL_MINUTES harus bilangan bulat positif")
		}
		ttlMinutes = n
	}

	appHost := getEnv("APP_HOST", "127.0.0.1")
	appPort := getEnv("APP_PORT", "8080")

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbHost := os.Getenv("DB_HOST")
		dbPort := getEnv("DB_PORT", "5432")
		dbUser := os.Getenv("DB_USER")
		dbPass := os.Getenv("DB_PASSWORD")
		dbName := os.Getenv("DB_NAME")
		dbSSL := getEnv("DB_SSLMODE", "disable")

		if dbHost == "" || dbUser == "" || dbName == "" {
			return Config{}, errors.New("DB_HOST, DB_USER, dan DB_NAME wajib diisi (atau isi DATABASE_URL)")
		}
		dbURL = fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", dbUser, dbPass, dbHost, dbPort, dbName, dbSSL)
	}

	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = fmt.Sprintf("%s:%s", getEnv("REDIS_HOST", "127.0.0.1"), getEnv("REDIS_PORT", "6379"))
	}

	rmqURL := os.Getenv("RABBITMQ_URL")
	if rmqURL == "" {
		rmqHost := getEnv("RABBITMQ_HOST", "127.0.0.1")
		rmqPort := getEnv("RABBITMQ_PORT", "5672")
		rmqUser := getEnv("RABBITMQ_USER", "krs")
		rmqPass := getEnv("RABBITMQ_PASSWORD", "krs_dev_password")
		rmqURL = fmt.Sprintf("amqp://%s:%s@%s:%s/", rmqUser, rmqPass, rmqHost, rmqPort)
	}

	cfg := Config{
		AppAddr:             fmt.Sprintf("%s:%s", appHost, appPort),
		DatabaseURL:         dbURL,
		RedisAddr:           redisAddr,
		RabbitMQURL:         rmqURL,
		JWTSecret:           os.Getenv("JWT_SECRET"),
		JWTIssuer:           getEnv("JWT_ISSUER", "cyber-campus-krs"),
		JWTAccessTTLMinutes: ttlMinutes,
		DemoPassword:        getEnv("DEMO_PASSWORD", "DemoPassword123!"),
		DBMaxConns:          maxConns,
	}

	if len(cfg.JWTSecret) < 32 {
		return Config{}, errors.New("JWT_SECRET wajib minimal 32 karakter")
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}