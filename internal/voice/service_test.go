package voice

import (
	"context"
	"testing"
	"time"
)

func TestService_SynthesizeSpeech_Failover(t *testing.T) {
	svc := NewService()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Text to synthesize
	text := "Hello, welcome to your system design interview. Let's design a distributed system."
	audio, rate, mimeType, err := svc.SynthesizeSpeech(ctx, text, "Puck")
	if err != nil {
		t.Fatalf("SynthesizeSpeech failed unexpectedly: %v", err)
	}

	if len(audio) == 0 {
		t.Fatalf("expected non-empty audio base64")
	}

	if rate != 24000 {
		t.Errorf("expected sampleRate 24000, got %d", rate)
	}

	if mimeType == "" {
		t.Errorf("expected non-empty mimeType")
	}

	t.Logf("SynthesizeSpeech returned %d base64 chars with mimeType %s", len(audio), mimeType)
}
