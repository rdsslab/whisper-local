#!/bin/bash

# Navigate to project root if run from test directory
DIR="$( cd "$( dirname "${BASH_SOURCE[0]}" )" >/dev/null 2>&1 && pwd )"
ENV_FILE="$DIR/../.env"

# Default values
PORT=8080
API_KEY="your-api-key-here"

# Load values from .env if it exists
if [ -f "$ENV_FILE" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
        # Ignore comments and empty lines
        if [[ ! "$line" =~ ^# ]] && [[ "$line" =~ = ]]; then
            key=$(echo "$line" | cut -d'=' -f1 | xargs)
            value=$(echo "$line" | cut -d'=' -f2- | cut -d'#' -f1 | xargs)
            if [ "$key" = "PORT" ]; then
                PORT=$value
            elif [ "$key" = "API_KEY" ]; then
                API_KEY=$value
            fi
        fi
    done < "$ENV_FILE"
fi

echo "=========================================="
echo "Testing OpenAI-Compatible Endpoints"
echo "Port: $PORT"
echo "=========================================="
echo ""

# 1. Test Languages endpoint
echo "1. Querying supported languages (/v1/audio/languages)..."
curl -s "http://localhost:$PORT/v1/audio/languages" | cut -c 1-120
echo "... (truncated)"
echo ""

# 2. Test Transcriptions endpoint
echo "2. Transcribing Spanish audio (/v1/audio/transcriptions)..."
curl -X POST \
  -H "X-API-Key: $API_KEY" \
  -F "file=@$DIR/test.mp3" \
  -F "model=base" \
  -F "language=es" \
  "http://localhost:$PORT/v1/audio/transcriptions"
echo ""
echo ""

# 3. Test Translations endpoint
echo "3. Translating Spanish audio to English (/v1/audio/translations)..."
curl -X POST \
  -H "X-API-Key: $API_KEY" \
  -F "file=@$DIR/test.mp3" \
  -F "model=base" \
  "http://localhost:$PORT/v1/audio/translations"
echo ""
echo ""
