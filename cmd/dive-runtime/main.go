package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/web-casa/divemakeup/internal/config"
	"github.com/web-casa/divemakeup/internal/control"
	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/dsl"
	"github.com/web-casa/divemakeup/internal/engine/classic"
	"github.com/web-casa/divemakeup/internal/ipc"
	"github.com/web-casa/divemakeup/internal/platform/keychain"
	"github.com/web-casa/divemakeup/internal/platform/observe"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/privacy"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

// ipcActionProposer implements ports.ActionProposer strictly over authenticated local IPC.
// cmd/dive-runtime NEVER imports internal/broker, internal/executor, or internal/store (Codex P1-6).
type ipcActionProposer struct {
	client *ipc.Client
}

var _ ports.ActionProposer = (*ipcActionProposer)(nil)

func (p *ipcActionProposer) Propose(ctx context.Context, prop domain.ActionProposal) (domain.ActionResult, error) {
	var resp ipc.ProposalResponse
	if err := p.client.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{Proposal: prop}, &resp); err != nil {
		return domain.ActionResult{ActionID: prop.ActionID, Epoch: prop.Epoch, Outcome: domain.OutcomeUnknown, Reason: err.Error()}, err
	}
	return resp.Result, nil
}

// ipcStepPersistence routes fenced durable step intent recording through SafetyBroker's SQLite WAL.
type ipcStepPersistence struct {
	client   *ipc.Client
	claimGen int64
}

var _ classic.StepPersistence = (*ipcStepPersistence)(nil)

func (s *ipcStepPersistence) RecordPendingStep(ctx context.Context, intent classic.PendingStepIntent) error {
	return s.client.Call(ctx, ipc.MsgStepRecordPending, ipc.StepPendingRequest{
		TaskID:     intent.TaskID,
		ClaimGen:   s.claimGen,
		Seq:        intent.Seq,
		ActionID:   intent.ActionID,
		Epoch:      intent.Epoch,
		ActionKind: intent.ActionKind,
		Summary:    intent.Summary,
	}, nil)
}

func (s *ipcStepPersistence) FinalizeStep(ctx context.Context, taskID, actionID string, outcome domain.Outcome, verified bool, latencyMS float64) error {
	return s.client.Call(ctx, ipc.MsgStepFinalize, ipc.StepFinalizeRequest{
		TaskID:    taskID,
		ClaimGen:  s.claimGen,
		ActionID:  actionID,
		Outcome:   outcome,
		Verified:  verified,
		LatencyMS: latencyMS,
	}, nil)
}

// exclusionAwareObserver wraps observe.Observer so every Classic capture feeds privacy.ExclusionHealthMachine
// and fails closed if OS capture-side exclusion degrades or self-pollution occurs (Codex P1-7, ZCode P1-2).
type exclusionAwareObserver struct {
	inner           *observe.Observer
	onBeforeCapture func()
	mu              sync.Mutex
	excl            *privacy.ExclusionHealthMachine
	seen            bool
}

var _ ports.Observer = (*exclusionAwareObserver)(nil)

func (o *exclusionAwareObserver) Displays(ctx context.Context) ([]domain.DisplayInfo, error) {
	return o.inner.Displays(ctx)
}

func (o *exclusionAwareObserver) ActiveWindow(ctx context.Context, excludePID int) (domain.WindowIdentity, error) {
	return o.inner.ActiveWindow(ctx, excludePID)
}

func (o *exclusionAwareObserver) Capture(ctx context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	if o.onBeforeCapture != nil {
		o.onBeforeCapture()
	}
	o.mu.Lock()
	var gen uint64
	if o.excl.NeedsVerification() {
		gen, _ = o.excl.BeginVerifying()
	} else {
		gen = o.excl.Generation()
	}
	o.mu.Unlock()

	out, err := o.inner.CaptureDetailed(ctx, req)

	o.mu.Lock()
	o.seen = true
	o.excl.RecordObservation(gen, out.DisplayRevision, out.Exclusion, out.SelfPollution, err)
	healthy := o.excl.CanUpload()
	o.mu.Unlock()
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}
	if !healthy {
		return domain.ObservationSnapshot{}, fmt.Errorf("classic observer: capture self-exclusion unhealthy (%s)", out.Exclusion)
	}
	return out.Snapshot, nil
}

func (o *exclusionAwareObserver) Healthy() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.seen {
		return true // Pre-first-capture bootstrap; Capture() immediately evaluates and updates live OS exclusion.
	}
	return o.excl.CanUpload()
}

func parseShareMode(raw string) (domain.ShareMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "follow_active":
		return domain.ShareFollowActive, nil
	case "pinned_display":
		return domain.SharePinnedDisplay, nil
	case "explicit_displays":
		return domain.ShareExplicitDisplays, nil
	default:
		return domain.ShareDisabled, fmt.Errorf("invalid -classic-share-mode %q (allowed: follow_active, pinned_display, explicit_displays)", raw)
	}
}

