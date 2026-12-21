//go:build !mas && !msstore

package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
)

const fakeClaudeHelp = `usage: claude --print --tools <list> --permission-mode <mode> --strict-mcp-config --mcp-config <file> --disable-slash-commands --output-format json --input-format <format> --verbose --system-prompt <prompt> --model <model>`

// writeFakeClaude writes a stand-in `claude` that logs its argv and, per stdin line, whether the
// line carried an image, then answers with the given event lines. logDir is baked in because the
// session strips the environment.
func writeFakeClaude(t *testing.T, help, events string) (bin, logDir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub test")
	}
	dir := t.TempDir()
	logDir = filepath.Join(dir, "log")
	if err := os.Mkdir(logDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bin = filepath.Join(dir, "claude")
	script := `#!/bin/sh
LOG='` + logDir + `'
if [ "$1" = "--help" ]; then echo '` + help + `'; exit 0; fi
if [ "$1" = "--version" ]; then echo 'fake 1.0'; exit 0; fi
echo start >> "$LOG/starts"
for a in "$@"; do printf '[%s]' "$a" >> "$LOG/argv"; done
echo >> "$LOG/argv"
while IFS= read -r line; do
  case "$line" in
    *'"type":"image"'*) echo img >> "$LOG/lines" ;;
    *) echo noimg >> "$LOG/lines" ;;
  esac
  case "$line" in *unchanged*) echo unchanged >> "$LOG/lines" ;; esac
  cat <<'EOF'
` + events + `
EOF
done
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, logDir
}

const fakeClaudeOK = `{"type":"system","subtype":"init"}
{"type":"assistant","message":{"content":[{"type":"text","text":"x"}]}}
{"type":"result","subtype":"success","is_error":false,"result":"{\"done\":true,\"summary\":\"ok\"}","total_cost_usd":0.01,"usage":{"input_tokens":3,"cache_read_input_tokens":14000,"output_tokens":9}}`

func readLog(t *testing.T, logDir, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(logDir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(raw)
}

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestClaudeSessionKeepsOneLockedDownProcessAndSkipsUnchangedFrames(t *testing.T) {
	bin, logDir := writeFakeClaude(t, fakeClaudeHelp, fakeClaudeOK)
	s := &claudeSession{BinaryPath: bin, ModelID: "sonnet", SystemPrompt: "plan it"}
	defer s.Close()
	img := testJPEG(t, 32, 20)
	ctx := context.Background()

	for i, frame := range [][]byte{img, img, testJPEG(t, 40, 20)} {
		reply, err := s.Turn(ctx, "step", frame)
		if err != nil {
			t.Fatalf("turn %d: %v", i, err)
		}
		if reply != `{"done":true,"summary":"ok"}` {
			t.Fatalf("turn %d reply = %q", i, reply)
		}
	}
	if u := s.LastUsage(); u.CacheReadTokens != 14000 || u.OutputTokens != 9 || !u.ImageSent {
		t.Fatalf("usage not parsed: %+v", u)
	}
	if starts := strings.Count(readLog(t, logDir, "starts"), "start"); starts != 1 {
		t.Fatalf("expected one process for three steps, got %d", starts)
	}
	if got := readLog(t, logDir, "lines"); got != "img\nnoimg\nunchanged\nimg\n" {
		t.Fatalf("unchanged frame should be skipped once, got %q", got)
	}
	argv := readLog(t, logDir, "argv")
	for _, must := range []string{
		"[--print]", "[--input-format][stream-json]", "[--output-format][stream-json]",
		"[--tools][]", "[--permission-mode][plan]", "[--strict-mcp-config]", "[--mcp-config]",
		"[--disable-slash-commands]", "[--system-prompt][plan it]", "[--model][sonnet]",
	} {
		if !strings.Contains(argv, must) {
			t.Fatalf("argv missing %s: %s", must, argv)
		}
	}
	if strings.Contains(argv, "step") {
		t.Fatalf("step text leaked into argv: %s", argv)
	}

	s.Close()
	if _, err := s.Turn(ctx, "step", nil); err == nil {
		t.Fatal("turn after Close should fail")
	}
}

func TestClaudeSessionFailsClosed(t *testing.T) {
	ctx := context.Background()

	noStream := strings.Replace(fakeClaudeHelp, "--input-format <format> ", "", 1)
	bin, _ := writeFakeClaude(t, noStream, fakeClaudeOK)
	if _, err := (&claudeSession{BinaryPath: bin}).Turn(ctx, "x", nil); !errors.Is(err, ErrCLIStreamUnsupported) {
		t.Fatalf("missing --input-format: want ErrCLIStreamUnsupported, got %v", err)
	}

	toolUse := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash"}]}}`
	bin, logDir := writeFakeClaude(t, fakeClaudeHelp, toolUse+"\n"+fakeClaudeOK)
	s := &claudeSession{BinaryPath: bin}
	defer s.Close()
	if _, err := s.Turn(ctx, "x", nil); !errors.Is(err, ErrCLIPermissionViolation) {
		t.Fatalf("tool_use: want ErrCLIPermissionViolation, got %v", err)
	}
	// The killed process is replaced by a fresh one on the next step.
	_, _ = s.Turn(ctx, "x", nil)
	if starts := strings.Count(readLog(t, logDir, "starts"), "start"); starts != 2 {
		t.Fatalf("expected a restart after the violation, got %d starts", starts)
	}

	bin, _ = writeFakeClaude(t, fakeClaudeHelp, `{"type":"result","subtype":"error_during_execution","is_error":true,"result":"Not logged in"}`)
	s2 := &claudeSession{BinaryPath: bin}
	defer s2.Close()
	if _, err := s2.Turn(ctx, "x", nil); err == nil || !strings.Contains(err.Error(), "Not logged in") {
		t.Fatalf("error result should surface its text, got %v", err)
	}

	if _, err := (&claudeSession{BinaryPath: bin}).Turn(ctx, "x", []byte("GIF89a")); !errors.Is(err, ErrCLIImageUnsupported) {
		t.Fatalf("non-JPEG/PNG image: want ErrCLIImageUnsupported, got %v", err)
	}
}

