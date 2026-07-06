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

Write-Host "Testing Whisper Local Service on port: $Port (Translation to English)"
Write-Host "Sending test/test.mp3 to /transcribe with task=translate..."

# Run curl using curl.exe
curl.exe -X POST `
  -H "X-API-Key: $ApiKey" `
  -F "file=@$ScriptDir/test.mp3" `
  -F "task=translate" `
  "http://localhost:$Port/transcribe"

Write-Host ""
