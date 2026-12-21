package classic

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
)

const (
	defaultClassicHTTPTimeout = 45 * time.Second
	defaultClassicMaxTokens   = 2048
	maxClassicResponseBytes   = 256 * 1024
	defaultAnthropicVersion   = "2023-06-01"
	classicSystemPrompt       = `You are Dive Makeup's bounded desktop planning model. Given the user's goal, active window metadata, interactive AX controls, and recent step transcript, choose the next desktop action (or a short deterministic micro-batch of 1 to 4 actions), request a read-only 2x zoom inspection of a dense UI region, ask a brief clarification question when blocked by ambiguity, or finish the task.
Return ONLY valid JSON matching:
{"done":false,"summary":"short step summary","thought":"brief reasoning","clarify_question":"","inspect_roi":null,"action":{"kind":"open_url|open_app|move|click|double_click|right_click|drag|scroll|text|press|hotkey|release|focus_window","element_id":0,"x":0,"y":0,"end_x":0,"end_y":0,"delta_x":0,"delta_y":0,"text":"","keys":[],"mouse_button":"","target_window_id":"","summary":""}}
Or return a bounded single-turn sequence of 1..4 actions inside the current view via "actions":[ ... ] (preferred for deterministic chains like [click search input, text "query", press "return"] or [hotkey ["command","l"], text "https://google.com", press "return"]).
Prefer {"kind":"open_url","text":"https://..."} to open any HTTP/HTTPS URL directly in 1 step instead of multiple Spotlight/hotkey steps.
Prefer {"kind":"open_app","text":"App Name"} to launch or switch to an application directly in 1 step. When falling back to OS launchers: on macOS prefer "hotkey" with ["command","space"] (Spotlight), then "text" with the app name, then "hotkey" with ["return"]; on Windows prefer "hotkey" with ["win"] (Start search), then "text" with the app name, then "hotkey" with ["return"].
When "Interactive Controls" are listed, prefer setting 1-based "element_id" on pointer actions (click, double_click, right_click, move) to hit the exact control center.
To zoom into a small/dense area without performing any OS action, set "inspect_roi":{"x":0,"y":0,"width":200,"height":150} (in full-frame pixels) and omit "action"/"actions". When the prompt states "Inspect Zoom Active", return action coordinates ("x","y","end_x","end_y") in the zoomed image's pixel space (0..upscaled_w, 0..upscaled_h) and Dive Makeup will map them deterministically back to full-frame coordinates.
If user clarification is needed, set "clarify_question" and omit "action"/"actions". If the goal is complete, set "done":true and omit "action"/"actions". Never fabricate verification of an unconfirmed action. Always write "summary", "thought", and "clarify_question" in the same language as the user's goal.`
)

// StepTranscript summarizes a prior step for bounded planner context (never includes secrets or raw images).
type StepTranscript struct {
	Seq        int    `json:"seq"`
	ActionID   string `json:"action_id"`
	ActionKind string `json:"action_kind"`
	Summary    string `json:"summary"`
	Outcome    string `json:"outcome"`
	Verified   bool   `json:"verified"`
}

// MaxBatchActions caps single-turn micro-batch execution to 4 deterministic sub-actions.
const MaxBatchActions = 4

// PlanRequest carries sanitized, privacy-verified observation metadata to a Classic planner.
type PlanRequest struct {
	TaskID           string
	Prompt           string
	StepSeq          int
	History          []StepTranscript
	Observation      domain.ObservationSnapshot
	AXElements       []grounding.Element      // Optional filtered Top-40 live interactive AX controls (1-based element_id).
	InspectJPEG      []byte                   // Optional 2x zoomed privacy-checked crop from a read-only inspect step (v0.5.3).
	InspectTransform *grounding.ZoomTransform // Exact mapping of InspectJPEG back to full-frame pixels.
	AdvisoryHint     string                   // Optional non-authoritative harness advisory (e.g. unchanged screen after verified step).
	CaptureNote      string                   // What the screenshot covers when Config.CaptureScopes is on (window, screen, all_screens).
}

// PlanDecision is the bounded single step or micro-batch (1..4 actions) returned by a Classic planner.
type PlanDecision struct {
	Done             bool
	Summary          string
	Thought          string
	ClarifyQuestion  string
	Refused          bool            // Set when planner refuses BEFORE any OS action is submitted.
	InspectROI       *domain.Rect    // Optional read-only 2x zoom inspect request (zero OS write; v0.5.3).
	Action           *domain.Action  // First action (always populated for backward compatibility when Actions is non-empty).
	TargetElementID  int             // Optional 1-based AX element_id for Action.
	Actions          []domain.Action // Optional 1..4 micro-batch actions (capped at MaxBatchActions).
	ActionElementIDs []int           // Optional 1-based AX element_ids aligned with Actions.
	ExtraContent     json.RawMessage // Preserved vendor-specific extension metadata (e.g. Google thought_signature).
	CaptureScope     string          // Optional screenshot scope for the next step (CaptureWindow, CaptureScreen, CaptureAllScreens).
}

