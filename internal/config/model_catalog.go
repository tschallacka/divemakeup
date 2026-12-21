package config

import (
	"net/url"
	"strings"
)

// CapabilityState explicitly distinguishes verified support, verified lack of support,
// and unverified/unknown status (never guessing unsupported features as supported).
type CapabilityState string

const (
	CapSupported   CapabilityState = "supported"
	CapUnsupported CapabilityState = "unsupported"
	CapUnknown     CapabilityState = "unknown"
)

// ModelCapabilityEntry records verified modality and tool-calling capabilities for a known model ID.
type ModelCapabilityEntry struct {
	ModelID         string          `json:"model_id"`
	Provider        ProviderID      `json:"provider"`
	AudioInOut      CapabilityState `json:"audio_in_out"`
	ScreenVision    CapabilityState `json:"screen_vision"`
	FunctionCalling CapabilityState `json:"function_calling"`
	TypedTextInput  CapabilityState `json:"typed_text_input"`
	RecommendedTier string          `json:"recommended_tier"`
	HarnessGuidance string          `json:"harness_guidance"`
	VideoFCWarning  string          `json:"video_fc_warning,omitempty"`
}

var knownModelCatalog = []ModelCapabilityEntry{
	{
		ModelID:         DefaultQwenModel,
		Provider:        ProviderQwen,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Official Alibaba Cloud Model Studio Qwen3.8-Omni-Flash-Realtime (verified 2026-12, regions: cn, intl).",
	},
	{
		ModelID:         "qwen3.5-omni-plus-realtime",
		Provider:        ProviderQwen,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Official Alibaba Cloud Model Studio Qwen3.5-Omni-Plus-Realtime (verified 2026-12, regions: cn, intl).",
	},
	{
		ModelID:         "qwen3.5-omni-flash-realtime",
		Provider:        ProviderQwen,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Official Alibaba Cloud Model Studio Qwen3.5-Omni-Flash-Realtime (verified 2026-12, regions: cn, intl).",
	},
	{
		ModelID:         DefaultGeminiModel,
		Provider:        ProviderGemini,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Recommended primary realtime executor with strong spoken barge-in recovery (verified 2026-12).",
	},
	{
		ModelID:         "gemini-3.8-live",
		Provider:        ProviderGemini,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Official Gemini 3.8 Live multimodal realtime model (verified 2026-12).",
	},
	{
		ModelID:         DefaultOpenAIModel,
		Provider:        ProviderOpenAI,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "candidate_realtime",
		HarnessGuidance: "Native WebSocket realtime adapter verified against wire contract tests (verified 2026-12).",
	},
	{
		ModelID:         "gpt-realtime-2.1-mini",
		Provider:        ProviderOpenAI,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "candidate_realtime",
		HarnessGuidance: "Official OpenAI Realtime 2.1 Mini low-cost multimodal realtime model (verified 2026-12).",
	},
	{
		ModelID:         "gpt-live-1.1",
		Provider:        ProviderOpenAI,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "candidate_realtime",
		HarnessGuidance: "Official OpenAI GPT-Live 1.1 realtime multimodal model (verified 2026-12).",
	},
	{
		ModelID:         "glm-realtime-flash",
		Provider:        ProviderCustom,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapUnsupported,
		TypedTextInput:  CapUnknown,
		RecommendedTier: "unsupported_video_fc",
		HarnessGuidance: "Do not use for tool-calling screen automation.",
		VideoFCWarning:  "GLM-Realtime Flash lacks Function Calling in video mode; use Qwen3.8-Omni, Gemini 4 Live, or OpenAI Realtime instead.",
	},
	{
		ModelID:         DefaultDoubaoModel,
		Provider:        ProviderDoubao,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Native Doubao-Seed-Realtime-1.0 (model 1.3.0.0) JSON V3 realtime adapter on wss://openspeech.bytedance.com/api/v3/realtime with separate X-Api-Key credential isolation.",
	},
	{
		ModelID:         "doubao-seed-realtime-1.0",
		Provider:        ProviderDoubao,
		AudioInOut:      CapSupported,
		ScreenVision:    CapSupported,
		FunctionCalling: CapSupported,
		TypedTextInput:  CapSupported,
		RecommendedTier: "primary_realtime",
		HarnessGuidance: "Alias for native Doubao-Seed-Realtime-1.0 (session.model 1.3.0.0) JSON V3 realtime adapter.",
	},
}

