package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/gorilla/websocket"
	"github.com/rdsslab/whisper-local/internal/audio"
	"github.com/rdsslab/whisper-local/internal/cache"
	"github.com/rdsslab/whisper-local/internal/config"
	"github.com/rdsslab/whisper-local/internal/logger"
	"github.com/rdsslab/whisper-local/internal/queue"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024 * 1024,
	WriteBufferSize: 1024 * 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow requests from any origin (e.g. integrations/bots)
	},
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&TotalRequests, 1)

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		logger.Log.Error("Failed upgrading HTTP connection to WebSocket", "err", err)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}
	defer conn.Close()

	logger.Log.Debug("WebSocket client connected")

	// Read binary frame containing raw audio bytes
	mt, message, err := conn.ReadMessage()
	if err != nil {
		logger.Log.Error("Error reading WebSocket binary payload", "err", err)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	if mt != websocket.BinaryMessage {
		sendWSError(conn, "Invalid frames: payload must be standard binary audio data")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	if int64(len(message)) > config.C.MaxUploadBytes {
		sendWSError(conn, fmt.Sprintf("File size exceeds limit of %d MB", config.C.MaxUploadBytes/(1024*1024)))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Ensure temporary output directory path exists
	tempDir := filepath.Join(".", "tmp", "transcriptions")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		logger.Log.Error("Failed to initialize temp storage routes", "err", err)
		sendWSError(conn, "Internal server error")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	jobID := generateUUID()
	inputPath := filepath.Join(tempDir, jobID+"_input")

	// Save upload data locally
	err = os.WriteFile(inputPath, message, 0644)
	if err != nil {
		logger.Log.Error("Failed writing file payload", "err", err)
		sendWSError(conn, "Internal server error")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}
	defer func() {
		_ = os.Remove(inputPath)
	}()

	// Calculate SHA256 signature
	hash, err := audio.CalculateSHA256(inputPath)
	if err != nil {
		logger.Log.Error("Failed to calculate SHA256 hash", "err", err)
		sendWSError(conn, "Internal server error")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Read optional query parameters
	language := r.URL.Query().Get("language")
	taskName := r.URL.Query().Get("task")
	translateStr := r.URL.Query().Get("translate")

	translate := false
	if taskName == "translate" || translateStr == "true" {
		translate = true
	}

	// Construct composite cache key
	cacheKey := hash
	if language != "" {
		cacheKey += ":" + language
	}
	if translate {
		cacheKey += ":translate"
	}

	// Check cache
	if item, found := cache.GlobalCache.Get(cacheKey); found {
		logger.Log.Info("SHA256 cache HIT (WebSocket)", "hash", hash, "key", cacheKey)
		_ = conn.WriteJSON(map[string]any{
			"status": "completed",
			"data": map[string]any{
				"text":       item.Text,
				"language":   item.Language,
				"duration":   item.Duration,
				"segments":   segmentsToJSON(item.Segments),
				"model_used": item.Model,
				"cached":     true,
			},
		})
		return
	}

	// Validate duration using ffprobe
	duration, err := audio.GetAudioDuration(inputPath)
	if err != nil {
		logger.Log.Error("Failed validating file duration through ffprobe", "err", err)
		sendWSError(conn, "Invalid or corrupted audio structure")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	if duration > config.C.MaxAudioDuration {
		logger.Log.Warn("Audio duration too long", "duration", duration, "max", config.C.MaxAudioDuration)
		sendWSError(conn, fmt.Sprintf("Audio duration (%.2fs) exceeds maximum threshold of %.2fs", duration, config.C.MaxAudioDuration))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Pre-process conversion to PCM 16kHz WAV
	wavPath := filepath.Join(tempDir, jobID+".wav")
	defer func() {
		_ = os.Remove(wavPath)
	}()

	logger.Log.Info("Invoking FFmpeg conversion pipeline (WebSocket)", "job_id", jobID)
	err = audio.ConvertToPCM16kMonoWav(inputPath, wavPath)
	if err != nil {
		logger.Log.Error("FFmpeg pre-processing failed", "err", err)
		sendWSError(conn, "Audio pre-processing failed")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Setup channels to run queue tasks
	resChan := make(chan queue.TaskResult, 1)
	statusChan := make(chan string, 5)

	task := queue.Task{
		ID:         jobID,
		AudioPath:  wavPath,
		ResultChan: resChan,
		StatusChan: statusChan,
		Language:   language,
		Translate:  translate,
	}

	_, queuedJobs, _, _ := queue.GlobalQueue.GetStats()
	queuePosition := queuedJobs + 1

	err = queue.GlobalQueue.Submit(task)
	if err != nil {
		logger.Log.Warn("Server queue capacity reached, returning WebSocket error", "job_id", jobID)
		sendWSError(conn, "Server busy, queue is full")
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Notify client of queue position
	_ = conn.WriteJSON(map[string]any{
		"status":         "queued",
		"queue_position": queuePosition,
	})

	for {
		select {
		case status, ok := <-statusChan:
			if ok {
				_ = conn.WriteJSON(map[string]any{
					"status": status,
				})
			}
		case result := <-resChan:
			if result.Error != nil {
				logger.Log.Error("Task execution worker failed", "err", result.Error)
				sendWSError(conn, "Transcription processing failed")
				atomic.AddInt64(&FailedRequests, 1)
				return
			}

			// Cache successful result
			cache.GlobalCache.Set(cacheKey, result.Text, result.Language, duration, config.C.WhisperModel, result.Segments)

			// Send final result
			_ = conn.WriteJSON(map[string]any{
				"status": "completed",
				"data": map[string]any{
					"text":       result.Text,
					"language":   result.Language,
					"duration":   duration,
					"segments":   segmentsToJSON(result.Segments),
					"model_used": config.C.WhisperModel,
					"cached":     false,
				},
			})
			return
		}
	}
}

func sendWSError(conn *websocket.Conn, message string) {
	_ = conn.WriteJSON(map[string]any{
		"status": "error",
		"error":  message,
	})
}
