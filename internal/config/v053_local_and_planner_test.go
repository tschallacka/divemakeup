package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestV053FiveBackendLocalEngineAndPortConflicts(t *testing.T) {
	// 1. Default Lemonade & oMLX URLs and dynamic /api/v1 propagation (Codex P1-6).
	cfg := DefaultConfig()
	cfg.LocalLLM.RuntimeMode = LocalRuntimeLemonade
	if got := cfg.LocalLLM.LoopbackBaseURL(); got != DefaultLemonadeBaseURL {
		t.Fatalf("default Lemonade URL = %q, want %q", got, DefaultLemonadeBaseURL)
	}
	cfg.LocalLLM.LemonadeBaseURL = "http://127.0.0.1:13305/api/v1"
	if got := cfg.LocalLLM.LoopbackBaseURL(); got != "http://127.0.0.1:13305/api/v1" {
		t.Fatalf("propagated Lemonade /api/v1 URL = %q, want http://127.0.0.1:13305/api/v1", got)
	}
	if mode, ok := cfg.LocalLLM.MatchManagedLocalMode("http://[::1]:13305/api/v1"); !ok || mode != LocalRuntimeLemonade {
		t.Fatalf("expected IPv6 loopback Lemonade match, got mode=%q ok=%v", mode, ok)
	}

	cfg.LocalLLM.RuntimeMode = LocalRuntimeOMLX
	if got := cfg.LocalLLM.LoopbackBaseURL(); got != DefaultOMLXBaseURL {
		t.Fatalf("default oMLX URL = %q, want %q", got, DefaultOMLXBaseURL)
	}
	if mode, ok := cfg.LocalLLM.MatchManagedLocalMode("http://localhost:8000/v1"); !ok || mode != LocalRuntimeOMLX {
		t.Fatalf("expected localhost oMLX match, got mode=%q ok=%v", mode, ok)
	}

	// 2. Custom loopback port (:8080) or malformed URLs MUST NOT be hijacked!
	for _, bad := range []string{
		"http://127.0.0.1:8080/v1",
		"http://user:pass@127.0.0.1:13305/v1",
		"http://127.0.0.1:13305/v1?foo=bar",
		"http://127.0.0.1:13305/v1#frag",
		"https://example.com:13305/v1",
	} {
		if mode, ok := cfg.LocalLLM.MatchManagedLocalMode(bad); ok {
			t.Fatalf("MatchManagedLocalMode(%q) unexpectedly matched %q", bad, mode)
		}
	}

	// 3. Embedded port colliding with fixed external ports MUST fail Validate().
	for _, reserved := range []int{11434, 1234, 13305, 8000} {
		c := DefaultConfig()
		c.LocalLLM.Port = reserved
		if err := c.Validate(); err == nil {
			t.Fatalf("expected Validate() to reject embedded LocalLLM.Port=%d colliding with external runtime", reserved)
		}
	}
}

func TestV053ResolveLocalTokenStrictIsolation(t *testing.T) {
	secrets := NewMemorySecretStore()
	_ = secrets.Set(SecretKeyLocalLemonadeAPIKey, []byte("lemon-local-tok"))
	_ = secrets.Set(SecretKeyLocalOMLXAPIKey, []byte("omlx-local-tok"))
	_ = secrets.Set(SecretKeyOpenAIAPIKey, []byte("sk-cloud-never-leak"))
	_ = secrets.Set(SecretKeyCustomAPIKey, []byte("sk-custom-never-leak"))

	// Create a fake embedded runtime.token on a custom non-conflicting port 19492.
	dataDir := t.TempDir()
	tokPath := filepath.Join(dataDir, "runtime.token")
	if err := WriteManagedLocalTokenFile(tokPath, 19492, "embedded-ephemeral-tok"); err != nil {
		t.Fatalf("WriteManagedLocalTokenFile: %v", err)
	}
	t.Setenv(LocalLLMTokenFileEnv, tokPath)
	_ = os.ErrNotExist

	localCfg := LocalLLMConfig{
		Port: 19492,
	}

	// 1. Embedded port -> resolves embedded token ONLY.
	tok, err := ResolveLocalTokenForURL(localCfg, "", "http://127.0.0.1:19492/v1", secrets.Get)
	if err != nil || string(tok) != "embedded-ephemeral-tok" {
		t.Fatalf("embedded port token = %q err=%v, want embedded-ephemeral-tok", string(tok), err)
	}

	// 2. Lemonade port -> resolves isolated Lemonade slot ONLY.
	tok, err = ResolveLocalTokenForURL(localCfg, "", "http://127.0.0.1:13305/api/v1", secrets.Get)
	if err != nil || string(tok) != "lemon-local-tok" {
		t.Fatalf("lemonade token = %q err=%v, want lemon-local-tok", string(tok), err)
	}

	// 3. oMLX port -> resolves isolated oMLX slot ONLY.
	tok, err = ResolveLocalTokenForURL(localCfg, "", "http://127.0.0.1:8000/v1", secrets.Get)
	if err != nil || string(tok) != "omlx-local-tok" {
		t.Fatalf("omlx token = %q err=%v, want omlx-local-tok", string(tok), err)
	}

	// 4. Unmanaged loopback port (:8080) or Ollama (:11434) -> NEVER receives any token!
	for _, u := range []string{"http://127.0.0.1:8080/v1", "http://127.0.0.1:11434/v1", "http://127.0.0.1:1234/v1"} {
		tok, err = ResolveLocalTokenForURL(localCfg, "", u, secrets.Get)
		if err != nil || len(tok) != 0 {
			t.Fatalf("unmanaged/no-auth loopback %q got token=%q err=%v, want empty", u, string(tok), err)
		}
	}

	// 5. Malformed URL with userinfo -> MUST NEVER issue a token!
	if tok, err := ResolveLocalTokenForURL(localCfg, "", "http://evil:x@127.0.0.1:13305/v1", secrets.Get); err != nil || len(tok) != 0 {
		t.Fatalf("expected zero token on userinfo URL, got tok=%q err=%v", string(tok), err)
	}

	// 6. ErrSecretStoreUnsupported (Linux / headless without OS keychain) degrades cleanly to (nil, nil) (Pi A P1-1).
	tok, err = ResolveLocalTokenForURL(localCfg, "", "http://127.0.0.1:13305/v1", func(SecretKey) ([]byte, error) {
		return nil, ErrSecretStoreUnsupported
	})
	if err != nil || len(tok) != 0 {
		t.Fatalf("expected (nil, nil) on ErrSecretStoreUnsupported, got tok=%q err=%v", string(tok), err)
	}
}

