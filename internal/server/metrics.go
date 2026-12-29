package server

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rdsslab/whisper-local/internal/cache"
	"github.com/rdsslab/whisper-local/internal/config"
	"github.com/rdsslab/whisper-local/internal/model"
	"github.com/rdsslab/whisper-local/internal/queue"
	"github.com/rdsslab/whisper-local/internal/version"
)

// StartTime tracks the time when the server router was initialized
var StartTime time.Time

// RAMStats captures memory totals and deltas
type RAMStats struct {
	UsedBytes  uint64 `json:"ram_used_bytes"`
	FreeBytes  uint64 `json:"ram_free_bytes"`
	TotalBytes uint64 `json:"ram_total_bytes"`
}

var (
	cpuMu        sync.Mutex
	lastCPUStats []uint64
)

func getSystemRAM() RAMStats {
	// Process fallback memory stats
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	stats := RAMStats{
		UsedBytes:  m.Alloc,
		FreeBytes:  0,
		TotalBytes: m.Sys,
	}

	// Read Linux system RAM info
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return stats
	}
	defer file.Close()

	var memTotal, memFree, memAvailable uint64
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		key := strings.TrimSuffix(parts[0], ":")
		val, err := strconv.ParseUint(parts[1], 10, 64)
		if err != nil {
			continue
		}
		// Convert kB to Bytes
		switch key {
		case "MemTotal":
			memTotal = val * 1024
		case "MemFree":
			memFree = val * 1024
		case "MemAvailable":
			memAvailable = val * 1024
		}
	}

	if memTotal > 0 {
		stats.TotalBytes = memTotal
		if memAvailable > 0 {
			stats.FreeBytes = memAvailable
			stats.UsedBytes = memTotal - memAvailable
		} else {
			stats.FreeBytes = memFree
			stats.UsedBytes = memTotal - memFree
		}
	}

	return stats
}

func getSystemCPU() float64 {
	cpuMu.Lock()
	defer cpuMu.Unlock()

	file, err := os.Open("/proc/stat")
	if err != nil {
		return 0.0
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	if !scanner.Scan() {
		return 0.0
	}
	line := scanner.Text()
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0.0
	}

	var stats []uint64
	var total uint64
	for i := 1; i < len(fields); i++ {
		val, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			continue
		}
		stats = append(stats, val)
		total += val
	}

	if len(stats) < 4 {
		return 0.0
	}

	idle := stats[3]

	if lastCPUStats == nil {
		lastCPUStats = stats
		return 0.0
	}

	prevTotal := uint64(0)
	for _, v := range lastCPUStats {
		prevTotal += v
	}
	prevIdle := lastCPUStats[3]

	totalDiff := total - prevTotal
	idleDiff := idle - prevIdle

	lastCPUStats = stats

	if totalDiff == 0 {
		return 0.0
	}

	return float64(totalDiff-idleDiff) / float64(totalDiff) * 100.0
}

func handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	uptime := time.Since(StartTime).Seconds()

	activeWorkers, currentQueued, maxQueue, rejected := queue.GlobalQueue.GetStats()
	modelLoaded, lastAccessed, timeToIdle := model.GlobalManager.GetStats()
	hits, misses, cachedCount := cache.GlobalCache.GetStats()

	totalReq := atomic.LoadInt64(&TotalRequests)
	failedReq := atomic.LoadInt64(&FailedRequests)
	totalTimeMs := atomic.LoadInt64(&TotalResponseTimeMs)

	avgResponseTime := float64(0)
	successReq := totalReq - failedReq
	if successReq > 0 {
		avgResponseTime = float64(totalTimeMs) / float64(successReq)
	}

	sysRAM := getSystemRAM()
	sysCPU := getSystemCPU()

	metrics := map[string]any{
		"version":        version.Version,
		"uptime_seconds": int64(uptime),
		"system": map[string]any{
			"cpu_usage_pct":   sysCPU,
			"ram_used_bytes":  sysRAM.UsedBytes,
			"ram_free_bytes":  sysRAM.FreeBytes,
			"ram_total_bytes": sysRAM.TotalBytes,
		},
		"queue": map[string]any{
			"active_workers":          activeWorkers,
			"current_queued":          currentQueued,
			"max_queue_size":          maxQueue,
			"total_rejected_requests": rejected,
		},
		"model": map[string]any{
			"loaded":               modelLoaded,
			"active_model":         config.C.WhisperModel,
			"last_accessed_at":     lastAccessed.Format(time.RFC3339),
			"time_to_idle_seconds": int64(timeToIdle),
		},
		"cache": map[string]any{
			"total_hits":         hits,
			"total_misses":       misses,
			"cached_items_count": cachedCount,
		},
		"requests": map[string]any{
			"total_requests":         totalReq,
			"failed_requests":        failedReq,
			"avg_processing_time_ms": avgResponseTime,
		},
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(metrics)
}
