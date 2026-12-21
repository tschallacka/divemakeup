//go:build !mas && !msstore

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/ports"
)

func buildMockCLIBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	out := filepath.Join(dir, "helper"+ext)
	cmd := exec.Command("go", "build", "-o", out, filepath.Join("testdata", "mockcli", "main.go"))
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build mock CLI helper failed: %v\n%s", err, string(raw))
	}
	return out
}

func makeModeBinary(t *testing.T, baseBin, dir, mode string) string {
	t.Helper()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	dst := filepath.Join(dir, mode+ext)
	data, err := os.ReadFile(baseBin)
	if err != nil {
		t.Fatalf("read base mock bin: %v", err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatalf("write mode mock bin %s: %v", mode, err)
	}
	return dst
}

// TestCLIBridgeHelperProcess is reserved for GO_WANT_HELPER_PROCESS=1 invocation compatibility.
func TestCLIBridgeHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	t.Log("helper process active")
}

func TestCodexAppServerProbeFlagsModelsAndTurn(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()
	t.Setenv("OPENAI_API_KEY", "sk-must-be-stripped")
	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-must-be-stripped")

	for _, mode := range []string{"codex-stdio", "codex-listen", "codex-plain"} {
		bin := makeModeBinary(t, base, dir, mode)
		b := &CodexAppServerBridge{BinaryPath: bin, Timeout: 10 * time.Second, Deduper: &FrameDeduper{}}
		st := b.Probe(context.Background())
		if !st.Installed || !st.ReadOnlyVerified || !st.SupportsVision || len(st.AvailableModels) != 1 || st.AvailableModels[0] != "gpt-5-codex" {
			t.Fatalf("%s probe unexpected: %+v", mode, st)
		}
		img := []byte("png-frame-bytes")
		sum := sha256.Sum256(img)
		reply, err := b.Turn(context.Background(), "gpt-5-codex", "describe screen", img, hex.EncodeToString(sum[:]))
		if err != nil || reply != "codex image ok" {
			t.Fatalf("%s turn unexpected: reply=%q err=%v", mode, reply, err)
		}
		// Mismatched SHA-256 must fail closed.
		if _, err := b.Turn(context.Background(), "gpt-5-codex", "bad", img, strings.Repeat("0", 64)); err == nil {
			t.Fatalf("%s expected SHA-256 mismatch error", mode)
		}
	}

	// Probe turn failure must report ReadOnlyVerified=false (not trust model/list alone).
	failBin := makeModeBinary(t, base, dir, "codex-probe-fail")
	fb := &CodexAppServerBridge{BinaryPath: failBin, Timeout: 10 * time.Second}
	fst := fb.Probe(context.Background())
	if fst.ReadOnlyVerified || !strings.Contains(fst.ErrorText, "auth expired") {
		t.Fatalf("expected codex probe failure reported honestly, got %+v", fst)
	}
}

