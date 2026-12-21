package classic

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/web-casa/divemakeup/internal/decision"
	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
	"github.com/web-casa/divemakeup/internal/telemetry"
)

const (
	defaultMaxSteps               = 12
	defaultMaxConsecutiveRefusals = 3
	maxAllowedRefusalLimit        = 5
	defaultUnchangedScreenLimit   = 2
	maxAllowedUnchangedLimit      = 5
	unchangedBucketDeltaThreshold = 8
	defaultInterStepSettleDelay   = 80 * time.Millisecond
	defaultPostScrollSettleDelay  = 170 * time.Millisecond
	maxPlannerAXElements          = 40
	sameActionAdvisoryText        = "Exact previous action produced zero screen change; DO NOT repeat the same click/scroll/key — try open_url/open_app, a different control, or ask clarify_question"
)

var (
	// ErrCheckpointAmbiguousPending fails closed when resuming a checkpoint containing
	// any unverified submitted, pending, or unknown action step (Codex P0-3).
	ErrCheckpointAmbiguousPending = errors.New("classic: cannot resume checkpoint with pending, submitted-unverified, or unknown steps (fail-closed)")
)

// RunStatus classifies the terminal or paused state of a Classic Engine execution run.
type RunStatus string

const (
	RunCompleted                 RunStatus = "completed"
	RunPausedApproval            RunStatus = "paused_approval"
	RunPausedClarification       RunStatus = "paused_clarification"
	RunPausedConsecutiveRefusals RunStatus = "paused_consecutive_refusals"
	RunPausedUnchangedScreen     RunStatus = "paused_unchanged_screen"
	RunPausedUnverified          RunStatus = "paused_unverified"
	RunPausedMaxSteps            RunStatus = "paused_max_steps"
	RunPausedUnknown             RunStatus = "paused_unknown"
	RunPausedPrivacy             RunStatus = "paused_privacy_or_exclusion"
	RunPausedRejected            RunStatus = "paused_rejected"
	RunStoppedEpoch              RunStatus = "stopped_epoch"
	RunFailed                    RunStatus = "failed"
)

// CheckpointState captures a serializable, fail-closed execution checkpoint.
// ResumeFromCheckpoint refuses to resume whenever HasAmbiguousPending is true or any
// transcript step is unverified-submitted, pending, or unknown (Codex P0-3).
type CheckpointState struct {
	TaskID              string           `json:"task_id"`
	Prompt              string           `json:"prompt"`
	NextSeq             int              `json:"next_seq"`
	Transcript          []StepTranscript `json:"transcript"`
	HasAmbiguousPending bool             `json:"has_ambiguous_pending"`
	SafeToResume        bool             `json:"safe_to_resume"`
}

// ValidateForResume fails closed if checkpoint metadata is invalid, NextSeq regresses below
// any recorded step Seq, or any step has unknown/corrupt/unverified OS state (Codex P0-3, Pi Shard 2 P1-3).
func (c CheckpointState) ValidateForResume() error {
	if strings.TrimSpace(c.TaskID) == "" || strings.TrimSpace(c.Prompt) == "" || c.NextSeq < 1 {
		return errors.New("classic: invalid checkpoint metadata")
	}
	if c.HasAmbiguousPending || !c.SafeToResume {
		return ErrCheckpointAmbiguousPending
	}
	maxSeq := 0
	for _, st := range c.Transcript {
		if st.Seq <= 0 || st.Seq <= maxSeq {
			return ErrCheckpointAmbiguousPending
		}
		maxSeq = st.Seq
		switch st.Outcome {
		case "verified":
			if !st.Verified {
				return ErrCheckpointAmbiguousPending
			}
		case "submitted":
			if !st.Verified {
				return ErrCheckpointAmbiguousPending
			}
		case "rejected", "failed":
			// Safely unexecuted or definitively failed prior steps are non-ambiguous.
		default:
			// Fail closed on "unknown", "not_started", empty, or unrecognized/corrupt outcome values!
			return ErrCheckpointAmbiguousPending
		}
	}
	if maxSeq > 0 && c.NextSeq <= maxSeq {
		return ErrCheckpointAmbiguousPending
	}
	return nil
}

// PendingStepIntent is persisted BEFORE calling ActionProposer.Propose (Codex P0-2).
type PendingStepIntent struct {
	TaskID     string
	Seq        int
	ActionID   string
	Epoch      uint64
	ActionKind string
	Summary    string
}

// StepPersistence records step intents and post-dispatch verification status without coupling
// internal/engine/classic to internal/store or internal/broker (Codex P0-2 & P1-6).
type StepPersistence interface {
	RecordPendingStep(ctx context.Context, intent PendingStepIntent) error
	FinalizeStep(ctx context.Context, taskID, actionID string, outcome domain.Outcome, verified bool, latencyMS float64) error
}

// PostVerifier evaluates whether a freshly captured post-action observation confirms the intended
// effect of an OutcomeSubmitted OS action (Codex P0-2 & P1-1).
type PostVerifier func(ctx context.Context, before, after domain.ObservationSnapshot, act domain.Action) (verified bool, detail string)

// Config configures a pure-Go Classic discrete observe->plan->propose->verify engine.
type Config struct {
	SessionID              string
	PrincipalID            string
	PrincipalRole          domain.PrincipalRole
	ShareMode              domain.ShareMode
	AuthorizedDisplayIDs   []string
	StartSeq               int // Optional starting logical step sequence (default 1; advances on explicit resume).
	MaxSteps               int
	MaxConsecutiveRefusals int // Circuit breaker for consecutive unsubmitted planner refusals (default 3, max 5).
	UnchangedScreenLimit   int // Pause after N consecutive verified steps with unchanged interior screen (default 2, max 5).
	Observer               ports.Observer
	Proposer               ports.ActionProposer
	Planner                Planner
	Decider                decision.Engine
	Steps                  StepPersistence
	PostVerifier           PostVerifier
	ExclusionHealthy       func() bool
	Epochs                 *domain.EpochController
	EpochCheck             func(expectedEpoch uint64) bool // Optional remote broker epoch check (Codex P1-7).
	Clocks                 *telemetry.SixClockTracker
	GroundingMode          string
	VLMGrounder            grounding.VLMResolver
	AXElementsFn           func(ctx context.Context, pid int) []grounding.Element
	AXSnapshotFn           func(ctx context.Context, pid int) (elements []grounding.Element, truncated bool) // Preferred over AXElementsFn so Truncated propagates fail-closed (Pi Shard 2 P1-1).
	MaxImagesPerTask       int                                                                               // Optional per-task ceiling on screenshots passed to Planner (0 = unrestricted/planner-controlled).
	MaxImageBytesPerTask   int64                                                                             // Optional per-task byte ceiling on screenshots passed to Planner (0 = unrestricted/planner-controlled).
	InterStepSettleDelay   time.Duration                                                                     // Default 80ms between micro-batch sub-actions after click/hotkey/focus_window/open_app/open_url; negative disables delay.
	PostScrollSettleDelay  time.Duration                                                                     // Default 170ms after ActionScroll before next capture; negative disables delay.
	AllowSensitiveTargets  bool                                                                              // Allows observing/driving sensitive/secure-input targets in unattended full_auto VM mode (lockscreens remain blocked).
	WaitApproval           func(ctx context.Context, actionID string, expectedEpoch uint64) (domain.ActionResult, error)
	OnProgress             func(stage string, step int, detail string)
	// CaptureScopes lets the planner choose each next screenshot's scope with "capture"
	// (CaptureWindow by default, CaptureScreen, CaptureAllScreens). Only for planners whose
	// prompt includes CaptureScopeInstructions; never widens sharing beyond ShareMode/AuthorizedDisplayIDs.
	CaptureScopes bool
}

// RunResult summarizes a completed or safely paused Classic Engine run.
type RunResult struct {
	TaskID          string
	Status          RunStatus
	StepsRun        int
	Summary         string
	ClarifyQuestion string
	ChallengeID     string
	Detail          string
	Transcript      []StepTranscript
	Checkpoint      CheckpointState
}

// Engine executes bounded discrete Computer Use loops strictly through SafetyBroker's
// ports.ActionProposer interface — NEVER holding direct OS input handles or SQLite handles.
type Engine struct {
	cfg Config
	// scope is the capture scope of the running task (Config.CaptureScopes); every capture in a
	// step uses it so post-action verification compares like with like.
	scope atomic.Value // string
}

func (e *Engine) captureScope() string {
	if s, ok := e.scope.Load().(string); ok && s != "" {
		return s
	}
	return CaptureWindow
}

