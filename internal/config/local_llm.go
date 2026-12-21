package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// LocalRuntimeMode selects how Dive Makeup connects to local vision/text inference.
type LocalRuntimeMode string

const (
	LocalRuntimeEmbedded LocalRuntimeMode = "embedded" // Managed MIT llama-server owned by dive-launcher
	LocalRuntimeOllama   LocalRuntimeMode = "ollama"   // User's local Ollama (http://127.0.0.1:11434/v1)
	LocalRuntimeLMStudio LocalRuntimeMode = "lmstudio" // User's local LM Studio (http://127.0.0.1:1234/v1)
	LocalRuntimeLemonade LocalRuntimeMode = "lemonade" // AMD Lemonade Server (http://127.0.0.1:13305/v1 or /api/v1)
	LocalRuntimeOMLX     LocalRuntimeMode = "omlx"     // Apple Silicon oMLX (http://127.0.0.1:8000/v1)
)

// LocalAccelerator selects GPU/CPU backend preference for the embedded llama-server.
type LocalAccelerator string

const (
	LocalAccelAuto   LocalAccelerator = "auto"
	LocalAccelMetal  LocalAccelerator = "metal"
	LocalAccelVulkan LocalAccelerator = "vulkan"
	LocalAccelCUDA   LocalAccelerator = "cuda"
	LocalAccelCPU    LocalAccelerator = "cpu"
)

// Default local vision model IDs (verified late-2026 open-weights Apache-2.0 / MIT vision catalog).
const (
	DefaultLocalModelID        = "qwen3-vl-4b-q4"
	DefaultOllamaVisionModel   = "qwen3-vl:4b"
	DefaultOllamaPlannerModel  = "gemma4:e4b"
	DefaultEmbeddedLocalPort   = 18492
	DefaultOllamaPort          = 11434
	DefaultLMStudioPort        = 1234
	DefaultLemonadePort        = 13305
	DefaultOMLXPort            = 8000
	DefaultOllamaBaseURL       = "http://127.0.0.1:11434/v1"
	DefaultLMStudioBaseURL     = "http://127.0.0.1:1234/v1"
	DefaultLemonadeBaseURL     = "http://127.0.0.1:13305/v1"
	DefaultOMLXBaseURL         = "http://127.0.0.1:8000/v1"
	DefaultLemonadeSTTModel    = "Whisper-Large-v3-Turbo"
	DefaultLemonadeTTSModel    = "kokoro-v1"
	DefaultKokoroTTSBaseURL    = "http://127.0.0.1:8880/v1" // Kokoro-FastAPI's OpenAI-style /v1/audio/speech
	DefaultKokoroTTSModel      = "kokoro"
	DefaultKokoroTTSVoice      = "af_bella"
	DefaultEmbeddedContextSize = 8192
)

// LocalLLMConfig configures Dive Makeup's embedded managed llama-server runtime or external
// local Ollama/LM Studio/Lemonade/oMLX discovery. Strictly loopback-only.
type LocalLLMConfig struct {
	Enabled          bool             `json:"enabled,omitempty"`
	RuntimeMode      LocalRuntimeMode `json:"runtime_mode,omitempty"`
	ActiveModelID    string           `json:"active_model_id,omitempty"`
	OllamaModel      string           `json:"ollama_model,omitempty"`
	OllamaBaseURL    string           `json:"ollama_base_url,omitempty"`
	LMStudioModel    string           `json:"lmstudio_model,omitempty"`
	LMStudioBaseURL  string           `json:"lmstudio_base_url,omitempty"`
	LemonadeModel    string           `json:"lemonade_model,omitempty"`
	LemonadeBaseURL  string           `json:"lemonade_base_url,omitempty"`
	OMLXModel        string           `json:"omlx_model,omitempty"`
	OMLXBaseURL      string           `json:"omlx_base_url,omitempty"`
	CustomGGUFPath   string           `json:"custom_gguf_path,omitempty"`
	CustomMMProjPath string           `json:"custom_mmproj_path,omitempty"`
	Accelerator      LocalAccelerator `json:"accelerator,omitempty"`
	ContextSize      int              `json:"context_size,omitempty"`
	Port             int              `json:"port,omitempty"`
	MirrorEnabled    bool             `json:"mirror_enabled,omitempty"`
}

// EffectiveRuntimeMode returns the normalized local runtime mode (defaults to embedded).
func (l LocalLLMConfig) EffectiveRuntimeMode() LocalRuntimeMode {
	switch l.RuntimeMode {
	case LocalRuntimeEmbedded, LocalRuntimeOllama, LocalRuntimeLMStudio, LocalRuntimeLemonade, LocalRuntimeOMLX:
		return l.RuntimeMode
	default:
		return LocalRuntimeEmbedded
	}
}

