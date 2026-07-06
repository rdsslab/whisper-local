package whisper

// #cgo CFLAGS: -I../../whisper.cpp -I../../whisper.cpp/include -I../../whisper.cpp/common -I../../whisper.cpp/ggml/include -I../../whisper.cpp/ggml/include/ggml -I../../whisper.cpp/ggml -I../../whisper.cpp/ggml/src
// #cgo LDFLAGS: -L../../whisper.cpp -lwhisper -lggml -lggml-cpu -lggml-base -lm -lstdc++
// #include <stdlib.h>
// #include <whisper.h>
import "C"

import (
	"fmt"
	"strings"
	"unsafe"
)

// Context wraps the C pointer to the whisper_context
type Context struct {
	ctx *C.struct_whisper_context
}

// Segment represents a single block of transcribed audio with timestamps
type Segment struct {
	Text  string
	Start int // millisecond
	End   int // millisecond
}

// Result contains the full transcribed text, detected language, and timestamps
type Result struct {
	Language string
	Text     string
	Segments []Segment
}

// NewContext loads the ggml model and returns a new Whisper context
func NewContext(modelPath string) (*Context, error) {
	cModelPath := C.CString(modelPath)
	defer C.free(unsafe.Pointer(cModelPath))

	ctx := C.whisper_init_from_file(cModelPath)
	if ctx == nil {
		return nil, fmt.Errorf("failed to load model from %s", modelPath)
	}

	return &Context{ctx: ctx}, nil
}

// Free releases the allocated C memory for the whisper context
func (c *Context) Free() {
	if c.ctx != nil {
		C.whisper_free(c.ctx)
		c.ctx = nil
	}
}

// Process runs the inference on the given float32 PCM samples (16kHz, mono)
func (c *Context) Process(samples []float32, threads int, language string, translate bool) (Result, error) {
	if c.ctx == nil {
		return Result{}, fmt.Errorf("whisper context is nil")
	}
	if len(samples) == 0 {
		return Result{}, fmt.Errorf("no samples provided")
	}

	// Retrieve default params for greedy sampling
	params := C.whisper_full_default_params(C.WHISPER_SAMPLING_GREEDY)
	params.n_threads = C.int(threads)
	
	// Convert Go bool to C bool or equivalent
	if translate {
		params.translate = C.bool(true)
	} else {
		params.translate = C.bool(false)
	}

	if language != "" && language != "auto" {
		cLang := C.CString(language)
		defer C.free(unsafe.Pointer(cLang))
		params.language = cLang
	}

	cSamples := (*C.float)(unsafe.Pointer(&samples[0]))
	nSamples := C.int(len(samples))

	ret := C.whisper_full(c.ctx, params, cSamples, nSamples)
	if ret != 0 {
		return Result{}, fmt.Errorf("whisper_full inference failed with error code: %d", ret)
	}

	nSegments := int(C.whisper_full_n_segments(c.ctx))
	var segments []Segment
	var fullText strings.Builder

	for i := 0; i < nSegments; i++ {
		cText := C.whisper_full_get_segment_text(c.ctx, C.int(i))
		text := C.GoString(cText)
		t0 := int(C.whisper_full_get_segment_t0(c.ctx, C.int(i))) * 10 // Convert centiseconds to ms
		t1 := int(C.whisper_full_get_segment_t1(c.ctx, C.int(i))) * 10 // Convert centiseconds to ms

		segments = append(segments, Segment{
			Text:  text,
			Start: t0,
			End:   t1,
		})
		fullText.WriteString(text)
	}

	// Retrieve detected language
	lang := ""
	langID := C.whisper_full_lang_id(c.ctx)
	cLang := C.whisper_lang_str(langID)
	if cLang != nil {
		lang = C.GoString(cLang)
	}

	return Result{
		Language: lang,
		Text:     strings.TrimSpace(fullText.String()),
		Segments: segments,
	}, nil
}

// Languages returns a map of ISO-639-1 code to full language name for all supported languages in whisper.cpp
func Languages() map[string]string {
	langs := make(map[string]string)
	numLangs := int(C.whisper_lang_max_id())
	for i := 0; i <= numLangs; i++ {
		code := C.GoString(C.whisper_lang_str(C.int(i)))
		name := C.GoString(C.whisper_lang_str_full(C.int(i)))
		if code != "" && name != "" {
			langs[code] = name
		}
	}
	return langs
}