const (
	maxStdinBootstrapBytes = 128 * 1024
	approvalPollInterval   = 200 * time.Millisecond
	defaultApprovalWait    = 60 * time.Second
	maxRunTimeout          = 30 * time.Minute
	progressLinePrefix     = "DIVE_PROGRESS:"
)

type stdinBootstrapPayload struct {
	TicketPath string `json:"ticket_path"`
	Prompt     string `json:"prompt"`
}

func readStdinBootstrap(r io.Reader) (stdinBootstrapPayload, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxStdinBootstrapBytes+1))
	if err != nil {
		return stdinBootstrapPayload{}, fmt.Errorf("read stdin bootstrap: %w", err)
	}
	defer clear(raw)
	if len(raw) == 0 || len(raw) > maxStdinBootstrapBytes {
		return stdinBootstrapPayload{}, fmt.Errorf("stdin bootstrap payload must be 1..%d bytes", maxStdinBootstrapBytes)
	}
	var payload stdinBootstrapPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return stdinBootstrapPayload{}, fmt.Errorf("decode stdin bootstrap JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return stdinBootstrapPayload{}, errors.New("unexpected trailing data in stdin bootstrap")
	}
	payload.TicketPath = strings.TrimSpace(payload.TicketPath)
	payload.Prompt = strings.TrimSpace(payload.Prompt)
	if payload.TicketPath == "" || payload.Prompt == "" {
		return stdinBootstrapPayload{}, errors.New("stdin bootstrap requires non-empty ticket_path and prompt")
	}
	return payload, nil
}

func parseExcludePIDs(single int, csv string) ([]int, error) {
	seen := make(map[int]struct{})
	var out []int
	add := func(pid int) {
		if pid <= 0 {
			return
		}
		if _, dup := seen[pid]; dup {
			return
		}
		seen[pid] = struct{}{}
		out = append(out, pid)
	}
	if single < 0 {
		return nil, fmt.Errorf("invalid -classic-exclude-pid %d", single)
	}
	add(single)
	if strings.TrimSpace(csv) != "" {
		for _, part := range strings.Split(csv, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			pid, err := strconv.Atoi(trimmed)
			if err != nil || pid <= 0 {
				return nil, fmt.Errorf("invalid PID in -classic-exclude-pids: %q", trimmed)
			}
			add(pid)
		}
	}
	return out, nil
}

func sanitizeProgressDetail(raw string) string {
	redacted := telemetry.RedactString(strings.ToValidUTF8(strings.TrimSpace(raw), ""))
	var b strings.Builder
	for _, r := range redacted {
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
	if len(runes) > 160 {
		return string(runes[:160])
	}
	return clean
}

func emitProgressLine(w io.Writer, mu *sync.Mutex, stage string, step int, detail string) {
	if w == nil {
		return
	}
	switch stage {
	case "planning", "awaiting_approval", "executing":
	default:
		return
	}
	msg := struct {
		Stage  string `json:"stage"`
		Step   int    `json:"step"`
		Detail string `json:"detail"`
	}{
		Stage:  stage,
		Step:   step,
		Detail: sanitizeProgressDetail(detail),
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return
	}
	mu.Lock()
	_, _ = fmt.Fprintf(w, "%s%s\n", progressLinePrefix, raw)
	mu.Unlock()
}

func waitApprovalActionResult(ctx context.Context, client *ipc.Client, actionID string, expectedEpoch uint64, approvalWait time.Duration) (domain.ActionResult, error) {
	if approvalWait <= 0 {
		approvalWait = defaultApprovalWait
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, approvalWait)
	defer waitCancel()

	pollOnce := func() (domain.ActionResult, bool, error) {
		pollCtx, pollCancel := context.WithTimeout(waitCtx, 3*time.Second)
		defer pollCancel()
		var resp ipc.ActionResultResponse
		if err := client.Call(pollCtx, ipc.MsgActionResult, ipc.ActionResultRequest{ActionID: actionID}, &resp); err != nil {
			return domain.ActionResult{ActionID: actionID, Epoch: expectedEpoch, Outcome: domain.OutcomeUnknown, Reason: err.Error()}, true, err
		}
		if resp.Epoch != 0 && resp.Epoch != expectedEpoch {
			err := fmt.Errorf("classic wait approval: execution epoch changed (%d -> %d)", expectedEpoch, resp.Epoch)
			return domain.ActionResult{ActionID: actionID, Epoch: resp.Epoch, Outcome: domain.OutcomeUnknown, Reason: err.Error()}, true, err
		}
		switch resp.State {
		case "finished":
			return domain.ActionResult{
				ActionID: actionID,
				Epoch:    resp.Epoch,
				Outcome:  resp.Outcome,
				Reason:   resp.Reason,
			}, true, nil
		case "pending", "dispatching":
			return domain.ActionResult{}, false, nil
		case "unknown":
			err := errors.New("classic wait approval: broker reported unknown action state")
			return domain.ActionResult{ActionID: actionID, Epoch: resp.Epoch, Outcome: domain.OutcomeUnknown, Reason: err.Error()}, true, err
		default:
			err := fmt.Errorf("classic wait approval: unrecognized action state %q", resp.State)
			return domain.ActionResult{ActionID: actionID, Epoch: resp.Epoch, Outcome: domain.OutcomeUnknown, Reason: err.Error()}, true, err
		}
	}

	if res, done, err := pollOnce(); done {
		return res, err
	}
	tick := time.NewTicker(approvalPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-waitCtx.Done():
			err := fmt.Errorf("classic wait approval: %w", waitCtx.Err())
			return domain.ActionResult{ActionID: actionID, Epoch: expectedEpoch, Outcome: domain.OutcomeUnknown, Reason: err.Error()}, err
		case <-tick.C:
			if res, done, err := pollOnce(); done {
				return res, err
			}
		}
	}
}

