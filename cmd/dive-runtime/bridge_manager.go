//go:build !mas && !msstore

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/ipc"
)

type activeTurnEntry struct {
	id        uint64
	cancel    context.CancelFunc
	cancelled bool
}

// BridgeManager orchestrates all Tier-1 and opt-in Tier-2 official read-only CLI bridges
// inside cmd/dive-runtime (excluded compile-time on Store builds).
type BridgeManager struct {
	BinaryOverrides map[string]string
	Timeout         time.Duration

	mu       sync.Mutex
	nextTurn uint64
	active   map[string]*activeTurnEntry
	closed   bool
	dedup    map[string]*FrameDeduper
}

func NewBridgeManager() *BridgeManager {
	return &BridgeManager{
		active: make(map[string]*activeTurnEntry),
		dedup:  make(map[string]*FrameDeduper),
	}
}

func (m *BridgeManager) binOverride(id string) string {
	if m.BinaryOverrides == nil {
		return ""
	}
	return m.BinaryOverrides[id]
}

func (m *BridgeManager) deduperFor(id string) *FrameDeduper {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.dedup[id]
	if !ok {
		d = &FrameDeduper{}
		m.dedup[id] = d
	}
	return d
}

func (m *BridgeManager) timeout() time.Duration {
	if m.Timeout > 0 {
		return m.Timeout
	}
	return defaultCLITimeout
}

func (m *BridgeManager) registerActive(tag string, cancel context.CancelFunc) (uint64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, errors.New("cli-bridge: bridge manager closed")
	}
	if cur, exists := m.active[tag]; exists && !cur.cancelled {
		return 0, fmt.Errorf("cli-bridge: request_tag %q already in flight", tag)
	}
	m.nextTurn++
	id := m.nextTurn
	m.active[tag] = &activeTurnEntry{
		id:     id,
		cancel: cancel,
	}
	return id, nil
}

func (m *BridgeManager) removeActive(tag string, id uint64) {
	m.mu.Lock()
	if cur, ok := m.active[tag]; ok && cur.id == id {
		delete(m.active, tag)
	}
	m.mu.Unlock()
}

