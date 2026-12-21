//go:build !mas && !msstore

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/ipc"
)

// ADR-0006: Isolated Official CLI Subscription Bridge (strictly inside cmd/dive-runtime,
// excluded compile-time on mas/msstore builds; NEVER linked by cmd/dive or pure-core packages).

var (
	ErrCLIBinaryNotFound           = errors.New("cli-bridge: official CLI binary not found in PATH")
	ErrCLIToolLockUnsupported      = errors.New("cli-bridge: installed CLI version does not support mandatory read-only tool lock; refusing fail-closed")
	ErrCLIOutputTooLarge           = errors.New("cli-bridge: CLI stdout exceeded safety bound")
	ErrCLIPermissionViolation      = errors.New("cli-bridge: subprocess attempted forbidden tool/permission request; process group terminated")
	ErrCLITier2NotOptedIn          = errors.New("cli-bridge: Tier-2 CLI bridge requires explicit user opt-in")
	ErrCLIDiscontinued             = errors.New("cli-bridge: CLI agent is discontinued and permanently disabled")
	ErrCLIVisionUnsupported        = errors.New("cli-bridge: selected CLI bridge does not advertise image/vision support")
	ErrCLIModelUnsupported         = errors.New("cli-bridge: installed CLI version does not support --model flag; leave model empty to use CLI default")
	ErrCLITruncatedTurn            = errors.New("cli-bridge: subprocess exited before terminal completion event")
	ErrCLIBridgeUnsupportedOnStore = errors.New("cli-bridge: CLI subscription bridges are disabled in Store builds")
)

// CLIBridgeSupportedOnBuild reports whether official CLI bridges are compiled into this binary.
func CLIBridgeSupportedOnBuild() bool {
	return true
}

const (
	maxCLIOutputBytes = 512 * 1024
	defaultCLITimeout = 45 * time.Second
	defaultProbeLimit = 5 * time.Second
)

var safeChildEnvAllowlist = map[string]struct{}{
	"PATH":            {},
	"HOME":            {},
	"USER":            {},
	"LOGNAME":         {},
	"LANG":            {},
	"LC_ALL":          {},
	"LC_CTYPE":        {},
	"TERM":            {},
	"TMPDIR":          {},
	"XDG_CONFIG_HOME": {},
	"XDG_CACHE_HOME":  {},
	"XDG_STATE_HOME":  {},
	"USERPROFILE":     {},
	"APPDATA":         {},
	"LOCALAPPDATA":    {},
	"SYSTEMROOT":      {},
	"COMSPEC":         {},
	"WINDIR":          {},
}

// MinimalChildEnv filters an environment slice down to a strict non-secret allowlist,
// stripping ALL *_API_KEY, *_TOKEN, *_SECRET, OPENAI_*, ANTHROPIC_*, GEMINI_*, QWEN_*, CF_*
// variables so an untrusted screen prompt can never exfiltrate host credentials (ADR-0006 / BOT-HARI-01).
func MinimalChildEnv(environ []string) []string {
	out := make([]string, 0, 16)
	for _, kv := range environ {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(k))
		if _, allowed := safeChildEnvAllowlist[upper]; allowed {
			out = append(out, kv)
		}
	}
	return out
}

// PrepareReadOnlyWorkdir creates an isolated empty working directory with 0500 permissions
// on POSIX hosts so relative file writes fail at the OS layer (ADR-0006).
func PrepareReadOnlyWorkdir() (dir string, cleanup func(), err error) {
	tmp, err := os.MkdirTemp("", "dive-cli-ro-*")
	if err != nil {
		return "", nil, err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(tmp, 0o500); err != nil {
			_ = os.RemoveAll(tmp)
			return "", nil, err
		}
	}
	return tmp, func() {
		if runtime.GOOS != "windows" {
			_ = os.Chmod(tmp, 0o700)
		}
		_ = os.RemoveAll(tmp)
	}, nil
}

// FrameDeduper computes SHA-256 digests of outbound screenshots so unchanged frames are never
// redundantly transmitted to subscription CLI bridges.
type FrameDeduper struct {
	mu       sync.Mutex
	lastHash string
}

