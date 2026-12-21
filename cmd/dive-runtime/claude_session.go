//go:build !mas && !msstore

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// claudeSession keeps one `claude --print --input-format stream-json` process open for a whole
// task, so Claude Code's fixed prompt overhead (measured at 14k-17k input tokens per fresh call) is
// paid once and later steps reuse the prompt cache. Each step then only adds its own text and,
// when enabled, one screenshot (about width*height/750 tokens).
//
// The lockdown matches ClaudeCLIBridge.Turn: no tools, plan permission mode, an empty strict MCP
// config, no slash commands, MinimalChildEnv, an empty 0500 working directory and process-group
// isolation. Screen-derived text and images go in over stdin only, never argv.

const (
	// maxClaudeTurnOutputBytes bounds everything one step may print before its result event.
	maxClaudeTurnOutputBytes = 2 * 1024 * 1024
	// maxClaudeSessionTurns restarts the process now and then so its context cannot grow without
	// bound; every step prompt already carries the goal and recent steps, so nothing is lost.
	maxClaudeSessionTurns  = 25
	claudeSessionCloseWait = 3 * time.Second
)

var (
	ErrCLIStreamUnsupported = errors.New("cli-bridge: installed claude CLI lacks --input-format/--verbose/--system-prompt needed for a persistent session")
	ErrCLIImageUnsupported  = errors.New("cli-bridge: screenshot is neither JPEG nor PNG")
)

var jpegMagic = []byte{0xff, 0xd8, 0xff}

// newClaudeBridgeSession creates the persistent Claude session the classic planner uses per task.
// It starts no process until the first Turn.
func newClaudeBridgeSession(modelID, systemPrompt string) cliBridgeSession {
	return &claudeSession{ModelID: modelID, SystemPrompt: systemPrompt, TurnTimeout: defaultCLITimeout}
}

// ClaudeTurnUsage is the token accounting of one step, from the CLI's result event.
type ClaudeTurnUsage struct {
	InputTokens         int
	CacheCreationTokens int
	CacheReadTokens     int
	OutputTokens        int
	CostUSD             float64 // This step's API-equivalent price; on a subscription it counts against usage limits instead.
	ImageSent           bool
}

type claudeLine struct {
	data []byte
	err  error
}

type claudeSession struct {
	BinaryPath   string
	ModelID      string
	SystemPrompt string
	TurnTimeout  time.Duration

	mu        sync.Mutex
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	lines     chan claudeLine
	exited    chan struct{}
	cancel    context.CancelFunc
	cleanup   func()
	closed    bool
	turns     int
	lastImage string
	totalCost float64 // the CLI reports total_cost_usd cumulatively per process
	lastUsage ClaudeTurnUsage
}

func claudeImageMediaType(img []byte) (string, error) {
	switch {
	case bytes.HasPrefix(img, jpegMagic):
		return "image/jpeg", nil
	case bytes.HasPrefix(img, cliBridgePNGMagic):
		return "image/png", nil
	default:
		return "", ErrCLIImageUnsupported
	}
}

// LastUsage reports the token accounting of the most recent successful step.
func (s *claudeSession) LastUsage() ClaudeTurnUsage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastUsage
}

func (s *claudeSession) startLocked(ctx context.Context) error {
	if err := validateModelID(s.ModelID); err != nil {
		return err
	}
	caps, err := (&ClaudeCLIBridge{BinaryPath: s.BinaryPath}).probeDetailed(ctx)
	if err != nil {
		return err
	}
	if !caps.HasStreamSession {
		return ErrCLIStreamUnsupported
	}
	workdir, wdCleanup, err := PrepareReadOnlyWorkdir()
	if err != nil {
		return err
	}
	mcpDir, err := os.MkdirTemp("", "dive-claude-mcp-*")
	if err != nil {
		wdCleanup()
		return err
	}
	cleanup := func() {
		_ = os.RemoveAll(mcpDir)
		wdCleanup()
	}
	_ = os.Chmod(mcpDir, 0o700)
	emptyMCPPath := filepath.Join(mcpDir, "empty-mcp.json")
	if err := os.WriteFile(emptyMCPPath, []byte(`{"mcpServers":{}}`), 0o400); err != nil {
		cleanup()
		return err
	}

	args := []string{
		"--print", "--verbose",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--tools", "",
		"--permission-mode", "plan",
		"--strict-mcp-config", "--mcp-config", emptyMCPPath,
		"--disable-slash-commands",
	}
	// The system prompt is a compile-time constant, never screen-derived, so argv is safe for it.
	if sp := strings.TrimSpace(s.SystemPrompt); sp != "" {
		args = append(args, "--system-prompt", sp)
	}
	if m := strings.TrimSpace(s.ModelID); m != "" {
		if !caps.HasModel {
			cleanup()
			return fmt.Errorf("%w: claude", ErrCLIModelUnsupported)
		}
		args = append(args, "--model", m)
	}

	pctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(pctx, caps.ResolvedPath, args...)
	configureIsolatedProcGroup(cmd)
	cmd.Dir = workdir
	cmd.Env = MinimalChildEnv(os.Environ())
	cmd.Stderr = &limitedWriter{w: io.Discard, max: 16 * 1024}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		cleanup()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		cleanup()
		return err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		cleanup()
		return err
	}

	lines := make(chan claudeLine, 16)
	exited := make(chan struct{})
	go func() {
		r := bufio.NewReaderSize(stdout, 64*1024)
		for {
			line, rErr := readBoundedLine(r, maxCLIOutputBytes)
			if rErr != nil {
				lines <- claudeLine{err: rErr}
				close(lines)
				return
			}
			if len(line) > 0 {
				lines <- claudeLine{data: line}
			}
		}
	}()
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()

	s.cmd, s.stdin, s.lines, s.exited, s.cancel, s.cleanup = cmd, stdin, lines, exited, cancel, cleanup
	s.turns = 0
	s.lastImage = ""
	s.totalCost = 0
	return nil
}

