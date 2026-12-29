package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/rdsslab/whisper-local/internal/cache"
	"github.com/rdsslab/whisper-local/internal/config"
	"github.com/rdsslab/whisper-local/internal/logger"
	"github.com/rdsslab/whisper-local/internal/model"
	"github.com/rdsslab/whisper-local/internal/queue"
	"github.com/rdsslab/whisper-local/internal/server"
	"github.com/rdsslab/whisper-local/internal/version"
)

// WriteCounter tracks download chunks and logs progress
type WriteCounter struct {
	Total      uint64
	LastLogged uint64
	ContentLen uint64
	ModelName  string
}

func (wc *WriteCounter) Write(p []byte) (int, error) {
	n := len(p)
	wc.Total += uint64(n)

	// Log progress every 10 Megabytes
	if wc.Total-wc.LastLogged >= 10*1024*1024 {
		wc.LastLogged = wc.Total
		pct := float64(wc.Total) / float64(wc.ContentLen) * 100.0
		logger.Log.Info("Model download progress",
			"model", wc.ModelName,
			"downloaded", fmt.Sprintf("%.2f MB", float64(wc.Total)/(1024*1024)),
			"total", fmt.Sprintf("%.2f MB", float64(wc.ContentLen)/(1024*1024)),
			"percent", fmt.Sprintf("%.1f%%", pct),
		)
	}
	return n, nil
}

func downloadModel(modelsDir, modelName string) error {
	fileName := fmt.Sprintf("ggml-%s.bin", modelName)
	filePath := filepath.Join(modelsDir, fileName)
	tmpPath := filePath + ".tmp"

	// Hugging Face repository download link
	url := fmt.Sprintf("https://huggingface.co/ggerganov/whisper.cpp/resolve/main/%s", fileName)
	logger.Log.Info("Target model not found. Triggering automatic download", "url", url, "dest", filePath)

	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("failed fetching model from repository: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned bad status: %s", resp.Status)
	}

	contentLength := uint64(resp.ContentLength)
	logger.Log.Info("Starting file stream transfer", "size_bytes", contentLength, "size_mb", fmt.Sprintf("%.2f MB", float64(contentLength)/(1024*1024)))

	out, err := os.Create(tmpPath)
	if err != nil {
		return fmt.Errorf("failed constructing temporary download file: %w", err)
	}
	defer func() {
		out.Close()
		_ = os.Remove(tmpPath) // Cleanup tmp file if copying failed midway
	}()

	counter := &WriteCounter{
		ContentLen: contentLength,
		ModelName:  modelName,
	}

	_, err = io.Copy(out, io.TeeReader(resp.Body, counter))
	if err != nil {
		return fmt.Errorf("stream read copy failed: %w", err)
	}

	out.Close()

	// Atomic replacement to prevent reading partial/corrupt files on next start
	if err := os.Rename(tmpPath, filePath); err != nil {
		return fmt.Errorf("failed persisting finished model file: %w", err)
	}

	logger.Log.Info("Model file successfully downloaded and stored", "path", filePath)
	return nil
}

func main() {
	// 1. Setup config and logger
	config.LoadEnv(".env")
	config.LoadConfig()
	logger.Init(config.C.LogLevel)

	logger.Log.Info("Initializing local Whisper Service", "version", version.Version)

	// 2. Ensure models path and model file exist
	if err := os.MkdirAll(config.C.ModelsDir, 0755); err != nil {
		logger.Log.Error("Failed constructing models target directory", "err", err)
		os.Exit(1)
	}

	modelFileName := fmt.Sprintf("ggml-%s.bin", config.C.WhisperModel)
	modelPath := filepath.Join(config.C.ModelsDir, modelFileName)

	if _, err := os.Stat(modelPath); os.IsNotExist(err) {
		if err := downloadModel(config.C.ModelsDir, config.C.WhisperModel); err != nil {
			logger.Log.Error("Automatic model acquisition failed", "err", err)
			os.Exit(1)
		}
	} else {
		logger.Log.Info("Found model file locally. Skipping download check", "path", modelPath)
	}

	// 3. Initialize components
	cache.Init(config.C.CacheTTL)
	model.Init(modelPath, config.C.ModelIdleTimeout)
	queue.Init(config.C.Workers, config.C.QueueSize, config.C.WhisperThreads)

	// 4. Trap OS signals for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigChan
		logger.Log.Info("System shutdown signal captured, exiting cleanly", "signal", sig.String())
		os.Exit(0)
	}()

	// 5. Fire up the server
	if err := server.Start(config.C.Port); err != nil {
		logger.Log.Error("Web server stopped with fatal error", "err", err)
		os.Exit(1)
	}
}
