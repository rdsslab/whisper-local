package server

import (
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
	"github.com/rdsslab/whisper-local/pkg/whisper"
)

// handleOpenAITranscribe handles POST /v1/audio/transcriptions (OpenAI compatibility)
func handleOpenAITranscribe(w http.ResponseWriter, r *http.Request) {
	handleOpenAIAudioTask(w, r, false)
}

// handleOpenAITranslate handles POST /v1/audio/translations (OpenAI compatibility)
func handleOpenAITranslate(w http.ResponseWriter, r *http.Request) {
	handleOpenAIAudioTask(w, r, true)
}

func handleOpenAIAudioTask(w http.ResponseWriter, r *http.Request, forceTranslate bool) {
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

	// Read optional query/form parameters
	language := r.FormValue("language")
	if forceTranslate {
		language = "" // Translation always maps to English
	}
	responseFormat := r.FormValue("response_format")
	if responseFormat == "" {
		responseFormat = "json" // Default OpenAI format
	}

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

	// Construct composite cache key
	cacheKey := hash
	if language != "" {
		cacheKey += ":" + language
	}
	if forceTranslate {
		cacheKey += ":translate"
	}

	// Check cache database
	if item, found := cache.GlobalCache.Get(cacheKey); found {
		logger.Log.Info("SHA256 cache HIT (OpenAI compatible)", "hash", hash, "key", cacheKey)
		respondOpenAI(w, item.Text, item.Language, item.Duration, responseFormat, true, item.Segments)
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

	logger.Log.Info("Invoking FFmpeg conversion pipeline (OpenAI compatible)", "job_id", jobID, "filename", header.Filename)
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
		Translate:  forceTranslate,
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

	logger.Log.Info("Task successfully submitted to work queue (OpenAI compatible)", "job_id", jobID)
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

	respondOpenAI(w, result.Text, result.Language, duration, responseFormat, false, result.Segments)
	atomic.AddInt64(&TotalResponseTimeMs, time.Since(startTime).Milliseconds())
}

func respondOpenAI(w http.ResponseWriter, text, language string, duration float64, format string, cached bool, segments []whisper.Segment) {
	switch format {
	case "text":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(text))

	case "verbose_json":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		respBytes, _ := json.Marshal(map[string]any{
			"task":       "transcribe",
			"language":   language,
			"duration":   duration,
			"text":       text,
			"model_used": config.C.WhisperModel,
			"cached":     cached,
			"segments":   segmentsToJSON(segments),
		})
		_, _ = w.Write(respBytes)

	default: // "json" or fallback
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		respBytes, _ := json.Marshal(map[string]any{
			"text": text,
		})
		_, _ = w.Write(respBytes)
	}
}
