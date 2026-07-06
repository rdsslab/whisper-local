# Resolve paths
$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$EnvFile = Join-Path $ScriptDir "../.env"

# Default values
$Port = 8080
$ApiKey = "your-api-key-here"

# Load .env file
if (Test-Path $EnvFile) {
    Get-Content $EnvFile | ForEach-Object {
        $line = $_.Trim()
        if ($line -and -not $line.StartsWith("#") -and $line.Contains("=")) {
            $parts = $line.Split("=", 2)
            $key = $parts[0].Trim()
            $value = $parts[1].Split("#", 2)[0].Trim()
            if ($key -eq "PORT") { $Port = $value }
            elseif ($key -eq "API_KEY") { $ApiKey = $value }
        }
    }
}

Write-Host "=========================================="
Write-Host "Testing OpenAI-Compatible Endpoints"
Write-Host "Port: $Port"
Write-Host "=========================================="
Write-Host ""

# 1. Test Languages endpoint
Write-Host "1. Querying supported languages (/v1/audio/languages)..."
$LangsJson = curl.exe -s "http://localhost:$Port/v1/audio/languages"
if ($LangsJson) {
    $LangsJson.Substring(0, [System.Math]::Min(120, $LangsJson.Length)) + "... (truncated)"
}
Write-Host ""

# 2. Test Transcriptions endpoint
Write-Host "2. Transcribing Spanish audio (/v1/audio/transcriptions)..."
curl.exe -X POST `
  -H "X-API-Key: $ApiKey" `
  -F "file=@$ScriptDir/test.mp3" `
  -F "model=base" `
  -F "language=es" `
  "http://localhost:$Port/v1/audio/transcriptions"
Write-Host ""
Write-Host ""

# 3. Test Translations endpoint
Write-Host "3. Translating Spanish audio to English (/v1/audio/translations)..."
curl.exe -X POST `
  -H "X-API-Key: $ApiKey" `
  -F "file=@$ScriptDir/test.mp3" `
  -F "model=base" `
  "http://localhost:$Port/v1/audio/translations"
Write-Host ""
Write-Host ""
