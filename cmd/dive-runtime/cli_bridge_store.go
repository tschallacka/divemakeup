//go:build mas || msstore

package main

import (
	"context"
	"errors"
	"log/slog"
)

// ErrCLIBridgeUnsupportedOnStore is returned fail-closed on Mac App Store and Microsoft Store builds,
// where spawning external CLI subprocesses is compile-time excluded (zero os/exec imports).
var ErrCLIBridgeUnsupportedOnStore = errors.New("cli-bridge: CLI subscription bridges are disabled in Store builds")

// CLIBridgeSupportedOnBuild reports whether official CLI bridges are compiled into this binary.
func CLIBridgeSupportedOnBuild() bool {
	return false
}

// ExecutePlannerCLIBridge always fails closed on Store builds without spawning any process or HTTP call.
func ExecutePlannerCLIBridge(_ context.Context, _, _, _ string, _ bool) (string, error) {
	return "", ErrCLIBridgeUnsupportedOnStore
}

// ExecutePlannerCLIBridgeWithImage always fails closed on Store builds without spawning any process or HTTP call.
func ExecutePlannerCLIBridgeWithImage(_ context.Context, _, _, _ string, _ []byte, _ string, _, _ bool) (string, error) {
	return "", ErrCLIBridgeUnsupportedOnStore
}

// newClaudeBridgeSession returns nil on Store builds, so the planner falls back to the fail-closed path.
func newClaudeBridgeSession(_, _ string) cliBridgeSession {
	return nil
}

// RunReadOnlyBridgeServer always fails closed on Store builds.
func RunReadOnlyBridgeServer(_ context.Context, _, _ string, _ int, _ string, _ *slog.Logger) error {
	return ErrCLIBridgeUnsupportedOnStore
}
