# Especificación Técnica: Servicio de Transcripción Whisper Local (Go)

> Versión actual: **1.1.0**

Este documento proporciona una especificación técnica detallada (especificación de requerimientos de software) para construir un servicio de transcripción de audio local de alto rendimiento, ligero y eficiente en recursos utilizando **Go** y el motor de inferencia **whisper.cpp** oficial.

---

## 1. Resumen Ejecutivo y Perspectiva de la Arquitectura

El sistema está diseñado para ejecutarse en una máquina host con recursos limitados (máximo **2 CPUs** y **4GB RAM**). Actúa como un puente entre las solicitudes de los clientes (APIs REST y WebSockets, por ejemplo, para bots de Telegram) y la inferencia del modelo local de whisper.cpp.

### Objetivos Clave
*   **Huella Mínima**: Bajo uso de RAM (modelo descargado cuando está inactivo, límites estrictos de trabajadores de la cola).
*   **Alta Confiabilidad**: Gestión de solicitudes basada en colas para evitar el agotamiento de CPU/memoria.
*   **Procesamiento de Audio Robusto**: Conversión automática de cualquier formato de entrada a un formato WAV mono de 16kHz PCM compatible con Whisper.
*   **Deduplicación**: Caché de resultados mediante el hash SHA256 de los archivos.
*   **Despliegue Sencillo**: Configuración Docker multi-etapa autocontenida.

### Componentes de Alto Nivel

```mermaid
graph TD
    Client[Cliente / Bot de Telegram] -->|REST / WebSocket| API[API Gateway / Servidor Go]
    API -->|Autenticación y Validación| Check[Validación y Cálculo de Hash]
    Check -->|Búsqueda en Caché| Cache{Caché SHA256}
    Cache -->|Acierto (Hit)| ReturnCache[Retornar Texto en Caché]
    Cache -->|Fallo (Miss)| Queue[Cola de Trabajo]
    Queue -->|Ranura de Trabajador| AudioProc[Pipeline de Conversión FFmpeg]
    AudioProc -->|WAV PCM 16kHz| WhisperEngine[Motor Whisper.cpp]
    WhisperEngine -->|Carga / Descarga Inteligente| ModelMgr[Gestor de Ciclo de Vida del Modelo]
    ModelMgr -->|ggml-base.bin / ggml-large-v3-turbo.bin| ModelsDir[Almacén de Modelos]
```

---

## 2. Decisiones Técnicas y Límites del Sistema

| Parámetro | Elección / Límite | Justificación |
| :--- | :--- | :--- |
| **Lenguaje** | Go (1.22+) | Compilación nativa, bajo consumo de recursos, excelente concurrencia. |
| **Motor de Inferencia** | whisper.cpp (C/C++ oficial) | El rendimiento más alto en CPU, bucles optimizados en C/C++. |
| **Concurrencia** | 1 Trabajador en Cola (por defecto) | Evita la inanición de CPU en hosts de 1-2 núcleos. |
| **Límite de Memoria** | Objetivo de 4GB RAM | El modelo large-v3-turbo consume ~1.5GB de RAM. La liberación por inactividad es obligatoria. |
| **Procesamiento de Audio** | FFmpeg y FFprobe (Proceso OS) | Herramientas estándar para conversión de audio y extracción de metadatos. |
| **Caché** | Caché en Memoria con Clave SHA256 | Búsqueda ultrarrápida, evita procesar archivos idénticos. |

---

## 3. Estructura de Directorios

El proyecto DEBE seguir la siguiente estructura estándar de Go:

```text
whisper-local/
├── .env.example
├── .gitignore
├── .dockerignore
├── Dockerfile
├── Makefile
├── README.md
├── docker-compose.yml
├── go.mod
├── go.sum
├── main.go
├── docs/
│   └── whisper_service_spec.md
├── internal/
│   ├── auth/            # Middleware de autenticación por API Key
│   ├── config/          # Configuración centralizada (variables de entorno)
│   ├── queue/           # Gestión de tareas y cola de concurrencia
│   ├── model/           # Gestor de carga/descarga por inactividad del modelo
│   ├── cache/           # Caché concurrente con TTL y llaves compuestas
│   ├── audio/           # Envolturas de utilidades para FFmpeg y FFprobe
│   ├── server/          # Servidor HTTP/WebSocket, rutas y manejadores
│   │   ├── handlers.go
│   │   ├── openai_handlers.go
│   │   ├── metrics.go
│   │   ├── server.go
│   │   └── websocket.go
│   └── logger/          # Registro JSON estructurado (slog)
└── pkg/
    └── whisper/         # Envoltura en Go de las uniones CGO de whisper.cpp
```

---

## 4. Configuración y Entornos