// CheckAndMark returns (digest, unchanged).
func (d *FrameDeduper) CheckAndMark(frameBytes []byte) (string, bool) {
	sum := sha256.Sum256(frameBytes)
	digest := hex.EncodeToString(sum[:])
	d.mu.Lock()
	defer d.mu.Unlock()
	if digest == d.lastHash {
		return digest, true
	}
	d.lastHash = digest
	return digest, false
}

func verifyImageDigest(img []byte, declaredSHA256 string) (string, error) {
	sum := sha256.Sum256(img)
	actual := hex.EncodeToString(sum[:])
	decl := strings.ToLower(strings.TrimSpace(declaredSHA256))
	if decl != "" && decl != actual {
		return "", errors.New("cli-bridge: image SHA-256 digest mismatch")
	}
	return actual, nil
}

func normalizeCLIBridgeID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if id == "none" {
		return ""
	}
	return id
}

func isTier2CLIBridge(id string) bool {
	switch normalizeCLIBridgeID(id) {
	case "agy", "kimi", "cursor", "copilot", "gemini", "qoder", "codebuddy", "qwen-code":
		return true
	default:
		return false
	}
}

func validateModelID(modelID string) error {
	if err := config.ValidateCLIBridgeModelID(modelID); err != nil {
		return fmt.Errorf("cli-bridge: %w", err)
	}
	return nil
}

func isWordLikeByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == '_'
}

func isFlagEndDelim(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '=', ',', ':', ';', ')', ']', '}', '>', '|', '/', '.':
		return true
	default:
		return false
	}
}

// hasHelpToken performs case-insensitive boundary-aware flag/token matching so negative flags
// like "--no-sandbox" never match "--sandbox" and substrings like "explain" never match "plan".
func hasHelpToken(helpText, token string) bool {
	hay := strings.ToLower(helpText)
	needle := strings.ToLower(strings.TrimSpace(token))
	if needle == "" {
		return false
	}
	isFlag := strings.HasPrefix(needle, "-")
	for off := 0; off <= len(hay)-len(needle); {
		idx := strings.Index(hay[off:], needle)
		if idx < 0 {
			return false
		}
		pos := off + idx
		end := pos + len(needle)
		beforeOK := pos == 0 || !isWordLikeByte(hay[pos-1])
		var afterOK bool
		if isFlag {
			afterOK = end == len(hay) || isFlagEndDelim(hay[end])
		} else {
			afterOK = end == len(hay) || !isWordLikeByte(hay[end])
		}
		if beforeOK && afterOK {
			return true
		}
		off = pos + 1
	}
	return false
}

func hasHelpTokenGroup(helpText string, tokens []string) bool {
	if len(tokens) == 0 {
		return false
	}
	if len(tokens) == 1 {
		return hasHelpToken(helpText, tokens[0])
	}
	for _, line := range strings.Split(helpText, "\n") {
		matched := true
		for _, tok := range tokens {
			if !hasHelpToken(line, tok) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func resolveCLIBinary(configured, fallback string) (string, error) {
	bin := strings.TrimSpace(configured)
	if bin == "" {
		bin = fallback
	}
	resolved, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrCLIBinaryNotFound, bin)
	}
	return resolved, nil
}

func runBoundedProbeCommand(ctx context.Context, resolvedBin string, args []string, extraEnv []string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = defaultProbeLimit
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(pctx, resolvedBin, args...)
	configureIsolatedProcGroup(cmd)
	env := MinimalChildEnv(os.Environ())
	if len(extraEnv) > 0 {
		env = append(env, extraEnv...)
	}
	cmd.Env = env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderrBuf, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	rawOut, _ := io.ReadAll(io.LimitReader(stdout, 64*1024))
	waitErr := cmd.Wait()
	combined := strings.TrimSpace(string(rawOut))
	if errText := strings.TrimSpace(stderrBuf.String()); errText != "" {
		if combined != "" {
			combined += "\n" + errText
		} else {
			combined = errText
		}
	}
	return combined, waitErr
}

func probeCLIVersion(ctx context.Context, resolvedBin string) string {
	out, err := runBoundedProbeCommand(ctx, resolvedBin, []string{"--version"}, nil, 3*time.Second)
	if err != nil && out == "" {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		t := strings.TrimSpace(line)
		if t != "" {
			if len(t) > 96 {
				t = t[:96]
			}
			return t
		}
	}
	return ""
}

// readBoundedLine reads one newline-terminated line up to maxBytes without bufio.Scanner's 64 KiB ceiling.
func readBoundedLine(r *bufio.Reader, maxBytes int) ([]byte, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		if len(line)+len(chunk) > maxBytes {
			return nil, ErrCLIOutputTooLarge
		}
		line = append(line, chunk...)
		if err == nil {
			return bytes.TrimSpace(line), nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) {
			if len(bytes.TrimSpace(line)) > 0 {
				return bytes.TrimSpace(line), nil
			}
			return nil, io.EOF
		}
		return nil, err
	}
}