// OpenAIToolCallFunctionWire models an OpenAI-compatible tool call function payload.
type OpenAIToolCallFunctionWire struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// OpenAIToolCallWire models an OpenAI-compatible tool call preserving vendor extra_content
// (such as Google Gemini OpenAI-compat extra_content.google.thought_signature).
type OpenAIToolCallWire struct {
	ID           string                     `json:"id,omitempty"`
	Type         string                     `json:"type,omitempty"`
	Function     OpenAIToolCallFunctionWire `json:"function"`
	ExtraContent json.RawMessage            `json:"extra_content,omitempty"`
}

// OpenAIMessageWire models an OpenAI-compatible chat message preserving tool_calls and extra_content.
type OpenAIMessageWire struct {
	Role         string               `json:"role"`
	Content      string               `json:"content,omitempty"`
	ToolCalls    []OpenAIToolCallWire `json:"tool_calls,omitempty"`
	ExtraContent json.RawMessage      `json:"extra_content,omitempty"`
}

// Planner generates the next discrete desktop action or completion signal from an observation.
type Planner interface {
	Name() string
	Plan(ctx context.Context, req PlanRequest) (PlanDecision, error)
}

type jsonActionWire struct {
	Kind           string   `json:"kind"`
	ElementID      int      `json:"element_id,omitempty"`
	X              float64  `json:"x,omitempty"`
	Y              float64  `json:"y,omitempty"`
	EndX           float64  `json:"end_x,omitempty"`
	EndY           float64  `json:"end_y,omitempty"`
	DeltaX         float64  `json:"delta_x,omitempty"`
	DeltaY         float64  `json:"delta_y,omitempty"`
	Text           string   `json:"text,omitempty"`
	Keys           []string `json:"keys,omitempty"`
	MouseButton    string   `json:"mouse_button,omitempty"`
	TargetWindowID string   `json:"target_window_id,omitempty"`
	DisplayID      string   `json:"display_id,omitempty"`
	Summary        string   `json:"summary,omitempty"`
}

type jsonInspectROIWire struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type jsonPlanWire struct {
	Done            bool                `json:"done"`
	Summary         string              `json:"summary"`
	Thought         string              `json:"thought,omitempty"`
	ClarifyQuestion string              `json:"clarify_question,omitempty"`
	Refused         bool                `json:"refused,omitempty"`
	InspectROI      *jsonInspectROIWire `json:"inspect_roi,omitempty"`
	Action          *jsonActionWire     `json:"action,omitempty"`
	Actions         []jsonActionWire    `json:"actions,omitempty"`
}

const maxPlannerTextRunes = 512

// sanitizePlannerText validates UTF-8, strips control characters, and caps planner-authored
// summaries/clarification questions so untrusted LLM output cannot flood UI or TTS (Pi Shard 2 P2-7).
func sanitizePlannerText(raw string) string {
	if !utf8.ValidString(raw) {
		raw = strings.ToValidUTF8(raw, "")
	}
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if r == '\r' || r == '\n' || r == '\t' {
			b.WriteByte(' ')
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	clean := strings.Join(strings.Fields(b.String()), " ")
	runes := []rune(clean)
	if len(runes) > maxPlannerTextRunes {
		return string(runes[:maxPlannerTextRunes])
	}
	return clean
}

func (a jsonActionWire) toDomainAction() (domain.Action, error) {
	kind := strings.TrimSpace(a.Kind)
	if kind == "" {
		return domain.Action{}, errors.New("classic: planner returned action without kind")
	}
	return domain.Action{
		Kind:           domain.ActionKind(kind),
		TargetPoint:    domain.Point{X: a.X, Y: a.Y},
		EndPoint:       domain.Point{X: a.EndX, Y: a.EndY},
		DeltaX:         a.DeltaX,
		DeltaY:         a.DeltaY,
		Text:           a.Text,
		Keys:           a.Keys,
		MouseButton:    strings.TrimSpace(a.MouseButton),
		TargetWindowID: strings.TrimSpace(a.TargetWindowID),
		DisplayID:      strings.TrimSpace(a.DisplayID),
		Summary:        sanitizePlannerText(a.Summary),
	}, nil
}

func (w jsonPlanWire) toDecision() (PlanDecision, error) {
	dec := PlanDecision{
		Done:            w.Done,
		Summary:         sanitizePlannerText(w.Summary),
		Thought:         sanitizePlannerText(w.Thought),
		ClarifyQuestion: sanitizePlannerText(w.ClarifyQuestion),
		Refused:         w.Refused,
	}
	if dec.Done || dec.ClarifyQuestion != "" || dec.Refused {
		return dec, nil
	}
	if w.InspectROI != nil {
		roi := domain.Rect{X: w.InspectROI.X, Y: w.InspectROI.Y, Width: w.InspectROI.Width, Height: w.InspectROI.Height}
		if !roi.Valid() {
			return PlanDecision{}, errors.New("classic: planner returned invalid inspect_roi")
		}
		dec.InspectROI = &roi
		return dec, nil
	}
	if len(w.Actions) > 0 {
		limit := min(len(w.Actions), MaxBatchActions)
		dec.Actions = make([]domain.Action, 0, limit)
		dec.ActionElementIDs = make([]int, 0, limit)
		for i := 0; i < limit; i++ {
			act, err := w.Actions[i].toDomainAction()
			if err != nil {
				return PlanDecision{}, err
			}
			dec.Actions = append(dec.Actions, act)
			dec.ActionElementIDs = append(dec.ActionElementIDs, w.Actions[i].ElementID)
		}
		first := dec.Actions[0]
		dec.Action = &first
		dec.TargetElementID = dec.ActionElementIDs[0]
		return dec, nil
	}
	if w.Action == nil || strings.TrimSpace(w.Action.Kind) == "" {
		return PlanDecision{}, errors.New("classic: planner returned done=false without a valid action")
	}
	act, err := w.Action.toDomainAction()
	if err != nil {
		return PlanDecision{}, err
	}
	dec.Action = &act
	dec.TargetElementID = w.Action.ElementID
	dec.Actions = []domain.Action{act}
	dec.ActionElementIDs = []int{w.Action.ElementID}
	return dec, nil
}

func newHardenedHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultClassicHTTPTimeout
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			MaxIdleConns:    4,
			IdleConnTimeout: 30 * time.Second,
		},
	}
}