func TestV053SessionPolicyReauthCoversLocalLLMAndPlannerImageBudget(t *testing.T) {
	baseCfg := DefaultConfig()
	baseCfg.Provider.Active = ProviderCustom
	baseCfg.Provider.CustomBaseURL = "http://127.0.0.1:13305/v1"
	baseCfg.Provider.CustomModel = "Qwen3-VL-4B-GGUF"
	baseCfg.Planner.Enabled = true
	baseCfg.Planner.BaseURL = "http://127.0.0.1:11434/v1"
	baseCfg.Planner.Model = "qwen3-vl:4b"
	baseCfg.Planner.SendImage = false

	pol1, err := BuildSessionPolicy(SessionPolicyInput{
		SessionID:       "sess-reauth-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		Config:          baseCfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(base): %v", err)
	}

	// 1. Toggling Planner.SendImage MUST require reauthorization & change PolicyHash (Pi A P2-2).
	imgCfg := baseCfg.Clone()
	imgCfg.Planner.SendImage = true
	pol2, err := BuildSessionPolicy(SessionPolicyInput{
		SessionID:       "sess-reauth-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		Config:          imgCfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(imgCfg): %v", err)
	}
	if need, diffs := pol1.RequiresReauthorization(pol2); !need || !strings.Contains(strings.Join(diffs, ","), "planner_model") {
		t.Fatalf("expected planner_model reauth on Planner.SendImage toggle, got need=%v diffs=%v", need, diffs)
	}
	if pol1.PolicyHash() == pol2.PolicyHash() {
		t.Fatal("PolicyHash must change when Planner.SendImage toggles")
	}

	// 2. Changing LocalLLM.LemonadeBaseURL MUST require reauthorization & change PolicyHash.
	lemCfg := baseCfg.Clone()
	lemCfg.LocalLLM.LemonadeBaseURL = "http://127.0.0.1:13305/api/v1"
	pol3, err := BuildSessionPolicy(SessionPolicyInput{
		SessionID:       "sess-reauth-1",
		Epoch:           1,
		PinnedDisplayID: "disp-1",
		Config:          lemCfg,
	})
	if err != nil {
		t.Fatalf("BuildSessionPolicy(lemCfg): %v", err)
	}
	if need, diffs := pol1.RequiresReauthorization(pol3); !need || !strings.Contains(strings.Join(diffs, ","), "local_llm") {
		t.Fatalf("expected local_llm reauth on LemonadeBaseURL change, got need=%v diffs=%v", need, diffs)
	}
	if pol1.PolicyHash() == pol3.PolicyHash() {
		t.Fatal("PolicyHash must change when LocalLLM.LemonadeBaseURL changes")
	}
}

func TestV053CatalogAndPlannerBudgetBounds(t *testing.T) {
	// Verify Lemonade & oMLX presets in single-source catalog.
	hasDec := map[string]bool{}
	for _, p := range DecisionPresets() {
		hasDec[p.ID] = true
	}
	if !hasDec["local_lemonade"] || !hasDec["local_omlx"] {
		t.Fatalf("DecisionPresets missing local_lemonade or local_omlx: %+v", hasDec)
	}

	hasSTT := map[string]bool{}
	for _, p := range SpeechSTTPresets() {
		hasSTT[p.ID] = true
	}
	if !hasSTT["local_lemonade_stt"] {
		t.Fatalf("SpeechSTTPresets missing local_lemonade_stt: %+v", hasSTT)
	}

	hasTTS := map[string]bool{}
	for _, p := range SpeechTTSPresets() {
		hasTTS[p.ID] = true
	}
	if !hasTTS["local_lemonade_tts"] || !hasTTS["local_kokoro_tts"] || !hasTTS["openai_tts"] {
		t.Fatalf("SpeechTTSPresets missing expected presets: %+v", hasTTS)
	}

	// Verify Planner.SendImage defaults false (backward compatible) and bounds validate strictly.
	cfg := DefaultConfig()
	if cfg.Planner.SendImage {
		t.Fatal("Planner.SendImage must default to false")
	}
	if cfg.Planner.EffectiveMaxImagesPerTask() != DefaultPlannerMaxImagesPerTask {
		t.Fatalf("EffectiveMaxImagesPerTask = %d, want %d", cfg.Planner.EffectiveMaxImagesPerTask(), DefaultPlannerMaxImagesPerTask)
	}
	cfg.Planner.MaxImagesPerTask = MaxPlannerImagesPerTaskCeiling + 1
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "max_images_per_task") {
		t.Fatalf("expected max_images_per_task validation error, got %v", err)
	}
	cfg = DefaultConfig()
	cfg.Planner.MaxImageBytesPerTask = MaxPlannerImageBytesCeiling + 1
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "max_image_bytes_per_task") {
		t.Fatalf("expected max_image_bytes_per_task validation error, got %v", err)
	}
}
