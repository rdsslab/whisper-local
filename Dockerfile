# --- Stage 1: Build whisper.cpp static lib and Go binary ---
ARG VERSION=1.1.0
FROM golang:1.22-bookworm AS builder

# Install C/C++ compilation tools
RUN apt-get update && apt-get install -y \
    build-essential \
    cmake \
    git \
    pkg-config \
    libstdc++-12-dev \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# Clone whisper.cpp at specific version
RUN git clone --depth 1 --branch v1.7.3 https://github.com/ggml-org/whisper.cpp.git whisper.cpp

# Compile whisper.cpp static library
WORKDIR /app/whisper.cpp
RUN cmake -B build -DBUILD_SHARED_LIBS=OFF -DGGML_OPENMP=OFF
RUN cmake --build build --config Release
RUN find build -name "*.a" -exec cp {} ./ \;

# Set back to app root
WORKDIR /app

# Copy source code and module configurations
COPY go.mod ./
COPY . .

# Settle and verify dependencies with source files present
RUN go mod tidy

# Compile Go application, linking statically to C++ stdlib and built static whisper library
ARG VERSION=1.1.0
ENV CGO_ENABLED=1
RUN go build -ldflags "-extldflags '-static' -X github.com/rdsslab/whisper-local/internal/version.Version=${VERSION}" -o whisper-service main.go

# --- Stage 2: Minimal Runtime Image ---
FROM debian:bookworm-slim

ARG VERSION=1.1.0
LABEL org.opencontainers.image.title="whisper-local" \
      org.opencontainers.image.description="Local Whisper transcription service (Go + whisper.cpp)" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.source="https://github.com/rdsslab/whisper-local"
ENV APP_VERSION=${VERSION}

# Install ffmpeg, ffprobe, and CA certificates
RUN apt-get update && apt-get install -y \
    ffmpeg \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

# Copy compiled binary from builder
COPY --from=builder /app/whisper-service /app/whisper-service

# Create necessary directories
RUN mkdir -p /app/models /app/tmp/transcriptions

# Setup environment defaults
ENV PORT=8080
ENV WHISPER_MODEL=base
ENV MODELS_DIR=/app/models
ENV QUEUE_SIZE=100
ENV WORKERS=1
ENV WHISPER_THREADS=2
ENV CACHE_TTL=300
ENV MODEL_IDLE_TIMEOUT=1800
ENV MAX_AUDIO_DURATION=300
ENV MAX_UPLOAD_MB=25

EXPOSE 8080

CMD ["/app/whisper-service"]
