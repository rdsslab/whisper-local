package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/rdsslab/whisper-local/internal/audio"
	"github.com/rdsslab/whisper-local/internal/cache"
	"github.com/rdsslab/whisper-local/internal/config"
	"github.com/rdsslab/whisper-local/internal/logger"
	"github.com/rdsslab/whisper-local/internal/queue"
	"github.com/rdsslab/whisper-local/internal/version"
	"github.com/rdsslab/whisper-local/pkg/whisper"
)

var (
	// TotalRequests tracks total requests received by the server
	TotalRequests int64
	// FailedRequests tracks total requests that failed
	FailedRequests int64
	// TotalResponseTimeMs tracks cumulative response time for REST requests
	TotalResponseTimeMs int64
)

func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	respBytes, _ := json.Marshal(map[string]any{
		"status":  "UP",
		"version": version.Version,
	})
	_, _ = w.Write(respBytes)
}

func handleLanguages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	langs := whisper.Languages()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(langs)
}

func handleTranscribe(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&TotalRequests, 1)
	startTime := time.Now()

	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Max upload size constraint
	r.Body = http.MaxBytesReader(w, r.Body, config.C.MaxUploadBytes)
	err := r.ParseMultipartForm(config.C.MaxUploadBytes)
	if err != nil {
		logger.Log.Error("Request size exceeds maximum limit", "err", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"File size exceeds limit of %d MB"}`, config.C.MaxUploadBytes/(1024*1024))))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		logger.Log.Error("Multipart file form field missing", "err", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"Form parameter 'file' is required"}`))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}
	defer file.Close()

	// Ensure temp output directory exists
	tempDir := filepath.Join(".", "tmp", "transcriptions")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		logger.Log.Error("Failed to construct temporary storage paths", "err", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	jobID := generateUUID()
	inputPath := filepath.Join(tempDir, jobID+"_input")

	// Save binary payload
	outFile, err := os.OpenFile(inputPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		logger.Log.Error("Failed to write temp file to disk", "err", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	if _, err := io.Copy(outFile, file); err != nil {
		outFile.Close()
		_ = os.Remove(inputPath)
		logger.Log.Error("Failed writing file payload", "err", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}
	outFile.Close()

	defer func() {
		_ = os.Remove(inputPath)
	}()

	// Calculate file checksum hash
	hash, err := audio.CalculateSHA256(inputPath)
	if err != nil {
		logger.Log.Error("Failed to calculate SHA256 of uploaded file", "err", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Read optional query/form parameters
	language := r.FormValue("language")
	taskName := r.FormValue("task")
	translateStr := r.FormValue("translate")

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

	// Check cache database
	if item, found := cache.GlobalCache.Get(cacheKey); found {
		logger.Log.Info("SHA256 cache HIT", "hash", hash, "key", cacheKey)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		respBytes, _ := json.Marshal(map[string]any{
			"text":       item.Text,
			"language":   item.Language,
			"duration":   item.Duration,
			"model_used": item.Model,
			"cached":     true,
		})
		_, _ = w.Write(respBytes)
		atomic.AddInt64(&TotalResponseTimeMs, time.Since(startTime).Milliseconds())
		return
	}

	// Validate duration using ffprobe
	duration, err := audio.GetAudioDuration(inputPath)
	if err != nil {
		logger.Log.Error("Failed validating file duration through ffprobe", "err", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"Invalid or corrupted audio structure"}`))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	if duration > config.C.MaxAudioDuration {
		logger.Log.Warn("Audio duration exceeds limit", "duration", duration, "max", config.C.MaxAudioDuration)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"Audio duration (%.2fs) exceeds maximum threshold of %.2fs"}`, duration, config.C.MaxAudioDuration)))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Pre-process conversion to PCM 16kHz Wav
	wavPath := filepath.Join(tempDir, jobID+".wav")
	defer func() {
		_ = os.Remove(wavPath)
	}()

	logger.Log.Info("Invoking FFmpeg conversion pipeline", "job_id", jobID, "filename", header.Filename)
	err = audio.ConvertToPCM16kMonoWav(inputPath, wavPath)
	if err != nil {
		logger.Log.Error("FFmpeg pre-processing failed", "err", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"Audio pre-processing failed"}`))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Submit task to work dispatcher queue
	resChan := make(chan queue.TaskResult, 1)
	task := queue.Task{
		ID:         jobID,
		AudioPath:  wavPath,
		ResultChan: resChan,
		Language:   language,
		Translate:  translate,
	}

	err = queue.GlobalQueue.Submit(task)
	if err != nil {
		logger.Log.Warn("Server queue capacity reached, returning HTTP 429", "job_id", jobID)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"Server busy, queue is full"}`))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	logger.Log.Info("Task successfully submitted to work queue", "job_id", jobID)
	result := <-resChan
	if result.Error != nil {
		logger.Log.Error("Task execution worker failed", "err", result.Error)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"Transcription processing failed"}`))
		atomic.AddInt64(&FailedRequests, 1)
		return
	}

	// Cache successful result
	cache.GlobalCache.Set(cacheKey, result.Text, result.Language, duration, config.C.WhisperModel, result.Segments)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	respBytes, _ := json.Marshal(map[string]any{
		"text":       result.Text,
		"language":   result.Language,
		"duration":   duration,
		"segments":   segmentsToJSON(result.Segments),
		"model_used": config.C.WhisperModel,
		"cached":     false,
	})
	_, _ = w.Write(respBytes)

	atomic.AddInt64(&TotalResponseTimeMs, time.Since(startTime).Milliseconds())
}

func segmentsToJSON(segments []whisper.Segment) []map[string]any {
	result := make([]map[string]any, len(segments))
	for i, seg := range segments {
		result[i] = map[string]any{
			"start": float64(seg.Start) / 1000.0, // Convert ms to seconds
			"end":   float64(seg.End) / 1000.0,   // Convert ms to seconds
			"text":  seg.Text,
		}
	}
	return result
}
