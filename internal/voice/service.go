package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type Service interface {
	TranscribeAudio(ctx context.Context, reader io.Reader, filename string) (string, error)
	SynthesizeSpeech(ctx context.Context, text string, voice string) (string, int, error)
}

type serviceImpl struct {
	httpClient *http.Client
	keyIndex   uint64
}

func NewService() Service {
	return &serviceImpl{
		httpClient: &http.Client{
			Timeout: 45 * time.Second,
		},
	}
}

func (s *serviceImpl) getAllGeminiKeys() []string {
	keysStr := os.Getenv("GEMINI_API_KEYS")
	if keysStr == "" {
		keysStr = os.Getenv("GEMINI_API_KEY")
	}
	if keysStr == "" {
		return nil
	}
	keys := strings.Split(keysStr, ",")
	cleanKeys := make([]string, 0, len(keys))
	for _, k := range keys {
		trimmed := strings.TrimSpace(k)
		if trimmed != "" {
			cleanKeys = append(cleanKeys, trimmed)
		}
	}
	return cleanKeys
}

func (s *serviceImpl) TranscribeAudio(ctx context.Context, reader io.Reader, filename string) (string, error) {
	apiKey := os.Getenv("GROQ_API_KEY")
	if apiKey == "" {
		return "", fmt.Errorf("GROQ_API_KEY not configured on server")
	}

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	if filename == "" {
		filename = "speech.webm"
	}

	mimeType := "audio/webm"
	lowerName := strings.ToLower(filename)
	if strings.HasSuffix(lowerName, ".wav") {
		mimeType = "audio/wav"
	} else if strings.HasSuffix(lowerName, ".mp4") || strings.HasSuffix(lowerName, ".m4a") {
		mimeType = "audio/mp4"
	} else if strings.HasSuffix(lowerName, ".ogg") {
		mimeType = "audio/ogg"
	}

	h := make(map[string][]string)
	h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename="%s"`, filename)}
	h["Content-Type"] = []string{mimeType}

	part, err := writer.CreatePart(h)
	if err != nil {
		return "", fmt.Errorf("failed to create multipart form part: %w", err)
	}
	if _, err := io.Copy(part, reader); err != nil {
		return "", fmt.Errorf("failed to copy audio buffer: %w", err)
	}

	if err := writer.WriteField("model", "whisper-large-v3-turbo"); err != nil {
		return "", fmt.Errorf("failed to write form field 'model': %w", err)
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return "", fmt.Errorf("failed to write form field 'response_format': %w", err)
	}

	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("failed to close multipart writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.groq.com/openai/v1/audio/transcriptions", body)
	if err != nil {
		return "", fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("User-Agent", "ArchonVoice/1.0")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("groq whisper request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("groq whisper returned status %d: %s", resp.StatusCode, string(respBody))
	}

	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return "", fmt.Errorf("failed to parse groq response: %w", err)
	}

	return strings.TrimSpace(parsed.Text), nil
}

type geminiTTSRequest struct {
	Contents []struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"contents"`
	GenerationConfig struct {
		ResponseModalities []string `json:"responseModalities"`
		SpeechConfig       struct {
			VoiceConfig struct {
				PrebuiltVoiceConfig struct {
					VoiceName string `json:"voiceName"`
				} `json:"prebuiltVoiceConfig"`
			} `json:"voiceConfig"`
		} `json:"speechConfig"`
	} `json:"generationConfig"`
}

type geminiTTSResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				InlineData struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error,omitempty"`
}

func (s *serviceImpl) SynthesizeSpeech(ctx context.Context, text string, voice string) (string, int, error) {
	keys := s.getAllGeminiKeys()
	if len(keys) == 0 {
		return "", 0, fmt.Errorf("GEMINI_API_KEYS not configured on server")
	}

	if voice == "" {
		voice = "Puck"
	}

	// Optimize text for speech: cap at ~250 characters (1-2 core sentences) for instant sub-second response
	trimmedText := strings.TrimSpace(text)
	if len(trimmedText) > 250 {
		idx := strings.LastIndexAny(trimmedText[:250], ".!?")
		if idx > 80 {
			trimmedText = strings.TrimSpace(trimmedText[:idx+1])
		} else {
			trimmedText = strings.TrimSpace(trimmedText[:245]) + "..."
		}
	}

	// Rotate starting key and failover across all keys if quota/rate limit error occurs
	startIdx := int(atomic.AddUint64(&s.keyIndex, 1) - 1) % len(keys)
	var lastErr error

	for i := 0; i < len(keys); i++ {
		currentKey := keys[(startIdx+i)%len(keys)]
		audio, rate, err := s.synthesizeWithKey(ctx, trimmedText, voice, currentKey)
		if err == nil {
			return audio, rate, nil
		}
		lastErr = err
	}

	return "", 0, fmt.Errorf("gemini tts failed across all keys: %w", lastErr)
}

func (s *serviceImpl) synthesizeWithKey(ctx context.Context, text string, voice string, apiKey string) (string, int, error) {
	reqPayload := geminiTTSRequest{}
	reqPayload.Contents = []struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	}{
		{
			Parts: []struct {
				Text string `json:"text"`
			}{
				{Text: text},
			},
		},
	}
	reqPayload.GenerationConfig.ResponseModalities = []string{"AUDIO"}
	reqPayload.GenerationConfig.SpeechConfig.VoiceConfig.PrebuiltVoiceConfig.VoiceName = voice

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return "", 0, fmt.Errorf("failed to marshal gemini request: %w", err)
	}

	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-preview-tts:generateContent?key=%s", apiKey)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return "", 0, fmt.Errorf("failed to create gemini request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", 0, fmt.Errorf("gemini tts request failed: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", 0, fmt.Errorf("failed to read gemini response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("gemini tts returned status %d: %s", resp.StatusCode, string(respBytes))
	}

	var ttsResp geminiTTSResponse
	if err := json.Unmarshal(respBytes, &ttsResp); err != nil {
		return "", 0, fmt.Errorf("failed to parse gemini response: %w", err)
	}

	if ttsResp.Error != nil {
		return "", 0, fmt.Errorf("gemini tts error %d: %s", ttsResp.Error.Code, ttsResp.Error.Message)
	}

	if len(ttsResp.Candidates) == 0 || len(ttsResp.Candidates[0].Content.Parts) == 0 {
		return "", 0, fmt.Errorf("no audio candidate returned from gemini tts")
	}

	audioBase64 := ttsResp.Candidates[0].Content.Parts[0].InlineData.Data
	if audioBase64 == "" {
		return "", 0, fmt.Errorf("empty audio data in gemini tts response")
	}

	return audioBase64, 24000, nil
}
