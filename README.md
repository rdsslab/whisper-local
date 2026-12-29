# Local Whisper Transcription Service (Go)

![Version](https://img.shields.io/badge/version-1.1.0-blue)

A high-performance, lightweight, and resource-efficient local audio transcription service built in Go, utilizing the official [whisper.cpp](https://github.com/ggerganov/whisper.cpp) C++ inference engine.

Designed and optimized to run on low-resource machines (maximum **2 CPUs** and **4GB RAM**), ideal for self-hosted setups, automations, and messaging bots (like Telegram bots).

---

## 🚀 Pre-built Docker Hub Image (Quick Start)

If you don't want to compile the code from scratch, you can use the pre-built image published by user **edwinspire** on Docker Hub:

👉 **[edwinspire/whisper-local:1.1.0](https://hub.docker.com/r/edwinspire/whisper-local/tags)** (also available as `edwinspire/whisper-local:latest`)

### How to Run the Service Using the Published Image

You can start the service immediately using **Docker** or **Docker Compose** without downloading the source code or compiling anything locally.

#### Option A: Using Docker CLI
Create the required local folders for models and temporary files, and run the container:

```bash
# Create local directories
mkdir models tmp

# Start the container
docker run -d \
  --name whisper-local-service \
  -p 8080:8080 \
  -v $(pwd)/models:/app/models \
  -v $(pwd)/tmp:/app/tmp \
  -e PORT=8080 \
  -e API_AUTH=apikey \
  -e API_KEY=your-api-key-here \
  -e WHISPER_MODEL=base \
  -e WORKERS=1 \
  -e WHISPER_THREADS=2 \
  edwinspire/whisper-local:1.1.0
```

#### Option B: Using Docker Compose
Create a `docker-compose.yml` file in an empty directory with the following structure:

```yaml
version: '3.8'

services:
  whisper-local:
    image: edwinspire/whisper-local:1.1.0
    container_name: whisper-local-service
    ports:
      - "8080:8080"
    volumes:
      - ./models:/app/models
      - ./tmp:/app/tmp
    environment:
      - PORT=8080
      - API_AUTH=apikey                    # 'disabled' or 'apikey'
      - API_KEY=your-api-key-here          # Required if API_AUTH=apikey
      - WHISPER_MODEL=base                 # 'base' or 'large-v3-turbo'
      - MODELS_DIR=/app/models
      - WORKERS=1                          # Max concurrent transcription workers
      - WHISPER_THREADS=2                  # CPU threads assigned for inference
      - MODEL_IDLE_TIMEOUT=1800            # Unload model from RAM after 30 mins idle
      - MAX_AUDIO_DURATION=300             # Max audio duration limit (seconds)
      - MAX_UPLOAD_MB=25                   # Max upload size limit (MB)
      - CACHE_TTL=300                      # Transcript cache duration (seconds)
      - LOG_LEVEL=info
    restart: unless-stopped
```

Then, start the service with:
```bash
docker-compose up -d
```

---

## 🛠️ Building & Compiling from Source

If you want to modify the code or compile the service yourself, follow this detailed manual. The project uses multi-stage Docker builds to statically compile all C++ dependencies and Go binaries automatically without cluttering your host system.

### Prerequisites
*   **Docker** and **Docker Compose** installed on your system.

### Steps to Compile and Deploy:

1. **Clone/Download the repository** to your local machine.
2. **Configure environment variables:**
   Create a `.env` file in the root of the project by copying the example template:
   ```bash
   cp .env.example .env
   ```
   Edit the values in `.env` (port, security API key, CPU threads, etc.) to fit your setup.
3. **Build and start the containerized service:**
   Run the following command to compile the static C++ libraries, build the Go binary, and launch the service:
   ```bash
   docker-compose up -d --build
   ```
   *Note: The first build will take a few minutes as it downloads and compiles whisper.cpp and its static dependencies.*
4. **Verify the service is running:**
   Check the real-time logs to ensure the container started successfully and is downloading the Whisper model (if it doesn't already exist in your `./models` directory):
   ```bash
   docker logs -f whisper-local-service
   ```

---

## ⚙️ Configuration Variables (`.env`)

The following variables manage the service behavior:

```ini
# Server Configuration
PORT=8080
API_AUTH=apikey                    # 'disabled' or 'apikey'
API_KEY=your-api-key-here          # Authorization token for securing endpoints

# Whisper Model Configuration
WHISPER_MODEL=base                 # 'base' or 'large-v3-turbo'
MODELS_DIR=./models                # Directory where model files (.bin) are saved
MODEL_IDLE_TIMEOUT=1800            # Seconds before unloading model from RAM when idle (30m)

# Concurrency & Work Queue
WORKERS=1                          # Max concurrent transcription workers
QUEUE_SIZE=100                     # Max queue size before rejecting with 429
WHISPER_THREADS=2                  # CPU threads per worker run

# File and Audio Limits
MAX_AUDIO_DURATION=300             # Max audio duration allowed (seconds)
MAX_UPLOAD_MB=25                   # Max payload upload size (MB)

# Cache & Logging
CACHE_TTL=300                      # In-memory transcript cache TTL (5m)
LOG_LEVEL=info                     # debug, info, warn, error
```

---

## 🔌 API Documentation

The service includes legacy routes and basic compatibility with the official **OpenAI** Audio API.

> [!NOTE]
> If `API_AUTH=apikey`, all secured endpoints require the header `X-API-Key: <YOUR_API_KEY>` in the HTTP request.

### 1. Transcribe Audio (OpenAI Compatible) [`POST /v1/audio/transcriptions`]
Transcribes an uploaded audio file into its source language.

*   **Content-Type**: `multipart/form-data`
*   **Headers**: `X-API-Key: your-api-key`
*   **Body Parameters (Form-Data)**:
    *   `file`: The binary audio file data (mp3, wav, ogg, m4a, etc.).
    *   `model`: The model identifier (e.g., `base`).
    *   `language` (Optional): Forces transcription to a specific ISO-639-1 language code (e.g., `es` or `en`). Auto-detected if omitted.
    *   `response_format` (Optional): `"json"` (default) or `"verbose_json"` (includes segments with timestamps).

**Example cURL Request (Spanish Transcription):**
```bash
curl -X POST http://localhost:8080/v1/audio/transcriptions \
  -H "X-API-Key: your-api-key" \
  -F "file=@test/test.mp3" \
  -F "model=base" \
  -F "language=es"
```

**JSON Response Output (default `json` format):**
```json
{
  "text": "El microfon online es completamente gratuito y no tiene pagos ocultos en absoluto, no hay que pagar por activar licencias o por funciones adicionales."
}
```

**JSON Response Output (`verbose_json` format with timestamps):**
```json
{
  "task": "transcribe",
  "language": "es",
  "duration": 42.15,
  "text": "El microfon online es completamente gratuito y no tiene pagos ocultos en absoluto, no hay que pagar por activar licencias o por funciones adicionales.",
  "model_used": "base",
  "cached": false,
  "segments": [
    {"start": 0.0, "end": 3.5, "text": "El microfon online es completamente gratuito..."},
    {"start": 3.5, "end": 7.2, "text": "...y no tiene pagos ocultos en absoluto..."},
    ...
  ]
}
```

---

### 2. Translate to English (OpenAI Compatible) [`POST /v1/audio/translations`]
Transcribes any input audio file and translates it directly to **English**.

*   **Content-Type**: `multipart/form-data`
*   **Headers**: `X-API-Key: your-api-key`
*   **Body Parameters (Form-Data)**:
    *   `file`: The binary audio file data.
    *   `model`: The model identifier (e.g., `base`).

**Example cURL Request:**
```bash
curl -X POST http://localhost:8080/v1/audio/translations \
  -H "X-API-Key: your-api-key" \
  -F "file=@test/test.mp3" \
  -F "model=base"
```

**JSON Response Output:**
```json
{
  "text": "Our microphone online is completely free and it does not have any additional payment in absolute, you do not have to pay for active licenses or additional functions."
}
```

---

### 3. List Supported Languages [`GET /v1/audio/languages` or `/languages`]
Returns the full dictionary of the 99 languages supported by the Whisper engine with their respective ISO codes. No authentication required.

**Example cURL Request:**
```bash
curl http://localhost:8080/v1/audio/languages
```

**JSON Response:**
```json
{
  "es": "spanish",
  "en": "english",
  "fr": "french",
  "de": "german",
  "zh": "chinese"
  ...
}
```

---

### 4. WebSocket Transcription [`GET /ws/transcribe`]
Enables real-time, interactive transcription for streaming clients or bots.

*   **URL**: `ws://localhost:8080/ws/transcribe?api_key=your-api-key`
*   **Flow**: Connect to the channel and send the audio file bytes in a single **binary frame**. The server streams progress updates (`queued` with position, `processing`, and finally `completed` with the full transcription JSON including segments with timestamps).
*   **Final response includes segments**:
    ```json
    {
      "status": "completed",
      "data": {
        "text": "Texto transcrito...",
        "language": "es",
        "duration": 42.15,
        "segments": [
          {"start": 0.0, "end": 3.5, "text": "..."},
          ...
        ],
        "model_used": "base",
        "cached": false
      }
    }
    ```

---

### 5. Health & Monitoring
*   **Healthcheck**: `GET /health` -> Returns `{"status": "UP", "version": "1.1.0"}`. No auth required.
*   **System Metrics**: `GET /metrics` -> Returns a detailed JSON object including `version`, container CPU/RAM utilization, queue statistics, cache hits/misses, and request counters.

---

## 🔄 Automated Docker Hub Publishing (CI/CD)

The repository includes a GitHub Actions workflow (`.github/workflows/docker-publish.yml`) that builds and publishes the image automatically:

| Event | Published tags |
| :--- | :--- |
| Push to `main` | `edwinspire/whisper-local:latest` |
| Push tag `vX.Y.Z` (e.g. `v1.1.0`) | `X.Y.Z`, `X.Y`, `X`, `latest` |
| Pull request to `main` | Build check only (no push) |

Required repository secrets: `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` (Docker Hub Personal Access Token).

**To release a new version:**
1. Bump the version in `internal/version/version.go`, `Dockerfile` (`ARG VERSION`), `Makefile` (`VERSION`) and update `README.md` / `docs/whisper_service_spec.md`.
2. Commit and push to `main`, then tag and push the tag:
   ```bash
   git add -A
   git commit -m "Release v1.2.0: <description>"
   git push origin main
   git tag v1.2.0
   git push origin v1.2.0
   ```
3. GitHub Actions builds and pushes the image to Docker Hub automatically (check the **Actions** tab).

---

## 📝 Changelog

### v1.1.0
*   **Timestamps in API responses**: `segments` (`start`, `end` in seconds, `text`) are now returned by:
    *   `POST /v1/audio/transcriptions` and `POST /v1/audio/translations` when `response_format=verbose_json`
    *   `POST /transcribe` (legacy endpoint)
    *   `/ws/transcribe` WebSocket final `completed` message
*   Segments are preserved in the SHA256 transcript cache.
*   Service version is exposed in startup logs, `GET /health` (`version`), `GET /metrics` (`version`), and Docker image label `org.opencontainers.image.version`.
*   Published Docker Hub tags: `edwinspire/whisper-local:1.1.0` and `latest`.

### v1.0.0
*   Initial release: OpenAI-compatible audio transcription/translation endpoints, languages listing, WebSocket transcription, SHA256 cache, worker queue, and Docker Hub image (`latest`).