// EffectiveAccelerator returns the normalized hardware accelerator preference.
func (l LocalLLMConfig) EffectiveAccelerator() LocalAccelerator {
	switch l.Accelerator {
	case LocalAccelAuto, LocalAccelMetal, LocalAccelVulkan, LocalAccelCUDA, LocalAccelCPU:
		return l.Accelerator
	default:
		return LocalAccelAuto
	}
}

// EffectiveModelID returns the active local model catalog ID (defaults to qwen3-vl-4b-q4).
func (l LocalLLMConfig) EffectiveModelID() string {
	if s := strings.TrimSpace(l.ActiveModelID); s != "" {
		return s
	}
	return DefaultLocalModelID
}

// EffectivePort returns the configured loopback port (defaults to 18492 for embedded llama-server).
func (l LocalLLMConfig) EffectivePort() int {
	if l.Port >= 1024 && l.Port <= 65535 {
		return l.Port
	}
	return DefaultEmbeddedLocalPort
}

// EffectiveContextSize returns the configured token context window (defaults to 8192).
func (l LocalLLMConfig) EffectiveContextSize() int {
	if l.ContextSize >= 2048 && l.ContextSize <= 131072 {
		return l.ContextSize
	}
	return DefaultEmbeddedContextSize
}

// EffectiveLemonadeBaseURL returns the validated loopback base URL for AMD Lemonade Server
// (propagating whichever OpenAI path prefix — /v1 or /api/v1 — was detected or configured).
func (l LocalLLMConfig) EffectiveLemonadeBaseURL() string {
	if norm, ok := normalizeLemonadeLoopbackURL(l.LemonadeBaseURL); ok {
		return norm
	}
	return DefaultLemonadeBaseURL
}

func normalizeLemonadeLoopbackURL(rawURL string) (string, bool) {
	host, port, path, ok := parseStrictLoopbackBaseURL(rawURL)
	if !ok || port != DefaultLemonadePort {
		return "", false
	}
	switch path {
	case "/v1", "/api/v1":
		if strings.Contains(host, ":") {
			return fmt.Sprintf("http://[%s]:%d%s", host, port, path), true
		}
		return fmt.Sprintf("http://%s:%d%s", host, port, path), true
	default:
		return "", false
	}
}

// EffectiveOllamaBaseURL returns the validated loopback base URL for Ollama
// (defaulting to http://127.0.0.1:11434/v1, or a user-configured strict-loopback custom port).
func (l LocalLLMConfig) EffectiveOllamaBaseURL() string {
	if norm, _, ok := normalizeLoopbackV1URL(l.OllamaBaseURL); ok {
		return norm
	}
	return DefaultOllamaBaseURL
}

// EffectiveOllamaPort returns the validated loopback TCP port configured for Ollama (default 11434).
func (l LocalLLMConfig) EffectiveOllamaPort() int {
	if _, port, ok := normalizeLoopbackV1URL(l.OllamaBaseURL); ok {
		return port
	}
	return DefaultOllamaPort
}

// NormalizeOllamaLoopbackURL validates and canonicalizes an optional custom Ollama loopback base URL.
func NormalizeOllamaLoopbackURL(rawURL string) (string, bool) {
	norm, _, ok := normalizeLoopbackV1URL(rawURL)
	return norm, ok
}

// EffectiveLMStudioBaseURL returns the validated loopback base URL for LM Studio
// (defaulting to http://127.0.0.1:1234/v1, or a user-configured strict-loopback custom port).
func (l LocalLLMConfig) EffectiveLMStudioBaseURL() string {
	if norm, _, ok := normalizeLoopbackV1URL(l.LMStudioBaseURL); ok {
		return norm
	}
	return DefaultLMStudioBaseURL
}

// EffectiveLMStudioPort returns the validated loopback TCP port configured for LM Studio (default 1234).
func (l LocalLLMConfig) EffectiveLMStudioPort() int {
	if _, port, ok := normalizeLoopbackV1URL(l.LMStudioBaseURL); ok {
		return port
	}
	return DefaultLMStudioPort
}

// NormalizeLMStudioLoopbackURL validates and canonicalizes an optional custom LM Studio loopback base URL.
func NormalizeLMStudioLoopbackURL(rawURL string) (string, bool) {
	norm, _, ok := normalizeLoopbackV1URL(rawURL)
	return norm, ok
}

// EffectiveOMLXBaseURL returns the validated loopback base URL for Apple Silicon oMLX
// (defaulting to http://127.0.0.1:8000/v1, or a user-configured strict-loopback custom port such as :11436/v1; Issue #9).
func (l LocalLLMConfig) EffectiveOMLXBaseURL() string {
	if norm, _, ok := normalizeLoopbackV1URL(l.OMLXBaseURL); ok {
		return norm
	}
	return DefaultOMLXBaseURL
}

