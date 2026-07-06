package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Config holds all the service configurations
type Config struct {
	Port             int
	APIAuth          string // 'disabled' or 'apikey'
	APIKey           string
	WhisperModel     string // 'base' or 'large-v3-turbo'
	ModelsDir        string
	ModelIdleTimeout int // seconds
	Workers          int
	QueueSize        int
	WhisperThreads   int
	MaxAudioDuration float64 // seconds
	MaxUploadBytes   int64   // bytes
	CacheTTL         int     // seconds
	LogLevel         string
}

// Global configuration instance
var C *Config

// LoadEnv reads a .env file and sets variables in the environment if not already set
func LoadEnv(path string) {
	file, err := os.Open(path)
	if err != nil {
		return // .env is optional
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		if (strings.HasPrefix(val, "\"") && strings.HasSuffix(val, "\"")) ||
			(strings.HasPrefix(val, "'") && strings.HasSuffix(val, "'")) {
			val = val[1 : len(val)-1]
		}
		if os.Getenv(key) == "" {
			_ = os.Setenv(key, val)
		}
	}
}

// LoadConfig initializes the Config structure
func LoadConfig() {
	C = &Config{
		Port:             getEnvAsInt("PORT", 8080),
		APIAuth:          getEnv("API_AUTH", "apikey"),
		APIKey:           getEnv("API_KEY", ""),
		WhisperModel:     getEnv("WHISPER_MODEL", "base"),
		ModelsDir:        getEnv("MODELS_DIR", "./models"),
		ModelIdleTimeout: getEnvAsInt("MODEL_IDLE_TIMEOUT", 1800),
		Workers:          getEnvAsInt("WORKERS", 1),
		QueueSize:        getEnvAsInt("QUEUE_SIZE", 100),
		WhisperThreads:   getEnvAsInt("WHISPER_THREADS", 2),
		MaxAudioDuration: getEnvAsFloat("MAX_AUDIO_DURATION", 300),
		MaxUploadBytes:   int64(getEnvAsInt("MAX_UPLOAD_MB", 25)) * 1024 * 1024,
		CacheTTL:         getEnvAsInt("CACHE_TTL", 300),
		LogLevel:         getEnv("LOG_LEVEL", "info"),
	}
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func getEnvAsInt(key string, defaultVal int) int {
	valStr := getEnv(key, "")
	if valStr == "" {
		return defaultVal
	}
	val, err := strconv.Atoi(valStr)
	if err != nil {
		return defaultVal
	}
	return val
}

func getEnvAsFloat(key string, defaultVal float64) float64 {
	valStr := getEnv(key, "")
	if valStr == "" {
		return defaultVal
	}
	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		return defaultVal
	}
	return val
}