func TestACPClientOpenCodeVisionPermissionRejectAndCancelFallback(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	t.Setenv("OPENAI_API_KEY", "sk-must-be-stripped")

	// 1. OpenCode without --pure fails closed.
	noPure := makeModeBinary(t, base, dir, "opencode-no-pure")
	npClient := &ACPClient{Spec: acpAgentSpecs["opencode"], BinaryPath: noPure, Timeout: 5 * time.Second}
	npStatus := npClient.Probe(context.Background())
	if npStatus.ReadOnlyVerified {
		t.Fatalf("opencode without --pure must fail closed: %+v", npStatus)
	}

	// 2. OpenCode with image:true succeeds for both probe and image turn.
	okBin := makeModeBinary(t, base, dir, "opencode-ok")
	okClient := &ACPClient{Spec: acpAgentSpecs["opencode"], BinaryPath: okBin, Timeout: 10 * time.Second}
	okStatus := okClient.Probe(context.Background())
	if !okStatus.ReadOnlyVerified || !okStatus.SupportsVision || okStatus.Version != "mock-cli 1.2.3" || len(okStatus.AvailableModels) != 1 {
		t.Fatalf("opencode-ok probe unexpected: %+v", okStatus)
	}
	reply, err := okClient.Turn(context.Background(), "opencode/model-1", "hi", []byte("png-1"), "")
	if err != nil || reply != "opencode image ok" {
		t.Fatalf("opencode-ok image turn unexpected: reply=%q err=%v", reply, err)
	}

	// 3. OpenCode with image:false refuses image attachment fail-closed rather than silently dropping it.
	noVis := makeModeBinary(t, base, dir, "opencode-no-vision")
	nvClient := &ACPClient{Spec: acpAgentSpecs["opencode"], BinaryPath: noVis, Timeout: 10 * time.Second}
	if _, err := nvClient.Turn(context.Background(), "", "hi", []byte("png-1"), ""); !errors.Is(err, ErrCLIVisionUnsupported) {
		t.Fatalf("expected ErrCLIVisionUnsupported when promptCapabilities.image=false, got %v", err)
	}

	// 4. session/request_permission with reject_once returns ACP v1 selected optionId AND kills child group!
	rejBin := makeModeBinary(t, base, dir, "opencode-perm-reject")
	rejClient := &ACPClient{Spec: acpAgentSpecs["opencode"], BinaryPath: rejBin, Timeout: 10 * time.Second}
	start := time.Now()
	if _, err := rejClient.Turn(context.Background(), "", "hi", nil, ""); !errors.Is(err, ErrCLIPermissionViolation) {
		t.Fatalf("expected ErrCLIPermissionViolation, got %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("expected rapid kill-on-violation, took %v", time.Since(start))
	}
	rejLog, err := os.ReadFile(filepath.Join(fakeHome, "opencode-perm-reject.log"))
	if err != nil {
		t.Fatalf("read reject log: %v", err)
	}
	if !strings.Contains(string(rejLog), `"outcome":"selected"`) || !strings.Contains(string(rejLog), `"optionId":"rej-once-42"`) {
		t.Fatalf("expected ACP v1 selected reject_once optionId, got %s", string(rejLog))
	}

	// 5. session/request_permission without reject option returns ACP v1 cancelled (NEVER literal "Deny")!
	canBin := makeModeBinary(t, base, dir, "opencode-perm-cancel")
	canClient := &ACPClient{Spec: acpAgentSpecs["opencode"], BinaryPath: canBin, Timeout: 10 * time.Second}
	if _, err := canClient.Turn(context.Background(), "", "hi", nil, ""); !errors.Is(err, ErrCLIPermissionViolation) {
		t.Fatalf("expected ErrCLIPermissionViolation for cancel fallback, got %v", err)
	}
	canLog, err := os.ReadFile(filepath.Join(fakeHome, "opencode-perm-cancel.log"))
	if err != nil {
		t.Fatalf("read cancel log: %v", err)
	}
	if !strings.Contains(string(canLog), `"outcome":"cancelled"`) || strings.Contains(string(canLog), `"Deny"`) {
		t.Fatalf("expected ACP v1 cancelled fallback (never Deny), got %s", string(canLog))
	}
}

func TestPiRPCAndHardenedClaudeAndTier2OptIn(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()
	t.Setenv("OPENAI_API_KEY", "sk-must-be-stripped")

	// Pi RPC: unsafe missing --no-tools fails closed, safe passes all flags, tool_execution_start kills group.
	piUnsafe := makeModeBinary(t, base, dir, "pi-unsafe")
	if st := (&PiRPCBridge{BinaryPath: piUnsafe}).Probe(context.Background()); st.ReadOnlyVerified {
		t.Fatalf("pi-unsafe must fail closed: %+v", st)
	}
	piOK := makeModeBinary(t, base, dir, "pi-ok")
	piReply, err := (&PiRPCBridge{BinaryPath: piOK, Timeout: 10 * time.Second}).Turn(context.Background(), "", "hello pi")
	if err != nil || piReply != "pi rpc ok" {
		t.Fatalf("pi-ok turn unexpected: reply=%q err=%v", piReply, err)
	}
	piViol := makeModeBinary(t, base, dir, "pi-tool-violation")
	if _, err := (&PiRPCBridge{BinaryPath: piViol, Timeout: 10 * time.Second}).Turn(context.Background(), "", "oops"); !errors.Is(err, ErrCLIPermissionViolation) {
		t.Fatalf("expected ErrCLIPermissionViolation on Pi tool_execution_start, got %v", err)
	}

	// Claude hardened probe & empty MCP JSON + disabled slash commands + honest SupportsVision:false.
	claudeUnsafe := makeModeBinary(t, base, dir, "claude-unsafe")
	if st := (&ClaudeCLIBridge{BinaryPath: claudeUnsafe}).Probe(context.Background()); st.ReadOnlyVerified {
		t.Fatalf("claude-unsafe must fail closed: %+v", st)
	}
	claudeNoStrict := makeModeBinary(t, base, dir, "claude-missing-strict-mcp")
	if st := (&ClaudeCLIBridge{BinaryPath: claudeNoStrict}).Probe(context.Background()); st.ReadOnlyVerified {
		t.Fatalf("claude-missing-strict-mcp must fail closed: %+v", st)
	}
	if _, err := (&ClaudeCLIBridge{BinaryPath: claudeNoStrict}).Turn(context.Background(), "plan", ""); !errors.Is(err, ErrCLIToolLockUnsupported) {
		t.Fatalf("claude-missing-strict-mcp Turn expected ErrCLIToolLockUnsupported, got %v", err)
	}
	claudeOK := makeModeBinary(t, base, dir, "claude-hardened")
	cs := (&ClaudeCLIBridge{BinaryPath: claudeOK}).Probe(context.Background())
	if !cs.ReadOnlyVerified || cs.SupportsVision {
		t.Fatalf("claude-hardened status unexpected (must be ReadOnlyVerified=true, SupportsVision=false): %+v", cs)
	}
	cReply, err := (&ClaudeCLIBridge{BinaryPath: claudeOK, Timeout: 10 * time.Second}).Turn(context.Background(), "plan safely", "")
	if err != nil || cReply != "claude hardened ok" {
		t.Fatalf("claude-hardened turn unexpected: reply=%q err=%v", cReply, err)
	}

	// Tier-2 opt-in rejection when false, success when true, and discontinued iflow always rejected.
	agyOK := makeModeBinary(t, base, dir, "agy-ok")
	mgr := NewBridgeManager()
	mgr.BinaryOverrides = map[string]string{"agy": agyOK}
	for _, t2 := range tier2Order {
		resp := mgr.Handle(context.Background(), ipc.CLIBridgeRequest{Action: "probe", AgentID: t2, AllowTier2OptIn: false})
		if !strings.Contains(resp.ErrorText, "opt-in") {
			t.Fatalf("tier-2 %s must be rejected without opt-in, got %+v", t2, resp)
		}
	}
	agyResp := mgr.Handle(context.Background(), ipc.CLIBridgeRequest{Action: "turn", AgentID: "agy", Prompt: "hi", AllowTier2OptIn: true})
	if agyResp.ErrorText != "" || agyResp.ReplyText != "agy tier2 ok" {
		t.Fatalf("tier-2 agy opted-in turn failed: %+v", agyResp)
	}
	iflowResp := mgr.Handle(context.Background(), ipc.CLIBridgeRequest{Action: "probe", AgentID: "iflow", AllowTier2OptIn: true})
	if !strings.Contains(iflowResp.ErrorText, "discontinued") {
		t.Fatalf("iflow must remain permanently rejected, got %+v", iflowResp)
	}
}

func TestPlannerConfigCLIBridgeZeroHTTPAndProposalJSONRejected(t *testing.T) {
	// 1. planner_config returns Source=cli_bridge with zero Endpoint and zero APIKey lookup.
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	store, err := config.NewStore(cfgPath)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	cfg := config.DefaultConfig()
	cfg.Planner.Enabled = true
	cfg.Planner.BaseURL = "https://api.openai.com/v1"
	cfg.Planner.Model = "gpt-5-codex"
	cfg.Planner.CLIBridge = config.CLIBridgeCodex
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}
	res, _, err := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath: cfgPath,
		Secrets:    config.NewMemorySecretStore(),
	})
	if err != nil {
		t.Fatalf("resolveClassicPlannerSettings cli_bridge: %v", err)
	}
	if res.Source != "cli_bridge" || res.CLIBridge != "codex" || res.Endpoint != "" || len(res.APIKey) != 0 {
		t.Fatalf("cli_bridge must bypass HTTPS and API keys completely, got %+v", res)
	}

	// 2. Compiled dive-runtime binary MUST fail-closed reject deprecated -proposal-json.
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	rtBin := filepath.Join(dir, "dive-runtime"+ext)
	buildCmd := exec.Command("go", "build", "-o", rtBin, ".")
	if raw, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build dive-runtime: %v\n%s", err, string(raw))
	}
	badCmd := exec.Command(rtBin, "-ticket-file", "unused.ticket", "-proposal-json", `{"action":"click"}`)
	out, runErr := badCmd.CombinedOutput()
	if runErr == nil {
		t.Fatalf("expected -proposal-json to fail closed with non-zero exit")
	}
	if !strings.Contains(string(out), "-proposal-file") {
		t.Fatalf("expected migration guidance pointing to -proposal-file, got: %s", string(out))
	}

	// 3. Inline -classic-prompt MUST fail closed with migration guidance.
	badPromptCmd := exec.Command(rtBin, "-classic-prompt", "click submit")
	pOut, pRunErr := badPromptCmd.CombinedOutput()
	if pRunErr == nil {
		t.Fatalf("expected -classic-prompt inline argv to fail closed with non-zero exit")
	}
	if !strings.Contains(string(pOut), "-classic-prompt-file") || !strings.Contains(string(pOut), "-classic-prompt-stdin") {
		t.Fatalf("expected migration guidance for -classic-prompt, got: %s", string(pOut))
	}

	// 4. -classic-prompt-stdin MUST NOT block unrelated non-Classic modes (smoke mode with open stdin pipe).
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer func() {
		_ = pw.Close()
		_ = pr.Close()
	}()
	smokeCtx, smokeCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer smokeCancel()
	smokeCmd := exec.CommandContext(smokeCtx, rtBin, "-classic-prompt-stdin")
	smokeCmd.Stdin = pr
	smokeOut, smokeErr := smokeCmd.CombinedOutput()
	if smokeErr != nil {
		t.Fatalf("smoke mode with -classic-prompt-stdin should not block or fail: err=%v out=%s", smokeErr, string(smokeOut))
	}
	if !strings.Contains(string(smokeOut), "dive-runtime ok:") {
		t.Fatalf("expected smoke output, got: %s", string(smokeOut))
	}
}