// EffectiveOMLXPort returns the validated loopback TCP port configured for Apple oMLX (default 8000).
func (l LocalLLMConfig) EffectiveOMLXPort() int {
	if _, port, ok := normalizeLoopbackV1URL(l.OMLXBaseURL); ok {
		return port
	}
	return DefaultOMLXPort
}

func normalizeLoopbackV1URL(rawURL string) (string, int, bool) {
	host, port, path, ok := parseStrictLoopbackBaseURL(rawURL)
	if !ok {
		return "", 0, false
	}
	switch path {
	case "", "/v1":
		if strings.Contains(host, ":") {
			return fmt.Sprintf("http://[%s]:%d/v1", host, port), port, true
		}
		return fmt.Sprintf("http://%s:%d/v1", host, port), port, true
	default:
		return "", 0, false
	}
}

// NormalizeOMLXLoopbackURL validates and canonicalizes an optional custom oMLX loopback base URL.
func NormalizeOMLXLoopbackURL(rawURL string) (string, bool) {
	norm, _, ok := normalizeLoopbackV1URL(rawURL)
	return norm, ok
}

// parseStrictLoopbackBaseURL validates that rawURL is a clean http:// loopback endpoint with an
// explicit port in [1024, 65535], no userinfo, no query, and no fragment.
func parseStrictLoopbackBaseURL(rawURL string) (host string, port int, cleanPath string, ok bool) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || !IsLoopbackEndpoint(trimmed) {
		return "", 0, "", false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return "", 0, "", false
	}
	if !strings.EqualFold(u.Scheme, "http") {
		return "", 0, "", false
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", 0, "", false
	}
	h := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if h != "127.0.0.1" && h != "localhost" && h != "::1" {
		return "", 0, "", false
	}
	portStr := u.Port()
	if portStr == "" {
		return "", 0, "", false
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1024 || p > 65535 {
		return "", 0, "", false
	}
	cleanPath = strings.TrimRight(strings.TrimSpace(u.Path), "/")
	return h, p, cleanPath, true
}

// LoopbackBaseURL returns the canonical 127.0.0.1 OpenAI-compatible base URL for this local runtime.
func (l LocalLLMConfig) LoopbackBaseURL() string {
	return l.LoopbackBaseURLForMode(l.EffectiveRuntimeMode())
}

// LoopbackBaseURLForMode returns the canonical loopback OpenAI-compatible base URL for mode.
func (l LocalLLMConfig) LoopbackBaseURLForMode(mode LocalRuntimeMode) string {
	switch mode {
	case LocalRuntimeOllama:
		return l.EffectiveOllamaBaseURL()
	case LocalRuntimeLMStudio:
		return l.EffectiveLMStudioBaseURL()
	case LocalRuntimeLemonade:
		return l.EffectiveLemonadeBaseURL()
	case LocalRuntimeOMLX:
		return l.EffectiveOMLXBaseURL()
	default:
		return fmt.Sprintf("http://127.0.0.1:%d/v1", l.EffectivePort())
	}
}

// EffectiveModelForMode returns the served/selected model identifier for the given local runtime mode.
// For external local runtimes, returns the persisted user choice (or DefaultOllamaVisionModel only as a
// placeholder when no custom selection is saved yet — callers must check live discovery before claiming readiness).
func (l LocalLLMConfig) EffectiveModelForMode(mode LocalRuntimeMode) string {
	switch mode {
	case LocalRuntimeOllama:
		if s := strings.TrimSpace(l.OllamaModel); s != "" {
			return s
		}
		return DefaultOllamaVisionModel
	case LocalRuntimeLMStudio:
		if s := strings.TrimSpace(l.LMStudioModel); s != "" {
			return s
		}
		return DefaultOllamaVisionModel
	case LocalRuntimeLemonade:
		if s := strings.TrimSpace(l.LemonadeModel); s != "" {
			return s
		}
		return DefaultOllamaVisionModel
	case LocalRuntimeOMLX:
		if s := strings.TrimSpace(l.OMLXModel); s != "" {
			return s
		}
		return DefaultOllamaVisionModel
	default:
		if spec, ok := LookupLocalModel(l.EffectiveModelID()); ok && strings.TrimSpace(spec.ServedModelName) != "" {
			return spec.ServedModelName
		}
		return DefaultOllamaVisionModel
	}
}