// LookupModelCapability returns known capability metadata for modelID (case-insensitive).
// Unknown models return an entry populated with CapUnknown (never falsely claiming support).
func LookupModelCapability(modelID string) (ModelCapabilityEntry, bool) {
	norm := strings.ToLower(strings.TrimSpace(modelID))
	for _, entry := range knownModelCatalog {
		if strings.ToLower(entry.ModelID) == norm {
			return entry, true
		}
	}
	if strings.Contains(norm, "glm-realtime") {
		for _, entry := range knownModelCatalog {
			if entry.ModelID == "glm-realtime-flash" {
				cp := entry
				cp.ModelID = strings.TrimSpace(modelID)
				return cp, true
			}
		}
	}
	return ModelCapabilityEntry{
		ModelID:         strings.TrimSpace(modelID),
		AudioInOut:      CapUnknown,
		ScreenVision:    CapUnknown,
		FunctionCalling: CapUnknown,
		TypedTextInput:  CapUnknown,
		RecommendedTier: "custom_unverified",
		HarnessGuidance: "Custom model capabilities are unverified; run connectivity probe and keep M1 Read-Only or Standard approval tier.",
	}, false
}

// KnownRealtimeCatalog returns a copy of all documented realtime model entries.
func KnownRealtimeCatalog() []ModelCapabilityEntry {
	out := make([]ModelCapabilityEntry, len(knownModelCatalog))
	copy(out, knownModelCatalog)
	return out
}

// Single Source of Truth verified preset model IDs for built-in UI quick chips (v0.5.2).
// Custom text inputs always remain open for arbitrary user-entered model IDs.
func QwenRealtimePresets() []string {
	return []string{
		"qwen3.8-omni-flash-realtime",
		"qwen3.5-omni-plus-realtime",
		"qwen3.5-omni-flash-realtime",
	}
}

func GeminiRealtimePresets() []string {
	return []string{
		"gemini-4-live",
		"gemini-3.8-live",
	}
}

func OpenAIRealtimePresets() []string {
	return []string{
		"gpt-realtime-2.1",
		"gpt-realtime-2.1-mini",
		"gpt-live-1.1",
	}
}

func DoubaoRealtimePresets() []string {
	return []string{
		"1.3.0.0",
	}
}

func ClefDecisionPresets() []string {
	return []string{
		"@cf/cloudflare/clef-flash",
		"@cf/cloudflare/clef-2",
	}
}

// GroundingCloudPreset describes a verified cloud vision-grounding endpoint preset.
type GroundingCloudPreset struct {
	ID       string
	Label    string
	BaseURL  string
	Model    string
	FreeTier bool
}