func runClassicTask(
	logger *slog.Logger,
	configPath, ticketFile, taskID, prompt, provider, endpoint, model, apiKeyEnv, shareModeStr, displayIDsCSV string,
	excludePIDs []int,
	maxSteps int,
	approvalWait time.Duration,
	resumeCheckpointFile string,
) int {
	shareMode, err := parseShareMode(shareModeStr)
	if err != nil {
		logger.Error("fail-closed share mode validation failed", "err", err)
		return 1
	}
	var authDisplays []string
	for _, part := range strings.Split(displayIDsCSV, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			authDisplays = append(authDisplays, trimmed)
		}
	}
	if (shareMode == domain.SharePinnedDisplay || shareMode == domain.ShareExplicitDisplays) && len(authDisplays) == 0 {
		logger.Error("fail-closed: -classic-display-ids is required for pinned_display/explicit_displays")
		return 1
	}

	ticket, secret, err := ipc.ConsumeTicketFile(ticketFile)
	if err != nil {
		logger.Error("consume runtime IPC ticket failed", "err", err)
		return 1
	}
	if ticket.Role != domain.RoleRuntime {
		clear(secret)
		logger.Error("fail-closed: classic runtime requires RoleRuntime ticket", "role", ticket.Role)
		return 1
	}

	runTimeout := 3 * time.Minute
	if approvalWait > 0 {
		if maxSteps <= 0 {
			runTimeout += approvalWait
		} else if approvalWait >= maxRunTimeout {
			runTimeout = maxRunTimeout
		} else if rem := maxRunTimeout - runTimeout; int64(maxSteps) >= int64(rem/approvalWait) {
			runTimeout = maxRunTimeout
		} else {
			runTimeout += time.Duration(maxSteps) * approvalWait
		}
		if runTimeout > maxRunTimeout {
			runTimeout = maxRunTimeout
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
	defer cancel()

	client, err := ipc.Dial(ctx, ticket.SocketPath, ticket.PrincipalID, secret)
	clear(secret)
	if err != nil {
		logger.Error("dial broker IPC failed", "err", err)
		return 1
	}
	defer func() { _ = client.Close() }()
	client.StartHeartbeat(ctx, 5*time.Second)

	var lease ipc.LeaseResponse
	if err := client.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{}, &lease); err != nil {
		logger.Error("acquire write lease failed", "err", err)
		return 1
	}

	if strings.TrimSpace(taskID) == "" {
		taskID = fmt.Sprintf("task_rt_%d", time.Now().Unix())
	}
	// Fail-closed task creation & fenced ClaimTask (Codex P1-3, ZCode P2-3).
	if err := client.Call(ctx, ipc.MsgTaskCreate, ipc.TaskCreateRequest{
		ID:     taskID,
		Title:  taskID,
		Prompt: prompt,
	}, nil); err != nil {
		logger.Error("fail-closed: durable task creation failed", "task_id", taskID, "err", err)
		return 1
	}
	var claim ipc.TaskClaimResponse
	if err := client.Call(ctx, ipc.MsgTaskClaim, ipc.TaskClaimRequest{TaskID: taskID}, &claim); err != nil {
		logger.Error("fail-closed: fenced task claim failed", "task_id", taskID, "err", err)
		return 1
	}

	secReader := keychain.NewReader(config.DefaultServiceID)
	resolved, persistedCfg, rErr := resolveClassicPlannerSettings(classicPlannerResolveOpts{
		ConfigPath:   configPath,
		FlagProvider: provider,
		FlagEndpoint: endpoint,
		FlagModel:    model,
		FlagKeyEnv:   apiKeyEnv,
		Secrets:      secReader,
	})
	if rErr != nil {
		logger.Error("resolve classic planner configuration failed", "err", rErr)
		return 1
	}
	defer config.ZeroBytes(resolved.APIKey)
	logger.Info("resolved classic planner", "source", resolved.Source, "protocol", resolved.Protocol, "model", resolved.Model, "cli_bridge", resolved.CLIBridge)

	// Fail-closed CLI subscription bridge path (v0.7.0 / ADR-0006): ZERO HTTP/TLS requests, never falls back to HTTPS!
	// Routes through the REAL classic.Engine loop (observer, checkpoint, SafetyBroker, cmd/dive-approval).
	var planner classic.Planner
	var plannerSendImage bool
	var plannerMaxImages int
	var plannerMaxImageBytes int64
	// Planner-chosen screenshot scope (window by default) is only offered by the CLI bridge
	// planner, whose prompt and parser know the "capture" field.
	var plannerCaptureScopes bool
	groundingMode := ""
	if persistedCfg.Grounding.Enabled {
		groundingMode = string(persistedCfg.Grounding.EffectiveMode())
	} else if persistedCfg.Grounding.Mode == config.GroundingModeAXOnly {
		groundingMode = string(config.GroundingModeAXOnly)
	}
	if resolved.CLIBridge != "" {
		if !CLIBridgeSupportedOnBuild() {
			logger.Error("classic CLI bridge unsupported on this build", "cli_bridge", resolved.CLIBridge, "err", ErrCLIBridgeUnsupportedOnStore)
			_ = client.Call(ctx, ipc.MsgTaskUpdateStatus, ipc.TaskStatusUpdateRequest{
				TaskID:        taskID,
				ClaimGen:      claim.ClaimGen,
				Status:        "failed",
				SpokenSummary: "cli_bridge unsupported",
				ResumeNote:    ErrCLIBridgeUnsupportedOnStore.Error(),
			}, nil)
			return 1
		}
		plannerSendImage = persistedCfg.Planner.SendImage && groundingMode != string(config.GroundingModeAXOnly) && cliBridgeMaySupportVision(resolved.CLIBridge)
		if plannerSendImage {
			plannerMaxImages = persistedCfg.Planner.EffectiveMaxImagesPerTask()
			plannerMaxImageBytes = persistedCfg.Planner.EffectiveMaxImageBytesPerTask()
		}
		cp := newCLIBridgeClassicPlanner(resolved.CLIBridge, resolved.Model, resolved.CLIBridgeTier2OptIn)
		cp.sendImage = plannerSendImage
		plannerCaptureScopes = plannerSendImage
		cp.captureScopes = plannerCaptureScopes
		defer cp.Close()
		planner = cp
	} else {
		plannerSendImage = shouldSendPlannerImages(persistedCfg, resolved, groundingMode)
		if plannerSendImage {
			plannerMaxImages = persistedCfg.Planner.EffectiveMaxImagesPerTask()
			plannerMaxImageBytes = persistedCfg.Planner.EffectiveMaxImageBytesPerTask()
		}
		switch resolved.Protocol {
		case config.CustomProtocolAnthropic:
			ap, pErr := classic.NewAnthropicCompatPlanner(classic.AnthropicCompatConfig{
				Endpoint:              resolved.Endpoint,
				AllowLANPlaintextHTTP: persistedCfg.Privacy.AllowLANPlaintextHTTP,
				Model:                 resolved.Model,
				APIKeyBytes:           resolved.APIKey,
				SendImage:             plannerSendImage,
			})
			if pErr != nil {
				logger.Error("init Anthropic classic planner failed", "err", pErr)
				return 1
			}
			defer ap.Close()
			planner = ap
		case config.CustomProtocolOpenAIResponses:
			rp, pErr := classic.NewOpenAIResponsesPlanner(classic.OpenAICompatConfig{
				Endpoint:              resolved.Endpoint,
				AllowLANPlaintextHTTP: persistedCfg.Privacy.AllowLANPlaintextHTTP,
				Model:                 resolved.Model,
				APIKeyBytes:           resolved.APIKey,
				SendImage:             plannerSendImage,
			})
			if pErr != nil {
				logger.Error("init OpenAI Responses classic planner failed", "err", pErr)
				return 1
			}
			defer rp.Close()
			planner = rp
		default:
			op, pErr := classic.NewOpenAICompatPlanner(classic.OpenAICompatConfig{
				Endpoint:              resolved.Endpoint,
				AllowLANPlaintextHTTP: persistedCfg.Privacy.AllowLANPlaintextHTTP,
				Model:                 resolved.Model,
				APIKeyBytes:           resolved.APIKey,
				SendImage:             plannerSendImage,
			})
			if pErr != nil {
				logger.Error("init OpenAI-compat classic planner failed", "err", pErr)
				return 1
			}
			defer op.Close()
			planner = op
		}
	}
	decider := buildRuntimeDecisionRouterWithPolicy(persistedCfg.Decision, persistedCfg.LocalLLM, secReader, persistedCfg.Privacy.AllowLANPlaintextHTTP, logger)
	vlmGrounder := buildRuntimeVLMGrounderWithPolicy(persistedCfg.Grounding, persistedCfg.LocalLLM, secReader, persistedCfg.Privacy.AllowLANPlaintextHTTP, logger)

	fullAutoVM := persistedCfg.Execution.EffectiveStartupMode() == config.ExecutionModeAuto &&
		persistedCfg.Execution.EffectiveApprovalTier() == config.ApprovalPolicyFullAuto
	rawObs := observe.New(observe.Options{ExcludePIDs: excludePIDs})
	rawObs.SetAllowSensitiveCapture(fullAutoVM)
	defer rawObs.Close()
	var onBeforeCapture func()
	if fullAutoVM {
		if cfgStore, csErr := config.NewStore(configPath); csErr == nil {
			var cfgModMu sync.Mutex
			var lastMod time.Time
			if fi, stErr := os.Stat(cfgStore.Path()); stErr == nil {
				lastMod = fi.ModTime()
			}
			onBeforeCapture = func() {
				fi, stErr := os.Stat(cfgStore.Path())
				if stErr != nil {
					rawObs.SetAllowSensitiveCapture(false)
					return
				}
				cfgModMu.Lock()
				if fi.ModTime().Equal(lastMod) {
					cfgModMu.Unlock()
					return
				}
				lastMod = fi.ModTime()
				cfgModMu.Unlock()
				loadRes, loadErr := cfgStore.Load()
				if loadErr != nil ||
					loadRes.Config.Execution.EffectiveStartupMode() != config.ExecutionModeAuto ||
					loadRes.Config.Execution.EffectiveApprovalTier() != config.ApprovalPolicyFullAuto {
					rawObs.SetAllowSensitiveCapture(false)
				}
			}
		}
	}
	obsAdapter := &exclusionAwareObserver{
		inner:           rawObs,
		onBeforeCapture: onBeforeCapture,
		excl:            privacy.NewExclusionHealthMachine(time.Now),
	}

	// Authoritative broker epoch validation before capture, propose, and post-verification (Codex P1-7).
	epochCheck := func(expected uint64) bool {
		checkCtx, checkCancel := context.WithTimeout(ctx, 3*time.Second)
		defer checkCancel()
		var st ipc.BrokerStatusResponse
		if err := client.Call(checkCtx, ipc.MsgBrokerStatus, nil, &st); err != nil {
			return false
		}
		return st.MonitorHealthy && st.Epoch == expected
	}

	// Wire read-only AXSnapshotFn (including ParentTitle + Truncated propagation — Pi Shard 2 P1-1 & P2-9).
	axRunner := observe.NewBoundedAXRunner(2, 400*time.Millisecond)
	axSnapshotFn := func(callCtx context.Context, pid int) ([]grounding.Element, bool) {
		snap, axErr := observe.SnapshotUIElements(callCtx, axRunner, pid)
		if axErr != nil {
			return nil, false
		}
		out := make([]grounding.Element, 0, len(snap.Elements))
		for _, el := range snap.Elements {
			out = append(out, grounding.Element{
				ID:          el.ID,
				Role:        el.Role,
				Name:        el.Name,
				ParentTitle: el.ParentTitle,
				Bounds:      el.Bounds,
				Enabled:     el.Enabled,
				Focused:     el.Focused,
				Sensitive:   el.Sensitive,
			})
		}
		return out, snap.Truncated
	}

	var progressMu sync.Mutex
	eng, err := classic.NewEngine(classic.Config{
		SessionID:             lease.SessionID,
		PrincipalID:           ticket.PrincipalID,
		PrincipalRole:         ticket.Role,
		ShareMode:             shareMode,
		AuthorizedDisplayIDs:  authDisplays,
		MaxSteps:              maxSteps,
		Observer:              obsAdapter,
		Proposer:              &ipcActionProposer{client: client},
		Planner:               planner,
		Decider:               decider,
		Steps:                 &ipcStepPersistence{client: client, claimGen: claim.ClaimGen},
		ExclusionHealthy:      obsAdapter.Healthy,
		EpochCheck:            epochCheck,
		GroundingMode:         groundingMode,
		VLMGrounder:           vlmGrounder,
		AXSnapshotFn:          axSnapshotFn,
		MaxImagesPerTask:      plannerMaxImages,
		MaxImageBytesPerTask:  plannerMaxImageBytes,
		AllowSensitiveTargets: fullAutoVM,
		CaptureScopes:         plannerCaptureScopes,
		WaitApproval: func(wctx context.Context, actionID string, expectedEpoch uint64) (domain.ActionResult, error) {
			return waitApprovalActionResult(wctx, client, actionID, expectedEpoch, approvalWait)
		},
		OnProgress: func(stage string, step int, detail string) {
			emitProgressLine(os.Stderr, &progressMu, stage, step, detail)
		},
		// Multi-signal PostVerifier: rejects self-polluted frames and missing post-action screenshots,
		// checks window/revision/digest/local-patch/global-frame changes, and polls boundedly (<=2 x 180ms)
		// for async open_app / open_url transitions so real launches observe the new window/frame state.
		PostVerifier: func(pctx context.Context, before, after domain.ObservationSnapshot, act domain.Action) (bool, string) {
			expectShot := len(before.EncodedJPEG) > 0
			ok, detail := verifyClassicPostActionWithPolicy(before, after, act, expectShot)
			if !ok {
				return false, detail
			}
			if act.Kind == domain.ActionOpenApp || act.Kind == domain.ActionOpenURL {
				latest := after
				for attempt := 0; attempt < 2 && !hasObservablePostActionChange(before, latest, act); attempt++ {
					t := time.NewTimer(180 * time.Millisecond)
					select {
					case <-pctx.Done():
						t.Stop()
						return ok, detail
					case <-t.C:
					}
					if !epochCheck(lease.Epoch) {
						return false, "execution epoch revoked during post-launch verification"
					}
					polled, capErr := obsAdapter.Capture(pctx, ports.CaptureRequest{
						SessionID:            lease.SessionID,
						Epoch:                lease.Epoch,
						ShareMode:            shareMode,
						AuthorizedDisplayIDs: authDisplays,
					})
					if !obsAdapter.Healthy() {
						return false, "capture self-exclusion degraded during post-launch verification"
					}
					if capErr != nil {
						continue
					}
					if polled.SelfPolluted {
						return false, "post-action frame self-polluted"
					}
					if expectShot && len(polled.EncodedJPEG) == 0 {
						return false, "post-action screenshot missing"
					}
					latest = polled
					if hasObservablePostActionChange(before, latest, act) {
						return verifyClassicPostActionWithPolicy(before, latest, act, expectShot)
					}
				}
			}
			return ok, detail
		},
	})
	if err != nil {
		logger.Error("init classic engine failed", "err", err)
		return 1
	}

	var res classic.RunResult
	var runErr error
	if strings.TrimSpace(resumeCheckpointFile) != "" {
		rawCP, rErr := os.ReadFile(resumeCheckpointFile)
		if rErr != nil {
			logger.Error("read classic checkpoint file failed", "err", rErr)
			return 1
		}
		var cp classic.CheckpointState
		if uErr := json.Unmarshal(rawCP, &cp); uErr != nil {
			logger.Error("invalid classic checkpoint JSON", "err", uErr)
			return 1
		}
		res, runErr = eng.ResumeFromCheckpoint(ctx, cp, lease.Epoch)
	} else {
		res, runErr = eng.Run(ctx, taskID, prompt, lease.Epoch)
	}

	// Codex P1-4: On RunPausedApproval, keep the authenticated IPC connection + write lease + heartbeat
	// ALIVE until the approval window finishes or times out so pending challenges are NOT deleted by EOF!
	if res.Status == classic.RunPausedApproval && approvalWait > 0 {
		logger.Info("awaiting user decision in isolated approval window", "challenge_id", res.ChallengeID, "timeout", approvalWait)
		waitCtx, waitCancel := context.WithTimeout(ctx, approvalWait)
		tick := time.NewTicker(500 * time.Millisecond)
		for {
			select {
			case <-waitCtx.Done():
				goto doneApprovalWait
			case <-tick.C:
				var st ipc.BrokerStatusResponse
				if err := client.Call(waitCtx, ipc.MsgBrokerStatus, nil, &st); err != nil || st.Epoch != lease.Epoch {
					goto doneApprovalWait
				}
			}
		}
	doneApprovalWait:
		tick.Stop()
		waitCancel()
	}

	// Persist terminal or paused task status using fenced claim_gen (Codex P1-3).
	finalStatus := "paused"
	if res.Status == classic.RunCompleted {
		finalStatus = "completed"
	} else if res.Status == classic.RunFailed {
		finalStatus = "failed"
	}
	_ = client.Call(ctx, ipc.MsgTaskUpdateStatus, ipc.TaskStatusUpdateRequest{
		TaskID:        taskID,
		ClaimGen:      claim.ClaimGen,
		Status:        finalStatus,
		SpokenSummary: res.Summary,
		ResumeNote:    res.Detail,
	}, nil)

	_ = json.NewEncoder(os.Stdout).Encode(res)
	if runErr != nil {
		logger.Error("classic run ended with error", "status", res.Status, "err", runErr)
		return 1
	}
	return 0
}

