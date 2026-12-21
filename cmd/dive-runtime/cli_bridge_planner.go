package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/ipc"
)

const (
	cliBridgeClassicSystemPrompt = `You are Dive Makeup's bounded desktop planning model running over an isolated read-only CLI bridge.
Given the user's goal, active window metadata, and recent step transcript, choose ONE concrete next desktop action, request a read-only 2x zoom inspection of a dense UI region, ask a brief clarification question when blocked by ambiguity, or finish the task.
Return ONLY valid JSON matching:
{"done":false,"summary":"short step summary","thought":"brief reasoning","clarify_question":"","inspect_roi":null,"action":{"kind":"move|click|double_click|right_click|drag|scroll|text|press|hotkey|release|focus_window","x":0,"y":0,"end_x":0,"end_y":0,"delta_x":0,"delta_y":0,"text":"","keys":[],"mouse_button":"","target_window_id":"","summary":""}}
To zoom into a small/dense area without performing any OS action, set "inspect_roi":{"x":0,"y":0,"width":200,"height":150} and omit "action".
If user clarification is needed, set "clarify_question" and omit "action". If the goal is complete, set "done":true and omit "action". Never fabricate verification of an unconfirmed action.`
	maxCLIBridgePlanTextRunes = 512

	// cliBridgeClaudeSessionSystemPrompt replaces Claude Code's own system prompt in the persistent
	// Claude session, where each user message is one step and may carry a screenshot.
	cliBridgeClaudeSessionSystemPrompt = cliBridgeClassicSystemPrompt + `
Each user message is the next step of the same task. When a screenshot is attached it shows the current screen: give x, y, end_x, end_y and inspect_roi in that screenshot's pixel space, unless the step says "Inspect Zoom Active". Reply with the JSON object only, with no prose and no code fence.`

	// maxClaudeImageBytes keeps the base64 form under the Messages API's 5 MB per-image cap.
	maxClaudeImageBytes = 3_750_000
)

// cliBridgeSession is one long-lived CLI conversation that spans the steps of a task.
// newClaudeBridgeSession returns nil on builds without CLI bridges.
type cliBridgeSession interface {
	Turn(ctx context.Context, text string, img []byte) (string, error)
	Close()
}

// cliBridgeClassicPlanner adapts ExecutePlannerCLIBridgeWithImage to classic.Planner so CLI bridge
// tasks execute through the full real Classic Engine loop (observer, resume checkpoint,
// structured proposal parsing, SafetyBroker, and cmd/dive-approval) with zero HTTP/TLS calls.
type cliBridgeClassicPlanner struct {
	agentID              string
	modelID              string
	allowTier2           bool
	sendImage            bool
	executeFunc          func(ctx context.Context, agentID, modelID, prompt string, allowTier2 bool) (string, error)
	executeWithImageFunc func(ctx context.Context, agentID, modelID, prompt string, imagePNG []byte, imageSHA256 string, privacyCertified, allowTier2 bool) (string, error)

	// captureScopes mirrors classic.Config.CaptureScopes: the prompt then explains "capture".
	captureScopes bool

	// Claude keeps one CLI process per task (see claudeSession); newSession is a test seam.
	newSession   func(modelID, systemPrompt string) cliBridgeSession
	mu           sync.Mutex
	claude       cliBridgeSession
	claudeTaskID string
}

var _ classic.Planner = (*cliBridgeClassicPlanner)(nil)

var cliBridgePNGMagic = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

func cliBridgeMaySupportVision(agentID string) bool {
	switch strings.ToLower(strings.TrimSpace(agentID)) {
	case "", "pi":
		return false
	default:
		return true
	}
}

func selectCLIBridgeSourceImage(req classic.PlanRequest) []byte {
	if req.Observation.SelfPolluted {
		return nil
	}
	if len(req.InspectJPEG) > 0 {
		return req.InspectJPEG
	}
	return req.Observation.EncodedJPEG
}