func GroundingCloudPresets() []GroundingCloudPreset {
	return []GroundingCloudPreset{
		{ID: "siliconflow_qwen3vl", Label: "SiliconFlow Qwen3-VL", BaseURL: "https://api.siliconflow.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", FreeTier: true},
		{ID: "openrouter_free", Label: "OpenRouter Free", BaseURL: "https://openrouter.ai/api/v1", Model: "openrouter/free", FreeTier: true},
		{ID: "openrouter_gemini35", Label: "OpenRouter Gemini 3.5 Flash", BaseURL: "https://openrouter.ai/api/v1", Model: "google/gemini-3.5-flash"},
		{ID: "bigmodel_glm5v_turbo", Label: "Zhipu GLM-5V-Turbo", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-5V-Turbo"},
		{ID: "bigmodel_glm46v", Label: "Zhipu GLM-4.6V", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-4.6V"},
		{ID: "modelscope_qwen3vl", Label: "ModelScope Qwen3-VL", BaseURL: "https://api-inference.modelscope.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", FreeTier: true},
		{ID: "vercel_gpt62", Label: "Vercel AI Gateway gpt-6.2-sol", BaseURL: "https://ai-gateway.vercel.sh/v1", Model: "gpt-6.2-sol"},
	}
}

// CloudModelPreset describes a verified OpenAI/Anthropic-compatible cloud HTTP preset.
type CloudModelPreset struct {
	ID       string
	Label    string
	BaseURL  string
	Model    string
	Protocol CustomProtocol
	FreeTier bool
}

// PlannerCloudPresets returns curated L3 Planner HTTP model presets.
func PlannerCloudPresets() []CloudModelPreset {
	return []CloudModelPreset{
		{ID: "deepseek_flash", Label: "DeepSeek Flash", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-flash", Protocol: CustomProtocolOpenAI},
		{ID: "deepseek_v4_pro", Label: "DeepSeek V4 Pro", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-v4-pro", Protocol: CustomProtocolOpenAI},
		{ID: "openrouter_free", Label: "OpenRouter Free", BaseURL: "https://openrouter.ai/api/v1", Model: "openrouter/free", Protocol: CustomProtocolOpenAI, FreeTier: true},
		{ID: "openrouter_sonnet", Label: "OpenRouter Claude Sonnet 5.5", BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-sonnet-5-5", Protocol: CustomProtocolOpenAI},
		{ID: "openrouter_gpt62", Label: "OpenRouter gpt-6.2-sol", BaseURL: "https://openrouter.ai/api/v1", Model: "openai/gpt-6.2-sol", Protocol: CustomProtocolOpenAI},
		{ID: "bigmodel_glm54", Label: "Zhipu GLM-5.4", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-5.4", Protocol: CustomProtocolOpenAI},
		{ID: "bigmodel_glm5v_turbo", Label: "Zhipu GLM-5V-Turbo", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-5V-Turbo", Protocol: CustomProtocolOpenAI},
		{ID: "bigmodel_glm46v", Label: "Zhipu GLM-4.6V", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-4.6V", Protocol: CustomProtocolOpenAI},
		{ID: "modelscope_qwen3vl", Label: "ModelScope Qwen3-VL", BaseURL: "https://api-inference.modelscope.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", Protocol: CustomProtocolOpenAI, FreeTier: true},
		{ID: "siliconflow_qwen3vl", Label: "SiliconFlow Qwen3-VL", BaseURL: "https://api.siliconflow.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", Protocol: CustomProtocolOpenAI, FreeTier: true},
		{ID: "vercel_gpt62", Label: "Vercel AI Gateway gpt-6.2-sol", BaseURL: "https://ai-gateway.vercel.sh/v1", Model: "gpt-6.2-sol", Protocol: CustomProtocolOpenAI},
	}
}

// CustomPrimaryPresets returns curated cloud primary HTTP vision/chat presets.
// Labels stay concise so the 3 collapsed chips + expand pill fit cleanly on a single row at 920px.
func CustomPrimaryPresets() []CloudModelPreset {
	return []CloudModelPreset{
		{ID: "deepseek_flash", Label: "DeepSeek Flash", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-flash", Protocol: CustomProtocolOpenAI},
		{ID: "openrouter_free", Label: "OpenRouter Free", BaseURL: "https://openrouter.ai/api/v1", Model: "openrouter/free", Protocol: CustomProtocolOpenAI, FreeTier: true},
		{ID: "bigmodel_glm5v_turbo", Label: "GLM-5V-Turbo", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-5V-Turbo", Protocol: CustomProtocolOpenAI},
		{ID: "openrouter_gemini35", Label: "Gemini 3.5 (OR)", BaseURL: "https://openrouter.ai/api/v1", Model: "google/gemini-3.5-flash", Protocol: CustomProtocolOpenAI},
		{ID: "bigmodel_glm46v", Label: "GLM-4.6V", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-4.6V", Protocol: CustomProtocolOpenAI},
		{ID: "modelscope_qwen3vl", Label: "ModelScope VL", BaseURL: "https://api-inference.modelscope.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", Protocol: CustomProtocolOpenAI, FreeTier: true},
		{ID: "siliconflow_qwen3vl", Label: "SiliconFlow VL", BaseURL: "https://api.siliconflow.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", Protocol: CustomProtocolOpenAI, FreeTier: true},
		{ID: "vercel_gpt62", Label: "Vercel gpt-6.2", BaseURL: "https://ai-gateway.vercel.sh/v1", Model: "gpt-6.2-sol", Protocol: CustomProtocolOpenAI},
	}
}

// CLIBridgeModelPresets returns common quick-pick model IDs for each supported CLI bridge.
// Leaving Planner.CLIBridgeModel empty always defers to the CLI's own default model, and
// users may enter any valid custom model ID manually.
func CLIBridgeModelPresets(bridge CLIBridgeKind) []string {
	switch CLIBridgeKind(strings.ToLower(strings.TrimSpace(string(bridge)))) {
	case CLIBridgeCodex:
		return []string{"gpt-5-codex", "gpt-5.3-codex", "gpt-5"}
	case CLIBridgeOpenCode:
		return []string{"anthropic/claude-sonnet-4-5", "openai/gpt-5", "google/gemini-2.5-pro"}
	case CLIBridgeClaude:
		return []string{"sonnet", "opus", "haiku"}
	case CLIBridgePi:
		return []string{"anthropic/claude-sonnet-4-5", "openai/gpt-5", "deepseek/deepseek-flash"}
	case CLIBridgeAgy:
		return []string{"gemini-2.5-pro", "gemini-2.5-flash", "claude-sonnet-4-5"}
	case CLIBridgeKimi:
		return []string{"kimi-k2-thinking", "kimi-k2-turbo-preview"}
	case CLIBridgeCursor:
		return []string{"auto", "sonnet-4.5", "gpt-5"}
	case CLIBridgeCopilot:
		return []string{"claude-sonnet-4.5", "gpt-5", "gemini-2.5-pro"}
	case CLIBridgeGemini:
		return []string{"gemini-2.5-pro", "gemini-2.5-flash"}
	case CLIBridgeQoder:
		return []string{"auto", "efficient", "performance"}
	case CLIBridgeCodeBuddy:
		return []string{"deepseek-v3", "claude-sonnet-4.5"}
	case CLIBridgeQwenCode:
		return []string{"qwen3-coder-plus", "qwen3-coder-flash"}
	default:
		return nil
	}
}

// SpeechSTTPreset describes a verified speech-to-text preset.
type SpeechSTTPreset struct {
	ID       string
	Provider SpeechSTTProvider
	BaseURL  string
	Model    string
	FreeTier bool
}

func SpeechSTTPresets() []SpeechSTTPreset {
	return []SpeechSTTPreset{
		{ID: "local_whisper", Provider: SpeechSTTLocalWhisper, BaseURL: DefaultSTTBaseURL, Model: DefaultSTTModel},
		{ID: "local_lemonade_stt", Provider: SpeechSTTLocalWhisper, BaseURL: DefaultLemonadeBaseURL, Model: DefaultLemonadeSTTModel},
		{ID: "groq_whisper", Provider: SpeechSTTOpenAICompat, BaseURL: "https://api.groq.com/openai/v1", Model: "whisper-large-v3", FreeTier: true},
		{ID: "openai_whisper", Provider: SpeechSTTOpenAICompat, BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini-transcribe"},
	}
}

// SpeechTTSPreset describes a verified text-to-speech preset.
type SpeechTTSPreset struct {
	ID       string
	Provider SpeechTTSProvider
	BaseURL  string
	Model    string
	Voice    string
}

func SpeechTTSPresets() []SpeechTTSPreset {
	return []SpeechTTSPreset{
		{ID: "local_lemonade_tts", Provider: SpeechTTSLocalHTTP, BaseURL: DefaultLemonadeBaseURL, Model: DefaultLemonadeTTSModel, Voice: "alloy"},
		{ID: "local_kokoro_tts", Provider: SpeechTTSLocalHTTP, BaseURL: DefaultKokoroTTSBaseURL, Model: DefaultKokoroTTSModel, Voice: DefaultKokoroTTSVoice},
		{ID: "openai_tts", Provider: SpeechTTSOpenAICompat, BaseURL: DefaultTTSBaseURL, Model: DefaultTTSModel, Voice: DefaultTTSVoice},
	}
}

// FreeTierGuideURL returns the official Dive Makeup documentation page listing verified
// free-tier LLM API providers, quotas, and privacy caveats for the given language code.
func FreeTierGuideURL(lang string) string {
	switch NormalizeLanguageCode(lang) {
	case "zh", "zh-TW":
		return "https://dive.makeup/zh/docs/models/free-tiers"
	default:
		return "https://dive.makeup/docs/models/free-tiers"
	}
}

// DecisionPresetEntry describes a curated 2026 L1 fast-decision model preset (12+ verified options).
type DecisionPresetEntry struct {
	ID       string
	Label    string
	Backend  DecisionBackend
	BaseURL  string
	Model    string
	FreeTier bool
	Local    bool
}

var decisionPresets2026 = []DecisionPresetEntry{
	{ID: "gemini_dec2", Label: "Gemini Decision 2", Backend: DecisionBackendGemini, Model: DefaultDecisionGeminiModel},
	{ID: "openai_luna", Label: "OpenAI gpt-6-luna", Backend: DecisionBackendOpenAI, BaseURL: DefaultDecisionOpenAIURL, Model: DefaultDecisionOpenAIModel},
	{ID: "clef_flash", Label: "Cloudflare Clef Flash", Backend: DecisionBackendClef, Model: DefaultDecisionClefModel, FreeTier: true},
	{ID: "clef_2", Label: "Cloudflare Clef 2", Backend: DecisionBackendClef, Model: "@cf/cloudflare/clef-2", FreeTier: true},
	{ID: "openrouter_jev", Label: "OpenRouter TypeSafe Jev", Backend: DecisionBackendJev, BaseURL: DefaultDecisionJevURL, Model: DefaultDecisionJevModel},
	{ID: "deepseek_flash", Label: "DeepSeek Flash (V4.1)", Backend: DecisionBackendStructured, BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-flash"},
	{ID: "gemini_flash_lite", Label: "Gemini 3.5 Flash-Lite", Backend: DecisionBackendStructured, BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-3.5-flash-lite", FreeTier: true},
	{ID: "qwen38_flash", Label: "Qwen3.8 Flash", Backend: DecisionBackendStructured, BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen3.8-flash", FreeTier: true},
	{ID: "groq_llama", Label: "Groq Llama 3.3 70B", Backend: DecisionBackendStructured, BaseURL: "https://api.groq.com/openai/v1", Model: "llama-3.3-70b-versatile", FreeTier: true},
	{ID: "siliconflow_qwen3vl", Label: "SiliconFlow Qwen3-VL", Backend: DecisionBackendStructured, BaseURL: "https://api.siliconflow.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", FreeTier: true},
	{ID: "openrouter_free", Label: "OpenRouter Free Router", Backend: DecisionBackendStructured, BaseURL: "https://openrouter.ai/api/v1", Model: "openrouter/free", FreeTier: true},
	{ID: "bigmodel_glm46v", Label: "Zhipu GLM-4.6V", Backend: DecisionBackendStructured, BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "GLM-4.6V"},
	{ID: "modelscope_qwen3vl", Label: "ModelScope Qwen3-VL", Backend: DecisionBackendStructured, BaseURL: "https://api-inference.modelscope.cn/v1", Model: "Qwen/Qwen3-VL-8B-Instruct", FreeTier: true},
	{ID: "vercel_gpt62", Label: "Vercel AI Gateway gpt-6.2-sol", Backend: DecisionBackendStructured, BaseURL: "https://ai-gateway.vercel.sh/v1", Model: "gpt-6.2-sol"},
	{ID: "local_embedded", Label: "Local Built-in", Backend: DecisionBackendStructured, BaseURL: "http://127.0.0.1:18492/v1", Model: DefaultOllamaVisionModel, Local: true},
	{ID: "local_ollama", Label: "Ollama", Backend: DecisionBackendStructured, BaseURL: "http://127.0.0.1:11434/v1", Model: DefaultOllamaVisionModel, Local: true},
	{ID: "local_lmstudio", Label: "LM Studio", Backend: DecisionBackendStructured, BaseURL: "http://127.0.0.1:1234/v1", Model: DefaultOllamaVisionModel, Local: true},
	{ID: "local_lemonade", Label: "Lemonade", Backend: DecisionBackendStructured, BaseURL: DefaultLemonadeBaseURL, Model: DefaultOllamaVisionModel, Local: true},
	{ID: "local_omlx", Label: "oMLX", Backend: DecisionBackendStructured, BaseURL: DefaultOMLXBaseURL, Model: DefaultOllamaVisionModel, Local: true},
}

// DecisionPresets returns a copy of all verified 2026 L1 Decision model presets.
func DecisionPresets() []DecisionPresetEntry {
	out := make([]DecisionPresetEntry, len(decisionPresets2026))
	copy(out, decisionPresets2026)
	return out
}

func endpointHost(rawURL, defaultURL string) string {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		u = strings.TrimSpace(defaultURL)
	}
	parsed, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// MigrateDeprecatedModelIDs upgrades retired upstream model IDs (such as DeepSeek's retired
// deepseek-chat / deepseek-reasoner as of 2026-07-24) to their verified current equivalents
// ONLY when the configured endpoint targets the issuing official provider host, so custom
// gateways, proxies, and local servers that still serve legacy aliases are never broken.
func MigrateDeprecatedModelIDs(cfg Config) (Config, []string) {
	out := cfg.Clone()
	var notes []string
	upgrade := func(slot, rawURL, defaultURL, cur string) string {
		host := endpointHost(rawURL, defaultURL)
		switch strings.ToLower(strings.TrimSpace(cur)) {
		case "deepseek-chat":
			if host == "api.deepseek.com" {
				notes = append(notes, slot+": deepseek-chat -> deepseek-flash")
				return "deepseek-flash"
			}
		case "deepseek-reasoner":
			if host == "api.deepseek.com" {
				notes = append(notes, slot+": deepseek-reasoner -> deepseek-v4-pro")
				return "deepseek-v4-pro"
			}
		case "claude-sonnet-4-6":
			if host == "api.anthropic.com" {
				notes = append(notes, slot+": claude-sonnet-4-6 -> claude-sonnet-5-5")
				return "claude-sonnet-5-5"
			}
		}
		return cur
	}
	// Safely migrate historical mistaken preset "qwen3.6-omni-realtime" ONLY when active Qwen
	// region supports qwen3.8-omni-flash-realtime (cn/intl), so US-region configs never break (Codex P1-8).
	if strings.EqualFold(strings.TrimSpace(out.Provider.QwenModel), "qwen3.6-omni-realtime") &&
		(out.Provider.QwenRegion == QwenRegionCN || out.Provider.QwenRegion == QwenRegionIntl) {
		notes = append(notes, "provider.qwen_model: qwen3.6-omni-realtime -> qwen3.8-omni-flash-realtime")
		out.Provider.QwenModel = DefaultQwenModel
	}
	out.Provider.CustomModel = upgrade("provider.custom_model", out.Provider.CustomBaseURL, DefaultCustomBaseURL, out.Provider.CustomModel)
	out.Decision.StructuredModel = upgrade("decision.structured_model", out.Decision.StructuredURL, DefaultDecisionStructuredURL, out.Decision.StructuredModel)
	out.Planner.Model = upgrade("planner.model", out.Planner.BaseURL, DefaultPlannerBaseURL, out.Planner.Model)
	return out, notes
}