func TestReadOnlyBridgeServerEndToEndAndCancel(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir, err := os.MkdirTemp("", "dv-robs-")
	if err != nil {
		t.Fatalf("mkdirtemp: %v", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	slowBin := makeModeBinary(t, base, dir, "hang-slow")
	mgr := NewBridgeManager()
	mgr.BinaryOverrides = map[string]string{"pi": slowBin}

	sock := filepath.Join(dir, "cb.sock")
	ticketPath := filepath.Join(dir, "cb.ticket")
	secret := make([]byte, 32)
	_, _ = rand.Read(secret)
	if err := ipc.WriteTicketFileExclusive(ticketPath, ipc.Ticket{
		PrincipalID: "ui-ro-1",
		Role:        domain.RoleUI,
		SocketPath:  sock,
		SecretHex:   hex.EncodeToString(secret),
	}); err != nil {
		t.Fatalf("write ticket: %v", err)
	}

	peer := ipc.PeerIdentity{PID: os.Getpid(), BinaryPath: "/test/dive-launcher"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srvErrCh := make(chan error, 1)
	go func() {
		srvErrCh <- runReadOnlyBridgeServerWithOpts(ctx, readOnlyBridgeServerOpts{
			SocketPath:    sock,
			TicketFile:    ticketPath,
			PeerPID:       peer.PID,
			PeerBin:       peer.BinaryPath,
			PeerInspector: func(_ net.Conn) (ipc.PeerIdentity, error) { return peer, nil },
			Manager:       mgr,
		})
	}()

	var client *ipc.Client
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		c, dErr := ipc.Dial(ctx, sock, "ui-ro-1", secret)
		if dErr == nil {
			client = c
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if client == nil {
		t.Fatalf("failed to dial readonly bridge IPC server")
	}

	// 1. Discover succeeds.
	var disc ipc.CLIBridgeResponse
	if err := client.Call(ctx, ipc.MsgCLIBridge, ipc.CLIBridgeRequest{Action: "discover"}, &disc); err != nil || !disc.SupportedOnBuild || len(disc.Agents) == 0 {
		t.Fatalf("discover failed: resp=%+v err=%v", disc, err)
	}

	// 2. Non-CLIBridge messages (MsgBrokerStatus, MsgTaskCreate, MsgActionProposal) MUST fail closed with ErrForbiddenRole.
	for _, badMsg := range []string{ipc.MsgBrokerStatus, ipc.MsgTaskCreate, ipc.MsgActionProposal} {
		var dummy any
		err := client.Call(ctx, badMsg, map[string]any{}, &dummy)
		if err == nil || !strings.Contains(err.Error(), ipc.ErrForbiddenRole.Error()) {
			t.Fatalf("expected ErrForbiddenRole for %s on readonly bridge server, got %v", badMsg, err)
		}
	}

	// 3. In-flight turn cancelled via Action: "cancel" returns rapidly.
	turnDone := make(chan ipc.CLIBridgeResponse, 1)
	go func() {
		var resp ipc.CLIBridgeResponse
		_ = client.Call(ctx, ipc.MsgCLIBridge, ipc.CLIBridgeRequest{
			Action:     "turn",
			AgentID:    "pi",
			Prompt:     "slow",
			RequestTag: "cancel-me-1",
		}, &resp)
		turnDone <- resp
	}()
	time.Sleep(150 * time.Millisecond)
	var cancelResp ipc.CLIBridgeResponse
	if err := client.Call(ctx, ipc.MsgCLIBridge, ipc.CLIBridgeRequest{Action: "cancel", RequestTag: "cancel-me-1"}, &cancelResp); err != nil {
		t.Fatalf("cancel IPC failed: %v", err)
	}
	select {
	case resp := <-turnDone:
		if resp.ErrorText == "" {
			t.Fatalf("expected cancelled turn to return error text, got %+v", resp)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled CLI bridge turn")
	}

	// Confirm clean exit on disconnect.
	_ = client.Close()
	select {
	case err := <-srvErrCh:
		if err != nil {
			t.Fatalf("readonly bridge server exited with error: %v", err)
		}
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("readonly bridge server did not exit promptly after client disconnect")
	}
}

func TestTier2ACPToolLockMandatoryFailClosed(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()
	t.Setenv("OPENAI_API_KEY", "sk-must-be-stripped")

	unsafeCases := []struct {
		id   string
		mode string
	}{
		{"agy", "agy-no-sandbox"},
		{"kimi", "kimi-no-plan"},
		{"cursor", "cursor-unsafe"},
		{"copilot", "copilot-unsafe"},
		{"gemini", "gemini-unsafe"},
		{"gemini", "gemini-no-sandbox-trap"},
		{"gemini", "gemini-sandbox-ok"}, // standalone --sandbox is no longer sufficient read-only tool lock
		{"qoder", "qoder-unsafe"},
		{"codebuddy", "codebuddy-unsafe"},
		{"qwen-code", "qwen-code-unsafe"},
	}
	for _, tc := range unsafeCases {
		bin := makeModeBinary(t, base, dir, tc.mode)
		c := &ACPClient{Spec: acpAgentSpecs[tc.id], BinaryPath: bin, Timeout: 5 * time.Second}
		st := c.Probe(context.Background())
		if st.ReadOnlyVerified {
			t.Fatalf("%s (%s) must fail closed with ReadOnlyVerified=false, got %+v", tc.id, tc.mode, st)
		}
		if !strings.Contains(st.ErrorText, "lacks verifiable read-only tool-lock/sandbox flags") {
			t.Fatalf("%s (%s) unexpected error text: %q", tc.id, tc.mode, st.ErrorText)
		}
		if _, err := c.Turn(context.Background(), "", "prompt must never be sent", nil, ""); !errors.Is(err, ErrCLIToolLockUnsupported) {
			t.Fatalf("%s (%s) Turn expected ErrCLIToolLockUnsupported, got %v", tc.id, tc.mode, err)
		}
	}

	// Verified isolation flags succeed: agy (split help), kimi (--plan + isolated env), cursor (--plan), gemini (--approval-mode plan).
	okCases := []struct {
		id   string
		mode string
		want string
	}{
		{"agy", "agy-split-help", "agy tier2 ok"},
		{"kimi", "kimi-ok", "kimi plan ok"},
		{"cursor", "cursor-plan-ok", "cursor plan ok"},
		{"gemini", "gemini-plan-ok", "gemini plan ok"},
	}
	for _, tc := range okCases {
		bin := makeModeBinary(t, base, dir, tc.mode)
		c := &ACPClient{Spec: acpAgentSpecs[tc.id], BinaryPath: bin, Timeout: 10 * time.Second}
		st := c.Probe(context.Background())
		if !st.ReadOnlyVerified {
			t.Fatalf("%s (%s) expected ReadOnlyVerified=true, got %+v", tc.id, tc.mode, st)
		}
		reply, err := c.Turn(context.Background(), "", "hi", nil, "")
		if err != nil || reply != tc.want {
			t.Fatalf("%s (%s) unexpected turn result: reply=%q err=%v", tc.id, tc.mode, reply, err)
		}
	}

	// hasHelpTokenGroup MUST match tokens strictly within the same line (never across adjacent lines).
	if hasHelpTokenGroup("--mode foo\nplan next step", []string{"--mode", "plan"}) {
		t.Fatal("hasHelpTokenGroup must not join two unrelated consecutive lines")
	}
	if !hasHelpTokenGroup("  --mode <mode>  use plan mode\n  --other flag", []string{"--mode", "plan"}) {
		t.Fatal("hasHelpTokenGroup should match tokens on the same line")
	}
}

func TestPiMandatoryNoExtensionsAndNoMCP(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()
	for _, mode := range []string{"pi-missing-no-ext", "pi-missing-no-mcp"} {
		bin := makeModeBinary(t, base, dir, mode)
		b := &PiRPCBridge{BinaryPath: bin, Timeout: 5 * time.Second}
		st := b.Probe(context.Background())
		if st.ReadOnlyVerified || !strings.Contains(st.ErrorText, ErrCLIToolLockUnsupported.Error()) {
			t.Fatalf("%s must fail closed with ErrCLIToolLockUnsupported, got %+v", mode, st)
		}
		if _, err := b.Turn(context.Background(), "", "hi"); !errors.Is(err, ErrCLIToolLockUnsupported) {
			t.Fatalf("%s Turn expected ErrCLIToolLockUnsupported, got %v", mode, err)
		}
	}
}

func TestCodexAndPiTruncatedEOFFailClosed(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()

	// Codex EOF after partial delta without turn/completed -> ErrCLITruncatedTurn.
	codexTrunc := makeModeBinary(t, base, dir, "codex-truncated")
	if _, err := (&CodexAppServerBridge{BinaryPath: codexTrunc, Timeout: 5 * time.Second}).Turn(context.Background(), "", "hi", nil, ""); !errors.Is(err, ErrCLITruncatedTurn) {
		t.Fatalf("expected ErrCLITruncatedTurn for codex-truncated, got %v", err)
	}
	codexFailed := makeModeBinary(t, base, dir, "codex-completed-failed")
	if _, err := (&CodexAppServerBridge{BinaryPath: codexFailed, Timeout: 5 * time.Second}).Turn(context.Background(), "", "hi", nil, ""); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("expected failed status error for codex-completed-failed, got %v", err)
	}
	codexNoStatus := makeModeBinary(t, base, dir, "codex-completed-missing-status")
	if _, err := (&CodexAppServerBridge{BinaryPath: codexNoStatus, Timeout: 5 * time.Second}).Turn(context.Background(), "", "hi", nil, ""); !errors.Is(err, ErrCLITruncatedTurn) {
		t.Fatalf("expected ErrCLITruncatedTurn for codex-completed-missing-status, got %v", err)
	}

	// Pi EOF after partial delta without agent_end/turn_end -> ErrCLITruncatedTurn.
	piTrunc := makeModeBinary(t, base, dir, "pi-truncated")
	if _, err := (&PiRPCBridge{BinaryPath: piTrunc, Timeout: 5 * time.Second}).Turn(context.Background(), "", "hi"); !errors.Is(err, ErrCLITruncatedTurn) {
		t.Fatalf("expected ErrCLITruncatedTurn for pi-truncated, got %v", err)
	}
	piTurnEndErr := makeModeBinary(t, base, dir, "pi-turn-end-error")
	if _, err := (&PiRPCBridge{BinaryPath: piTurnEndErr, Timeout: 5 * time.Second}).Turn(context.Background(), "", "hi"); err == nil || !strings.Contains(err.Error(), "error") {
		t.Fatalf("expected error for pi-turn-end-error, got %v", err)
	}
	piTurnEndOK := makeModeBinary(t, base, dir, "pi-turn-end-ok")
	reply, err := (&PiRPCBridge{BinaryPath: piTurnEndOK, Timeout: 5 * time.Second}).Turn(context.Background(), "", "hi")
	if err != nil || reply != "pi rpc ok" {
		t.Fatalf("expected success for pi-turn-end-ok, got reply=%q err=%v", reply, err)
	}
}

func TestBridgeManagerCancelTagReuseRace(t *testing.T) {
	mgr := NewBridgeManager()
	var cancelled1, cancelled2 atomic.Bool
	id1, err := mgr.registerActive("same-tag", func() { cancelled1.Store(true) })
	if err != nil {
		t.Fatalf("register id1: %v", err)
	}
	if !mgr.cancelTag("same-tag") || !cancelled1.Load() {
		t.Fatal("expected cancelTag to cancel id1")
	}
	// Re-registering same tag before id1 defers removeActive MUST supersede cleanly.
	id2, err := mgr.registerActive("same-tag", func() { cancelled2.Store(true) })
	if err != nil {
		t.Fatalf("register id2: %v", err)
	}
	if id2 == id1 {
		t.Fatalf("expected unique turnID, got duplicate %d", id2)
	}
	// Deferred removeActive for id1 MUST NOT delete id2.
	mgr.removeActive("same-tag", id1)
	if !mgr.cancelTag("same-tag") || !cancelled2.Load() {
		t.Fatal("expected id2 to remain registered and cancellable after id1 removeActive")
	}
	mgr.removeActive("same-tag", id2)

	// Concurrent stress check under -race.
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				ctx, cancel := context.WithCancel(context.Background())
				if id, rErr := mgr.registerActive("race-tag", cancel); rErr == nil {
					mgr.cancelTag("race-tag")
					mgr.removeActive("race-tag", id)
				}
				cancel()
				_ = ctx.Err()
			}
		}()
	}
	wg.Wait()
}

type fakeClassicObserver struct {
	seq atomic.Int32
}

func (o *fakeClassicObserver) Displays(_ context.Context) ([]domain.DisplayInfo, error) {
	return []domain.DisplayInfo{{
		ID:             "disp-1",
		Name:           "Primary",
		PhysicalBounds: domain.Rect{Width: 1280, Height: 720},
		LogicalBounds:  domain.Rect{Width: 1280, Height: 720},
		ScaleFactor:    1,
		IsPrimary:      true,
	}}, nil
}

func (o *fakeClassicObserver) ActiveWindow(_ context.Context, _ int) (domain.WindowIdentity, error) {
	return domain.WindowIdentity{
		WindowID:             "win-1",
		PID:                  123,
		ProcessStartUnixNano: 1,
		AppID:                "app",
		Title:                "Demo",
		Integrity:            domain.IntegrityMedium,
		Bounds:               domain.Rect{Width: 1280, Height: 720},
	}, nil
}

func (o *fakeClassicObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	n := o.seq.Add(1)
	return domain.ObservationSnapshot{
		ObservationID:      "obs-" + string(rune('0'+n)),
		SessionID:          req.SessionID,
		Epoch:              req.Epoch,
		DisplayRevision:    1,
		TargetRevision:     uint64(n),
		TargetRegionDigest: "digest-" + string(rune('0'+n)),
		CapturedAt:         time.Now(),
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "win-1",
			PID:                  123,
			ProcessStartUnixNano: 1,
			AppID:                "app",
			Title:                "Demo",
			Integrity:            domain.IntegrityMedium,
			Bounds:               domain.Rect{Width: 1280, Height: 720},
		},
	}, nil
}