Todos los ajustes se gestionan a través de variables de entorno. Se utiliza un cargador de `.env` en `internal/config`.

### Variables de Configuración (`.env.example`)
```ini
# Configuración del Servidor
PORT=8080
API_AUTH=apikey                    # Opciones: 'disabled' o 'apikey'
API_KEY=super-secret-api-token-xyz # Activo si API_AUTH=apikey

# Configuración del Modelo Whisper
WHISPER_MODEL=large-v3-turbo       # Opciones: 'base' o 'large-v3-turbo'
MODELS_DIR=./models
MODEL_IDLE_TIMEOUT=1800            # Segundos antes de descargar el modelo de RAM (ej. 30m)

# Concurrencia y Cola de Trabajo
WORKERS=1                          # Hilos de procesamiento concurrentes (ajustar a CPUs disponibles)
QUEUE_SIZE=100                     # Tamaño máximo de cola antes de retornar 429
WHISPER_THREADS=2                  # Hilos físicos de CPU usados por whisper.cpp por corrida

# Duración y Límites de Archivo
MAX_AUDIO_DURATION=300             # Duración máxima de audio permitida en segundos (5 minutos)
MAX_UPLOAD_MB=25                   # Tamaño máximo de carga multipart en Megabytes

# Caché
CACHE_TTL=300                      # Segundos de permanencia en caché (5 minutos)

# Registro (Logging)
LOG_LEVEL=info                     # debug, info, warn, error
```

---

## 5. Definición de la API

### 5.1 Endpoints REST

#### 1. Autenticación
Si `API_AUTH=apikey`, las peticiones deben incluir la cabecera:
```http
X-API-Key: <API_KEY>
```
Si falta o no es válida, retorna `401 Unauthorized` con el cuerpo JSON:
```json
{ "error": "Unauthorized" }
```

#### 2. Petición de Transcripción OpenAI (`POST /v1/audio/transcriptions`)
*   **Content-Type**: `multipart/form-data`
*   **Parámetros**:
    *   `file`: Datos binarios del archivo de audio.
    *   `model`: Nombre del modelo a utilizar.
    *   `language` (Opcional): Código de idioma ISO-639-1 (ej. `"es"`).
    *   `response_format` (Opcional): `"json"` (por defecto) o `"verbose_json"` (incluye segmentos con timestamps).
*   **Flujo de Validación**:
    1. Comprueba el tamaño de subida del archivo. Si excede `MAX_UPLOAD_MB`, retorna `413 Payload Too Large`.
    2. Calcula el hash SHA256 del archivo.
    3. Construye la clave de caché (`hash:language:translate`) y comprueba la caché. Si existe, retorna el resultado inmediatamente.
    4. Ejecuta `ffprobe` para verificar la duración del audio. Si excede `MAX_AUDIO_DURATION`, retorna `400 Bad Request`.
    5. Convierte el archivo a PCM 16kHz WAV en `./tmp/transcriptions/`.
    6. Encola la tarea. Si la cola está llena, retorna `429 Too Many Requests`.
    7. Procesa la inferencia, guarda en caché y retorna.
*   **Respuesta Estándar (200 OK)** con `response_format=json`:
    ```json
    {
      "text": "Texto transcrito aquí..."
    }
    ```
*   **Respuesta con timestamps (200 OK)** con `response_format=verbose_json`:
    ```json
    {
      "task": "transcribe",
      "language": "es",
      "duration": 42.15,
      "text": "Texto transcrito aquí...",
      "model_used": "base",
      "cached": false,
      "segments": [
        {"start": 0.0, "end": 3.5, "text": "Texto transcrito..."},
        {"start": 3.5, "end": 7.2, "text": "...aquí..."},
        ...
      ]
    }
    ```

#### 3. Petición de Traducción OpenAI (`POST /v1/audio/translations`)
*   **Content-Type**: `multipart/form-data`
*   **Parámetros**:
    *   `file`: Datos binarios del archivo de audio.
    *   `model`: Nombre del modelo.
    *   `response_format` (Opcional): `"json"` o `"verbose_json"` (incluye segmentos con timestamps).
*   **Comportamiento**: Transcribe y traduce automáticamente cualquier audio a texto en **Inglés**.

#### 4. Listado de Idiomas (`GET /v1/audio/languages` o `/languages`)
*   **Respuesta (200 OK)**: Retorna un diccionario con los 99 idiomas soportados. No requiere clave de API.
    ```json
    {
      "es": "spanish",
      "en": "english",
      "fr": "french"
    }
    ```

#### 5. Chequeo de Salud (`GET /health`)
*   **Respuesta (200 OK)**:
    ```json
    { "status": "UP", "version": "1.1.0" }
    ```

