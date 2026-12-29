package queue

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/rdsslab/whisper-local/internal/logger"
	"github.com/rdsslab/whisper-local/internal/model"
	"github.com/rdsslab/whisper-local/pkg/whisper"
)

// TaskResult contains the final output or error from transcription
type TaskResult struct {
	Text     string
	Language string
	Segments []whisper.Segment
	Duration time.Duration
	Error    error
}

// Task represents a single transcription request in the queue
type Task struct {
	ID         string
	AudioPath  string
	ResultChan chan TaskResult
	StatusChan chan string // Optional channel to stream live status (e.g., "processing")
	Language   string
	Translate  bool
}

// Queue coordinates job distribution to a limited set of worker goroutines
type Queue struct {
	jobs          chan Task
	workers       int
	threads       int
	activeWorkers int32
	maxQueueSize  int
	rejectedCount int64
}

// GlobalQueue is the singleton runtime queue
var GlobalQueue *Queue

// Init initializes the task queue and spins up workers
func Init(workers, queueSize, threads int) {
	GlobalQueue = &Queue{
		jobs:         make(chan Task, queueSize),
		workers:      workers,
		threads:      threads,
		maxQueueSize: queueSize,
	}
	GlobalQueue.Start()
}

// Start launches the worker goroutines
func (q *Queue) Start() {
	for i := 0; i < q.workers; i++ {
		go q.worker(i)
	}
}

// Submit inserts a task into the queue. Returns error if queue is full.
func (q *Queue) Submit(task Task) error {
	select {
	case q.jobs <- task:
		return nil
	default:
		atomic.AddInt64(&q.rejectedCount, 1)
		return errors.New("queue is full")
	}
}

// GetStats returns (active_workers, queued_jobs, max_queue_size, total_rejected)
func (q *Queue) GetStats() (int, int, int, int64) {
	return int(atomic.LoadInt32(&q.activeWorkers)), len(q.jobs), q.maxQueueSize, atomic.LoadInt64(&q.rejectedCount)
}

func (q *Queue) worker(workerID int) {
	logger.Log.Info("Starting queue worker", "worker_id", workerID)
	for task := range q.jobs {
		atomic.AddInt32(&q.activeWorkers, 1)

		if task.StatusChan != nil {
			select {
			case task.StatusChan <- "processing":
			default:
			}
		}

		logger.Log.Info("Worker processing task", "worker_id", workerID, "task_id", task.ID)
		startTime := time.Now()

		result := q.processTask(task)
		result.Duration = time.Since(startTime)

		task.ResultChan <- result
		close(task.ResultChan)

		if task.StatusChan != nil {
			close(task.StatusChan)
		}

		atomic.AddInt32(&q.activeWorkers, -1)
		logger.Log.Info("Worker finished task", "worker_id", workerID, "task_id", task.ID, "duration_ms", result.Duration.Milliseconds())
	}
}

func (q *Queue) processTask(task Task) TaskResult {
	// Parse WAV file to float32 samples
	samples, err := readWavSamples(task.AudioPath)
	if err != nil {
		return TaskResult{Error: fmt.Errorf("failed to parse audio WAV: %w", err)}
	}

	// Acquire Whisper model context from manager (lazy load if needed)
	ctx, err := model.GlobalManager.AcquireContext()
	if err != nil {
		return TaskResult{Error: fmt.Errorf("failed to load model context: %w", err)}
	}
	defer model.GlobalManager.ReleaseContext()

	// Execute inference
	logger.Log.Info("Running model inference", "task_id", task.ID, "samples", len(samples), "threads", q.threads, "language", task.Language, "translate", task.Translate)
	res, err := ctx.Process(samples, q.threads, task.Language, task.Translate)
	if err != nil {
		return TaskResult{Error: fmt.Errorf("inference failed: %w", err)}
	}

	return TaskResult{
		Text:     res.Text,
		Language: res.Language,
		Segments: res.Segments,
	}
}

// readWavSamples reads a standard 16kHz mono WAV file and extracts float32 audio samples
func readWavSamples(filePath string) ([]float32, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	// Read RIFF WAVE header details
	header := make([]byte, 12)
	if _, err := io.ReadFull(file, header); err != nil {
		return nil, fmt.Errorf("failed to read WAV file header: %w", err)
	}

	if string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return nil, errors.New("file is not a valid RIFF WAVE audio file")
	}

	// Scan chunks to locate the 'data' block
	var dataSize uint32
	foundData := false
	chunkHeader := make([]byte, 8)

	for {
		_, err := io.ReadFull(file, chunkHeader)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("failed parsing WAV subchunks: %w", err)
		}

		chunkID := string(chunkHeader[0:4])
		size := uint32(chunkHeader[4]) | (uint32(chunkHeader[5]) << 8) | (uint32(chunkHeader[6]) << 16) | (uint32(chunkHeader[7]) << 24)

		if chunkID == "data" {
			dataSize = size
			foundData = true
			break
		}

		// Skip this chunk's content
		_, err = file.Seek(int64(size), io.SeekCurrent)
		if err != nil {
			return nil, fmt.Errorf("failed seeking past chunk '%s': %w", chunkID, err)
		}
	}

	if !foundData {
		return nil, errors.New("WAV file contains no 'data' chunk")
	}

	// Parse PCM raw values
	samples := make([]float32, 0, dataSize/2)
	buf := make([]byte, 4096)
	bytesRead := uint32(0)

	for bytesRead < dataSize {
		toRead := uint32(len(buf))
		if dataSize-bytesRead < toRead {
			toRead = dataSize - bytesRead
		}

		n, err := file.Read(buf[:toRead])
		if n > 0 {
			for i := 0; i < n; i += 2 {
				if i+1 >= n {
					break
				}
				// Convert little-endian 16-bit signed integer to float32
				val := int16(buf[i]) | (int16(buf[i+1]) << 8)
				samples = append(samples, float32(val)/32768.0)
			}
			bytesRead += uint32(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("error reading PCM data: %w", err)
		}
	}

	return samples, nil
}
