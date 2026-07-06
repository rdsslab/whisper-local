package server

import (
	"fmt"
	"net/http"
	"time"

	"github.com/rdsslab/whisper-local/internal/auth"
	"github.com/rdsslab/whisper-local/internal/config"
	"github.com/rdsslab/whisper-local/internal/logger"
)

// Start sets up the endpoints and spawns the HTTP/WS router
func Start(port int) error {
	StartTime = time.Now()

	mux := http.NewServeMux()

	// Public health check and language listing routes
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/languages", handleLanguages)
	mux.HandleFunc("/v1/audio/languages", handleLanguages)

	// Secured routes wrapped in authorization middleware
	mux.Handle("/transcribe", auth.Middleware(http.HandlerFunc(handleTranscribe)))
	mux.Handle("/v1/audio/transcriptions", auth.Middleware(http.HandlerFunc(handleOpenAITranscribe)))
	mux.Handle("/v1/audio/translations", auth.Middleware(http.HandlerFunc(handleOpenAITranslate)))
	mux.Handle("/ws/transcribe", auth.Middleware(http.HandlerFunc(handleWebSocket)))
	mux.Handle("/metrics", auth.Middleware(http.HandlerFunc(handleMetrics)))

	addr := fmt.Sprintf(":%d", port)

	// Custom HTTP Server config to ensure robust connection timeouts
	s := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  15 * time.Minute, // Large limits to accommodate big file uploads or WebSocket latency
		WriteTimeout: 15 * time.Minute,
		IdleTimeout:  120 * time.Second,
	}

	logger.Log.Info("Starting HTTP / WebSocket engine", "port", port, "auth_mode", config.C.APIAuth)
	return s.ListenAndServe()
}