type fakeBridgeSession struct {
	texts  []string
	images [][]byte
	closed bool
}

func (f *fakeBridgeSession) Turn(_ context.Context, text string, img []byte) (string, error) {
	f.texts = append(f.texts, text)
	f.images = append(f.images, img)
	return `{"done":false,"summary":"click","action":{"kind":"click","x":10,"y":12}}`, nil
}

func (f *fakeBridgeSession) Close() { f.closed = true }

func TestCLIBridgePlannerUsesOneClaudeSessionPerTaskWithScreenshots(t *testing.T) {
	var made []*fakeBridgeSession
	var gotSystem string
	p := newCLIBridgeClassicPlanner("claude", "sonnet", false)
	p.sendImage = true
	p.newSession = func(_, systemPrompt string) cliBridgeSession {
		gotSystem = systemPrompt
		f := &fakeBridgeSession{}
		made = append(made, f)
		return f
	}
	shot := testJPEG(t, 64, 48)
	req := classic.PlanRequest{TaskID: "t1", Prompt: "open mail", StepSeq: 1, Observation: domain.ObservationSnapshot{EncodedJPEG: shot}}
	dec, err := p.Plan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if dec.Action == nil || dec.Action.TargetPoint.X != 10 {
		t.Fatalf("decision not parsed: %+v", dec)
	}
	req.StepSeq = 2
	if _, err := p.Plan(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if len(made) != 1 || len(made[0].texts) != 2 {
		t.Fatalf("want one session with two steps, got %d sessions", len(made))
	}
	f := made[0]
	if !bytes.Equal(f.images[0], shot) || !strings.Contains(f.texts[0], "Screenshot attached: 64x48 pixels.") {
		t.Fatalf("screenshot not attached as JPEG with its size: %q", f.texts[0])
	}
	if strings.Contains(f.texts[0], "bounded desktop planning model") || !strings.Contains(gotSystem, "pixel space") {
		t.Fatal("system prompt belongs in the session, not in each step")
	}

	// A self-polluted frame (Dive's own overlay visible) is never sent.
	req.Observation.SelfPolluted = true
	_, _ = p.Plan(context.Background(), req)
	if f.images[2] != nil {
		t.Fatal("self-polluted frame was sent")
	}

	// A new task gets a new session; the old one is closed.
	req.TaskID = "t2"
	_, _ = p.Plan(context.Background(), req)
	if len(made) != 2 || !f.closed {
		t.Fatalf("task change should replace the session, made=%d closed=%v", len(made), f.closed)
	}
	p.Close()
	if !made[1].closed {
		t.Fatal("Close should end the session")
	}

	// With sendImage off nothing image-shaped goes out.
	q := newCLIBridgeClassicPlanner("claude", "", false)
	var only *fakeBridgeSession
	q.newSession = func(_, _ string) cliBridgeSession { only = &fakeBridgeSession{}; return only }
	req.Observation.SelfPolluted = false
	_, _ = q.Plan(context.Background(), req)
	if only.images[0] != nil || strings.Contains(only.texts[0], "Screenshot") {
		t.Fatal("image sent although sendImage is off")
	}
}