// HasEmbeddedPortConflict reports whether the configured embedded port collides with a reserved
// external local backend port (Ollama default/custom, LM Studio default/custom, Lemonade :13305,
// oMLX default :8000 or custom oMLX port) or whether any custom backend port collides with another.
func (l LocalLLMConfig) HasEmbeddedPortConflict() bool {
	p := l.EffectivePort()
	ollamaPort := l.EffectiveOllamaPort()
	lmstudioPort := l.EffectiveLMStudioPort()
	omlxPort := l.EffectiveOMLXPort()
	if p == DefaultOllamaPort || p == ollamaPort ||
		p == DefaultLMStudioPort || p == lmstudioPort ||
		p == DefaultLemonadePort ||
		p == DefaultOMLXPort || p == omlxPort {
		return true
	}
	if ollamaPort == lmstudioPort || ollamaPort == omlxPort ||
		ollamaPort == DefaultLMStudioPort || ollamaPort == DefaultLemonadePort || ollamaPort == DefaultOMLXPort {
		return true
	}
	if lmstudioPort == omlxPort ||
		lmstudioPort == DefaultOllamaPort || lmstudioPort == DefaultLemonadePort || lmstudioPort == DefaultOMLXPort {
		return true
	}
	if omlxPort == DefaultOllamaPort || omlxPort == DefaultLMStudioPort || omlxPort == DefaultLemonadePort {
		return true
	}
	return false
}

// MatchManagedLocalMode checks whether rawURL strictly matches one of Dive Makeup's five known local
// engine base URLs (embedded configured port, Ollama :11434, LM Studio :1234, Lemonade :13305 [/v1 or /api/v1],
// or oMLX :8000). Rejects URLs with userinfo/query/fragment/invalid ports and returns ("", false) on
// port ambiguity or arbitrary custom loopback ports (e.g. :8080) so hand-configured Custom endpoints are preserved.
func (l LocalLLMConfig) MatchManagedLocalMode(rawURL string) (LocalRuntimeMode, bool) {
	return l.matchManagedLocalURL(rawURL, false)
}

// MatchManagedLocalEndpointURL is like MatchManagedLocalMode but also accepts known OpenAI-compatible
// leaf endpoint paths (e.g. /v1/chat/completions, /v1/responses, /v1/models, /api/v1/chat/completions,
// /v1/audio/transcriptions, /v1/audio/speech) used after endpoint normalization.
func (l LocalLLMConfig) MatchManagedLocalEndpointURL(rawURL string) (LocalRuntimeMode, bool) {
	return l.matchManagedLocalURL(rawURL, true)
}

func (l LocalLLMConfig) matchManagedLocalURL(rawURL string, allowLeafPaths bool) (LocalRuntimeMode, bool) {
	if l.HasEmbeddedPortConflict() {
		return "", false
	}
	_, port, path, ok := parseStrictLoopbackBaseURL(rawURL)
	if !ok {
		return "", false
	}
	matchesPrefix := func(base string) bool {
		if path == base {
			return true
		}
		if !allowLeafPaths {
			return false
		}
		switch path {
		case base + "/chat/completions",
			base + "/responses",
			base + "/models",
			base + "/audio/transcriptions",
			base + "/audio/speech",
			base + "/messages":
			return true
		default:
			return false
		}
	}
	switch {
	case port == l.EffectivePort() && matchesPrefix("/v1"):
		return LocalRuntimeEmbedded, true
	case port == l.EffectiveOllamaPort() && matchesPrefix("/v1"):
		return LocalRuntimeOllama, true
	case port == l.EffectiveLMStudioPort() && matchesPrefix("/v1"):
		return LocalRuntimeLMStudio, true
	case port == DefaultLemonadePort && (matchesPrefix("/v1") || matchesPrefix("/api/v1")):
		return LocalRuntimeLemonade, true
	case port == l.EffectiveOMLXPort() && matchesPrefix("/v1"):
		return LocalRuntimeOMLX, true
	default:
		return "", false
	}
}

// ApplyDisableThinkingPayload injects backend-appropriate thinking-suppression parameters into an
// OpenAI-compatible chat-completions JSON payload without sending unknown vendor keys to strict
// official OpenAI endpoints (Issue #10, Issue #17). It delegates to ApplyDisableThinkingForModel
// using payload["model"] when present.
func ApplyDisableThinkingPayload(payload map[string]any, baseURL string, localCfg LocalLLMConfig) bool {
	return ApplyDisableThinkingForModel(payload, baseURL, modelFromPayload(payload), localCfg)
}

func modelFromPayload(payload map[string]any) string {
	if payload == nil {
		return ""
	}
	m, _ := payload["model"].(string)
	return m
}

func usesThinkingTypeDisabled(baseURL, model string) bool {
	if IsOpenCodeEndpoint(baseURL) {
		return true
	}
	if u, err := url.Parse(strings.TrimSpace(baseURL)); err == nil {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
		for _, dom := range []string{
			"deepseek.com",
			"bigmodel.cn",
			"volces.com",
			"volcengine.com",
			"moonshot.cn",
			"moonshot.ai",
			"minimax.io",
			"minimaxi.com",
		} {
			if host == dom || strings.HasSuffix(host, "."+dom) {
				return true
			}
		}
	}
	m := strings.ToLower(strings.TrimSpace(model))
	for _, tok := range []string{"deepseek", "glm-", "kimi-", "minimax", "doubao-", "mimo-", "step-", "hy4"} {
		if strings.Contains(m, tok) {
			return true
		}
	}
	return false
}

