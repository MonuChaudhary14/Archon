package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type mockVoiceService struct {
	transcribeText string
	transcribeErr  error
	synthesizeData string
	synthesizeRate int
	synthesizeMime string
	synthesizeErr  error
}

func (m *mockVoiceService) TranscribeAudio(ctx context.Context, reader io.Reader, filename string) (string, error) {
	if m.transcribeErr != nil {
		return "", m.transcribeErr
	}
	return m.transcribeText, nil
}

func (m *mockVoiceService) SynthesizeSpeech(ctx context.Context, text string, voice string) (string, int, string, error) {
	if m.synthesizeErr != nil {
		return "", 0, "", m.synthesizeErr
	}
	mime := m.synthesizeMime
	if mime == "" {
		mime = "audio/pcm;rate=24000"
	}
	return m.synthesizeData, m.synthesizeRate, mime, nil
}

func TestVoiceHandler_Transcribe(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("successful transcription", func(t *testing.T) {
		mockSvc := &mockVoiceService{transcribeText: "Hello world"}
		h := NewHandler(mockSvc)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		part, err := writer.CreateFormFile("file", "audio.webm")
		if err != nil {
			t.Fatalf("failed to create form file: %v", err)
		}
		part.Write([]byte("dummy audio bytes"))
		writer.Close()

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/voice/transcribe", body)
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())

		h.Transcribe(c)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp TranscribeResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to parse response: %v", err)
		}
		if resp.Text != "Hello world" {
			t.Errorf("expected 'Hello world', got '%s'", resp.Text)
		}
	})

	t.Run("missing file form field", func(t *testing.T) {
		mockSvc := &mockVoiceService{}
		h := NewHandler(mockSvc)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/voice/transcribe", strings.NewReader(""))
		c.Request.Header.Set("Content-Type", "multipart/form-data; boundary=something")

		h.Transcribe(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400, got %d", w.Code)
		}
	})

	t.Run("service transcription error", func(t *testing.T) {
		mockSvc := &mockVoiceService{transcribeErr: errors.New("upstream failed")}
		h := NewHandler(mockSvc)

		body := &bytes.Buffer{}
		writer := multipart.NewWriter(body)
		part, _ := writer.CreateFormFile("file", "audio.webm")
		part.Write([]byte("audio"))
		writer.Close()

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/voice/transcribe", body)
		c.Request.Header.Set("Content-Type", writer.FormDataContentType())

		h.Transcribe(c)

		if w.Code != http.StatusInternalServerError {
			t.Fatalf("expected status 500, got %d", w.Code)
		}
	})
}

func TestVoiceHandler_Synthesize(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("successful synthesis", func(t *testing.T) {
		mockSvc := &mockVoiceService{synthesizeData: "pcmbase64data", synthesizeRate: 24000}
		h := NewHandler(mockSvc)

		reqBody, _ := json.Marshal(SynthesizeRequest{Text: "Test speech", Voice: "Puck"})
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/voice/synthesize", bytes.NewBuffer(reqBody))
		c.Request.Header.Set("Content-Type", "application/json")

		h.Synthesize(c)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
		}

		var resp SynthesizeResponse
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to parse response: %v", err)
		}
		if resp.Audio != "pcmbase64data" || resp.SampleRate != 24000 {
			t.Errorf("unexpected response: %+v", resp)
		}
	})

	t.Run("empty text", func(t *testing.T) {
		mockSvc := &mockVoiceService{}
		h := NewHandler(mockSvc)

		reqBody, _ := json.Marshal(map[string]string{"text": "   "})
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/voice/synthesize", bytes.NewBuffer(reqBody))
		c.Request.Header.Set("Content-Type", "application/json")

		h.Synthesize(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400, got %d", w.Code)
		}
	})
}