// NewEngine validates required components and creates a fail-closed Classic Engine.
func NewEngine(cfg Config) (*Engine, error) {
	if strings.TrimSpace(cfg.SessionID) == "" {
		return nil, errors.New("classic: SessionID is required")
	}
	if cfg.Observer == nil {
		return nil, errors.New("classic: Observer is required")
	}
	if cfg.Proposer == nil {
		return nil, errors.New("classic: ActionProposer is required")
	}
	if cfg.Planner == nil {
		return nil, errors.New("classic: Planner is required")
	}
	if cfg.Decider == nil {
		cfg.Decider = decision.NewLocalDecider()
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = defaultMaxSteps
	}
	if cfg.MaxConsecutiveRefusals <= 0 {
		cfg.MaxConsecutiveRefusals = defaultMaxConsecutiveRefusals
	}
	if cfg.MaxConsecutiveRefusals > maxAllowedRefusalLimit {
		cfg.MaxConsecutiveRefusals = maxAllowedRefusalLimit
	}
	if cfg.UnchangedScreenLimit <= 0 {
		cfg.UnchangedScreenLimit = defaultUnchangedScreenLimit
	}
	if cfg.UnchangedScreenLimit > maxAllowedUnchangedLimit {
		cfg.UnchangedScreenLimit = maxAllowedUnchangedLimit
	}
	if cfg.StartSeq <= 0 {
		cfg.StartSeq = 1
	}
	if cfg.InterStepSettleDelay == 0 {
		cfg.InterStepSettleDelay = defaultInterStepSettleDelay
	} else if cfg.InterStepSettleDelay < 0 {
		cfg.InterStepSettleDelay = 0
	}
	if cfg.PostScrollSettleDelay == 0 {
		cfg.PostScrollSettleDelay = defaultPostScrollSettleDelay
	} else if cfg.PostScrollSettleDelay < 0 {
		cfg.PostScrollSettleDelay = 0
	}
	if cfg.PrincipalRole == "" {
		cfg.PrincipalRole = domain.RoleRuntime
	}
	return &Engine{cfg: cfg}, nil
}

func (e *Engine) emitProgress(stage string, step int, detail string) {
	if e.cfg.OnProgress != nil {
		e.cfg.OnProgress(stage, step, sanitizePlannerText(detail))
	}
}

func (e *Engine) currentEpoch(fallback uint64) uint64 {
	if e.cfg.Epochs != nil {
		return e.cfg.Epochs.Current()
	}
	return fallback
}

func (e *Engine) epochValid(epoch uint64) bool {
	if e.cfg.Epochs != nil && !e.cfg.Epochs.IsValid(epoch) {
		return false
	}
	if e.cfg.EpochCheck != nil && !e.cfg.EpochCheck(epoch) {
		return false
	}
	return true
}

func (e *Engine) captureSafeObservation(ctx context.Context, epoch uint64) (domain.ObservationSnapshot, error) {
	// Codex P1-4 & P1-7: refuse capture/upload whenever ShareMode is disabled, display scope is empty
	// for pinned modes, or capture-side self-exclusion health is unverified.
	if e.cfg.ShareMode == domain.ShareDisabled {
		return domain.ObservationSnapshot{}, errors.New("classic: screen sharing disabled (fail-closed)")
	}
	if (e.cfg.ShareMode == domain.SharePinnedDisplay || e.cfg.ShareMode == domain.ShareExplicitDisplays) &&
		len(e.cfg.AuthorizedDisplayIDs) == 0 {
		return domain.ObservationSnapshot{}, errors.New("classic: authorized display IDs required for pinned/explicit share mode")
	}
	if e.cfg.ExclusionHealthy != nil && !e.cfg.ExclusionHealthy() {
		return domain.ObservationSnapshot{}, errors.New("classic: capture self-exclusion unverified (fail-closed)")
	}

	req, fallback, _ := e.captureRequestForScope(epoch, e.captureScope())
	snap, err := e.cfg.Observer.Capture(ctx, req)
	if err != nil && req.ShareMode != fallback.ShareMode {
		// The scoped request was narrower or wider than the user's own setting (e.g. the focused
		// window sits on a display that is not shared); fall back to exactly what the user set.
		snap, err = e.cfg.Observer.Capture(ctx, fallback)
	}
	if err != nil {
		return domain.ObservationSnapshot{}, err
	}
	// Re-check ExclusionHealthy after capture in case Capture updated the live exclusion state machine (ZCode P1-2).
	if e.cfg.ExclusionHealthy != nil && !e.cfg.ExclusionHealthy() {
		return domain.ObservationSnapshot{}, errors.New("classic: capture self-exclusion degraded during frame capture (fail-closed)")
	}
	// Never transmit self-polluted, secure-input, sensitive-app, or elevated/unknown UIPI observations to models.
	if snap.SelfPolluted {
		return domain.ObservationSnapshot{}, errors.New("classic: self-polluted capture frame blocked from model upload")
	}
	if domain.IsOSLockscreenWindow(snap.ActiveWindow) ||
		(!e.cfg.AllowSensitiveTargets && (snap.ActiveWindow.IsSecureInput || snap.ActiveWindow.SensitiveApp)) {
		return domain.ObservationSnapshot{}, errors.New("classic: sensitive app or secure input blocked from model upload")
	}
	if snap.ActiveWindow.Integrity == domain.IntegrityUnknown || snap.ActiveWindow.Integrity >= domain.IntegrityHigh {
		return domain.ObservationSnapshot{}, errors.New("classic: unknown or elevated UIPI target blocked from model upload")
	}
	return snap, nil
}

// Run executes up to cfg.MaxSteps bounded iterations for taskID starting at startEpoch.
// It NEVER auto-retries OutcomeSubmitted (without fresh verification), OutcomeUnknown,
// ApprovalRequired, persistence failures, or epoch revocations (Codex P0-2, P0-3, P1-2, P2-3).
func (e *Engine) Run(ctx context.Context, taskID, prompt string, startEpoch uint64) (RunResult, error) {
	return e.runInternal(ctx, taskID, prompt, startEpoch, e.cfg.StartSeq, nil)
}

// ResumeFromCheckpoint validates cp fail-closed before resuming from cp.NextSeq with prior transcript.
// Any checkpoint with pending, submitted-unverified, or unknown steps is rejected with ErrCheckpointAmbiguousPending.
func (e *Engine) ResumeFromCheckpoint(ctx context.Context, cp CheckpointState, startEpoch uint64) (RunResult, error) {
	if err := cp.ValidateForResume(); err != nil {
		return RunResult{
			TaskID:     cp.TaskID,
			Status:     RunPausedUnknown,
			Detail:     err.Error(),
			Transcript: slices.Clone(cp.Transcript),
			Checkpoint: cp,
		}, err
	}
	return e.runInternal(ctx, cp.TaskID, cp.Prompt, startEpoch, cp.NextSeq, cp.Transcript)
}