#### 6. Dashboard de Métricas (`GET /metrics`)
*   **Cabeceras**: Requiere API Key si está habilitada.
*   **Respuesta (200 OK)**: JSON con uso de recursos (CPU/RAM), estadísticas de la cola, hits/misses de caché e historial de peticiones.

---

### 5.2 Endpoint WebSocket (`GET /ws/transcribe`)

Proporciona notificaciones en tiempo real sobre el estado de la cola y el progreso de la transcripción.
*   **Autenticación**: Acepta API Key mediante la cabecera `X-API-Key` o el parámetro de consulta `?api_key=<KEY>`.
*   **Parámetros de Consulta**: Admite `?language=es` y `?task=translate`.
*   **Flujo**:
    1. El cliente se conecta: `ws://localhost:8080/ws/transcribe`.
    2. Envía un frame binario con el archivo de audio.
    3. El servidor calcula el hash y comprueba la caché. Si es acierto, retorna `"completed"` y cierra la conexión.
    4. De lo contrario, mete el trabajo en la cola y notifica al cliente:
       ```json
       { "status": "queued", "queue_position": 2 }
       ```
    5. Cuando un hilo toma el trabajo:
       ```json
       { "status": "processing" }
       ```
    6. Al finalizar la transcripción:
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
    7. Se cierra la conexión WebSocket.

---

## 6. Implementación Detallada de Componentes

### 6.1 Pipeline de Procesamiento de Audio (`internal/audio`)
Contiene utilidades de envoltura del sistema operativo:
1.  **Extractor de Duración**:
    Ejecuta `ffprobe` en segundo plano:
    ```bash
    ffprobe -v error -show_entries format=duration -of default=noprint_wrappers=1:nokey=1 <input_path>
    ```
    Parsea la salida a float64 (segundos).
2.  **Conversor**:
    Ejecuta `ffmpeg`:
    ```bash
    ffmpeg -y -i <input_path> -ar 16000 -ac 1 -c:a pcm_s16le <output_path>
    ```
    Valida que el archivo temporal se cree exitosamente en `./tmp/transcriptions/`.

### 6.2 Gestor de Ciclo de Vida del Modelo (`internal/model`)
*   **Carga Perezosa (Lazy Loading)**: El modelo Whisper no se carga en RAM al iniciar el servidor, sino que espera al primer trabajo encolado.
*   **Liberación por Inactividad (Idle Timeout)**:
    Una rutina de fondo comprueba cada 10 segundos:
    ```go
    if loaded && active_tasks == 0 && time.Since(last_accessed_at) > MODEL_IDLE_TIMEOUT {
        unloadModel()
    }
    ```
    `unloadModel()` libera la memoria virtual reservada por la estructura de C++ en whisper.cpp e invoca al recolector de basura de Go.

### 6.3 Cola de Concurrencia y Pool de Trabajadores (`internal/queue`)
Garantiza que la CPU no se congele:
*   Define el canal de entrada: `jobs := make(chan Task, QUEUE_SIZE)`.
*   Lanza la cantidad de goroutines especificadas en `WORKERS` que procesan secuencialmente los trabajos del canal.
*   Retorna `429 Too Many Requests` si el canal está lleno durante la inserción.

### 6.4 Uniones CGO de Whisper (`pkg/whisper`)
Se implementan bindings estáticos con CGO:
*   Pasa parámetros a la estructura `whisper_full_params` de C++:
    ```go
    params.translate = C.bool(translate)
    if language != "" {
        params.language = C.CString(language)
    }
    ```
*   Implementa `Languages() map[string]string` mapeando la salida del motor C++ mediante `whisper_lang_str()` y `whisper_lang_str_full()`.

---

## 7. Dockerización Multi-Etapa

El contenedor Docker descarga `whisper.cpp` en su etapa de construcción, desactiva OpenMP para simplificar y aligerar la vinculación estática, compila el binario autónomo de Go y crea una imagen final Debian Slim que incluye únicamente el binario compilado, FFmpeg y certificados CA.
Las carpetas de `/app/models` y `/app/tmp` se montan como volúmenes para el rendimiento del disco.

---

## 8. Historial de Versiones

| Versión | Cambios |
| :--- | :--- |
| **1.1.0** | Exposición de timestamps (`segments` con `start`/`end` en segundos y `text`) en `verbose_json`, endpoint legacy `/transcribe` y WebSocket `/ws/transcribe`; conservación de segmentos en caché SHA256; versión del servicio en logs, `/health`, `/metrics` y etiqueta OCI de la imagen Docker. |
| **1.0.0** | Versión inicial: API compatible con OpenAI, listado de idiomas, WebSocket, caché SHA256, cola de trabajadores e imagen Docker Hub. |