func buildUserPromptText(req PlanRequest) string {
	var b strings.Builder
	// Prompt cache optimization (v0.5.3): place task-static prefix (Task ID + Goal) BEFORE volatile
	// per-step metadata (Step, Active Window, Recent Steps, Harness Advisory) so KV-cache prefix
	// reuse works across all LLM providers without sending vendor-specific extensions to third-party hosts.
	fmt.Fprintf(&b, "Task ID: %s\nGoal: %s\n", req.TaskID, strings.TrimSpace(req.Prompt))
	fmt.Fprintf(&b, "Step: %d\n", req.StepSeq)
	w := req.Observation.ActiveWindow
	fmt.Fprintf(&b, "Active Window: id=%q app=%q title=%q bounds=(%.0f,%.0f %.0fx%.0f)\n",
		w.WindowID, w.AppID, w.Title, w.Bounds.X, w.Bounds.Y, w.Bounds.Width, w.Bounds.Height)
	if len(req.AXElements) > 0 {
		b.WriteString("Interactive Controls (use element_id or x,y):\n")
		for i, el := range req.AXElements {
			c := el.Center()
			role := sanitizePlannerText(el.Role)
			name := sanitizePlannerText(el.Name)
			fmt.Fprintf(&b, "  [%d] role=%q name=%q center=(%.0f,%.0f) focused=%t\n",
				i+1, role, name, c.X, c.Y, el.Focused)
		}
	}
	if len(req.History) > 0 {
		b.WriteString("Recent Steps:\n")
		start := 0
		if len(req.History) > 8 {
			start = len(req.History) - 8
		}
		for _, h := range req.History[start:] {
			fmt.Fprintf(&b, "- #%d action=%s kind=%s outcome=%s verified=%t summary=%q\n",
				h.Seq, h.ActionID, h.ActionKind, h.Outcome, h.Verified, h.Summary)
		}
	}
	if req.InspectTransform != nil {
		zt := req.InspectTransform
		fmt.Fprintf(&b, "Inspect Zoom Active: crop=(%.0f,%.0f %.0fx%.0f) upscaled=%dx%d within full=%dx%d; return x,y,end_x,end_y in zoomed crop pixel space (0..%d, 0..%d)\n",
			zt.CropRect.X, zt.CropRect.Y, zt.CropRect.Width, zt.CropRect.Height,
			zt.OutputWidth, zt.OutputHeight, zt.FullWidth, zt.FullHeight,
			zt.OutputWidth, zt.OutputHeight)
	}
	if strings.TrimSpace(req.AdvisoryHint) != "" {
		fmt.Fprintf(&b, "Harness Advisory: %s\n", strings.TrimSpace(req.AdvisoryHint))
	}
	if strings.TrimSpace(req.CaptureNote) != "" {
		fmt.Fprintf(&b, "Screenshot shows: %s\n", strings.TrimSpace(req.CaptureNote))
	}
	return b.String()
}

func selectPlannerImageJPEG(req PlanRequest) []byte {
	if req.Observation.SelfPolluted {
		return nil
	}
	if len(req.InspectJPEG) > 0 {
		return req.InspectJPEG
	}
	return req.Observation.EncodedJPEG
}

func stripMarkdownFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		} else {
			// Handle single-line fenced JSON like ```{"done":true}``` (ZCode P2-4).
			s = strings.TrimPrefix(s, "```")
			s = strings.TrimPrefix(s, "json")
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
}

func cloneNoRedirectClient(override *http.Client, timeout time.Duration) *http.Client {
	if override == nil {
		return newHardenedHTTPClient(timeout)
	}
	cp := *override
	if cp.CheckRedirect == nil {
		cp.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return &cp
}

func extractBalancedJSONObject(s string) string {
	for offset := 0; offset < len(s); {
		rel := strings.IndexByte(s[offset:], '{')
		if rel < 0 {
			return ""
		}
		start := offset + rel
		depth := 0
		inStr := false
		escaped := false
		matchedEnd := -1
		for i := start; i < len(s); i++ {
			ch := s[i]
			if inStr {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
				} else if ch == '"' {
					inStr = false
				}
				continue
			}
			switch ch {
			case '"':
				inStr = true
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					matchedEnd = i + 1
				}
			}
			if matchedEnd > 0 {
				break
			}
		}
		if matchedEnd < 0 {
			return ""
		}
		cand := s[start:matchedEnd]
		if json.Valid([]byte(cand)) {
			return cand
		}
		offset = start + 1
	}
	return ""
}

