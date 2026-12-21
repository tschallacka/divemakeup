package main

import (
	"strings"
	"testing"

	"github.com/web-casa/divemakeup/internal/engine/classic"
)

func TestCLIBridgePlanParsesCaptureScope(t *testing.T) {
	dec, err := parseCLIBridgePlanDecision(`{"done":false,"summary":"need the taskbar","capture":"screen"}`)
	if err != nil {
		t.Fatalf("capture-only reply must parse, got %v", err)
	}
	if dec.CaptureScope != classic.CaptureScreen || dec.Action != nil {
		t.Fatalf("got %+v", dec)
	}
	dec, err = parseCLIBridgePlanDecision(`{"done":false,"summary":"click","capture":"all_screens","action":{"kind":"click","x":5,"y":6,"summary":"click"}}`)
	if err != nil || dec.CaptureScope != classic.CaptureAllScreens || dec.Action == nil {
		t.Fatalf("capture with action: %+v %v", dec, err)
	}
	// An unknown scope is ignored, so a reply with nothing else is still an error.
	if _, err := parseCLIBridgePlanDecision(`{"done":false,"summary":"x","capture":"everything"}`); err == nil {
		t.Fatal("unknown capture value with no action should be rejected")
	}
}

func TestCLIBridgeStepPromptCarriesCaptureNote(t *testing.T) {
	got := buildCLIBridgeStepPrompt(classic.PlanRequest{TaskID: "t", Prompt: "p", StepSeq: 1, CaptureNote: "window (only the focused window)"})
	if !strings.Contains(got, "Screenshot shows: window (only the focused window)") {
		t.Fatalf("step prompt lacks the capture note:\n%s", got)
	}
}