func (e *Engine) runInternal(
	ctx context.Context,
	taskID, prompt string,
	startEpoch uint64,
	startSeq int,
	priorTranscript []StepTranscript,
) (RunResult, error) {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(prompt) == "" {
		return RunResult{TaskID: taskID, Status: RunFailed}, errors.New("classic: taskID and prompt are required")
	}
	if startEpoch == 0 {
		startEpoch = e.currentEpoch(1)
	}
	if startSeq <= 0 {
		startSeq = 1
	}
	res := RunResult{
		TaskID:     taskID,
		Transcript: slices.Clone(priorTranscript),
	}
	e.scope.Store(CaptureWindow)

	nextSeq := startSeq
	buildCheckpoint := func(ambiguous bool, safe bool) CheckpointState {
		return CheckpointState{
			TaskID:              taskID,
			Prompt:              prompt,
			NextSeq:             nextSeq,
			Transcript:          slices.Clone(res.Transcript),
			HasAmbiguousPending: ambiguous,
			SafeToResume:        safe && !ambiguous,
		}
	}

	// Zero-LLM desktop micro-command fast-path on fresh task start.
	if len(priorTranscript) == 0 && startSeq == 1 {
		if microAct, doneSummary, ok := MatchDesktopMicroCommand(prompt, runtime.GOOS); ok {
			return e.runMicroCommandFastPath(ctx, taskID, startEpoch, startSeq, microAct, doneSummary, &res, &nextSeq, buildCheckpoint)
		}
	}

	type verifiedScreenBaseline struct {
		digest      screenPerceptualDigest
		windowID    string
		windowTitle string
		actionKey   string
	}
	consecutiveRefusals := 0
	consecutiveUnchanged := 0
	sameActionUnchanged := 0
	lastUnchangedActionKey := ""
	var pendingVerifiedBefore *verifiedScreenBaseline
	advisoryHint := ""
	evaluateUnchanged := func(prevBaseline verifiedScreenBaseline, curObs domain.ObservationSnapshot) (shouldPause bool, detail string) {
		sameWindow := curObs.ActiveWindow.WindowID == prevBaseline.windowID &&
			curObs.ActiveWindow.Title == prevBaseline.windowTitle
		if len(curObs.EncodedJPEG) == 0 {
			consecutiveUnchanged = 0
			sameActionUnchanged = 0
			lastUnchangedActionKey = ""
			advisoryHint = ""
			return false, ""
		}
		curDigest := computeInteriorPerceptualDigest(curObs.EncodedJPEG)
		if !(sameWindow && curDigest.unchangedFrom(prevBaseline.digest)) {
			consecutiveUnchanged = 0
			sameActionUnchanged = 0
			lastUnchangedActionKey = ""
			advisoryHint = ""
			return false, ""
		}
		consecutiveUnchanged++
		if prevBaseline.actionKey != "" && lastUnchangedActionKey == prevBaseline.actionKey {
			sameActionUnchanged++
			if sameActionUnchanged >= 2 {
				return true, fmt.Sprintf("exact same action produced zero screen change across %d repeats", sameActionUnchanged)
			}
			advisoryHint = sameActionAdvisoryText
		} else {
			sameActionUnchanged = 0
			lastUnchangedActionKey = prevBaseline.actionKey
			advisoryHint = "Interior screen appeared visually unchanged after the previous verified step; choose a different target, verify focus, or ask the user for clarification."
		}
		if consecutiveUnchanged >= e.cfg.UnchangedScreenLimit {
			return true, fmt.Sprintf("interior screen unchanged across %d consecutive verified steps", consecutiveUnchanged)
		}
		return false, ""
	}
	plannerImagesSent := 0
	var plannerImageBytesSent int64
	type pendingInspectState struct {
		jpeg        []byte
		transform   grounding.ZoomTransform
		windowID    string
		displayRev  uint64
		targetRev   uint64
		frameDigest screenPerceptualDigest
	}
	var pendingInspect *pendingInspectState

	// Track logical action sequence independently from unsubmitted planner refusals so refusals
	// neither create actionID gaps nor inflate StepsRun (Pi Shard 2 P2-6).
	seq := startSeq
	maxLoopTurns := e.cfg.MaxSteps + e.cfg.MaxConsecutiveRefusals
	nextScope := ""
	for turn := 0; turn < maxLoopTurns && res.StepsRun < e.cfg.MaxSteps; turn++ {
		nextSeq = seq
		if nextScope != "" {
			e.scope.Store(nextScope)
			nextScope = ""
		}
		if err := ctx.Err(); err != nil {
			res.Status = RunStoppedEpoch
			res.Detail = err.Error()
			res.Checkpoint = buildCheckpoint(false, true)
			return res, err
		}
		if !e.epochValid(startEpoch) {
			res.Status = RunStoppedEpoch
			res.Detail = "execution epoch revoked before observation"
			res.Checkpoint = buildCheckpoint(false, true)
			return res, nil
		}

		// 1. Privacy & ExclusionHealth gated observation.
		tObs := time.Now()
		before, err := e.captureSafeObservation(ctx, startEpoch)
		if e.cfg.Clocks != nil {
			e.cfg.Clocks.Record(telemetry.ClockObs, time.Since(tObs))
		}
		if err != nil {
			res.Status = RunPausedPrivacy
			res.Detail = err.Error()
			res.Checkpoint = buildCheckpoint(false, true)
			return res, err
		}
		if before.ObservationID == "" {
			before.ObservationID = fmt.Sprintf("%s-obs-%03d", taskID, seq)
		}

		// Compare interior-masked perceptual screen change AND active window ID/title ONCE per
		// verified step/batch; always clear pendingVerifiedBefore so frameless turns never compare
		// stale digests across gaps (Pi Shard 2 P2-5).
		prevBaseline := pendingVerifiedBefore
		pendingVerifiedBefore = nil
		if prevBaseline != nil {
			if shouldPause, detail := evaluateUnchanged(*prevBaseline, before); shouldPause {
				res.Status = RunPausedUnchangedScreen
				res.Detail = detail
				res.Checkpoint = buildCheckpoint(false, true)
				return res, nil
			}
		}

		// 2. Discrete model planning call (never sees secrets or sensitive/polluted frames).
		// Enforce per-task planner screenshot count/byte budget when configured (Codex P1-9).
		// Validate pendingInspect against fresh observation provenance BEFORE delivery so a stale
		// zoom crop from a changed window/revision/frame is NEVER used (Codex B P1-1, ZCode B P2-1).
		plannerObs := before
		var inspectJPEG []byte
		var inspectTransform *grounding.ZoomTransform
		stepAdvisory := advisoryHint
		if pendingInspect != nil {
			curDigest := computeInteriorPerceptualDigest(before.EncodedJPEG)
			sameObs := before.ActiveWindow.WindowID == pendingInspect.windowID &&
				before.DisplayRevision == pendingInspect.displayRev &&
				before.TargetRevision == pendingInspect.targetRev &&
				curDigest.unchangedFrom(pendingInspect.frameDigest)
			if sameObs {
				inspectJPEG = pendingInspect.jpeg
				ztCopy := pendingInspect.transform
				inspectTransform = &ztCopy
			} else {
				staleNote := "Previous inspect zoom crop was discarded because the screen changed; fresh full frame provided."
				if stepAdvisory == "" {
					stepAdvisory = staleNote
				} else {
					stepAdvisory = stepAdvisory + " " + staleNote
				}
			}
			pendingInspect = nil
		}

		// Planner-chosen screenshot scope (Config.CaptureScopes): crop to the focused window unless
		// the planner asked for the screen or all screens. Actions planned on the crop are mapped
		// back to full-frame pixels through scopeTransform before anything is proposed.
		var scopeTransform *grounding.ZoomTransform
		captureNote := ""
		if e.cfg.CaptureScopes {
			scope := e.captureScope()
			_, _, captureNote = e.captureRequestForScope(startEpoch, scope)
			switch {
			case len(inspectJPEG) > 0:
				captureNote = "" // the inspect zoom line describes this image
			case scope == CaptureWindow:
				if crop, zt, note, ok := cropToFocusedWindow(plannerObs); ok {
					plannerObs.EncodedJPEG = crop
					scopeTransform = zt
					captureNote = note
				} else if len(plannerObs.EncodedJPEG) > 0 {
					captureNote = "screen (no focused window to crop to, or it fills the screen)"
				}
			case captureNote == "":
				captureNote = "screen (the whole display that holds the focused window)"
			}
		}

		activeImgLen := len(plannerObs.EncodedJPEG)
		if len(inspectJPEG) > 0 {
			activeImgLen = len(inspectJPEG)
		}
		if activeImgLen > 0 && (e.cfg.MaxImagesPerTask > 0 || e.cfg.MaxImageBytesPerTask > 0) {
			overCount := e.cfg.MaxImagesPerTask > 0 && plannerImagesSent >= e.cfg.MaxImagesPerTask
			overBytes := e.cfg.MaxImageBytesPerTask > 0 && plannerImageBytesSent+int64(activeImgLen) > e.cfg.MaxImageBytesPerTask
			if overCount || overBytes {
				plannerObs.EncodedJPEG = nil
				inspectJPEG = nil
				inspectTransform = nil
				scopeTransform = nil
				captureNote = ""
				budgetNote := "Planner screenshot budget reached for this task; screenshot omitted for this step."
				if stepAdvisory == "" {
					stepAdvisory = budgetNote
				} else {
					stepAdvisory = stepAdvisory + " " + budgetNote
				}
			} else {
				plannerImagesSent++
				plannerImageBytesSent += int64(activeImgLen)
			}
		}
		// Capture live AX controls ONCE per turn for both the planner Top-40 table and grounding reuse.
		var rawAXEls []grounding.Element
		var rawAXTruncated bool
		var axFetched bool
		var topAX []grounding.Element
		if before.ActiveWindow.PID > 0 {
			if e.cfg.AXSnapshotFn != nil {
				rawAXEls, rawAXTruncated = e.cfg.AXSnapshotFn(ctx, before.ActiveWindow.PID)
				axFetched = true
			} else if e.cfg.AXElementsFn != nil {
				rawAXEls = e.cfg.AXElementsFn(ctx, before.ActiveWindow.PID)
				axFetched = true
			}
			if axFetched && len(rawAXEls) > 0 {
				topAX = filterAndCapAXElements(rawAXEls, before.ActiveWindow.Bounds, maxPlannerAXElements)
			}
		}
		e.emitProgress("planning", seq, fmt.Sprintf("step %d", seq))
		tInf := time.Now()
		plan, err := e.cfg.Planner.Plan(ctx, PlanRequest{
			TaskID:           taskID,
			Prompt:           prompt,
			StepSeq:          seq,
			History:          res.Transcript,
			Observation:      plannerObs,
			AXElements:       topAX,
			InspectJPEG:      inspectJPEG,
			InspectTransform: inspectTransform,
			AdvisoryHint:     stepAdvisory,
			CaptureNote:      captureNote,
		})
		if e.cfg.Clocks != nil {
			e.cfg.Clocks.Record(telemetry.ClockInf, time.Since(tInf))
		}
		if err != nil {
			res.Status = RunFailed
			res.Detail = err.Error()
			res.Checkpoint = buildCheckpoint(false, true)
			return res, err
		}
		requestedScope := ""
		if e.cfg.CaptureScopes {
			// Applied at the start of the next step, so this step's post-action captures still
			// match the scope its before-frame was taken with.
			requestedScope = NormalizeCaptureScope(plan.CaptureScope)
			nextScope = requestedScope
		}
		if cq := sanitizePlannerText(plan.ClarifyQuestion); cq != "" {
			res.Status = RunPausedClarification
			res.ClarifyQuestion = cq
			res.Summary = sanitizePlannerText(plan.Summary)
			res.Detail = "planner requested user clarification before acting"
			res.Checkpoint = buildCheckpoint(false, true)
			return res, nil
		}
		// 3-turn consecutive UNSUBMITTED planner refusal circuit breaker (Codex P0-3: applies ONLY
		// before any OS action is proposed; NEVER retries broker denials, unknown, or unverified steps).
		if plan.Refused {
			consecutiveRefusals++
			if consecutiveRefusals >= e.cfg.MaxConsecutiveRefusals {
				res.Status = RunPausedConsecutiveRefusals
				res.Summary = plan.Summary
				res.Detail = fmt.Sprintf("planner refused %d consecutive turns without submitting an OS action", consecutiveRefusals)
				res.Checkpoint = buildCheckpoint(false, true)
				return res, nil
			}
			advisoryHint = "Previous planning turn refused without proposing a safe action; either propose a valid bounded action, ask a clarification question, or return done=true."
			continue
		}
		consecutiveRefusals = 0
		if plan.Done {
			res.Status = RunCompleted
			res.Summary = plan.Summary
			res.Checkpoint = buildCheckpoint(false, true)
			return res, nil
		}
		// 2a. Zero-side-effect read-only 2x zoom inspect step (v0.5.3): consumes 1 step budget,
		// NEVER proposes an OS write action, and fails closed if ROI intersects any sensitive region.
		if plan.InspectROI != nil && plan.Action == nil {
			if e.cfg.GroundingMode == "ax_only" {
				res.Status = RunPausedPrivacy
				res.Detail = "classic: inspect screenshot crop is forbidden in ax_only mode"
				res.Checkpoint = buildCheckpoint(false, true)
				return res, errors.New(res.Detail)
			}
			sensRects, sensErr := sensitiveRectsInFramePx(before)
			if sensErr != nil {
				res.Status = RunPausedPrivacy
				res.Detail = sensErr.Error()
				res.Checkpoint = buildCheckpoint(false, true)
				return res, sensErr
			}
			roi := *plan.InspectROI
			if scopeTransform != nil {
				// The planner saw the window crop, so its ROI is in crop pixels.
				roi = mapRectCropToFull(roi, *scopeTransform)
			}
			zoomJPEG, zt, zErr := grounding.CropAndZoomJPEG(before.EncodedJPEG, roi, sensRects, grounding.DefaultZoomFactor)
			if errors.Is(zErr, grounding.ErrInspectSensitiveROI) {
				res.Status = RunPausedPrivacy
				res.Detail = zErr.Error()
				res.Checkpoint = buildCheckpoint(false, true)
				return res, zErr
			}
			actionID := fmt.Sprintf("%s-s%03d", taskID, seq)
			res.StepsRun++
			if zErr != nil {
				res.Transcript = append(res.Transcript, StepTranscript{
					Seq:        seq,
					ActionID:   actionID,
					ActionKind: "inspect",
					Summary:    sanitizePlannerText("inspect failed: " + zErr.Error()),
					Outcome:    "failed",
					Verified:   false,
				})
				advisoryHint = "Previous inspect_roi was invalid or out of bounds; choose a valid ROI inside the frame or propose a concrete action."
				seq++
				continue
			}
			pendingInspect = &pendingInspectState{
				jpeg:        zoomJPEG,
				transform:   zt,
				windowID:    before.ActiveWindow.WindowID,
				displayRev:  before.DisplayRevision,
				targetRev:   before.TargetRevision,
				frameDigest: computeInteriorPerceptualDigest(before.EncodedJPEG),
			}
			sum := plan.Summary
			if sum == "" {
				sum = fmt.Sprintf("inspect 2x zoom (%.0f,%.0f %.0fx%.0f)", zt.CropRect.X, zt.CropRect.Y, zt.CropRect.Width, zt.CropRect.Height)
			}
			res.Transcript = append(res.Transcript, StepTranscript{
				Seq:        seq,
				ActionID:   actionID,
				ActionKind: "inspect",
				Summary:    sum,
				Outcome:    "verified",
				Verified:   true,
			})
			advisoryHint = ""
			seq++
			continue
		}
		// A view-only step: the planner just changed the screenshot scope. It costs one step so a
		// planner cannot flip scopes forever, and proposes no OS action.
		if plan.Action == nil && len(plan.Actions) == 0 && requestedScope != "" {
			res.StepsRun++
			res.Transcript = append(res.Transcript, StepTranscript{
				Seq:        seq,
				ActionID:   fmt.Sprintf("%s-s%03d", taskID, seq),
				ActionKind: "capture",
				Summary:    sanitizePlannerText("screenshot scope set to " + requestedScope + ": " + plan.Summary),
				Outcome:    "verified",
				Verified:   true,
			})
			advisoryHint = ""
			seq++
			continue
		}
		var batchActions []domain.Action
		var batchElemIDs []int
		if len(plan.Actions) > 0 {
			n := min(len(plan.Actions), MaxBatchActions)
			batchActions = plan.Actions[:n]
			batchElemIDs = make([]int, n)
			for i := 0; i < n && i < len(plan.ActionElementIDs); i++ {
				batchElemIDs[i] = plan.ActionElementIDs[i]
			}
		} else if plan.Action != nil {
			batchActions = []domain.Action{*plan.Action}
			batchElemIDs = []int{plan.TargetElementID}
		} else {
			res.Status = RunFailed
			res.Detail = "planner returned nil action"
			res.Checkpoint = buildCheckpoint(false, true)
			return res, errors.New(res.Detail)
		}

		batchBefore := before
		stepBefore := before
		var prevSubActionKind domain.ActionKind
		var lastBatchActionKey string
		batchSawVerifiedChange := false

	batchLoop:
		for bi, rawAct := range batchActions {
			if bi > 0 {
				if res.StepsRun >= e.cfg.MaxSteps {
					break
				}
				if err := ctx.Err(); err != nil {
					res.Status = RunStoppedEpoch
					res.Detail = err.Error()
					res.Checkpoint = buildCheckpoint(false, true)
					return res, err
				}
				if !e.epochValid(startEpoch) {
					res.Status = RunStoppedEpoch
					res.Detail = "execution epoch revoked during micro-batch"
					res.Checkpoint = buildCheckpoint(false, true)
					return res, nil
				}
				if shouldSettleBetweenSubActions(prevSubActionKind, rawAct.Kind) {
					if err := sleepCtx(ctx, e.cfg.InterStepSettleDelay); err != nil {
						res.Status = RunStoppedEpoch
						res.Detail = err.Error()
						res.Checkpoint = buildCheckpoint(false, true)
						return res, err
					}
					if !e.epochValid(startEpoch) {
						res.Status = RunStoppedEpoch
						res.Detail = "execution epoch revoked during micro-batch settle"
						res.Checkpoint = buildCheckpoint(false, true)
						return res, nil
					}
				}
			} else if !e.epochValid(startEpoch) {
				res.Status = RunStoppedEpoch
				res.Detail = "execution epoch revoked before proposal"
				res.Checkpoint = buildCheckpoint(false, true)
				return res, nil
			}

			// 3. Resolve element_id, crop unprojection, AX/VLM grounding, and local risk pre-evaluation.
			act := rawAct
			elemID := batchElemIDs[bi]
			isPointerAction := act.Kind == domain.ActionClick || act.Kind == domain.ActionDoubleClick || act.Kind == domain.ActionRightClick || act.Kind == domain.ActionMove
			resolvedByElementID := false
			if isPointerAction && elemID != 0 {
				if elemID < 1 || elemID > len(topAX) {
					err := fmt.Errorf("classic: planner returned out-of-range element_id %d", elemID)
					res.Status = RunPausedRejected
					res.Detail = err.Error()
					res.Checkpoint = buildCheckpoint(false, true)
					return res, err
				}
				if bi > 0 {
					// Codex P1-3: Re-verify element_id against a fresh AX snapshot before executing
					// sub-action i > 0 so menus/popups/reflows cleanly end the micro-batch instead of
					// clicking stale coordinates.
					if stepBefore.ActiveWindow.WindowID != before.ActiveWindow.WindowID ||
						stepBefore.ActiveWindow.PID != before.ActiveWindow.PID ||
						e.cfg.AXSnapshotFn == nil {
						pendingVerifiedBefore = nil
						break
					}
					origEl := topAX[elemID-1]
					freshEls, _ := e.cfg.AXSnapshotFn(ctx, before.ActiveWindow.PID)
					matchedEl, ok := findFreshMatchingAXElement(freshEls, origEl, maxBatchAXDriftPx)
					if !ok {
						pendingVerifiedBefore = nil
						break
					}
					act.TargetPoint = matchedEl.Center()
					if act.Summary == "" && matchedEl.Name != "" {
						act.Summary = sanitizePlannerText(matchedEl.Name)
					}
				} else {
					if stepBefore.ActiveWindow.WindowID != before.ActiveWindow.WindowID {
						err := fmt.Errorf("classic: planner returned stale element_id %d", elemID)
						res.Status = RunPausedRejected
						res.Detail = err.Error()
						res.Checkpoint = buildCheckpoint(false, true)
						return res, err
					}
					el := topAX[elemID-1]
					act.TargetPoint = el.Center()
					if act.Summary == "" && el.Name != "" {
						act.Summary = sanitizePlannerText(el.Name)
					}
				}
				resolvedByElementID = true
			}
			// Deterministic crop -> full-frame coordinate unprojection when the planner acted on a
			// 2x inspect zoom image (Codex B P1-2, ZCode B P1-1).
			if !resolvedByElementID && scopeTransform != nil {
				// Every sub-action of this plan was chosen on the window crop.
				if err := mapActionCropToFull(&act, *scopeTransform); err != nil {
					res.Status = RunPausedRejected
					res.Detail = fmt.Sprintf("classic: map window crop coordinates to full frame failed: %v", err)
					res.Checkpoint = buildCheckpoint(false, true)
					return res, err
				}
			}
			if bi == 0 && inspectTransform != nil && !resolvedByElementID {
				if err := mapActionCropToFull(&act, *inspectTransform); err != nil {
					res.Status = RunPausedRejected
					res.Detail = fmt.Sprintf("classic: map inspect crop coordinates to full frame failed: %v", err)
					res.Checkpoint = buildCheckpoint(false, true)
					return res, err
				}
			}
			if act.TargetWindowID == "" && act.Kind != domain.ActionOpenURL && act.Kind != domain.ActionOpenApp {
				act.TargetWindowID = stepBefore.ActiveWindow.WindowID
			}
			if act.Summary == "" {
				act.Summary = plan.Summary
			}
			// 3a. Hybrid AX / L2 VLM grounding refinement when configured (fail-closed in ax_only mode,
			// propagating SnapshotTruncated from AXSnapshotFn — Pi Shard 2 P1-1 & P2-4).
			if e.cfg.GroundingMode != "" && isPointerAction && !resolvedByElementID {
				var els []grounding.Element
				var axTruncated bool
				if axFetched && stepBefore.ActiveWindow.PID == before.ActiveWindow.PID {
					els = rawAXEls
					axTruncated = rawAXTruncated
				} else if e.cfg.AXSnapshotFn != nil {
					els, axTruncated = e.cfg.AXSnapshotFn(ctx, stepBefore.ActiveWindow.PID)
				} else if e.cfg.AXElementsFn != nil {
					els = e.cfg.AXElementsFn(ctx, stepBefore.ActiveWindow.PID)
				}
				pt := act.TargetPoint
				gReq := grounding.ResolveRequest{
					Mode:              e.cfg.GroundingMode,
					Target:            act.Summary,
					RawPoint:          &pt,
					Elements:          els,
					SnapshotTruncated: axTruncated,
					FrameJPEG:         stepBefore.EncodedJPEG,
				}
				if stepBefore.Layout.EncodedSize.Valid() {
					gReq.FrameWidth = int(stepBefore.Layout.EncodedSize.Width)
					gReq.FrameHeight = int(stepBefore.Layout.EncodedSize.Height)
					if len(stepBefore.Layout.Tiles) == 1 {
						if stepBefore.Layout.Tiles[0].LogicalBounds.Valid() {
							gReq.DisplayBounds = stepBefore.Layout.Tiles[0].LogicalBounds
						} else if stepBefore.Layout.Tiles[0].PhysicalBounds.Valid() {
							gReq.DisplayBounds = stepBefore.Layout.Tiles[0].PhysicalBounds
						}
					}
				}
				gRes, gErr := grounding.ResolveTarget(ctx, e.cfg.VLMGrounder, gReq)
				if gErr != nil {
					res.Status = RunPausedRejected
					res.Detail = gErr.Error()
					res.Checkpoint = buildCheckpoint(false, true)
					return res, gErr
				}
				act.TargetPoint = gRes.Point
			}
			riskEval := decision.EvaluateRiskFailClosed(
				ctx,
				e.cfg.Decider,
				&stepBefore,
				act.BaseRisk,
				decision.Question{
					Name:         "risk",
					Kind:         decision.KindPredicate,
					Instructions: "Does this planned desktop action involve sensitive credentials, payment, deletion, or unexpected UI state?",
				},
				0.70,
				0.60,
			)
			if riskEval.EffectiveRisk > act.BaseRisk {
				act.BaseRisk = riskEval.EffectiveRisk
			}

			// 4. Deterministic logical step actionID (independent of epoch!) persisted BEFORE proposing to SafetyBroker
			// so epoch bumps or restarts can NEVER silently duplicate logical step seq (Codex P0-2 & P1-2).
			actionID := fmt.Sprintf("%s-s%03d", taskID, seq)
			if e.cfg.Steps != nil {
				if err := e.cfg.Steps.RecordPendingStep(ctx, PendingStepIntent{
					TaskID:     taskID,
					Seq:        seq,
					ActionID:   actionID,
					Epoch:      startEpoch,
					ActionKind: string(act.Kind),
					Summary:    act.Summary,
				}); err != nil {
					res.Status = RunPausedUnknown
					res.Detail = fmt.Sprintf("persist pending step failed (aborted before dispatch): %v", err)
					res.Checkpoint = buildCheckpoint(true, false)
					return res, err
				}
			}

			// 5. Submit proposal strictly via ports.ActionProposer (SafetyBroker IPC).
			// Leave process-local DisplayRevision/TargetRevision unset (0) so cross-process
			// Observer counter differences between fresh dive-runtime and persistent dive-broker
			// never cause false drift rejections; SafetyBroker enforces TargetWindowID + Bounds
			// on Propose and pins its own local DisplayRevision/TargetRevision across approval.
			e.emitProgress("executing", seq, act.Summary)
			t0 := time.Now()
			prop := domain.ActionProposal{
				ActionID:      actionID,
				SessionID:     e.cfg.SessionID,
				Epoch:         startEpoch,
				PrincipalID:   e.cfg.PrincipalID,
				PrincipalRole: e.cfg.PrincipalRole,
				ObservationID: stepBefore.ObservationID,
				Action:        act,
			}
			propRes, propErr := e.cfg.Proposer.Propose(ctx, prop)
			dispDur := time.Since(t0)
			if e.cfg.Clocks != nil {
				e.cfg.Clocks.Record(telemetry.ClockDisp, dispDur)
			}
			latencyMS := float64(dispDur.Microseconds()) / 1000.0
			res.StepsRun++

			finalize := func(outcome domain.Outcome, verified bool) error {
				res.Transcript = append(res.Transcript, StepTranscript{
					Seq:        seq,
					ActionID:   actionID,
					ActionKind: string(act.Kind),
					Summary:    act.Summary,
					Outcome:    outcomeLabel(outcome),
					Verified:   verified,
				})
				if e.cfg.Steps != nil {
					return e.cfg.Steps.FinalizeStep(ctx, taskID, actionID, outcome, verified, latencyMS)
				}
				return nil
			}

			// 6. Strict outcome state machine — NEVER auto-retry ambiguous/submitted-unverified/unknown actions (Codex P0-2)
			// AND NEVER swallow FinalizeStep persistence errors (Codex P2-3, ZCode P2-2).
			if propErr != nil {
				outcome := propRes.Outcome
				if outcome == domain.OutcomeNotStarted {
					outcome = domain.OutcomeUnknown
				}
				_ = finalize(outcome, false)
				if outcome == domain.OutcomeRejected {
					res.Status = RunPausedRejected
					res.Checkpoint = buildCheckpoint(false, false)
				} else {
					res.Status = RunPausedUnknown
					res.Checkpoint = buildCheckpoint(true, false)
				}
				res.Detail = propErr.Error()
				return res, propErr
			}

			if propRes.ApprovalRequired {
				if e.cfg.WaitApproval == nil {
					if fErr := finalize(domain.OutcomeNotStarted, false); fErr != nil {
						res.Status = RunPausedUnknown
						res.Detail = fmt.Sprintf("finalize approval pause failed: %v", fErr)
						res.Checkpoint = buildCheckpoint(true, false)
						return res, fErr
					}
					res.Status = RunPausedApproval
					res.ChallengeID = propRes.ChallengeID
					res.Detail = propRes.Reason
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}

				// Durable approval continuation: keep step pending in StepPersistence while awaiting
				// broker-authoritative resolution (NEVER re-propose the same actionID).
				e.emitProgress("awaiting_approval", seq, propRes.Reason)
				waited, wErr := e.cfg.WaitApproval(ctx, prop.ActionID, startEpoch)
				latencyMS = float64(time.Since(t0).Microseconds()) / 1000.0
				if wErr != nil {
					_ = finalize(domain.OutcomeUnknown, false)
					res.Status = RunPausedUnknown
					res.ChallengeID = propRes.ChallengeID
					res.Detail = wErr.Error()
					res.Checkpoint = buildCheckpoint(true, false)
					return res, wErr
				}
				if waited.ActionID != "" && waited.ActionID != prop.ActionID {
					_ = finalize(domain.OutcomeUnknown, false)
					res.Status = RunPausedUnknown
					res.ChallengeID = propRes.ChallengeID
					res.Detail = "approval wait returned mismatched action ID"
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				if waited.Epoch != 0 && waited.Epoch != startEpoch {
					_ = finalize(domain.OutcomeUnknown, false)
					res.Status = RunPausedUnknown
					res.ChallengeID = propRes.ChallengeID
					res.Detail = fmt.Sprintf("execution epoch changed during approval wait (%d -> %d)", startEpoch, waited.Epoch)
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				if waited.Outcome == domain.OutcomeNotStarted {
					_ = finalize(domain.OutcomeUnknown, false)
					res.Status = RunPausedUnknown
					res.ChallengeID = propRes.ChallengeID
					res.Detail = "approval wait ended without a terminal broker outcome"
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				propRes.Outcome = waited.Outcome
				propRes.Reason = waited.Reason
				propRes.ApprovalRequired = false
			}

			switch propRes.Outcome {
			case domain.OutcomeVerified:
				if fErr := finalize(domain.OutcomeVerified, true); fErr != nil {
					res.Status = RunPausedUnknown
					res.Detail = fmt.Sprintf("finalize verified step failed: %v", fErr)
					res.Checkpoint = buildCheckpoint(true, false)
					return res, fErr
				}
				seq++
				nextSeq = seq
				prevSubActionKind = act.Kind
				lastBatchActionKey = actionBucketKey(act)
				if !e.epochValid(startEpoch) {
					res.Status = RunStoppedEpoch
					res.Detail = "execution epoch revoked after verified step"
					res.Checkpoint = buildCheckpoint(false, true)
					return res, nil
				}
				if act.Kind == domain.ActionScroll {
					if err := sleepCtx(ctx, e.cfg.PostScrollSettleDelay); err != nil {
						res.Status = RunStoppedEpoch
						res.Detail = err.Error()
						res.Checkpoint = buildCheckpoint(false, true)
						return res, err
					}
				}
				if isNavigationActionKind(act.Kind) && bi < len(batchActions)-1 {
					pendingVerifiedBefore = nil
					break batchLoop
				}
				if bi == len(batchActions)-1 {
					if !batchSawVerifiedChange && len(batchBefore.EncodedJPEG) > 0 {
						pendingVerifiedBefore = &verifiedScreenBaseline{
							digest:      computeInteriorPerceptualDigest(batchBefore.EncodedJPEG),
							windowID:    batchBefore.ActiveWindow.WindowID,
							windowTitle: batchBefore.ActiveWindow.Title,
							actionKey:   lastBatchActionKey,
						}
					} else {
						pendingVerifiedBefore = nil
					}
				}

			case domain.OutcomeSubmitted:
				// Codex P0-2 & ZCode P2-7: Verify epoch BEFORE post-action capture, then require substantive
				// PostVerifier confirmation before advancing; otherwise PAUSE cleanly.
				if !e.epochValid(startEpoch) {
					_ = finalize(domain.OutcomeSubmitted, false)
					res.Status = RunStoppedEpoch
					res.Detail = "execution epoch revoked before post-action verification"
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				if e.cfg.PostVerifier == nil {
					_ = finalize(domain.OutcomeSubmitted, false)
					res.Status = RunPausedUnverified
					res.Detail = "action submitted to OS without PostVerifier; paused to prevent duplicate execution"
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				if act.Kind == domain.ActionScroll {
					if err := sleepCtx(ctx, e.cfg.PostScrollSettleDelay); err != nil {
						_ = finalize(domain.OutcomeSubmitted, false)
						res.Status = RunStoppedEpoch
						res.Detail = err.Error()
						res.Checkpoint = buildCheckpoint(true, false)
						return res, err
					}
				}
				var after domain.ObservationSnapshot
				var capErr error
				if act.Kind == domain.ActionOpenURL || act.Kind == domain.ActionOpenApp {
					after, capErr = e.waitForNavigationSettle(ctx, startEpoch, stepBefore)
				} else {
					after, capErr = e.captureSafeObservation(ctx, startEpoch)
				}
				if capErr != nil {
					_ = finalize(domain.OutcomeSubmitted, false)
					res.Status = RunPausedUnverified
					res.Detail = fmt.Sprintf("post-action observation failed: %v", capErr)
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				ok, detail := e.cfg.PostVerifier(ctx, stepBefore, after, act)
				if fErr := finalize(domain.OutcomeSubmitted, ok); fErr != nil {
					res.Status = RunPausedUnknown
					res.Detail = fmt.Sprintf("finalize submitted step failed: %v", fErr)
					res.Checkpoint = buildCheckpoint(true, false)
					return res, fErr
				}
				if !ok {
					res.Status = RunPausedUnverified
					res.Detail = detail
					if res.Detail == "" {
						res.Detail = "postcondition verification did not confirm submitted action; paused"
					}
					res.Checkpoint = buildCheckpoint(true, false)
					return res, nil
				}
				seq++
				nextSeq = seq
				stepBefore = after
				prevSubActionKind = act.Kind
				lastBatchActionKey = actionBucketKey(act)
				pendingVerifiedBefore = nil
				if isNavigationActionKind(act.Kind) && bi < len(batchActions)-1 {
					break batchLoop
				}
				if bi == len(batchActions)-1 {
					if !batchSawVerifiedChange && len(batchBefore.EncodedJPEG) > 0 {
						base := verifiedScreenBaseline{
							digest:      computeInteriorPerceptualDigest(batchBefore.EncodedJPEG),
							windowID:    batchBefore.ActiveWindow.WindowID,
							windowTitle: batchBefore.ActiveWindow.Title,
							actionKey:   lastBatchActionKey,
						}
						if shouldPause, uDetail := evaluateUnchanged(base, after); shouldPause {
							res.Status = RunPausedUnchangedScreen
							res.Detail = uDetail
							res.Checkpoint = buildCheckpoint(false, true)
							return res, nil
						}
					}
				} else if len(after.EncodedJPEG) > 0 && len(batchBefore.EncodedJPEG) > 0 {
					sameWindow := after.ActiveWindow.WindowID == batchBefore.ActiveWindow.WindowID &&
						after.ActiveWindow.Title == batchBefore.ActiveWindow.Title
					if !sameWindow || !computeInteriorPerceptualDigest(after.EncodedJPEG).unchangedFrom(computeInteriorPerceptualDigest(batchBefore.EncodedJPEG)) {
						batchSawVerifiedChange = true
						consecutiveUnchanged = 0
						sameActionUnchanged = 0
						lastUnchangedActionKey = ""
						advisoryHint = ""
					}
				}

			case domain.OutcomeUnknown:
				_ = finalize(domain.OutcomeUnknown, false)
				res.Status = RunPausedUnknown
				res.Detail = propRes.Reason
				res.Checkpoint = buildCheckpoint(true, false)
				return res, nil

			default:
				if fErr := finalize(propRes.Outcome, false); fErr != nil {
					res.Status = RunPausedUnknown
					res.Detail = fmt.Sprintf("finalize rejected/failed step failed: %v", fErr)
					res.Checkpoint = buildCheckpoint(true, false)
					return res, fErr
				}
				res.Status = RunPausedRejected
				res.Detail = propRes.Reason
				res.Checkpoint = buildCheckpoint(false, false)
				return res, nil
			}
		}
	}

	res.Status = RunPausedMaxSteps
	res.Detail = fmt.Sprintf("reached max step limit (%d)", e.cfg.MaxSteps)
	res.Checkpoint = buildCheckpoint(false, true)
	return res, nil
}

func (e *Engine) runMicroCommandFastPath(
	ctx context.Context,
	taskID string,
	startEpoch uint64,
	seq int,
	microAct domain.Action,
	doneSummary string,
	res *RunResult,
	nextSeq *int,
	buildCheckpoint func(ambiguous bool, safe bool) CheckpointState,
) (RunResult, error) {
	if err := ctx.Err(); err != nil {
		res.Status = RunStoppedEpoch
		res.Detail = err.Error()
		res.Checkpoint = buildCheckpoint(false, true)
		return *res, err
	}
	if !e.epochValid(startEpoch) {
		res.Status = RunStoppedEpoch
		res.Detail = "execution epoch revoked before micro-command observation"
		res.Checkpoint = buildCheckpoint(false, true)
		return *res, nil
	}

	tObs := time.Now()
	obs, err := e.captureSafeObservation(ctx, startEpoch)
	if e.cfg.Clocks != nil {
		e.cfg.Clocks.Record(telemetry.ClockObs, time.Since(tObs))
	}
	if err != nil {
		res.Status = RunPausedPrivacy
		res.Detail = err.Error()
		res.Checkpoint = buildCheckpoint(false, true)
		return *res, err
	}
	if obs.ObservationID == "" {
		obs.ObservationID = fmt.Sprintf("%s-obs-%03d", taskID, seq)
	}

	act := microAct
	if act.TargetWindowID == "" && act.Kind != domain.ActionOpenURL && act.Kind != domain.ActionOpenApp {
		act.TargetWindowID = obs.ActiveWindow.WindowID
	}
	if act.Summary == "" {
		act.Summary = doneSummary
	}

	actionID := fmt.Sprintf("%s-s%03d", taskID, seq)
	if e.cfg.Steps != nil {
		if err := e.cfg.Steps.RecordPendingStep(ctx, PendingStepIntent{
			TaskID:     taskID,
			Seq:        seq,
			ActionID:   actionID,
			Epoch:      startEpoch,
			ActionKind: string(act.Kind),
			Summary:    act.Summary,
		}); err != nil {
			res.Status = RunPausedUnknown
			res.Detail = fmt.Sprintf("persist pending micro-command failed (aborted before dispatch): %v", err)
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, err
		}
	}

	if !e.epochValid(startEpoch) {
		res.Status = RunStoppedEpoch
		res.Detail = "execution epoch revoked before micro-command proposal"
		res.Checkpoint = buildCheckpoint(false, true)
		return *res, nil
	}

	e.emitProgress("executing", seq, act.Summary)
	t0 := time.Now()
	prop := domain.ActionProposal{
		ActionID:      actionID,
		SessionID:     e.cfg.SessionID,
		Epoch:         startEpoch,
		PrincipalID:   e.cfg.PrincipalID,
		PrincipalRole: e.cfg.PrincipalRole,
		ObservationID: obs.ObservationID,
		Action:        act,
	}
	propRes, propErr := e.cfg.Proposer.Propose(ctx, prop)
	dispDur := time.Since(t0)
	if e.cfg.Clocks != nil {
		e.cfg.Clocks.Record(telemetry.ClockDisp, dispDur)
	}
	latencyMS := float64(dispDur.Microseconds()) / 1000.0
	res.StepsRun++

	finalize := func(outcome domain.Outcome, verified bool) error {
		res.Transcript = append(res.Transcript, StepTranscript{
			Seq:        seq,
			ActionID:   actionID,
			ActionKind: string(act.Kind),
			Summary:    act.Summary,
			Outcome:    outcomeLabel(outcome),
			Verified:   verified,
		})
		if e.cfg.Steps != nil {
			return e.cfg.Steps.FinalizeStep(ctx, taskID, actionID, outcome, verified, latencyMS)
		}
		return nil
	}

	if propErr != nil {
		outcome := propRes.Outcome
		if outcome == domain.OutcomeNotStarted {
			outcome = domain.OutcomeUnknown
		}
		_ = finalize(outcome, false)
		if outcome == domain.OutcomeRejected {
			res.Status = RunPausedRejected
			res.Checkpoint = buildCheckpoint(false, false)
		} else {
			res.Status = RunPausedUnknown
			res.Checkpoint = buildCheckpoint(true, false)
		}
		res.Detail = propErr.Error()
		return *res, propErr
	}

	if propRes.ApprovalRequired {
		if e.cfg.WaitApproval == nil {
			if fErr := finalize(domain.OutcomeNotStarted, false); fErr != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("finalize approval pause failed: %v", fErr)
				res.Checkpoint = buildCheckpoint(true, false)
				return *res, fErr
			}
			res.Status = RunPausedApproval
			res.ChallengeID = propRes.ChallengeID
			res.Detail = propRes.Reason
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, nil
		}

		e.emitProgress("awaiting_approval", seq, propRes.Reason)
		waited, wErr := e.cfg.WaitApproval(ctx, prop.ActionID, startEpoch)
		latencyMS = float64(time.Since(t0).Microseconds()) / 1000.0
		if wErr != nil {
			_ = finalize(domain.OutcomeUnknown, false)
			res.Status = RunPausedUnknown
			res.ChallengeID = propRes.ChallengeID
			res.Detail = wErr.Error()
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, wErr
		}
		if waited.ActionID != "" && waited.ActionID != prop.ActionID {
			_ = finalize(domain.OutcomeUnknown, false)
			res.Status = RunPausedUnknown
			res.ChallengeID = propRes.ChallengeID
			res.Detail = "approval wait returned mismatched action ID"
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, nil
		}
		if waited.Epoch != 0 && waited.Epoch != startEpoch {
			_ = finalize(domain.OutcomeUnknown, false)
			res.Status = RunPausedUnknown
			res.ChallengeID = propRes.ChallengeID
			res.Detail = fmt.Sprintf("execution epoch changed during approval wait (%d -> %d)", startEpoch, waited.Epoch)
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, nil
		}
		if waited.Outcome == domain.OutcomeNotStarted {
			_ = finalize(domain.OutcomeUnknown, false)
			res.Status = RunPausedUnknown
			res.ChallengeID = propRes.ChallengeID
			res.Detail = "approval wait ended without a terminal broker outcome"
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, nil
		}
		propRes.Outcome = waited.Outcome
		propRes.Reason = waited.Reason
		propRes.ApprovalRequired = false
	}

	if !e.epochValid(startEpoch) {
		_ = finalize(propRes.Outcome, false)
		res.Status = RunStoppedEpoch
		res.Detail = "execution epoch revoked after micro-command proposal/approval"
		res.Checkpoint = buildCheckpoint(true, false)
		return *res, nil
	}

	switch propRes.Outcome {
	case domain.OutcomeVerified:
		if fErr := finalize(domain.OutcomeVerified, true); fErr != nil {
			res.Status = RunPausedUnknown
			res.Detail = fmt.Sprintf("finalize verified micro-command failed: %v", fErr)
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, fErr
		}
		*nextSeq = seq + 1
		res.Status = RunCompleted
		res.Summary = doneSummary
		res.Checkpoint = buildCheckpoint(false, true)
		return *res, nil

	case domain.OutcomeSubmitted:
		verified := false
		if e.cfg.PostVerifier != nil {
			if act.Kind == domain.ActionScroll {
				if err := sleepCtx(ctx, e.cfg.PostScrollSettleDelay); err != nil {
					_ = finalize(domain.OutcomeSubmitted, false)
					res.Status = RunStoppedEpoch
					res.Detail = err.Error()
					res.Checkpoint = buildCheckpoint(true, false)
					return *res, err
				}
			}
			if !e.epochValid(startEpoch) {
				_ = finalize(domain.OutcomeSubmitted, false)
				res.Status = RunStoppedEpoch
				res.Detail = "execution epoch revoked before micro-command post-verification"
				res.Checkpoint = buildCheckpoint(true, false)
				return *res, nil
			}
			after, capErr := e.captureSafeObservation(ctx, startEpoch)
			if capErr != nil {
				_ = finalize(domain.OutcomeSubmitted, false)
				res.Status = RunPausedUnverified
				res.Detail = fmt.Sprintf("post-action observation failed: %v", capErr)
				res.Checkpoint = buildCheckpoint(true, false)
				return *res, nil
			}
			ok, detail := e.cfg.PostVerifier(ctx, obs, after, act)
			if fErr := finalize(domain.OutcomeSubmitted, ok); fErr != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("finalize submitted micro-command failed: %v", fErr)
				res.Checkpoint = buildCheckpoint(true, false)
				return *res, fErr
			}
			if !ok {
				res.Status = RunPausedUnverified
				res.Detail = detail
				if res.Detail == "" {
					res.Detail = "postcondition verification did not confirm submitted micro-command; paused"
				}
				res.Checkpoint = buildCheckpoint(true, false)
				return *res, nil
			}
			verified = true
		} else {
			if fErr := finalize(domain.OutcomeSubmitted, false); fErr != nil {
				res.Status = RunPausedUnknown
				res.Detail = fmt.Sprintf("finalize submitted micro-command failed: %v", fErr)
				res.Checkpoint = buildCheckpoint(true, false)
				return *res, fErr
			}
		}
		*nextSeq = seq + 1
		res.Status = RunCompleted
		res.Summary = doneSummary
		res.Checkpoint = buildCheckpoint(!verified, verified)
		return *res, nil

	case domain.OutcomeUnknown:
		_ = finalize(domain.OutcomeUnknown, false)
		res.Status = RunPausedUnknown
		res.Detail = propRes.Reason
		res.Checkpoint = buildCheckpoint(true, false)
		return *res, nil

	default:
		if fErr := finalize(propRes.Outcome, false); fErr != nil {
			res.Status = RunPausedUnknown
			res.Detail = fmt.Sprintf("finalize rejected/failed micro-command failed: %v", fErr)
			res.Checkpoint = buildCheckpoint(true, false)
			return *res, fErr
		}
		res.Status = RunPausedRejected
		res.Detail = propRes.Reason
		res.Checkpoint = buildCheckpoint(false, false)
		return *res, nil
	}
}

type screenPerceptualDigest struct {
	isGrid  bool
	buckets [64]uint8
	rawHash string
}

func computeInteriorPerceptualDigest(jpegBytes []byte) screenPerceptualDigest {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil || img == nil || img.Bounds().Empty() {
		sum := sha256.Sum256(jpegBytes)
		return screenPerceptualDigest{rawHash: hex.EncodeToString(sum[:])}
	}
	b := img.Bounds()
	// Exclude outer 8% margin (system clock, battery, menu bar, cursor shadow).
	mx := int(float64(b.Dx()) * 0.08)
	my := int(float64(b.Dy()) * 0.08)
	inner := image.Rect(b.Min.X+mx, b.Min.Y+my, b.Max.X-mx, b.Max.Y-my)
	if inner.Empty() {
		inner = b
	}
	var out screenPerceptualDigest
	out.isGrid = true
	const cols, rows = 8, 8
	cellW := max(inner.Dx()/cols, 1)
	cellH := max(inner.Dy()/rows, 1)
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			x0 := inner.Min.X + c*cellW
			y0 := inner.Min.Y + r*cellH
			x1 := x0 + cellW
			y1 := y0 + cellH
			if c == cols-1 {
				x1 = inner.Max.X
			}
			if r == rows-1 {
				y1 = inner.Max.Y
			}
			var sum uint64
			var count uint64
			stepX := max((x1-x0)/8, 1)
			stepY := max((y1-y0)/8, 1)
			for y := y0; y < y1; y += stepY {
				for x := x0; x < x1; x += stepX {
					cr, cg, cb, _ := img.At(x, y).RGBA()
					luma := ((uint64(cr>>8)*77 + uint64(cg>>8)*150 + uint64(cb>>8)*29) >> 8)
					sum += luma
					count++
				}
			}
			if count > 0 {
				out.buckets[r*cols+c] = uint8(sum / count)
			}
		}
	}
	return out
}

func (d screenPerceptualDigest) unchangedFrom(other screenPerceptualDigest) bool {
	if d.isGrid && other.isGrid {
		maxDiff := 0
		for i := range d.buckets {
			diff := int(d.buckets[i]) - int(other.buckets[i])
			if diff < 0 {
				diff = -diff
			}
			if diff > maxDiff {
				maxDiff = diff
			}
		}
		return maxDiff < unchangedBucketDeltaThreshold
	}
	return d.rawHash != "" && d.rawHash == other.rawHash
}

func outcomeLabel(o domain.Outcome) string {
	switch o {
	case domain.OutcomeNotStarted:
		return "not_started"
	case domain.OutcomeSubmitted:
		return "submitted"
	case domain.OutcomeVerified:
		return "verified"
	case domain.OutcomeRejected:
		return "rejected"
	case domain.OutcomeFailed:
		return "failed"
	case domain.OutcomeUnknown:
		return "unknown"
	default:
		return "unknown"
	}
}

// mapActionCropToFull maps pointer/drag/scroll coordinates returned in zoomed inspect crop space
// deterministically back to full-frame pixel space before grounding, risk evaluation, or proposal.
func mapActionCropToFull(act *domain.Action, zt grounding.ZoomTransform) error {
	if act == nil {
		return nil
	}
	switch act.Kind {
	case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick, domain.ActionMove:
		pt, err := zt.MapCropToFull(act.TargetPoint)
		if err != nil {
			return err
		}
		act.TargetPoint = pt
	case domain.ActionDrag:
		p0, err := zt.MapCropToFull(act.TargetPoint)
		if err != nil {
			return err
		}
		p1, err := zt.MapCropToFull(act.EndPoint)
		if err != nil {
			return err
		}
		act.TargetPoint = p0
		act.EndPoint = p1
	case domain.ActionScroll:
		if !act.CoordinateLess && (act.TargetPoint.X != 0 || act.TargetPoint.Y != 0) {
			pt, err := zt.MapCropToFull(act.TargetPoint)
			if err != nil {
				return err
			}
			act.TargetPoint = pt
		}
	}
	return nil
}

// sensitiveRectsInFramePx converts OverlayLocal/DIP SensitiveRects into EncodedJPEG pixel space so
// fail-closed inspect privacy checks remain exact across HiDPI/Retina displays (Pi Shard B P1-2).
// When SensitiveRects are present on a multi-tile frame whose per-tile ownership is ambiguous,
// fails closed with grounding.ErrInspectSensitiveROI rather than silently degrading to 1x.
func sensitiveRectsInFramePx(obs domain.ObservationSnapshot) ([]domain.Rect, error) {
	if len(obs.SensitiveRects) == 0 {
		return nil, nil
	}
	if len(obs.Layout.Tiles) > 1 {
		return nil, grounding.ErrInspectSensitiveROI
	}
	var sx, sy, offX, offY float64 = 1.0, 1.0, 0.0, 0.0
	if len(obs.Layout.Tiles) == 1 {
		tile := obs.Layout.Tiles[0]
		contentRect := tile.ContentTileRect()
		if !contentRect.Valid() {
			contentRect = tile.TileRect
		}
		if contentRect.Valid() && tile.LogicalBounds.Valid() {
			sx = contentRect.Width / tile.LogicalBounds.Width
			sy = contentRect.Height / tile.LogicalBounds.Height
			offX = contentRect.X
			offY = contentRect.Y
		} else if obs.Layout.EncodedSize.Valid() && tile.LogicalBounds.Valid() {
			sx = obs.Layout.EncodedSize.Width / tile.LogicalBounds.Width
			sy = obs.Layout.EncodedSize.Height / tile.LogicalBounds.Height
		}
	}
	out := make([]domain.Rect, 0, len(obs.SensitiveRects)*2)
	for _, r := range obs.SensitiveRects {
		if !r.Valid() {
			continue
		}
		if sx != 1.0 || sy != 1.0 || offX != 0 || offY != 0 {
			out = append(out, domain.Rect{
				X:      offX + r.X*sx,
				Y:      offY + r.Y*sy,
				Width:  r.Width * sx,
				Height: r.Height * sy,
			})
		}
		// Include raw rect as well for callers supplying frame-pixel coordinates directly.
		out = append(out, r)
	}
	return out, nil
}

func actionBucketKey(act domain.Action) string {
	return fmt.Sprintf("%s:%.0f,%.0f:%s:%s",
		act.Kind,
		math.Round(act.TargetPoint.X/24.0),
		math.Round(act.TargetPoint.Y/24.0),
		strings.TrimSpace(act.Text),
		strings.Join(act.Keys, "+"),
	)
}

const maxBatchAXDriftPx = 20.0

func isNavigationActionKind(kind domain.ActionKind) bool {
	return kind == domain.ActionOpenURL || kind == domain.ActionOpenApp || kind == domain.ActionFocusWindow
}

func findFreshMatchingAXElement(fresh []grounding.Element, orig grounding.Element, maxDriftPx float64) (grounding.Element, bool) {
	origC := orig.Center()
	var best grounding.Element
	bestDist := math.Inf(1)
	found := false
	for _, cand := range fresh {
		if !cand.Enabled || cand.Sensitive || !cand.Bounds.Valid() {
			continue
		}
		if cand.Role != orig.Role || cand.Name != orig.Name {
			continue
		}
		if orig.ID != "" && cand.ID != "" && cand.ID != orig.ID {
			continue
		}
		cc := cand.Center()
		dist := math.Hypot(cc.X-origC.X, cc.Y-origC.Y)
		if dist <= maxDriftPx && dist < bestDist {
			best = cand
			bestDist = dist
			found = true
		}
	}
	return best, found
}

func shouldSettleBetweenSubActions(prev, next domain.ActionKind) bool {
	if next == domain.ActionText || next == domain.ActionPress || next == domain.ActionHotkey {
		switch prev {
		case domain.ActionClick, domain.ActionDoubleClick, domain.ActionRightClick,
			domain.ActionHotkey, domain.ActionFocusWindow, domain.ActionOpenApp, domain.ActionOpenURL:
			return true
		}
	}
	return prev == domain.ActionFocusWindow || prev == domain.ActionOpenApp || prev == domain.ActionOpenURL
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func isInteractiveAXRole(role string) bool {
	r := strings.ToLower(strings.TrimSpace(role))
	for _, tok := range []string{
		"button", "link", "hyperlink", "textfield", "textarea", "searchfield",
		"combobox", "tab", "menuitem", "checkbox", "radio", "switch", "slider", "edit",
	} {
		if strings.Contains(r, tok) {
			return true
		}
	}
	return false
}

func rectsIntersect(a, b domain.Rect) bool {
	return a.X < b.X+b.Width && a.X+a.Width > b.X &&
		a.Y < b.Y+b.Height && a.Y+a.Height > b.Y
}

func filterAndCapAXElements(raw []grounding.Element, windowBounds domain.Rect, limit int) []grounding.Element {
	if limit <= 0 || len(raw) == 0 {
		return nil
	}
	type rankedElem struct {
		el    grounding.Element
		score int
	}
	ranked := make([]rankedElem, 0, min(len(raw), limit*2))
	for _, el := range raw {
		if el.Sensitive || !el.Enabled || !el.Bounds.Valid() {
			continue
		}
		if strings.TrimSpace(el.Role) == "" && strings.TrimSpace(el.Name) == "" {
			continue
		}
		if windowBounds.Valid() && !rectsIntersect(el.Bounds, windowBounds) {
			continue
		}
		score := 0
		if el.Focused {
			score += 100
		}
		if isInteractiveAXRole(el.Role) {
			score += 10
		}
		if strings.TrimSpace(el.Name) != "" {
			score += 2
		}
		ranked = append(ranked, rankedElem{el: el, score: score})
	}
	slices.SortStableFunc(ranked, func(a, b rankedElem) int {
		return b.score - a.score
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	out := make([]grounding.Element, len(ranked))
	for i, r := range ranked {
		out[i] = r.el
	}
	return out
}

// waitForNavigationSettle waits for a newly opened URL or application (e.g. cold-launching Safari)
// to finish coming to the foreground and rendering before Step 2 takes its planning observation.
// Fast synthetic unit tests (InterStepSettleDelay < 20ms) perform a single immediate capture so
// deterministic slice-backed mock observers remain 1-to-1.
func (e *Engine) waitForNavigationSettle(ctx context.Context, startEpoch uint64, before domain.ObservationSnapshot) (domain.ObservationSnapshot, error) {
	if e.cfg.InterStepSettleDelay < 20*time.Millisecond {
		return e.captureSafeObservation(ctx, startEpoch)
	}
	const (
		pollInterval   = 220 * time.Millisecond
		maxWait        = 2400 * time.Millisecond
		postSwitchWait = 380 * time.Millisecond
	)
	deadline := time.Now().Add(maxWait)
	var last domain.ObservationSnapshot
	var haveLast bool
	for {
		if err := sleepCtx(ctx, pollInterval); err != nil {
			return domain.ObservationSnapshot{}, err
		}
		cand, err := e.captureSafeObservation(ctx, startEpoch)
		if err != nil {
			return domain.ObservationSnapshot{}, err
		}
		last = cand
		haveLast = true
		changed := cand.ActiveWindow.PID != before.ActiveWindow.PID ||
			cand.ActiveWindow.WindowID != before.ActiveWindow.WindowID ||
			cand.ActiveWindow.Title != before.ActiveWindow.Title
		if changed {
			if err := sleepCtx(ctx, postSwitchWait); err != nil {
				return domain.ObservationSnapshot{}, err
			}
			return e.captureSafeObservation(ctx, startEpoch)
		}
		if time.Now().After(deadline) {
			break
		}
	}
	if haveLast {
		return last, nil
	}
	return e.captureSafeObservation(ctx, startEpoch)
}