// extractPlannerJSON strips reasoning <think> blocks outside JSON string literals and markdown
// code fences, then extracts the balanced top-level JSON object when prose wraps the model output.
func extractPlannerJSON(raw string) string {
	s := strings.TrimSpace(stripMarkdownFence(strings.TrimSpace(config.StripThinkBlocksOutsideQuotes(raw))))
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "{") && json.Valid([]byte(s)) {
		return s
	}
	if obj := extractBalancedJSONObject(s); obj != "" {
		return obj
	}
	return s
}

func clonePlannerBody(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		if k == "messages" {
			if msgs, ok := v.([]map[string]any); ok {
				cp := make([]map[string]any, len(msgs))
				for i, m := range msgs {
					mc := make(map[string]any, len(m))
					for mk, mv := range m {
						mc[mk] = mv
					}
					cp[i] = mc
				}
				dst[k] = cp
				continue
			}
		}
		dst[k] = v
	}
	return dst
}

// OpenAICompatConfig configures an OpenAI-compatible Classic planner (OpenCode Go DeepSeek V4.1 Flash,
// OpenAI GPT, Ollama, or LM Studio).
type OpenAICompatConfig struct {
	Endpoint              string
	AllowLANPlaintextHTTP bool
	Model                 string
	APIKey                string
	APIKeyBytes           []byte // Optional byte-slice secret avoiding immutable Go string copies (Astra P2-6).
	ExtraHeaders          map[string]string
	SendImage             bool
	MaxTokens             int
	DisableThinking       *bool // Defaults to true for structured Classic desktop JSON planning when nil.
	Timeout               time.Duration
	HTTPClient            *http.Client
}

// OpenAICompatPlanner implements Planner over OpenAI-compatible Chat Completions endpoints.
type OpenAICompatPlanner struct {
	mu              sync.Mutex
	closed          bool
	endpoint        string
	model           string
	apiKey          []byte
	extraHeaders    map[string]string
	sendImage       bool
	maxTokens       int
	disableThinking bool
	client          *http.Client
}

// NewOpenAICompatPlanner validates endpoint TLS/loopback rules and initializes a hardened OpenAI-compatible planner.
func NewOpenAICompatPlanner(cfg OpenAICompatConfig) (*OpenAICompatPlanner, error) {
	ep, err := decision.ValidateDecisionEndpointWithPolicy(strings.TrimSpace(cfg.Endpoint), cfg.AllowLANPlaintextHTTP)
	if err != nil {
		return nil, fmt.Errorf("classic openai: %w", err)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("classic openai: model is required")
	}
	cli := cloneNoRedirectClient(cfg.HTTPClient, cfg.Timeout)
	hdrs := make(map[string]string, len(cfg.ExtraHeaders))
	for k, v := range cfg.ExtraHeaders {
		// Never allow ExtraHeaders to override Authorization or Content-Type (ZCode P2-6).
		if strings.EqualFold(strings.TrimSpace(k), "Authorization") || strings.EqualFold(strings.TrimSpace(k), "Content-Type") {
			continue
		}
		hdrs[k] = v
	}
	var keyBuf []byte
	if len(cfg.APIKeyBytes) > 0 {
		keyBuf = bytes.Clone(bytes.TrimSpace(cfg.APIKeyBytes))
	} else if s := strings.TrimSpace(cfg.APIKey); s != "" {
		keyBuf = []byte(s)
	}
	maxTok := cfg.MaxTokens
	if maxTok <= 0 {
		maxTok = defaultClassicMaxTokens
	}
	disableThinking := true
	if cfg.DisableThinking != nil {
		disableThinking = *cfg.DisableThinking
	}
	return &OpenAICompatPlanner{
		endpoint:        ep,
		model:           model,
		apiKey:          keyBuf,
		extraHeaders:    hdrs,
		sendImage:       cfg.SendImage,
		maxTokens:       maxTok,
		disableThinking: disableThinking,
		client:          cli,
	}, nil
}

// Close zeroes in-memory API key bytes and marks the planner closed (ZCode P2-8).
func (p *OpenAICompatPlanner) Close() {
	p.mu.Lock()
	clear(p.apiKey)
	p.apiKey = nil
	p.closed = true
	p.mu.Unlock()
}

func (p *OpenAICompatPlanner) Name() string { return "openai_compat:" + p.model }