func downscaleImageNearest(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := sb.Min.Y + (y*sh)/dstH
		for x := 0; x < dstW; x++ {
			sx := sb.Min.X + (x*sw)/dstW
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

func prepareCLIBridgeImagePNG(raw []byte) (pngBytes []byte, sha256Hex string, note string) {
	if len(raw) == 0 {
		return nil, "", ""
	}
	if bytes.HasPrefix(raw, cliBridgePNGMagic) && len(raw) <= ipc.MaxCLIBridgeImageBytes {
		sum := sha256.Sum256(raw)
		return raw, hex.EncodeToString(sum[:]), ""
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || int64(cfg.Width)*int64(cfg.Height) > 32*1024*1024 {
		return nil, "", "Screenshot omitted: image could not be safely decoded for CLI bridge PNG conversion."
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", "Screenshot omitted: image decode failed for CLI bridge PNG conversion."
	}
	enc := &png.Encoder{CompressionLevel: png.BestCompression}
	encode := func(im image.Image) ([]byte, error) {
		var buf bytes.Buffer
		if err := enc.Encode(&buf, im); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	out, err := encode(img)
	if err != nil {
		return nil, "", "Screenshot omitted: PNG encoding failed for CLI bridge attachment."
	}
	cur := img
	for attempt := 0; len(out) > ipc.MaxCLIBridgeImageBytes && attempt < 8; attempt++ {
		b := cur.Bounds()
		nw := (b.Dx() * 3) / 4
		nh := (b.Dy() * 3) / 4
		if nw < 64 || nh < 64 {
			break
		}
		cur = downscaleImageNearest(cur, nw, nh)
		nextOut, eErr := encode(cur)
		if eErr != nil {
			return nil, "", "Screenshot omitted: downscaled PNG encoding failed for CLI bridge attachment."
		}
		out = nextOut
	}
	if len(out) > ipc.MaxCLIBridgeImageBytes {
		return nil, "", "Screenshot omitted: converted PNG exceeded 512 KiB CLI bridge limit."
	}
	sum := sha256.Sum256(out)
	return out, hex.EncodeToString(sum[:]), ""
}

func newCLIBridgeClassicPlanner(agentID, modelID string, allowTier2 bool) *cliBridgeClassicPlanner {
	return &cliBridgeClassicPlanner{
		agentID:    strings.ToLower(strings.TrimSpace(agentID)),
		modelID:    strings.TrimSpace(modelID),
		allowTier2: allowTier2,
	}
}

func (p *cliBridgeClassicPlanner) Name() string {
	if p.modelID != "" {
		return "cli_bridge:" + p.agentID + ":" + p.modelID
	}
	return "cli_bridge:" + p.agentID
}

func (p *cliBridgeClassicPlanner) Plan(ctx context.Context, req classic.PlanRequest) (classic.PlanDecision, error) {
	if p.agentID == "claude" && p.executeFunc == nil && p.executeWithImageFunc == nil {
		if dec, handled, err := p.planViaClaudeSession(ctx, req); handled {
			return dec, err
		}
	}
	var imagePNG []byte
	var imageSHA256 string
	var privacyCertified bool
	var imageNote string

	rawImg := selectCLIBridgeSourceImage(req)
	if len(rawImg) > 0 {
		if !cliBridgeMaySupportVision(p.agentID) {
			imageNote = fmt.Sprintf("Screenshot omitted: CLI bridge %q is text-only.", p.agentID)
		} else if p.sendImage {
			imagePNG, imageSHA256, imageNote = prepareCLIBridgeImagePNG(rawImg)
			if len(imagePNG) > 0 {
				// classic.Engine verifies screen exclusion and redaction before invoking Planner.Plan.
				privacyCertified = true
			}
		}
	}

	prompt := buildCLIBridgePlanPrompt(req)
	if p.captureScopes {
		prompt = classic.CaptureScopeInstructions + "\n" + prompt
	}
	if imageNote != "" {
		prompt += imageNote + "\n"
	}

	var reply string
	var err error
	switch {
	case p.executeWithImageFunc != nil:
		reply, err = p.executeWithImageFunc(ctx, p.agentID, p.modelID, prompt, imagePNG, imageSHA256, privacyCertified, p.allowTier2)
	case p.executeFunc != nil:
		reply, err = p.executeFunc(ctx, p.agentID, p.modelID, prompt, p.allowTier2)
	default:
		reply, err = ExecutePlannerCLIBridgeWithImage(ctx, p.agentID, p.modelID, prompt, imagePNG, imageSHA256, privacyCertified, p.allowTier2)
	}
	if err != nil {
		return classic.PlanDecision{}, err
	}
	return parseCLIBridgePlanDecision(reply)
}

// planViaClaudeSession runs one step through the task's persistent Claude session, attaching the
// screenshot when sendImage allows it. handled is false only when no session exists on this build.
func (p *cliBridgeClassicPlanner) planViaClaudeSession(ctx context.Context, req classic.PlanRequest) (dec classic.PlanDecision, handled bool, err error) {
	factory := p.newSession
	if factory == nil {
		factory = newClaudeBridgeSession
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.claude != nil && p.claudeTaskID != req.TaskID {
		p.claude.Close()
		p.claude = nil
	}
	if p.claude == nil {
		sys := cliBridgeClaudeSessionSystemPrompt
		if p.captureScopes {
			sys += "\n" + classic.CaptureScopeInstructions
		}
		s := factory(p.modelID, sys)
		if s == nil {
			return classic.PlanDecision{}, false, nil
		}
		p.claude, p.claudeTaskID = s, req.TaskID
	}

	var img []byte
	note := ""
	if p.sendImage {
		// classic.Engine verifies screen exclusion and redaction before invoking Planner.Plan.
		if raw := selectCLIBridgeSourceImage(req); len(raw) > 0 {
			cfg, _, dErr := image.DecodeConfig(bytes.NewReader(raw))
			switch {
			case len(raw) > maxClaudeImageBytes:
				note = "Screenshot omitted: larger than the Claude bridge image limit."
			case dErr != nil:
				note = "Screenshot omitted: image could not be decoded."
			default:
				img = raw
				note = fmt.Sprintf("Screenshot attached: %dx%d pixels.", cfg.Width, cfg.Height)
			}
		}
	}
	prompt := buildCLIBridgeStepPrompt(req)
	if note != "" {
		prompt += note + "\n"
	}
	reply, err := p.claude.Turn(ctx, prompt, img)
	if err != nil {
		return classic.PlanDecision{}, true, err
	}
	dec, err = parseCLIBridgePlanDecision(reply)
	return dec, true, err
}

// Close ends the planner's persistent CLI session, if one was started.
func (p *cliBridgeClassicPlanner) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.claude != nil {
		p.claude.Close()
		p.claude = nil
	}
}

func buildCLIBridgePlanPrompt(req classic.PlanRequest) string {
	return cliBridgeClassicSystemPrompt + "\n\n" + buildCLIBridgeStepPrompt(req)
}

// buildCLIBridgeStepPrompt is the per-step part of the prompt, without the system prompt.
func buildCLIBridgeStepPrompt(req classic.PlanRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task ID: %s\nGoal: %s\n", req.TaskID, strings.TrimSpace(req.Prompt))
	fmt.Fprintf(&b, "Step: %d\n", req.StepSeq)
	w := req.Observation.ActiveWindow
	fmt.Fprintf(&b, "Active Window: id=%q app=%q title=%q bounds=(%.0f,%.0f %.0fx%.0f)\n",
		w.WindowID, w.AppID, w.Title, w.Bounds.X, w.Bounds.Y, w.Bounds.Width, w.Bounds.Height)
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

type cliBridgePlanActionWire struct {
	Kind           string   `json:"kind"`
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

type cliBridgePlanROIWire struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type cliBridgePlanWire struct {
	Done            bool                     `json:"done"`
	Summary         string                   `json:"summary"`
	Thought         string                   `json:"thought,omitempty"`
	ClarifyQuestion string                   `json:"clarify_question,omitempty"`
	Refused         bool                     `json:"refused,omitempty"`
	InspectROI      *cliBridgePlanROIWire    `json:"inspect_roi,omitempty"`
	Action          *cliBridgePlanActionWire `json:"action,omitempty"`
	Capture         string                   `json:"capture,omitempty"`
}

func stripCLIBridgeMarkdownFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		} else {
			s = strings.TrimPrefix(s, "```")
			s = strings.TrimPrefix(s, "json")
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
}

func sanitizeCLIBridgePlanText(raw string) string {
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
	if len(runes) > maxCLIBridgePlanTextRunes {
		return string(runes[:maxCLIBridgePlanTextRunes])
	}
	return clean
}

func parseCLIBridgePlanDecision(raw string) (classic.PlanDecision, error) {
	cleaned := stripCLIBridgeMarkdownFence(raw)
	if cleaned == "" {
		return classic.PlanDecision{}, errors.New("cli-bridge planner: empty reply")
	}
	var wire cliBridgePlanWire
	if err := json.Unmarshal([]byte(cleaned), &wire); err != nil {
		return classic.PlanDecision{}, fmt.Errorf("cli-bridge planner: decode plan JSON: %w", err)
	}
	dec := classic.PlanDecision{
		Done:            wire.Done,
		Summary:         sanitizeCLIBridgePlanText(wire.Summary),
		Thought:         sanitizeCLIBridgePlanText(wire.Thought),
		ClarifyQuestion: sanitizeCLIBridgePlanText(wire.ClarifyQuestion),
		Refused:         wire.Refused,
		CaptureScope:    classic.NormalizeCaptureScope(wire.Capture),
	}
	if dec.Done || dec.ClarifyQuestion != "" || dec.Refused {
		return dec, nil
	}
	// A capture-only reply just changes what the next screenshot shows.
	if wire.Action == nil && wire.InspectROI == nil && dec.CaptureScope != "" {
		return dec, nil
	}
	if wire.InspectROI != nil {
		roi := domain.Rect{
			X:      wire.InspectROI.X,
			Y:      wire.InspectROI.Y,
			Width:  wire.InspectROI.Width,
			Height: wire.InspectROI.Height,
		}
		if !roi.Valid() {
			return classic.PlanDecision{}, errors.New("cli-bridge planner: invalid inspect_roi")
		}
		dec.InspectROI = &roi
		return dec, nil
	}
	if wire.Action == nil || strings.TrimSpace(wire.Action.Kind) == "" {
		return classic.PlanDecision{}, errors.New("cli-bridge planner: done=false without a valid action")
	}
	dec.Action = &domain.Action{
		Kind:           domain.ActionKind(strings.TrimSpace(wire.Action.Kind)),
		TargetPoint:    domain.Point{X: wire.Action.X, Y: wire.Action.Y},
		EndPoint:       domain.Point{X: wire.Action.EndX, Y: wire.Action.EndY},
		DeltaX:         wire.Action.DeltaX,
		DeltaY:         wire.Action.DeltaY,
		Text:           wire.Action.Text,
		Keys:           wire.Action.Keys,
		MouseButton:    strings.TrimSpace(wire.Action.MouseButton),
		TargetWindowID: strings.TrimSpace(wire.Action.TargetWindowID),
		DisplayID:      strings.TrimSpace(wire.Action.DisplayID),
		Summary:        strings.TrimSpace(wire.Action.Summary),
	}
	return dec, nil
}
