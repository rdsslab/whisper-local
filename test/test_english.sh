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

echo "Testing Whisper Local Service on port: $PORT (Translation to English)"
echo "Sending test/test.mp3 to /transcribe with task=translate..."

# Run curl command forcing task to translate
curl -X POST \
  -H "X-API-Key: $API_KEY" \
  -F "file=@$DIR/test.mp3" \
  -F "task=translate" \
  "http://localhost:$PORT/transcribe"

echo ""