func main() {
	configPath := flag.String("config", "", "Optional path to Dive Makeup config.json (defaults to OS user config path; supplies L3 Planner & L1 Decision)")
	ticketFile := flag.String("ticket-file", "", "Optional one-shot 0600 IPC ticket file to submit a proposal or run Classic task")
	proposalFile := flag.String("proposal-file", "", "Path to JSON proposal file (or '-' for stdin; avoids argv exposure)")
	proposalJSON := flag.String("proposal-json", "", "Removed (fail-closed): inline JSON proposal is rejected; use -proposal-file or stdin")
	classicPrompt := flag.String("classic-prompt", "", "Removed (fail-closed): inline prompt is rejected; use -classic-prompt-file or -classic-prompt-stdin")
	classicPromptFile := flag.String("classic-prompt-file", "", "Preferred safe path to Classic Engine task goal text file (avoids argv exposure)")
	classicPromptStdin := flag.Bool("classic-prompt-stdin", false, "Preferred safe path: read Classic Engine task goal from stdin")
	readonlyBridge := flag.Bool("readonly-bridge", false, "Run strictly isolated read-only CLI bridge IPC server (MsgCLIBridge only)")
	bridgeSocket := flag.String("bridge-socket", "", "AF_UNIX socket path for -readonly-bridge mode")
	bridgeTicket := flag.String("bridge-ticket", "", "One-shot 0600 RoleUI ticket path for -readonly-bridge mode")
	bridgePeerPID := flag.Int("bridge-peer-pid", 0, "Expected launcher peer PID for -readonly-bridge OS peer check (defaults to parent PID)")
	bridgePeerBin := flag.String("bridge-peer-bin", "", "Expected launcher peer binary path for -readonly-bridge OS peer check")
	classicTaskID := flag.String("classic-task-id", "", "Optional explicit task ID for Classic Engine mode")
	classicProvider := flag.String("classic-provider", "openai", "Classic planner protocol: openai or anthropic")
	classicEndpoint := flag.String("classic-endpoint", "", "HTTPS or loopback model endpoint for Classic Engine")
	classicModel := flag.String("classic-model", "", "Model ID for Classic Engine")
	classicKeyEnv := flag.String("classic-api-key-env", "", "Environment variable name holding API key (never pass secret on CLI)")
	classicShareMode := flag.String("classic-share-mode", "follow_active", "Share mode: follow_active, pinned_display, or explicit_displays")
	classicDisplayIDs := flag.String("classic-display-ids", "", "Comma-separated authorized display IDs for pinned/explicit share modes")
	classicExcludePID := flag.Int("classic-exclude-pid", 0, "Optional companion GUI PID to exclude from Classic capture")
	classicExcludePIDs := flag.String("classic-exclude-pids", "", "Optional comma-separated companion PIDs to exclude from Classic capture")
	stdinBootstrap := flag.Bool("stdin-bootstrap", false, "Read bounded JSON {\"ticket_path\":\"...\",\"prompt\":\"...\"} once from stdin (mutually exclusive with -ticket-file, -classic-prompt-stdin, -proposal-file -)")
	classicMaxSteps := flag.Int("classic-max-steps", 8, "Maximum discrete Classic Engine iterations")
	classicApprovalWait := flag.Duration("classic-approval-wait", defaultApprovalWait, "Keep IPC lease alive while awaiting isolated approval decision")
	classicResumeCheckpoint := flag.String("classic-resume-checkpoint", "", "Optional CheckpointState JSON file for fail-closed Classic Engine resume")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if *proposalJSON != "" {
		logger.Error("fail-closed: -proposal-json is deprecated and rejected because inline argv exposes payloads; migrate to -proposal-file <path> or -proposal-file - (stdin)")
		os.Exit(1)
	}
	if *classicPrompt != "" {
		logger.Error("fail-closed: -classic-prompt is rejected because inline argv exposes task goals in process listings; migrate to -classic-prompt-file <path> or -classic-prompt-stdin")
		os.Exit(1)
	}
	if *stdinBootstrap {
		if *ticketFile != "" || *classicPromptStdin || strings.TrimSpace(*proposalFile) != "" || strings.TrimSpace(*classicPromptFile) != "" {
			logger.Error("fail-closed: -stdin-bootstrap is mutually exclusive with -ticket-file, -classic-prompt-stdin, -classic-prompt-file, and -proposal-file")
			os.Exit(1)
		}
		excludePIDs, pErr := parseExcludePIDs(*classicExcludePID, *classicExcludePIDs)
		if pErr != nil {
			logger.Error("parse exclude PIDs failed", "err", pErr)
			os.Exit(1)
		}
		boot, bErr := readStdinBootstrap(os.Stdin)
		if bErr != nil {
			logger.Error("read stdin bootstrap failed", "err", bErr)
			os.Exit(1)
		}
		os.Exit(runClassicTask(logger, *configPath, boot.TicketPath, *classicTaskID, boot.Prompt, *classicProvider, *classicEndpoint, *classicModel, *classicKeyEnv, *classicShareMode, *classicDisplayIDs, excludePIDs, *classicMaxSteps, *classicApprovalWait, *classicResumeCheckpoint))
	}

	if *readonlyBridge {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := RunReadOnlyBridgeServer(ctx, *bridgeSocket, *bridgeTicket, *bridgePeerPID, *bridgePeerBin, logger); err != nil {
			logger.Error("readonly CLI bridge server failed", "err", err)
			os.Exit(1)
		}
		return
	}

	if *ticketFile != "" && (strings.TrimSpace(*classicPromptFile) != "" || *classicPromptStdin || strings.TrimSpace(*classicResumeCheckpoint) != "") {
		excludePIDs, pErr := parseExcludePIDs(*classicExcludePID, *classicExcludePIDs)
		if pErr != nil {
			logger.Error("parse exclude PIDs failed", "err", pErr)
			os.Exit(1)
		}
		resolvedPrompt, promptErr := loadClassicPrompt(*classicPromptFile, *classicPromptStdin)
		if promptErr != nil {
			logger.Error("load classic prompt failed", "err", promptErr)
			os.Exit(1)
		}
		if strings.TrimSpace(resolvedPrompt) == "" && strings.TrimSpace(*classicResumeCheckpoint) == "" {
			logger.Error("load classic prompt failed: empty task goal")
			os.Exit(1)
		}
		os.Exit(runClassicTask(logger, *configPath, *ticketFile, *classicTaskID, resolvedPrompt, *classicProvider, *classicEndpoint, *classicModel, *classicKeyEnv, *classicShareMode, *classicDisplayIDs, excludePIDs, *classicMaxSteps, *classicApprovalWait, *classicResumeCheckpoint))
	}

	if *ticketFile != "" {
		var rawProp []byte
		switch {
		case *proposalFile == "-":
			var err error
			rawProp, err = io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
			if err != nil {
				logger.Error("read proposal from stdin failed", "err", err)
				os.Exit(1)
			}
		case *proposalFile != "":
			var err error
			rawProp, err = os.ReadFile(*proposalFile)
			if err != nil {
				logger.Error("read proposal file failed", "err", err)
				os.Exit(1)
			}
		default:
			logger.Error("-proposal-file (or -classic-prompt-file/-classic-prompt-stdin) is required when -ticket-file is set")
			os.Exit(1)
		}
		var prop domain.ActionProposal
		if err := json.Unmarshal(rawProp, &prop); err != nil {
			logger.Error("invalid proposal JSON", "err", err)
			os.Exit(1)
		}
		ticket, secret, err := ipc.ConsumeTicketFile(*ticketFile)
		if err != nil {
			logger.Error("consume runtime IPC ticket failed", "err", err)
			os.Exit(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		client, err := ipc.Dial(ctx, ticket.SocketPath, ticket.PrincipalID, secret)
		clear(secret)
		if err != nil {
			logger.Error("dial broker IPC failed", "err", err)
			os.Exit(1)
		}
		defer func() { _ = client.Close() }()

		var leaseResp ipc.LeaseResponse
		if err := client.Call(ctx, ipc.MsgLeaseAcquire, ipc.LeaseRequest{SessionID: prop.SessionID}, &leaseResp); err != nil {
			logger.Error("acquire write lease failed", "err", err)
			os.Exit(1)
		}
		if prop.Epoch == 0 {
			prop.Epoch = leaseResp.Epoch
		}
		var propResp ipc.ProposalResponse
		if err := client.Call(ctx, ipc.MsgActionProposal, ipc.ProposalRequest{Proposal: prop}, &propResp); err != nil {
			logger.Error("proposal rejected", "err", err)
			os.Exit(1)
		}
		_ = json.NewEncoder(os.Stdout).Encode(propResp.Result)
		return
	}

	epochs := domain.NewEpochController()
	sm := control.NewStateMachine(epochs.Current())
	budget := control.NewSessionBudget(control.DefaultQwenLimits())
	decider := decision.NewLocalDecider()
	parser := dsl.NewStreamingCommandParser(dsl.ModeTutorOnly)
	rec := telemetry.NewRecorder(256)

	cmds, err := parser.Feed("circle 640,360,40 blue id demo_btn\n")
	if err != nil {
		logger.Error("dsl parse failed", "err", err)
		os.Exit(1)
	}
	if err := budget.AllowPaidRequest(); err != nil {
		logger.Error("session budget check failed", "err", err)
		os.Exit(1)
	}
	obs := &domain.ObservationSnapshot{
		ObservationID: "init",
		SessionID:     "runtime-smoke",
		Epoch:         epochs.Current(),
		CapturedAt:    time.Now(),
		ActiveWindow: domain.WindowIdentity{
			WindowID:             "smoke-win",
			PID:                  os.Getpid(),
			ProcessStartUnixNano: 1,
			Integrity:            domain.IntegrityMedium,
		},
	}
	answers, err := decider.Decide(context.Background(), obs, []decision.Question{
		{Name: "risk", Kind: decision.KindPredicate, Instructions: "baseline check"},
	})
	if err != nil {
		logger.Error("baseline decision failed", "err", err)
		os.Exit(1)
	}
	if ans, ok := answers["risk"]; !ok || ans.Refusal != "" || ans.Err != nil {
		logger.Error("baseline decision returned invalid answer", "ok", ok)
		os.Exit(1)
	}
	rec.Log(telemetry.TraceContext{SessionID: "runtime-smoke", Epoch: epochs.Current()}, "runtime_ready", map[string]string{
		"control": string(sm.Snapshot().Control),
	})
	fmt.Fprintf(os.Stderr, "dive-runtime ok: epoch=%d parsed_annotations=%d\n", epochs.Current(), len(cmds))
}

func loadClassicPrompt(filePath string, fromStdin bool) (string, error) {
	const maxPromptBytes = 1 << 20
	if fromStdin {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, maxPromptBytes+1))
		if err != nil {
			return "", err
		}
		if len(raw) > maxPromptBytes {
			return "", fmt.Errorf("classic prompt from stdin exceeds %d bytes", maxPromptBytes)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	if strings.TrimSpace(filePath) != "" {
		raw, err := os.ReadFile(filePath)
		if err != nil {
			return "", err
		}
		if len(raw) > maxPromptBytes {
			return "", fmt.Errorf("classic prompt file exceeds %d bytes", maxPromptBytes)
		}
		return strings.TrimSpace(string(raw)), nil
	}
	return "", nil
}
