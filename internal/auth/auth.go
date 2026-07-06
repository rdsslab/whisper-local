package auth

import (
	"net/http"

	"github.com/rdsslab/whisper-local/internal/config"
)

// Middleware wraps an http.Handler to validate the API key if configured
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if config.C.APIAuth == "apikey" {
			key := r.Header.Get("X-API-Key")
			// WebSocket connections might pass the key via query parameters
			if key == "" {
				key = r.URL.Query().Get("api_key")
			}

			if key == "" || key != config.C.APIKey {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"Unauthorized"}`))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
