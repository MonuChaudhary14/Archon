package voice

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	service Service
}

func NewHandler(service Service) *Handler {
	return &Handler{
		service: service,
	}
}

type SynthesizeRequest struct {
	Text  string `json:"text" binding:"required"`
	Voice string `json:"voice"`
}

type SynthesizeResponse struct {
	Audio      string `json:"audio"`
	SampleRate int    `json:"sampleRate"`
	MimeType   string `json:"mimeType"`
}

type TranscribeResponse struct {
	Text string `json:"text"`
}

// Transcribe godoc
// @Summary      Transcribe candidate audio using Groq Whisper Turbo
// @Description  Accepts audio/webm or audio/mp4 multipart upload and returns transcribed speech text.
// @Tags         voice
// @Accept       multipart/form-data
// @Produce      json
// @Security     BearerAuth
// @Param        file formData file true "Audio file blob"
// @Success      200 {object} TranscribeResponse
// @Failure      400 {object} map[string]string "{"error": "..."}"
// @Failure      500 {object} map[string]string "{"error": "..."}"
// @Router       /api/v1/voice/transcribe [post]
func (h *Handler) Transcribe(c *gin.Context) {
	// Limit incoming audio upload size to 10MB to protect server memory
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 10<<20)

	fileHeader, err := c.FormFile("file")
	if err != nil {
		log.Printf("[Voice] Transcribe: missing 'file' or payload too large: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing 'file' field in multipart form or audio exceeds 10MB limit"})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		log.Printf("[Voice] Transcribe: failed to open file: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to open uploaded file"})
		return
	}
	defer file.Close()

	log.Printf("[Voice] Transcribing audio: filename=%s, size=%d bytes", fileHeader.Filename, fileHeader.Size)

	text, err := h.service.TranscribeAudio(c.Request.Context(), file, fileHeader.Filename)
	if err != nil {
		log.Printf("[Voice] Transcription error: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	log.Printf("[Voice] Transcription completed (%d chars): %q", len(text), text)
	c.JSON(http.StatusOK, TranscribeResponse{
		Text: text,
	})
}

// Synthesize godoc
// @Summary      Synthesize AI speech audio using Gemini 2.5 Flash TTS
// @Description  Generates 24kHz linear PCM audio base64 from input text.
// @Tags         voice
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body SynthesizeRequest true "TTS request"
// @Success      200 {object} SynthesizeResponse
// @Failure      400 {object} map[string]string "{"error": "..."}"
// @Failure      500 {object} map[string]string "{"error": "..."}"
// @Router       /api/v1/voice/synthesize [post]
func (h *Handler) Synthesize(c *gin.Context) {
	var req SynthesizeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body: 'text' field is required"})
		return
	}

	trimmedText := strings.TrimSpace(req.Text)
	if trimmedText == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "'text' field cannot be empty"})
		return
	}

	voice := req.Voice
	if voice == "" {
		voice = "Puck"
	}

	audioBase64, sampleRate, err := h.service.SynthesizeSpeech(c.Request.Context(), trimmedText, voice)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, SynthesizeResponse{
		Audio:      audioBase64,
		SampleRate: sampleRate,
		MimeType:   "audio/pcm;rate=24000",
	})
}