type fakeClassicProposer struct {
	proposals []domain.ActionProposal
}

func (p *fakeClassicProposer) Propose(_ context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	p.proposals = append(p.proposals, prop)
	return domain.ActionResult{ActionID: prop.ActionID, Epoch: prop.Epoch, Outcome: domain.OutcomeSubmitted}, nil
}

func TestCLIBridgeClassicPlannerThroughRealClassicEngine(t *testing.T) {
	base := buildMockCLIBinary(t)
	dir := t.TempDir()
	codexPlanBin := makeModeBinary(t, base, dir, "codex-classic-plan")

	planner := newCLIBridgeClassicPlanner("codex", "gpt-5-codex", false)
	planner.executeFunc = func(ctx context.Context, agentID, modelID, prompt string, _ bool) (string, error) {
		if agentID != "codex" {
			t.Fatalf("unexpected agentID %q", agentID)
		}
		b := &CodexAppServerBridge{BinaryPath: codexPlanBin, Timeout: 10 * time.Second}
		return b.Turn(ctx, modelID, prompt, nil, "")
	}

	prop := &fakeClassicProposer{}
	eng, err := classic.NewEngine(classic.Config{
		SessionID:     "sess-cb-1",
		PrincipalID:   "rt-1",
		PrincipalRole: domain.RoleRuntime,
		ShareMode:     domain.ShareFollowActive,
		MaxSteps:      4,
		Observer:      &fakeClassicObserver{},
		Proposer:      prop,
		Planner:       planner,
		PostVerifier: func(_ context.Context, before, after domain.ObservationSnapshot, _ domain.Action) (bool, string) {
			return after.TargetRegionDigest != before.TargetRegionDigest, "changed"
		},
	})
	if err != nil {
		t.Fatalf("classic.NewEngine: %v", err)
	}
	res, err := eng.Run(context.Background(), "task-cb-1", "move cursor then finish", 1)
	if err != nil {
		t.Fatalf("eng.Run: %v", err)
	}
	if res.Status != classic.RunCompleted || res.Summary != "goal complete" {
		t.Fatalf("expected completed run from CLI bridge classic planner, got %+v", res)
	}
	if len(prop.proposals) != 1 || prop.proposals[0].Action.Kind != domain.ActionMove || prop.proposals[0].Action.TargetPoint.X != 120 {
		t.Fatalf("expected 1 structured move proposal via SafetyBroker proposer path, got %+v", prop.proposals)
	}

	// Malformed non-JSON reply from CLI bridge must fail closed (never fake completion).
	if _, err := parseCLIBridgePlanDecision("not json at all"); err == nil {
		t.Fatal("expected malformed CLI bridge reply rejected fail-closed")
	}
}