func writeJSONLine(w io.Writer, msg any) error {
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	_, err = w.Write(raw)
	return err
}

// CodexReadOnlyArgs returns the ADR-0006 mandatory read-only arguments for official codex CLI:
// sandbox_mode="read-only", web_search="disabled", shell_tool=false, apps=false.
func CodexReadOnlyArgs() []string {
	return codexReadOnlyArgsWithFlags([]string{"--stdio"})
}

// ClaudeCLIBridge invokes the official installed `claude` CLI in strict zero-tool read-only mode.
type ClaudeCLIBridge struct {
	BinaryPath string
	Timeout    time.Duration
	Deduper    *FrameDeduper
}

type claudeProbeCaps struct {
	ResolvedPath string
	Version      string
	HasModel     bool
	// HasStreamSession reports the flags claudeSession needs to keep one process open per task
	// and attach screenshots: --input-format, --verbose and --system-prompt.
	HasStreamSession bool
}

func (b *ClaudeCLIBridge) probeDetailed(ctx context.Context) (claudeProbeCaps, error) {
	resolved, err := resolveCLIBinary(b.BinaryPath, "claude")
	if err != nil {
		return claudeProbeCaps{}, err
	}
	helpText, _ := runBoundedProbeCommand(ctx, resolved, []string{"--help"}, nil, defaultProbeLimit)
	for _, reqFlag := range []string{
		"--tools",
		"--permission-mode",
		"--strict-mcp-config",
		"--mcp-config",
		"--disable-slash-commands",
	} {
		if !hasHelpToken(helpText, reqFlag) {
			return claudeProbeCaps{}, fmt.Errorf("%w: claude missing required flag %s", ErrCLIToolLockUnsupported, reqFlag)
		}
	}
	caps := claudeProbeCaps{
		ResolvedPath: resolved,
		Version:      probeCLIVersion(ctx, resolved),
		HasModel:     hasHelpToken(helpText, "--model"),
		HasStreamSession: hasHelpToken(helpText, "--input-format") &&
			hasHelpToken(helpText, "--verbose") &&
			hasHelpToken(helpText, "--system-prompt"),
	}
	return caps, nil
}

// ProbeReadOnlySupport verifies the installed claude CLI binary supports all mandatory read-only
// tool-lock flags (--tools, --permission-mode, --strict-mcp-config, --mcp-config,
// --disable-slash-commands) before any prompt is ever sent, failing closed otherwise (Pi P0-2 / ADR-0006).
func (b *ClaudeCLIBridge) ProbeReadOnlySupport(ctx context.Context) error {
	_, err := b.probeDetailed(ctx)
	return err
}

