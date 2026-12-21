package config

import "testing"

// TestKokoroTTSPresetIsLoopbackAndValidates pins the Kokoro-FastAPI preset to loopback and
// checks that applying it to a default config passes Validate with TTS enabled.
func TestKokoroTTSPresetIsLoopbackAndValidates(t *testing.T) {
	var kokoro *SpeechTTSPreset
	for _, p := range SpeechTTSPresets() {
		if p.ID == "local_kokoro_tts" {
			p := p
			kokoro = &p
		}
	}
	if kokoro == nil {
		t.Fatal("SpeechTTSPresets has no local_kokoro_tts preset")
	}
	if kokoro.Provider != SpeechTTSLocalHTTP {
		t.Fatalf("kokoro provider = %q, want %q", kokoro.Provider, SpeechTTSLocalHTTP)
	}
	if !IsLoopbackEndpoint(kokoro.BaseURL) {
		t.Fatalf("kokoro base URL %q is not loopback", kokoro.BaseURL)
	}

	cfg := DefaultConfig()
	cfg.Speech.TTSEnabled = true
	cfg.Speech.TTSProvider = kokoro.Provider
	cfg.Speech.TTSBaseURL = kokoro.BaseURL
	cfg.Speech.TTSModel = kokoro.Model
	cfg.Speech.TTSVoice = kokoro.Voice
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config with kokoro preset failed Validate: %v", err)
	}

	// The same provider pointed off-machine must still be refused.
	cfg.Speech.TTSBaseURL = "https://tts.example.com/v1"
	if err := cfg.Validate(); err == nil {
		t.Fatal("local_http TTS with a remote base URL passed Validate")
	}
}