func (p *OpenAICompatPlanner) Plan(ctx context.Context, req PlanRequest) (PlanDecision, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return PlanDecision{}, errors.New("classic openai: planner closed")
	}
	keyCopy := bytes.Clone(p.apiKey)
	p.mu.Unlock()
	defer clear(keyCopy)
	userText := buildUserPromptText(req)
	var userContent any = userText
	sentImage := false
	if imgBytes := selectPlannerImageJPEG(req); p.sendImage && len(imgBytes) > 0 && !config.IsKnownTextOnlyModel(p.model) {
		sentImage = true
		userContent = []map[string]any{
			{"type": "text", "text": userText},
			{
				"type": "image_url",
				"image_url": map[string]string{
					"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(imgBytes),
				},
			},
		}
	}

	bodyObj := map[string]any{
		"model":       p.model,
		"temperature": 0,
		"max_tokens":  p.maxTokens,
		"response_format": map[string]string{
			"type": "json_object",
		},
		"messages": []map[string]any{
			{"role": "system", "content": classicSystemPrompt},
			{"role": "user", "content": userContent},
		},
	}
	if config.IsOfficialOpenAIEndpoint(p.endpoint) {
		if key := config.StableAnonymousCacheKey("plan", req.TaskID); key != "" {
			bodyObj["prompt_cache_key"] = key
		}
	}
	thinkingInjected := false
	if p.disableThinking {
		thinkingInjected = config.ApplyDisableThinkingForModel(bodyObj, p.endpoint, p.model, config.LocalLLMConfig{})
	}

	sendOnce := func(payload map[string]any) (int, []byte, error) {
		rawReq, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(rawReq))
		if err != nil {
			return 0, nil, err
		}
		httpReq.Header.Set("Content-Type", "application/json")
		if len(keyCopy) > 0 {
			httpReq.Header.Set("Authorization", "Bearer "+string(keyCopy))
		}
		for k, v := range p.extraHeaders {
			httpReq.Header.Set(k, v)
		}
		if hk, hv, ok := config.OpenCodeSessionHeader(p.endpoint, "plan", req.TaskID); ok && httpReq.Header.Get(hk) == "" {
			httpReq.Header.Set(hk, hv)
		}
		resp, err := p.client.Do(httpReq)
		if err != nil {
			return 0, nil, fmt.Errorf("classic openai: request failed: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxClassicResponseBytes+1))
		if err != nil {
			return resp.StatusCode, nil, fmt.Errorf("classic openai: read body: %w", err)
		}
		if len(rawResp) > maxClassicResponseBytes {
			return resp.StatusCode, nil, errors.New("classic openai: response exceeds 256 KiB cap")
		}
		return resp.StatusCode, rawResp, nil
	}

	statusCode, rawResp, err := sendOnce(bodyObj)
	if err != nil {
		return PlanDecision{}, err
	}
	// Bounded single HTTP 400/422 compatibility retry for strict reasoning gateways or text-only models.
	if (statusCode == http.StatusBadRequest || statusCode == http.StatusUnprocessableEntity) && ctx.Err() == nil {
		errLower := strings.ToLower(string(rawResp))
		retryObj := clonePlannerBody(bodyObj)
		changed := false

		if sentImage && (strings.Contains(errLower, "image_url") ||
			strings.Contains(errLower, "vision") ||
			strings.Contains(errLower, "multimodal") ||
			strings.Contains(errLower, "image") ||
			strings.Contains(errLower, "modality")) {
			if msgs, ok := retryObj["messages"].([]map[string]any); ok && len(msgs) > 1 {
				msgs[1]["content"] = userText
				changed = true
			}
		}
		if thinkingInjected {
			config.StripDisableThinkingPayload(retryObj)
			changed = true
			if config.IsOpenCodeEndpoint(p.endpoint) {
				if _, hasTemp := retryObj["temperature"]; hasTemp {
					delete(retryObj, "temperature")
					changed = true
				}
				if _, hasRF := retryObj["response_format"]; hasRF {
					delete(retryObj, "response_format")
					changed = true
				}
				if !strings.Contains(errLower, "reasoning_effort") {
					retryObj["reasoning_effort"] = "low"
					changed = true
				}
			}
		}
		if strings.Contains(errLower, "response_format") || strings.Contains(errLower, "json_object") {
			if _, hasRF := retryObj["response_format"]; hasRF {
				delete(retryObj, "response_format")
				changed = true
			}
		}
		if strings.Contains(errLower, "temperature") {
			if _, hasTemp := retryObj["temperature"]; hasTemp {
				delete(retryObj, "temperature")
				changed = true
			}
		}
		if changed {
			statusCode, rawResp, err = sendOnce(retryObj)
			if err != nil {
				return PlanDecision{}, err
			}
		}
	}
	if statusCode < 200 || statusCode >= 300 {
		return PlanDecision{}, fmt.Errorf("classic openai: HTTP %d", statusCode)
	}

	var parsed struct {
		Choices []struct {
			FinishReason string            `json:"finish_reason"`
			Message      OpenAIMessageWire `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return PlanDecision{}, fmt.Errorf("classic openai: decode envelope: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return PlanDecision{}, errors.New("classic openai: empty completion content")
	}
	msg := parsed.Choices[0].Message
	rawPlan := strings.TrimSpace(msg.Content)
	extraContent := msg.ExtraContent
	if rawPlan == "" && len(msg.ToolCalls) > 0 {
		rawPlan = strings.TrimSpace(msg.ToolCalls[0].Function.Arguments)
		if len(msg.ToolCalls[0].ExtraContent) > 0 {
			extraContent = msg.ToolCalls[0].ExtraContent
		}
	}
	if rawPlan == "" {
		if strings.EqualFold(strings.TrimSpace(parsed.Choices[0].FinishReason), "length") {
			return PlanDecision{}, errors.New("classic openai: completion truncated by max_tokens during reasoning (finish_reason=length)")
		}
		return PlanDecision{}, errors.New("classic openai: empty completion content")
	}

	var wire jsonPlanWire
	if err := json.Unmarshal([]byte(extractPlannerJSON(rawPlan)), &wire); err != nil {
		return PlanDecision{}, fmt.Errorf("classic openai: decode plan JSON: %w", err)
	}
	dec, err := wire.toDecision()
	if err != nil {
		return PlanDecision{}, err
	}
	if len(extraContent) > 0 {
		dec.ExtraContent = append(json.RawMessage(nil), extraContent...)
	}
	return dec, nil
}

// AnthropicCompatConfig configures an Anthropic Messages API planner with strict security parity (Codex P1-4).
type AnthropicCompatConfig struct {
	Endpoint              string
	AllowLANPlaintextHTTP bool
	Model                 string
	APIKey                string
	APIKeyBytes           []byte // Optional byte-slice secret avoiding immutable Go string copies (Astra P2-6).
	AnthropicVersion      string
	SendImage             bool
	MaxTokens             int
	DisableThinking       *bool
	Timeout               time.Duration
	HTTPClient            *http.Client
}

// AnthropicCompatPlanner implements Planner over Anthropic /v1/messages using structured tool_use.
type AnthropicCompatPlanner struct {
	mu               sync.Mutex
	closed           bool
	endpoint         string
	model            string
	apiKey           []byte
	anthropicVersion string
	sendImage        bool
	maxTokens        int
	disableThinking  bool
	client           *http.Client
}

// NewAnthropicCompatPlanner enforces endpoint HTTPS/loopback validation, TLS >= 1.2, no redirects,
// bounded response reads, and key zeroing on Close (Codex P1-4).
func NewAnthropicCompatPlanner(cfg AnthropicCompatConfig) (*AnthropicCompatPlanner, error) {
	ep := strings.TrimSpace(cfg.Endpoint)
	if ep == "" {
		ep = "https://api.anthropic.com/v1/messages"
	}
	ep, err := decision.ValidateDecisionEndpointWithPolicy(ep, cfg.AllowLANPlaintextHTTP)
	if err != nil {
		return nil, fmt.Errorf("classic anthropic: %w", err)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("classic anthropic: model is required")
	}
	var keyBuf []byte
	if len(cfg.APIKeyBytes) > 0 {
		keyBuf = bytes.Clone(bytes.TrimSpace(cfg.APIKeyBytes))
	} else if s := strings.TrimSpace(cfg.APIKey); s != "" {
		keyBuf = []byte(s)
	}
	// Remote HTTPS Anthropic endpoints require an API key; loopback endpoints (local proxies/Ollama) allow empty key (Astra P2-3).
	if len(keyBuf) == 0 && !config.IsLoopbackEndpoint(ep) {
		return nil, errors.New("classic anthropic: api key is required")
	}
	ver := strings.TrimSpace(cfg.AnthropicVersion)
	if ver == "" {
		ver = defaultAnthropicVersion
	}
	cli := cloneNoRedirectClient(cfg.HTTPClient, cfg.Timeout)
	maxTok := cfg.MaxTokens
	if maxTok <= 0 {
		maxTok = defaultClassicMaxTokens
	}
	disableThinking := true
	if cfg.DisableThinking != nil {
		disableThinking = *cfg.DisableThinking
	}
	return &AnthropicCompatPlanner{
		endpoint:         ep,
		model:            model,
		apiKey:           keyBuf,
		anthropicVersion: ver,
		sendImage:        cfg.SendImage,
		maxTokens:        maxTok,
		disableThinking:  disableThinking,
		client:           cli,
	}, nil
}

// Close zeroes in-memory API key bytes and marks the planner closed (ZCode P2-8).
func (p *AnthropicCompatPlanner) Close() {
	p.mu.Lock()
	clear(p.apiKey)
	p.apiKey = nil
	p.closed = true
	p.mu.Unlock()
}

func (p *AnthropicCompatPlanner) Name() string { return "anthropic_compat:" + p.model }

func (p *AnthropicCompatPlanner) Plan(ctx context.Context, req PlanRequest) (PlanDecision, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return PlanDecision{}, errors.New("classic anthropic: planner closed")
	}
	keyCopy := bytes.Clone(p.apiKey)
	p.mu.Unlock()
	defer clear(keyCopy)

	blocks := []map[string]any{
		{"type": "text", "text": buildUserPromptText(req)},
	}
	if imgBytes := selectPlannerImageJPEG(req); p.sendImage && len(imgBytes) > 0 {
		blocks = append(blocks, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": "image/jpeg",
				"data":       base64.StdEncoding.EncodeToString(imgBytes),
			},
		})
	}

	var systemField any = classicSystemPrompt
	if config.IsOfficialAnthropicEndpoint(p.endpoint) {
		systemField = []map[string]any{
			{
				"type":          "text",
				"text":          classicSystemPrompt,
				"cache_control": map[string]string{"type": "ephemeral"},
			},
		}
	}
	bodyObj := map[string]any{
		"model":       p.model,
		"max_tokens":  p.maxTokens,
		"temperature": 0,
		"system":      systemField,
		"tool_choice": map[string]string{"type": "any"},
		"tools": []map[string]any{
			{
				"name":        "desktop_action",
				"description": "Propose one bounded desktop action for Dive Makeup SafetyBroker.",
				"input_schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind":             map[string]string{"type": "string"},
						"element_id":       map[string]string{"type": "integer"},
						"x":                map[string]string{"type": "number"},
						"y":                map[string]string{"type": "number"},
						"end_x":            map[string]string{"type": "number"},
						"end_y":            map[string]string{"type": "number"},
						"delta_x":          map[string]string{"type": "number"},
						"delta_y":          map[string]string{"type": "number"},
						"text":             map[string]string{"type": "string"},
						"keys":             map[string]any{"type": "array", "items": map[string]string{"type": "string"}},
						"mouse_button":     map[string]string{"type": "string"},
						"target_window_id": map[string]string{"type": "string"},
						"summary":          map[string]string{"type": "string"},
					},
					"required": []string{"kind"},
				},
			},
			{
				"name":        "inspect_region",
				"description": "Read-only 2x zoom inspection of a dense UI region without performing any OS action.",
				"input_schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"x":       map[string]string{"type": "number"},
						"y":       map[string]string{"type": "number"},
						"width":   map[string]string{"type": "number"},
						"height":  map[string]string{"type": "number"},
						"summary": map[string]string{"type": "string"},
					},
					"required": []string{"x", "y", "width", "height"},
				},
			},
			{
				"name":        "finish_task",
				"description": "Mark the current task as completed after verifying the desktop state.",
				"input_schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"summary": map[string]string{"type": "string"},
					},
					"required": []string{"summary"},
				},
			},
		},
		"messages": []map[string]any{
			{"role": "user", "content": blocks},
		},
	}

	rawReq, err := json.Marshal(bodyObj)
	if err != nil {
		return PlanDecision{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return PlanDecision{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if len(keyCopy) > 0 {
		httpReq.Header.Set("x-api-key", string(keyCopy))
	}
	httpReq.Header.Set("anthropic-version", p.anthropicVersion)
	if hk, hv, ok := config.OpenCodeSessionHeader(p.endpoint, "plan", req.TaskID); ok && httpReq.Header.Get(hk) == "" {
		httpReq.Header.Set(hk, hv)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return PlanDecision{}, fmt.Errorf("classic anthropic: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxClassicResponseBytes+1))
	if err != nil {
		return PlanDecision{}, fmt.Errorf("classic anthropic: read body: %w", err)
	}
	if len(rawResp) > maxClassicResponseBytes {
		return PlanDecision{}, errors.New("classic anthropic: response exceeds 256 KiB cap")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return PlanDecision{}, fmt.Errorf("classic anthropic: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return PlanDecision{}, fmt.Errorf("classic anthropic: decode envelope: %w", err)
	}

	var thought string
	for _, blk := range parsed.Content {
		switch blk.Type {
		case "text":
			if thought == "" {
				thought = strings.TrimSpace(blk.Text)
			}
		case "tool_use":
			switch blk.Name {
			case "inspect_region":
				var insp struct {
					X       float64 `json:"x"`
					Y       float64 `json:"y"`
					Width   float64 `json:"width"`
					Height  float64 `json:"height"`
					Summary string  `json:"summary"`
				}
				if err := json.Unmarshal(blk.Input, &insp); err != nil {
					return PlanDecision{}, fmt.Errorf("classic anthropic: decode inspect_region: %w", err)
				}
				return jsonPlanWire{
					Summary: insp.Summary,
					Thought: thought,
					InspectROI: &jsonInspectROIWire{
						X:      insp.X,
						Y:      insp.Y,
						Width:  insp.Width,
						Height: insp.Height,
					},
				}.toDecision()
			case "finish_task":
				var fin struct {
					Summary string `json:"summary"`
				}
				if err := json.Unmarshal(blk.Input, &fin); err != nil {
					return PlanDecision{}, fmt.Errorf("classic anthropic: decode finish_task: %w", err)
				}
				return PlanDecision{Done: true, Summary: sanitizePlannerText(fin.Summary), Thought: sanitizePlannerText(thought)}, nil
			case "desktop_action":
				var act jsonActionWire
				if err := json.Unmarshal(blk.Input, &act); err != nil {
					return PlanDecision{}, fmt.Errorf("classic anthropic: decode desktop_action: %w", err)
				}
				return jsonPlanWire{
					Done:    false,
					Summary: act.Summary,
					Thought: thought,
					Action:  &act,
				}.toDecision()
			}
		}
	}
	return PlanDecision{}, errors.New("classic anthropic: response contained neither desktop_action nor finish_task tool_use")
}

// OpenAIResponsesPlanner implements Planner over OpenAI's /v1/responses API with mandatory
// "store": false, typed input_text/input_image items, strict refusal/incomplete/failed handling,
// and in-memory key zeroing on Close (v0.5.1 Batch 3.3).
type OpenAIResponsesPlanner struct {
	mu              sync.Mutex
	closed          bool
	endpoint        string
	model           string
	apiKey          []byte
	extraHeaders    map[string]string
	sendImage       bool
	maxTokens       int
	disableThinking bool
	client          *http.Client
}

// NewOpenAIResponsesPlanner validates endpoint TLS/loopback rules and initializes an OpenAI Responses planner.
func NewOpenAIResponsesPlanner(cfg OpenAICompatConfig) (*OpenAIResponsesPlanner, error) {
	ep, err := decision.ValidateDecisionEndpointWithPolicy(strings.TrimSpace(cfg.Endpoint), cfg.AllowLANPlaintextHTTP)
	if err != nil {
		return nil, fmt.Errorf("classic openai_responses: %w", err)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("classic openai_responses: model is required")
	}
	cli := cloneNoRedirectClient(cfg.HTTPClient, cfg.Timeout)
	hdrs := make(map[string]string, len(cfg.ExtraHeaders))
	for k, v := range cfg.ExtraHeaders {
		if strings.EqualFold(strings.TrimSpace(k), "Authorization") || strings.EqualFold(strings.TrimSpace(k), "Content-Type") {
			continue
		}
		hdrs[k] = v
	}
	var keyBuf []byte
	if len(cfg.APIKeyBytes) > 0 {
		keyBuf = bytes.Clone(bytes.TrimSpace(cfg.APIKeyBytes))
	} else if s := strings.TrimSpace(cfg.APIKey); s != "" {
		keyBuf = []byte(s)
	}
	maxTok := cfg.MaxTokens
	if maxTok <= 0 {
		maxTok = defaultClassicMaxTokens
	}
	disableThinking := true
	if cfg.DisableThinking != nil {
		disableThinking = *cfg.DisableThinking
	}
	return &OpenAIResponsesPlanner{
		endpoint:        ep,
		model:           model,
		apiKey:          keyBuf,
		extraHeaders:    hdrs,
		sendImage:       cfg.SendImage,
		maxTokens:       maxTok,
		disableThinking: disableThinking,
		client:          cli,
	}, nil
}

// Close zeroes in-memory API key bytes and marks the planner closed.
func (p *OpenAIResponsesPlanner) Close() {
	p.mu.Lock()
	clear(p.apiKey)
	p.apiKey = nil
	p.closed = true
	p.mu.Unlock()
}

func (p *OpenAIResponsesPlanner) Name() string { return "openai_responses:" + p.model }

func (p *OpenAIResponsesPlanner) Plan(ctx context.Context, req PlanRequest) (PlanDecision, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return PlanDecision{}, errors.New("classic openai_responses: planner closed")
	}
	keyCopy := bytes.Clone(p.apiKey)
	p.mu.Unlock()
	defer clear(keyCopy)

	userParts := []map[string]any{
		{"type": "input_text", "text": buildUserPromptText(req)},
	}
	if imgBytes := selectPlannerImageJPEG(req); p.sendImage && len(imgBytes) > 0 {
		userParts = append(userParts, map[string]any{
			"type":      "input_image",
			"image_url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(imgBytes),
		})
	}

	bodyObj := map[string]any{
		"model":             p.model,
		"store":             false,
		"temperature":       0,
		"max_output_tokens": p.maxTokens,
		"instructions":      classicSystemPrompt,
		"text": map[string]any{
			"format": map[string]string{"type": "json_object"},
		},
		"input": []map[string]any{
			{"type": "message", "role": "user", "content": userParts},
		},
	}
	if config.IsOfficialOpenAIEndpoint(p.endpoint) {
		if key := config.StableAnonymousCacheKey("plan", req.TaskID); key != "" {
			bodyObj["prompt_cache_key"] = key
		}
	}
	rawReq, err := json.Marshal(bodyObj)
	if err != nil {
		return PlanDecision{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return PlanDecision{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if len(keyCopy) > 0 {
		httpReq.Header.Set("Authorization", "Bearer "+string(keyCopy))
	}
	for k, v := range p.extraHeaders {
		httpReq.Header.Set(k, v)
	}
	if hk, hv, ok := config.OpenCodeSessionHeader(p.endpoint, "plan", req.TaskID); ok && httpReq.Header.Get(hk) == "" {
		httpReq.Header.Set(hk, hv)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return PlanDecision{}, fmt.Errorf("classic openai_responses: request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxClassicResponseBytes+1))
	if err != nil {
		return PlanDecision{}, fmt.Errorf("classic openai_responses: read body: %w", err)
	}
	if len(rawResp) > maxClassicResponseBytes {
		return PlanDecision{}, errors.New("classic openai_responses: response exceeds 256 KiB cap")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return PlanDecision{}, fmt.Errorf("classic openai_responses: HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Status string `json:"status"`
		Error  *struct {
			Code string `json:"code"`
		} `json:"error"`
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return PlanDecision{}, fmt.Errorf("classic openai_responses: decode envelope: %w", err)
	}
	if parsed.Error != nil {
		return PlanDecision{}, errors.New("classic openai_responses: upstream returned error object")
	}
	switch strings.ToLower(strings.TrimSpace(parsed.Status)) {
	case "", "completed":
	case "incomplete", "failed", "cancelled":
		return PlanDecision{}, fmt.Errorf("classic openai_responses: terminal status %s", parsed.Status)
	default:
		return PlanDecision{}, fmt.Errorf("classic openai_responses: unexpected status %q", parsed.Status)
	}

	var content strings.Builder
	for _, item := range parsed.Output {
		for _, part := range item.Content {
			switch part.Type {
			case "refusal":
				return PlanDecision{Refused: true, Summary: "planner refused request"}, nil
			case "output_text":
				content.WriteString(part.Text)
			}
		}
	}
	txt := strings.TrimSpace(content.String())
	if txt == "" {
		return PlanDecision{}, errors.New("classic openai_responses: empty output_text")
	}

	var wire jsonPlanWire
	if err := json.Unmarshal([]byte(extractPlannerJSON(txt)), &wire); err != nil {
		return PlanDecision{}, fmt.Errorf("classic openai_responses: decode plan JSON: %w", err)
	}
	return wire.toDecision()
}