// Probe returns honest read-only capability status for Claude Code CLI. SupportsVision follows
// whether the installed CLI can run the stream-json session that carries screenshots.
func (b *ClaudeCLIBridge) Probe(ctx context.Context) ipc.CLIBridgeAgentStatus {
	st := ipc.CLIBridgeAgentStatus{
		ID:             "claude",
		DisplayName:    "Claude Code CLI",
		Tier:           1,
		SupportsVision: false,
		AuthHint:       "Sign in with 'claude' in terminal first",
	}
	caps, err := b.probeDetailed(ctx)
	if err != nil {
		st.Installed = !errors.Is(err, ErrCLIBinaryNotFound)
		st.ErrorText = err.Error()
		return st
	}
	st.Installed = true
	st.Version = caps.Version
	st.ReadOnlyVerified = true
	st.SupportsVision = caps.HasStreamSession
	return st
}

// PlanOnce sends a pure-text read-only planning prompt to `claude --print --tools "" --permission-mode plan`
// inside an empty 0500 directory with MinimalChildEnv, mandatory isolated empty MCP config,
// disabled slash commands, process-group isolation, and bounded JSON output.
func (b *ClaudeCLIBridge) PlanOnce(ctx context.Context, prompt string) (string, error) {
	return b.Turn(ctx, prompt, "")
}

// Turn runs a hardened single-turn text-only Claude Code CLI request.
func (b *ClaudeCLIBridge) Turn(ctx context.Context, prompt, modelID string) (string, error) {
	if err := validateModelID(modelID); err != nil {
		return "", err
	}
	caps, err := b.probeDetailed(ctx)
	if err != nil {
		return "", err
	}
	workdir, cleanup, err := PrepareReadOnlyWorkdir()
	if err != nil {
		return "", err
	}
	defer cleanup()

	args := []string{
		"--print",
		"--tools", "",
		"--permission-mode", "plan",
		"--output-format", "json",
	}
	mcpDir, mErr := os.MkdirTemp("", "dive-claude-mcp-*")
	if mErr != nil {
		return "", mErr
	}
	defer func() { _ = os.RemoveAll(mcpDir) }()
	_ = os.Chmod(mcpDir, 0o700)
	emptyMCPPath := filepath.Join(mcpDir, "empty-mcp.json")
	if wErr := os.WriteFile(emptyMCPPath, []byte(`{"mcpServers":{}}`), 0o400); wErr != nil {
		return "", wErr
	}
	args = append(args, "--strict-mcp-config", "--mcp-config", emptyMCPPath, "--disable-slash-commands")
	if m := strings.TrimSpace(modelID); m != "" {
		if !caps.HasModel {
			return "", fmt.Errorf("%w: claude", ErrCLIModelUnsupported)
		}
		args = append(args, "--model", m)
	}

	timeout := b.Timeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	rctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Pass untrusted prompt strictly via stdin (NEVER argv) so screen text cannot inject CLI flags
	// or leak via process listings (Pi P1-4 / ADR-0006).
	cmd := exec.CommandContext(rctx, caps.ResolvedPath, args...)
	configureIsolatedProcGroup(cmd)
	cmd.Dir = workdir
	cmd.Env = MinimalChildEnv(os.Environ())
	cmd.Stdin = strings.NewReader(prompt)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{w: &stderr, max: 16 * 1024}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	raw, readErr := io.ReadAll(io.LimitReader(stdout, maxCLIOutputBytes+1))
	waitErr := cmd.Wait()
	if readErr != nil {
		return "", readErr
	}
	if len(raw) > maxCLIOutputBytes {
		return "", ErrCLIOutputTooLarge
	}
	if waitErr != nil {
		return "", fmt.Errorf("cli-bridge claude exited with error: %w", waitErr)
	}
	var parsed struct {
		Result string `json:"result"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &parsed); err != nil {
		return "", errors.New("cli-bridge claude: malformed JSON output")
	}
	if strings.TrimSpace(parsed.Result) != "" {
		return strings.TrimSpace(parsed.Result), nil
	}
	return strings.TrimSpace(parsed.Text), nil
}

type limitedWriter struct {
	w   io.Writer
	max int
	n   int
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	origLen := len(p)
	if l.n >= l.max {
		return origLen, nil
	}
	rem := l.max - l.n
	if len(p) > rem {
		p = p[:rem]
	}
	n, err := l.w.Write(p)
	l.n += n
	if err != nil {
		return n, err
	}
	return origLen, nil
}
