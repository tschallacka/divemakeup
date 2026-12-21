//go:build !mas && !msstore

package main

import (
	"context"
	"os"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/engine/classic"
)

// TestLiveClaudeSession drives the real installed `claude` through the planner with two of the
// repo's documentation screenshots and logs the tokens each step used. It uses your Claude
// login and counts against your usage, so it only runs with DIVE_LIVE_CLAUDE=1:
//
//	DIVE_LIVE_CLAUDE=1 go test ./cmd/dive-runtime -run TestLiveClaudeSession -v
//
// DIVE_LIVE_CLAUDE_MODEL picks the model (default: the CLI's own default).
func TestLiveClaudeSession(t *testing.T) {
	if os.Getenv("DIVE_LIVE_CLAUDE") != "1" {
		t.Skip("set DIVE_LIVE_CLAUDE=1 to run against the real claude CLI")
	}
	shotA, err := os.ReadFile("../../docs/screenshots/en/windows-real-desktop.png")
	if err != nil {
		t.Fatal(err)
	}
	shotB, err := os.ReadFile("../../docs/screenshots/en/tutor-overlay-sandbox.png")
	if err != nil {
		t.Fatal(err)
	}
	var sess *claudeSession
	p := newCLIBridgeClassicPlanner("claude", os.Getenv("DIVE_LIVE_CLAUDE_MODEL"), false)
	p.sendImage = true
	p.newSession = func(modelID, systemPrompt string) cliBridgeSession {
		sess = newClaudeBridgeSession(modelID, systemPrompt).(*claudeSession)
		return sess
	}
	defer p.Close()

	for i, shot := range [][]byte{shotA, shotA, shotB, shotB} {
		dec, err := p.Plan(context.Background(), classic.PlanRequest{
			TaskID:      "live",
			Prompt:      "Open the system settings.",
			StepSeq:     i + 1,
			Observation: domain.ObservationSnapshot{EncodedJPEG: shot},
		})
		if err != nil {
			t.Fatalf("step %d: %v", i+1, err)
		}
		u := sess.LastUsage()
		t.Logf("step %d image_sent=%v input=%d cache_write=%d cache_read=%d output=%d cost_usd=%.4f summary=%q action=%+v",
			i+1, u.ImageSent, u.InputTokens, u.CacheCreationTokens, u.CacheReadTokens, u.OutputTokens, u.CostUSD, dec.Summary, dec.Action)
	}
}

// TestLiveClaudeCaptureScope checks that the real model asks for more than the focused window
// when the task needs something outside it. Same opt-in as TestLiveClaudeSession.
func TestLiveClaudeCaptureScope(t *testing.T) {
	if os.Getenv("DIVE_LIVE_CLAUDE") != "1" {
		t.Skip("set DIVE_LIVE_CLAUDE=1 to run against the real claude CLI")
	}
	window, err := os.ReadFile("../../docs/screenshots/en/tutor-overlay-sandbox.png")
	if err != nil {
		t.Fatal(err)
	}
	var sess *claudeSession
	p := newCLIBridgeClassicPlanner("claude", os.Getenv("DIVE_LIVE_CLAUDE_MODEL"), false)
	p.sendImage = true
	p.captureScopes = true
	p.newSession = func(modelID, systemPrompt string) cliBridgeSession {
		sess = newClaudeBridgeSession(modelID, systemPrompt).(*claudeSession)
		return sess
	}
	defer p.Close()
	dec, err := p.Plan(context.Background(), classic.PlanRequest{
		TaskID:      "live-scope",
		Prompt:      "Read the time on the clock in the Windows taskbar.",
		StepSeq:     1,
		Observation: domain.ObservationSnapshot{EncodedJPEG: window},
		CaptureNote: `window (only the focused window "Sandbox" plus a small margin)`,
	})
	if err != nil {
		t.Fatal(err)
	}
	u := sess.LastUsage()
	t.Logf("capture=%q summary=%q action=%+v input=%d cache_write=%d cost_usd=%.4f",
		dec.CaptureScope, dec.Summary, dec.Action, u.InputTokens, u.CacheCreationTokens, u.CostUSD)
	if dec.CaptureScope != classic.CaptureScreen && dec.CaptureScope != classic.CaptureAllScreens {
		t.Errorf("expected the model to ask for screen or all_screens, got %q", dec.CaptureScope)
	}
}