func makeTestJPEG(t *testing.T, w, h int, c color.Color, quality int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestCLIBridgeClassicPlannerPassesBoundedPNGAndNotesTextOnly(t *testing.T) {
	obsJPEG := makeTestJPEG(t, 64, 48, color.RGBA{R: 20, G: 80, B: 160, A: 255}, 80)
	inspectJPEG := makeTestJPEG(t, 40, 30, color.RGBA{R: 220, G: 60, B: 40, A: 255}, 85)

	// 1. Vision-capable bridge receives bounded PNG with matching SHA-256 and PrivacyCertified=true, preferring InspectJPEG.
	var gotPNG []byte
	var gotSHA string
	var gotCert bool
	var gotPrompt string
	vp := newCLIBridgeClassicPlanner("codex", "gpt-5-codex", false)
	vp.sendImage = true
	vp.executeWithImageFunc = func(_ context.Context, _, _, prompt string, imagePNG []byte, imageSHA256 string, privacyCertified, _ bool) (string, error) {
		gotPrompt = prompt
		gotPNG = imagePNG
		gotSHA = imageSHA256
		gotCert = privacyCertified
		return `{"done":true,"summary":"seen"}`, nil
	}
	if _, err := vp.Plan(context.Background(), classic.PlanRequest{
		TaskID:      "t-vis",
		Prompt:      "inspect",
		StepSeq:     1,
		Observation: domain.ObservationSnapshot{EncodedJPEG: obsJPEG},
		InspectJPEG: inspectJPEG,
	}); err != nil {
		t.Fatalf("vision Plan failed: %v", err)
	}
	if len(gotPNG) == 0 || len(gotPNG) > ipc.MaxCLIBridgeImageBytes || !bytes.HasPrefix(gotPNG, cliBridgePNGMagic) || !gotCert {
		t.Fatalf("expected valid certified PNG <= 512 KiB, len=%d cert=%v", len(gotPNG), gotCert)
	}
	sum := sha256.Sum256(gotPNG)
	if gotSHA != hex.EncodeToString(sum[:]) {
		t.Fatalf("SHA-256 mismatch: got %q want %q", gotSHA, hex.EncodeToString(sum[:]))
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(gotPNG))
	if err != nil || cfg.Width != 40 || cfg.Height != 30 {
		t.Fatalf("expected InspectJPEG (40x30) preferred over Observation JPEG, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}

	// 2. SelfPolluted observations MUST NEVER attach an image.
	gotPNG = nil
	gotCert = true
	if _, err := vp.Plan(context.Background(), classic.PlanRequest{
		TaskID:      "t-polluted",
		Prompt:      "inspect",
		StepSeq:     2,
		Observation: domain.ObservationSnapshot{EncodedJPEG: obsJPEG, SelfPolluted: true},
		InspectJPEG: inspectJPEG,
	}); err != nil {
		t.Fatalf("polluted Plan failed: %v", err)
	}
	if len(gotPNG) != 0 || gotCert {
		t.Fatalf("self-polluted observation must omit image and keep privacyCertified=false, len=%d cert=%v", len(gotPNG), gotCert)
	}

	// 3. Noisy large image (> 512 KiB as PNG) is downscaled to <= 512 KiB PNG.
	noisy := image.NewRGBA(image.Rect(0, 0, 900, 900))
	var noiseBuf [900 * 900 * 4]byte
	_, _ = rand.Read(noiseBuf[:])
	copy(noisy.Pix, noiseBuf[:])
	var bigJPEGBuf bytes.Buffer
	if err := jpeg.Encode(&bigJPEGBuf, noisy, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode noisy jpeg: %v", err)
	}
	scaledPNG, scaledSHA, note := prepareCLIBridgeImagePNG(bigJPEGBuf.Bytes())
	if note != "" || len(scaledPNG) == 0 || len(scaledPNG) > ipc.MaxCLIBridgeImageBytes || !bytes.HasPrefix(scaledPNG, cliBridgePNGMagic) {
		t.Fatalf("expected noisy image downscaled to <= 512 KiB PNG, len=%d note=%q", len(scaledPNG), note)
	}
	sumScaled := sha256.Sum256(scaledPNG)
	if scaledSHA != hex.EncodeToString(sumScaled[:]) {
		t.Fatalf("scaled PNG SHA-256 mismatch")
	}

	// 4. Text-only bridge (pi) omits image and documents omission cleanly in prompt.
	// Claude carries images through its persistent session; see claude_session_test.go.
	tp := newCLIBridgeClassicPlanner("pi", "", false)
	tp.sendImage = true
	tp.executeWithImageFunc = func(_ context.Context, _, _, prompt string, imagePNG []byte, imageSHA256 string, privacyCertified, _ bool) (string, error) {
		gotPrompt = prompt
		gotPNG = imagePNG
		gotSHA = imageSHA256
		gotCert = privacyCertified
		return `{"done":true,"summary":"text only"}`, nil
	}
	if _, err := tp.Plan(context.Background(), classic.PlanRequest{
		TaskID:      "t-text",
		Prompt:      "describe",
		StepSeq:     1,
		Observation: domain.ObservationSnapshot{EncodedJPEG: obsJPEG},
	}); err != nil {
		t.Fatalf("text-only Plan failed: %v", err)
	}
	if len(gotPNG) != 0 || gotSHA != "" || gotCert || !strings.Contains(gotPrompt, "text-only") {
		t.Fatalf("expected text-only bridge to omit image and note it, len=%d sha=%q cert=%v prompt=%q", len(gotPNG), gotSHA, gotCert, gotPrompt)
	}
}