func (m *BridgeManager) cancelTag(tag string) bool {
	m.mu.Lock()
	entry, ok := m.active[tag]
	var cancel context.CancelFunc
	if ok && !entry.cancelled {
		entry.cancelled = true
		cancel = entry.cancel
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

// Close cancels all active in-flight CLI bridge turns immediately.
func (m *BridgeManager) Close() {
	m.mu.Lock()
	m.closed = true
	cancels := make([]context.CancelFunc, 0, len(m.active))
	for tag, entry := range m.active {
		if !entry.cancelled && entry.cancel != nil {
			entry.cancelled = true
			cancels = append(cancels, entry.cancel)
		}
		delete(m.active, tag)
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

var (
	tier1Order = []string{"codex", "opencode", "claude", "pi"}
	tier2Order = []string{"agy", "kimi", "cursor", "copilot", "gemini", "qoder", "codebuddy", "qwen-code"}
)

type cliAgentMeta struct {
	DisplayName    string
	Tier           int
	DefaultBin     string
	SupportsVision bool
	AuthHint       string
}

func agentMetadata(id string) (cliAgentMeta, bool) {
	switch id {
	case "codex":
		return cliAgentMeta{DisplayName: "Codex CLI (app-server)", Tier: 1, DefaultBin: "codex", SupportsVision: true, AuthHint: "Run 'codex login' in terminal first"}, true
	case "claude":
		// Vision runs through claudeSession (stream-json); probe confirms the installed CLI supports it.
		return cliAgentMeta{DisplayName: "Claude Code CLI", Tier: 1, DefaultBin: "claude", SupportsVision: true, AuthHint: "Sign in with 'claude' in terminal first"}, true
	case "pi":
		return cliAgentMeta{DisplayName: "Pi Coding Agent (RPC)", Tier: 1, DefaultBin: "pi", SupportsVision: false, AuthHint: "Configure Pi auth in terminal first"}, true
	default:
		spec, ok := acpAgentSpecs[id]
		if !ok {
			return cliAgentMeta{}, false
		}
		return cliAgentMeta{
			DisplayName:    spec.DisplayName,
			Tier:           spec.Tier,
			DefaultBin:     spec.DefaultBin,
			SupportsVision: false, // Determined dynamically via ACP initialize.
			AuthHint:       spec.AuthHint,
		}, true
	}
}

func (m *BridgeManager) discover(allowTier2 bool) []ipc.CLIBridgeAgentStatus {
	ids := append([]string(nil), tier1Order...)
	ids = append(ids, tier2Order...)
	out := make([]ipc.CLIBridgeAgentStatus, 0, len(ids))
	for _, id := range ids {
		meta, ok := agentMetadata(id)
		if !ok {
			continue
		}
		st := ipc.CLIBridgeAgentStatus{
			ID:             id,
			DisplayName:    meta.DisplayName,
			Tier:           meta.Tier,
			SupportsVision: meta.SupportsVision,
			AuthHint:       meta.AuthHint,
		}
		bin := m.binOverride(id)
		if strings.TrimSpace(bin) == "" {
			bin = meta.DefaultBin
		}
		if _, err := exec.LookPath(bin); err == nil {
			st.Installed = true
		}
		if meta.Tier == 2 && !allowTier2 {
			st.ErrorText = ErrCLITier2NotOptedIn.Error()
		}
		out = append(out, st)
	}
	return out
}

func (m *BridgeManager) probeAgent(ctx context.Context, id string, allowTier2 bool) (ipc.CLIBridgeAgentStatus, error) {
	id = normalizeCLIBridgeID(id)
	if id == "iflow" {
		return ipc.CLIBridgeAgentStatus{ID: id, ErrorText: ErrCLIDiscontinued.Error()}, ErrCLIDiscontinued
	}
	if isTier2CLIBridge(id) && !allowTier2 {
		return ipc.CLIBridgeAgentStatus{ID: id, Tier: 2, ErrorText: ErrCLITier2NotOptedIn.Error()}, ErrCLITier2NotOptedIn
	}
	switch id {
	case "codex":
		b := &CodexAppServerBridge{BinaryPath: m.binOverride("codex"), Timeout: m.timeout(), Deduper: m.deduperFor("codex")}
		return b.Probe(ctx), nil
	case "claude":
		b := &ClaudeCLIBridge{BinaryPath: m.binOverride("claude"), Timeout: m.timeout(), Deduper: m.deduperFor("claude")}
		return b.Probe(ctx), nil
	case "pi":
		b := &PiRPCBridge{BinaryPath: m.binOverride("pi"), Timeout: m.timeout()}
		return b.Probe(ctx), nil
	default:
		spec, ok := acpAgentSpecs[id]
		if !ok {
			err := fmt.Errorf("cli-bridge: unsupported agent %q", id)
			return ipc.CLIBridgeAgentStatus{ID: id, ErrorText: err.Error()}, err
		}
		c := &ACPClient{Spec: spec, BinaryPath: m.binOverride(id), Timeout: m.timeout()}
		return c.Probe(ctx), nil
	}
}

func (m *BridgeManager) runTurn(ctx context.Context, req ipc.CLIBridgeRequest) (string, error) {
	id := normalizeCLIBridgeID(req.AgentID)
	if id == "iflow" {
		return "", ErrCLIDiscontinued
	}
	if isTier2CLIBridge(id) && !req.AllowTier2OptIn {
		return "", ErrCLITier2NotOptedIn
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return "", errors.New("cli-bridge: prompt must not be empty")
	}
	if err := validateModelID(req.ModelID); err != nil {
		return "", err
	}
	if len(req.ImagePNG) > ipc.MaxCLIBridgeImageBytes {
		return "", fmt.Errorf("cli-bridge: image exceeds %d bytes limit", ipc.MaxCLIBridgeImageBytes)
	}
	if len(req.ImagePNG) > 0 && !req.PrivacyCertified {
		return "", errors.New("cli-bridge: image attachment refused (privacy exclusion not certified)")
	}
	switch id {
	case "codex":
		b := &CodexAppServerBridge{BinaryPath: m.binOverride("codex"), Timeout: m.timeout(), Deduper: m.deduperFor("codex")}
		return b.Turn(ctx, req.ModelID, req.Prompt, req.ImagePNG, req.ImageSHA256)
	case "claude":
		if len(req.ImagePNG) > 0 {
			if _, err := verifyImageDigest(req.ImagePNG, req.ImageSHA256); err != nil {
				return "", err
			}
			s := &claudeSession{BinaryPath: m.binOverride("claude"), ModelID: req.ModelID, TurnTimeout: m.timeout()}
			defer s.Close()
			return s.Turn(ctx, req.Prompt, req.ImagePNG)
		}
		b := &ClaudeCLIBridge{BinaryPath: m.binOverride("claude"), Timeout: m.timeout(), Deduper: m.deduperFor("claude")}
		return b.Turn(ctx, req.Prompt, req.ModelID)
	case "pi":
		if len(req.ImagePNG) > 0 {
			return "", fmt.Errorf("%w: pi", ErrCLIVisionUnsupported)
		}
		b := &PiRPCBridge{BinaryPath: m.binOverride("pi"), Timeout: m.timeout()}
		return b.Turn(ctx, req.ModelID, req.Prompt)
	default:
		spec, ok := acpAgentSpecs[id]
		if !ok {
			return "", fmt.Errorf("cli-bridge: unsupported agent %q", id)
		}
		c := &ACPClient{Spec: spec, BinaryPath: m.binOverride(id), Timeout: m.timeout()}
		return c.Turn(ctx, req.ModelID, req.Prompt, req.ImagePNG, req.ImageSHA256)
	}
}

func randomRequestTag() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("cb-%d", time.Now().UnixNano())
	}
	return "cb-" + hex.EncodeToString(b[:])
}

// Handle processes one sanitized ipc.CLIBridgeRequest fail-closed.
func (m *BridgeManager) Handle(ctx context.Context, req ipc.CLIBridgeRequest) ipc.CLIBridgeResponse {
	if len(req.ImagePNG) > ipc.MaxCLIBridgeImageBytes {
		return ipc.CLIBridgeResponse{SupportedOnBuild: true, ErrorText: fmt.Sprintf("cli-bridge: image exceeds %d bytes", ipc.MaxCLIBridgeImageBytes)}
	}
	if len(req.ImagePNG) > 0 && !req.PrivacyCertified {
		return ipc.CLIBridgeResponse{SupportedOnBuild: true, ErrorText: "cli-bridge: image attachment refused (privacy exclusion not certified)"}
	}

	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "discover":
		return ipc.CLIBridgeResponse{
			SupportedOnBuild: true,
			Agents:           m.discover(req.AllowTier2OptIn),
		}

	case "probe":
		st, err := m.probeAgent(ctx, req.AgentID, req.AllowTier2OptIn)
		resp := ipc.CLIBridgeResponse{
			SupportedOnBuild: true,
			Agents:           []ipc.CLIBridgeAgentStatus{st},
		}
		if err != nil {
			resp.ErrorText = err.Error()
		}
		return resp

	case "turn":
		tag := strings.TrimSpace(req.RequestTag)
		if tag == "" {
			tag = randomRequestTag()
		}
		turnCtx, cancel := context.WithCancel(ctx)
		turnID, err := m.registerActive(tag, cancel)
		if err != nil {
			cancel()
			return ipc.CLIBridgeResponse{SupportedOnBuild: true, RequestTag: tag, ErrorText: err.Error()}
		}
		defer func() {
			m.removeActive(tag, turnID)
			cancel()
		}()
		reply, err := m.runTurn(turnCtx, req)
		if err != nil {
			return ipc.CLIBridgeResponse{
				SupportedOnBuild: true,
				RequestTag:       tag,
				ErrorText:        err.Error(),
			}
		}
		return ipc.CLIBridgeResponse{
			SupportedOnBuild: true,
			ReplyText:        reply,
			ModelUsed:        strings.TrimSpace(req.ModelID),
			RequestTag:       tag,
		}

	case "cancel":
		tag := strings.TrimSpace(req.RequestTag)
		if tag == "" {
			return ipc.CLIBridgeResponse{SupportedOnBuild: true, ErrorText: "cli-bridge: request_tag required for cancel"}
		}
		m.cancelTag(tag)
		return ipc.CLIBridgeResponse{SupportedOnBuild: true, RequestTag: tag}

	default:
		return ipc.CLIBridgeResponse{SupportedOnBuild: true, ErrorText: fmt.Sprintf("cli-bridge: unknown action %q", req.Action)}
	}
}

// ExecutePlannerCLIBridge executes a single read-only Classic Planner turn via the selected official
// CLI bridge (zero HTTP endpoints, zero API keys, fail-closed on unsupported/error/empty reply).
func ExecutePlannerCLIBridge(ctx context.Context, agentID, modelID, prompt string, allowTier2 bool) (string, error) {
	return ExecutePlannerCLIBridgeWithImage(ctx, agentID, modelID, prompt, nil, "", false, allowTier2)
}

// ExecutePlannerCLIBridgeWithImage executes a single read-only Classic Planner turn with an optional
// privacy-certified bounded PNG attachment (<= ipc.MaxCLIBridgeImageBytes) and SHA-256 digest.
func ExecutePlannerCLIBridgeWithImage(ctx context.Context, agentID, modelID, prompt string, imagePNG []byte, imageSHA256 string, privacyCertified, allowTier2 bool) (string, error) {
	mgr := NewBridgeManager()
	defer mgr.Close()
	resp := mgr.Handle(ctx, ipc.CLIBridgeRequest{
		Action:           "turn",
		AgentID:          normalizeCLIBridgeID(agentID),
		ModelID:          strings.TrimSpace(modelID),
		Prompt:           prompt,
		ImagePNG:         imagePNG,
		ImageSHA256:      strings.TrimSpace(imageSHA256),
		PrivacyCertified: privacyCertified,
		AllowTier2OptIn:  allowTier2,
	})
	if resp.ErrorText != "" {
		return "", errors.New(resp.ErrorText)
	}
	if strings.TrimSpace(resp.ReplyText) == "" {
		return "", errors.New("cli-bridge: empty reply from planner CLI bridge")
	}
	return resp.ReplyText, nil
}