// ApplyDisableThinkingForModel injects host- and model-aware thinking-suppression fields:
//   - Strict official OpenAI (https://api.openai.com): skipped (uses reasoning_effort instead).
//   - Managed Ollama: sets "think": false only.
//   - Managed Apple oMLX, Embedded llama-server, LM Studio, AMD Lemonade: sets "chat_template_kwargs": {"enable_thinking": false} only.
//   - OpenCode Go endpoints (including loopback mock/proxy paths) and remote DeepSeek/GLM/Kimi/MiniMax/Doubao/MiMo/Step/HY4
//     hosts or models: sets "thinking": {"type": "disabled"} ONLY so strict validators do not reject unknown keys.
//   - Other loopback custom-port, DashScope/Bailian, SiliconFlow, ModelScope, or vLLM/SGLang endpoints:
//     sets both "chat_template_kwargs": {"enable_thinking": false} and "think": false.
func ApplyDisableThinkingForModel(payload map[string]any, baseURL, model string, localCfg LocalLLMConfig) bool {
	if payload == nil || IsOfficialOpenAIEndpoint(baseURL) {
		return false
	}
	if mode, ok := localCfg.MatchManagedLocalEndpointURL(baseURL); ok {
		switch mode {
		case LocalRuntimeOllama:
			payload["think"] = false
			return true
		default:
			payload["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
			return true
		}
	}
	if IsOpenCodeEndpoint(baseURL) || (!IsLoopbackEndpoint(baseURL) && usesThinkingTypeDisabled(baseURL, model)) {
		payload["thinking"] = map[string]any{"type": "disabled"}
		return true
	}
	payload["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	payload["think"] = false
	return true
}

// StripDisableThinkingPayload removes non-standard thinking-suppression fields for bounded HTTP 400/422 fallback retries.
func StripDisableThinkingPayload(payload map[string]any) {
	if payload == nil {
		return
	}
	delete(payload, "thinking")
	delete(payload, "think")
	delete(payload, "chat_template_kwargs")
}

// HasCuratedLlamaRuntime reports whether an official prebuilt llama-server archive exists for goos/goarch.
func HasCuratedLlamaRuntime(goos, goarch string) bool {
	_, ok := CuratedLlamaRuntime(goos, goarch)
	return ok
}

// Validate checks bounds and enum values for LocalLLMConfig.
func (l LocalLLMConfig) Validate() error {
	switch l.RuntimeMode {
	case "", LocalRuntimeEmbedded, LocalRuntimeOllama, LocalRuntimeLMStudio, LocalRuntimeLemonade, LocalRuntimeOMLX:
	default:
		return fmt.Errorf("%w: unsupported local_llm.runtime_mode %q", ErrInvalidConfig, l.RuntimeMode)
	}
	switch l.Accelerator {
	case "", LocalAccelAuto, LocalAccelMetal, LocalAccelVulkan, LocalAccelCUDA, LocalAccelCPU:
	default:
		return fmt.Errorf("%w: unsupported local_llm.accelerator %q", ErrInvalidConfig, l.Accelerator)
	}
	if err := validateShortIdentifier("local_llm.active_model_id", l.ActiveModelID, maxModelNameLen, false); err != nil {
		return err
	}
	if err := validateShortIdentifier("local_llm.ollama_model", l.OllamaModel, maxModelNameLen, false); err != nil {
		return err
	}
	if err := validateShortIdentifier("local_llm.lmstudio_model", l.LMStudioModel, maxModelNameLen, false); err != nil {
		return err
	}
	if err := validateShortIdentifier("local_llm.lemonade_model", l.LemonadeModel, maxModelNameLen, false); err != nil {
		return err
	}
	if err := validateShortIdentifier("local_llm.omlx_model", l.OMLXModel, maxModelNameLen, false); err != nil {
		return err
	}
	if s := strings.TrimSpace(l.OllamaBaseURL); s != "" {
		_, ollamaPort, ok := normalizeLoopbackV1URL(s)
		if !ok {
			return fmt.Errorf("%w: local_llm.ollama_base_url must be a strict http:// loopback endpoint with port in [1024, 65535] and /v1 path", ErrInvalidConfig)
		}
		if ollamaPort == DefaultLMStudioPort || ollamaPort == l.EffectiveLMStudioPort() ||
			ollamaPort == DefaultLemonadePort || ollamaPort == DefaultOMLXPort ||
			ollamaPort == l.EffectiveOMLXPort() || ollamaPort == l.EffectivePort() {
			return fmt.Errorf("%w: local_llm.ollama_base_url port %d conflicts with another managed local backend port", ErrInvalidConfig, ollamaPort)
		}
	}
	if s := strings.TrimSpace(l.LMStudioBaseURL); s != "" {
		_, lmstudioPort, ok := normalizeLoopbackV1URL(s)
		if !ok {
			return fmt.Errorf("%w: local_llm.lmstudio_base_url must be a strict http:// loopback endpoint with port in [1024, 65535] and /v1 path", ErrInvalidConfig)
		}
		if lmstudioPort == DefaultOllamaPort || lmstudioPort == l.EffectiveOllamaPort() ||
			lmstudioPort == DefaultLemonadePort || lmstudioPort == DefaultOMLXPort ||
			lmstudioPort == l.EffectiveOMLXPort() || lmstudioPort == l.EffectivePort() {
			return fmt.Errorf("%w: local_llm.lmstudio_base_url port %d conflicts with another managed local backend port", ErrInvalidConfig, lmstudioPort)
		}
	}
	if s := strings.TrimSpace(l.LemonadeBaseURL); s != "" {
		if _, ok := normalizeLemonadeLoopbackURL(s); !ok {
			return fmt.Errorf("%w: local_llm.lemonade_base_url must be http://127.0.0.1:13305/v1 or /api/v1", ErrInvalidConfig)
		}
	}
	if s := strings.TrimSpace(l.OMLXBaseURL); s != "" {
		_, omlxPort, ok := normalizeLoopbackV1URL(s)
		if !ok {
			return fmt.Errorf("%w: local_llm.omlx_base_url must be a strict http:// loopback endpoint with port in [1024, 65535] and /v1 path", ErrInvalidConfig)
		}
		if omlxPort == DefaultOllamaPort || omlxPort == l.EffectiveOllamaPort() ||
			omlxPort == DefaultLMStudioPort || omlxPort == l.EffectiveLMStudioPort() ||
			omlxPort == DefaultLemonadePort || omlxPort == l.EffectivePort() {
			return fmt.Errorf("%w: local_llm.omlx_base_url port %d conflicts with another managed local backend port", ErrInvalidConfig, omlxPort)
		}
	}
	if len(strings.TrimSpace(l.CustomGGUFPath)) > maxCustomURLLen {
		return fmt.Errorf("%w: local_llm.custom_gguf_path too long", ErrInvalidConfig)
	}
	if len(strings.TrimSpace(l.CustomMMProjPath)) > maxCustomURLLen {
		return fmt.Errorf("%w: local_llm.custom_mmproj_path too long", ErrInvalidConfig)
	}
	if l.Port != 0 && (l.Port < 1024 || l.Port > 65535) {
		return fmt.Errorf("%w: local_llm.port must be in [1024, 65535]", ErrInvalidConfig)
	}
	if l.Port != 0 && l.HasEmbeddedPortConflict() {
		return fmt.Errorf("%w: local_llm.port %d conflicts with reserved external local backend port", ErrInvalidConfig, l.Port)
	}
	if l.ContextSize != 0 && (l.ContextSize < 2048 || l.ContextSize > 131072) {
		return fmt.Errorf("%w: local_llm.context_size must be in [2048, 131072]", ErrInvalidConfig)
	}
	return nil
}

// LocalModelSpec describes a curated, Apache-2.0 / MIT-licensed GGUF + mmproj vision model
// supported by Dive Makeup's embedded llama-server manager (Thin on-demand download & Bundled preloaded pack).
type LocalModelSpec struct {
	ID              string `json:"id"`
	DisplayName     string `json:"display_name"`
	ServedModelName string `json:"served_model_name"`
	License         string `json:"license"`
	SizeGB          string `json:"size_gb"`
	MinRAMGB        int    `json:"min_ram_gb"`
	Vision          bool   `json:"vision"`
	Recommended     bool   `json:"recommended,omitempty"`
	GGUFFile        string `json:"gguf_file"`
	GGUFURL         string `json:"gguf_url"`
	GGUFMirrorURL   string `json:"gguf_mirror_url"`
	GGUFSHA256      string `json:"gguf_sha256,omitempty"`
	MMProjFile      string `json:"mmproj_file,omitempty"`
	MMProjURL       string `json:"mmproj_url,omitempty"`
	MMProjMirrorURL string `json:"mmproj_mirror_url,omitempty"`
	MMProjSHA256    string `json:"mmproj_sha256,omitempty"`
	SummaryEN       string `json:"summary_en"`
	SummaryZH       string `json:"summary_zh"`
}

// LlamaRuntimeSpec describes a verified, pinned MIT llama.cpp server binary release for one OS/arch.
type LlamaRuntimeSpec struct {
	Tag        string
	OS         string
	Arch       string
	Archive    string // "tar.gz" or "zip"
	BinaryName string // "llama-server" or "llama-server.exe"
	URL        string
	SHA256     string
	License    string
}

const PinnedLlamaCppTag = "b13435"

var curatedLlamaRuntimes = []LlamaRuntimeSpec{
	{
		Tag:        PinnedLlamaCppTag,
		OS:         "darwin",
		Arch:       "arm64",
		Archive:    "tar.gz",
		BinaryName: "llama-server",
		URL:        "https://github.com/ggml-org/llama.cpp/releases/download/b13435/llama-b13435-bin-macos-arm64.tar.gz",
		SHA256:     "b8fc9481304339d3cc5f65765c15a586ac23685a889e7f1c0d72a2e3218240b4",
		License:    "MIT",
	},
	{
		Tag:        PinnedLlamaCppTag,
		OS:         "windows",
		Arch:       "amd64",
		Archive:    "zip",
		BinaryName: "llama-server.exe",
		URL:        "https://github.com/ggml-org/llama.cpp/releases/download/b13435/llama-b13435-bin-win-vulkan-x64.zip",
		SHA256:     "3944d9c22ea564b768eff65086dd701686912b9d4c4f88306dff6fe9c35fffc4",
		License:    "MIT",
	},
	{
		Tag:        PinnedLlamaCppTag,
		OS:         "windows",
		Arch:       "arm64",
		Archive:    "zip",
		BinaryName: "llama-server.exe",
		URL:        "https://github.com/ggml-org/llama.cpp/releases/download/b13435/llama-b13435-bin-win-vulkan-arm64.zip",
		SHA256:     "b8fa762e2f71820b6a65097eb5a9cdef511e2dc034b1e46863fc2bdb7da24d2d",
		License:    "MIT",
	},
	{
		Tag:        PinnedLlamaCppTag,
		OS:         "linux",
		Arch:       "amd64",
		Archive:    "tar.gz",
		BinaryName: "llama-server",
		URL:        "https://github.com/ggml-org/llama.cpp/releases/download/b13435/llama-b13435-bin-ubuntu-vulkan-x64.tar.gz",
		SHA256:     "ee501b9984abf969c13f98bf05b71046f8d15020fcf7049af11bc17769afc2e4",
		License:    "MIT",
	},
	{
		Tag:        PinnedLlamaCppTag,
		OS:         "linux",
		Arch:       "arm64",
		Archive:    "tar.gz",
		BinaryName: "llama-server",
		URL:        "https://github.com/ggml-org/llama.cpp/releases/download/b13435/llama-b13435-bin-ubuntu-vulkan-arm64.tar.gz",
		SHA256:     "3b9613b5b50d0c5ee24569d3d41596fb12e646ced50109d9040982dc6a529394",
		License:    "MIT",
	},
}

// CuratedLlamaRuntime returns the verified pinned MIT llama.cpp server release for (goos, goarch).
func CuratedLlamaRuntime(goos, goarch string) (LlamaRuntimeSpec, bool) {
	osNorm := strings.ToLower(strings.TrimSpace(goos))
	archNorm := strings.ToLower(strings.TrimSpace(goarch))
	for _, r := range curatedLlamaRuntimes {
		if r.OS == osNorm && r.Arch == archNorm {
			return r, true
		}
	}
	return LlamaRuntimeSpec{}, false
}

var curatedLocalModels = []LocalModelSpec{
	{
		ID:              "qwen3-vl-4b-q4",
		DisplayName:     "Qwen3-VL 4B Instruct (Q4_K_M + mmproj)",
		ServedModelName: "qwen3-vl:4b",
		License:         "Apache-2.0",
		SizeGB:          "2.95 GB",
		MinRAMGB:        6,
		Vision:          true,
		Recommended:     true,
		GGUFFile:        "Qwen3VL-4B-Instruct-Q4_K_M.gguf",
		GGUFURL:         "https://huggingface.co/Qwen/Qwen3-VL-4B-Instruct-GGUF/resolve/main/Qwen3VL-4B-Instruct-Q4_K_M.gguf",
		GGUFMirrorURL:   "https://hf-mirror.com/Qwen/Qwen3-VL-4B-Instruct-GGUF/resolve/main/Qwen3VL-4B-Instruct-Q4_K_M.gguf",
		GGUFSHA256:      "66358cb18bb6b3b1b6675aa412c7a88ef01d228f481184d13668e5201c730a0a",
		MMProjFile:      "mmproj-Qwen3VL-4B-Instruct-Q8_0.gguf",
		MMProjURL:       "https://huggingface.co/Qwen/Qwen3-VL-4B-Instruct-GGUF/resolve/main/mmproj-Qwen3VL-4B-Instruct-Q8_0.gguf",
		MMProjMirrorURL: "https://hf-mirror.com/Qwen/Qwen3-VL-4B-Instruct-GGUF/resolve/main/mmproj-Qwen3VL-4B-Instruct-Q8_0.gguf",
		MMProjSHA256:    "30ba2c7dd3127a4561b6cba9d13d0f711c91bdb38742e2f56d73c8cb596bd06d",
		SummaryEN:       "Best balanced local vision model (6 GB RAM); strong Chinese/English OCR & UI grounding.",
		SummaryZH:       "推荐平衡档（需 6 GB 内存）；中英文 OCR 与界面元素定位均优秀，可同时担任主视觉、L1 决策与 L2 定位。",
	},
	{
		ID:              "gemma4-e4b-q4",
		DisplayName:     "Gemma 4 E4B Vision (Q4_0 + mmproj)",
		ServedModelName: "gemma4:e4b",
		License:         "Apache-2.0",
		SizeGB:          "5.15 GB",
		MinRAMGB:        8,
		Vision:          true,
		GGUFFile:        "gemma-4-E4B-it-Q4_0.gguf",
		GGUFURL:         "https://huggingface.co/ggml-org/gemma-4-E4B-it-GGUF/resolve/main/gemma-4-E4B-it-Q4_0.gguf",
		GGUFMirrorURL:   "https://hf-mirror.com/ggml-org/gemma-4-E4B-it-GGUF/resolve/main/gemma-4-E4B-it-Q4_0.gguf",
		GGUFSHA256:      "a555b900214b477d8880e7832e0b8925e139b0159640036b09fe472b6f2097f2",
		MMProjFile:      "mmproj-gemma-4-E4B-it-Q8_0.gguf",
		MMProjURL:       "https://huggingface.co/ggml-org/gemma-4-E4B-it-GGUF/resolve/main/mmproj-gemma-4-E4B-it-Q8_0.gguf",
		MMProjMirrorURL: "https://hf-mirror.com/ggml-org/gemma-4-E4B-it-GGUF/resolve/main/mmproj-gemma-4-E4B-it-Q8_0.gguf",
		MMProjSHA256:    "9257f21a0f5358204b4a612cff83fad2e56412f4f607f0049331ce60c0cf9d34",
		SummaryEN:       "Google Apache-2.0 native multimodal model (8 GB RAM); crisp English & developer UI reasoning.",
		SummaryZH:       "Google Apache-2.0 原生多模态小模型（需 8 GB 内存）；英文、代码与开发工具界面理解极佳。",
	},
	{
		ID:              "qwen3-vl-8b-q4",
		DisplayName:     "Qwen3-VL 8B Instruct (Q4_K_M + mmproj)",
		ServedModelName: "qwen3-vl:8b",
		License:         "Apache-2.0",
		SizeGB:          "5.78 GB",
		MinRAMGB:        12,
		Vision:          true,
		GGUFFile:        "Qwen3VL-8B-Instruct-Q4_K_M.gguf",
		GGUFURL:         "https://huggingface.co/Qwen/Qwen3-VL-8B-Instruct-GGUF/resolve/main/Qwen3VL-8B-Instruct-Q4_K_M.gguf",
		GGUFMirrorURL:   "https://hf-mirror.com/Qwen/Qwen3-VL-8B-Instruct-GGUF/resolve/main/Qwen3VL-8B-Instruct-Q4_K_M.gguf",
		GGUFSHA256:      "67d1659bfe71b89d50b45a4ad1a9e5b997e5bb16ce5da66a6a6167abd569e9e2",
		MMProjFile:      "mmproj-Qwen3VL-8B-Instruct-Q8_0.gguf",
		MMProjURL:       "https://huggingface.co/Qwen/Qwen3-VL-8B-Instruct-GGUF/resolve/main/mmproj-Qwen3VL-8B-Instruct-Q8_0.gguf",
		MMProjMirrorURL: "https://hf-mirror.com/Qwen/Qwen3-VL-8B-Instruct-GGUF/resolve/main/mmproj-Qwen3VL-8B-Instruct-Q8_0.gguf",
		MMProjSHA256:    "c6ba85508d82f42590e6eb77d5340369ab6fecf107a7561d809523d8aa5f3bfd",
		SummaryEN:       "High-accuracy local flagship vision model (12+ GB RAM); ideal for dense dashboards and multi-step planning.",
		SummaryZH:       "高精度本地旗舰视觉模型（需 12 GB+ 内存）；适合复杂后台报表与长链路离线规划。",
	},
}

// CuratedLocalModels returns a copy of Dive Makeup's verified local vision GGUF catalog.
func CuratedLocalModels() []LocalModelSpec {
	out := make([]LocalModelSpec, len(curatedLocalModels))
	copy(out, curatedLocalModels)
	return out
}

// LookupLocalModel looks up a curated local model by ID or ServedModelName (case-insensitive).
func LookupLocalModel(id string) (LocalModelSpec, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range curatedLocalModels {
		if strings.ToLower(spec.ID) == norm || strings.ToLower(spec.ServedModelName) == norm {
			return spec, true
		}
	}
	return LocalModelSpec{}, false
}