// stopLocked ends the process. graceful closes stdin first and gives the CLI a moment to exit.
func (s *claudeSession) stopLocked(graceful bool) {
	if s.cmd == nil {
		return
	}
	if graceful {
		_ = s.stdin.Close()
		select {
		case <-s.exited:
		case <-time.After(claudeSessionCloseWait):
		}
	}
	s.cancel()
	<-s.exited
	// Drain so the reader goroutine is never left blocked on a full channel.
	go func(ch chan claudeLine) {
		for range ch {
		}
	}(s.lines)
	s.cleanup()
	s.cmd, s.stdin, s.lines, s.exited, s.cancel, s.cleanup = nil, nil, nil, nil, nil, nil
}

// Close ends the session process and removes its temporary directories.
func (s *claudeSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.stopLocked(true)
}

type claudeStreamEvent struct {
	Type      string  `json:"type"`
	Subtype   string  `json:"subtype"`
	IsError   bool    `json:"is_error"`
	Result    string  `json:"result"`
	TotalCost float64 `json:"total_cost_usd"`
	Usage     struct {
		InputTokens         int `json:"input_tokens"`
		CacheCreationTokens int `json:"cache_creation_input_tokens"`
		CacheReadTokens     int `json:"cache_read_input_tokens"`
		OutputTokens        int `json:"output_tokens"`
	} `json:"usage"`
	Message struct {
		Content []struct {
			Type string `json:"type"`
		} `json:"content"`
	} `json:"message"`
}

// Turn sends one step (text plus an optional JPEG/PNG screenshot) and returns Claude's reply.
// A screenshot identical to the one sent earlier in this process is not sent again.
// Any failure, timeout or cancellation ends the process; the next Turn starts a fresh one.
func (s *claudeSession) Turn(ctx context.Context, text string, img []byte) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("cli-bridge: prompt must not be empty")
	}
	var mediaType, digest string
	if len(img) > 0 {
		if len(img) > maxClaudeImageBytes {
			return "", fmt.Errorf("cli-bridge: image exceeds %d bytes limit", maxClaudeImageBytes)
		}
		mt, err := claudeImageMediaType(img)
		if err != nil {
			return "", err
		}
		mediaType = mt
		sum := sha256.Sum256(img)
		digest = hex.EncodeToString(sum[:])
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errors.New("cli-bridge: claude session closed")
	}
	if s.cmd != nil && s.turns >= maxClaudeSessionTurns {
		s.stopLocked(true)
	}
	if s.cmd == nil {
		if err := s.startLocked(ctx); err != nil {
			return "", err
		}
	}

	content := make([]map[string]any, 0, 2)
	imageSent := false
	if digest != "" {
		if digest == s.lastImage {
			text = "Screenshot unchanged since your previous step; use that one.\n" + text
		} else {
			content = append(content, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": mediaType,
					"data":       base64.StdEncoding.EncodeToString(img),
				},
			})
			imageSent = true
		}
	}
	content = append(content, map[string]any{"type": "text", "text": text})
	msg := map[string]any{
		"type":    "user",
		"message": map[string]any{"role": "user", "content": content},
	}
	if err := writeJSONLine(s.stdin, msg); err != nil {
		s.stopLocked(false)
		return "", fmt.Errorf("cli-bridge claude: write step: %w", err)
	}

	timeout := s.TurnTimeout
	if timeout <= 0 {
		timeout = defaultCLITimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	total := 0
	for {
		select {
		case <-ctx.Done():
			s.stopLocked(false)
			return "", ctx.Err()
		case <-timer.C:
			s.stopLocked(false)
			return "", fmt.Errorf("cli-bridge claude: step timed out after %s", timeout)
		case ln, ok := <-s.lines:
			if !ok || ln.err != nil {
				s.stopLocked(false)
				return "", ErrCLITruncatedTurn
			}
			total += len(ln.data)
			if total > maxClaudeTurnOutputBytes {
				s.stopLocked(false)
				return "", ErrCLIOutputTooLarge
			}
			var ev claudeStreamEvent
			if json.Unmarshal(ln.data, &ev) != nil {
				continue
			}
			switch ev.Type {
			case "control_request":
				// Tools are off, so a permission request means the lock failed: kill it.
				s.stopLocked(false)
				return "", ErrCLIPermissionViolation
			case "assistant":
				for _, c := range ev.Message.Content {
					if c.Type == "tool_use" || c.Type == "server_tool_use" {
						s.stopLocked(false)
						return "", ErrCLIPermissionViolation
					}
				}
			case "result":
				s.turns++
				if ev.IsError {
					reason := strings.TrimSpace(ev.Result)
					if len(reason) > 200 {
						reason = reason[:200]
					}
					s.stopLocked(false)
					return "", fmt.Errorf("cli-bridge claude: %s %s", ev.Subtype, reason)
				}
				if imageSent {
					s.lastImage = digest
				}
				s.lastUsage = ClaudeTurnUsage{
					InputTokens:         ev.Usage.InputTokens,
					CacheCreationTokens: ev.Usage.CacheCreationTokens,
					CacheReadTokens:     ev.Usage.CacheReadTokens,
					OutputTokens:        ev.Usage.OutputTokens,
					CostUSD:             ev.TotalCost - s.totalCost,
					ImageSent:           imageSent,
				}
				s.totalCost = ev.TotalCost
				return strings.TrimSpace(ev.Result), nil
			}
		}
	}
}
