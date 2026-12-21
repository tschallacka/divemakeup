package classic

import (
	"bytes"
	"context"
	"image"
	"strings"
	"sync"
	"testing"

	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

// scopeObs is an 800x600 single-display frame with an editor window at (100,100) 300x200.
func scopeObs(t *testing.T) domain.ObservationSnapshot {
	t.Helper()
	display := domain.Rect{X: 0, Y: 0, Width: 800, Height: 600}
	return domain.ObservationSnapshot{
		ObservationID: "obs-scope",
		EncodedJPEG:   makeClassicTestJPEG(t, 800, 600),
		ActiveWindow: domain.WindowIdentity{
			WindowID:  "win-editor",
			PID:       42,
			AppID:     "com.example.editor",
			Title:     "Notes",
			Integrity: domain.IntegrityMedium,
			Bounds:    domain.Rect{X: 100, Y: 100, Width: 300, Height: 200},
		},
		Layout: domain.CompositionLayout{
			EncodedSize: domain.Size{Width: 800, Height: 600},
			Tiles: []domain.DisplayTransform{{
				DisplayID:       "d1",
				Authorized:      true,
				IsPrimaryActive: true,
				TileRect:        display,
				CropRect:        display,
				PhysicalBounds:  display,
				LogicalBounds:   display,
				ScaleFactor:     1,
			}},
		},
	}
}

type recordingObserver struct {
	mu   sync.Mutex
	snap domain.ObservationSnapshot
	reqs []ports.CaptureRequest
}

func (o *recordingObserver) Capture(_ context.Context, req ports.CaptureRequest) (domain.ObservationSnapshot, error) {
	o.mu.Lock()
	o.reqs = append(o.reqs, req)
	o.mu.Unlock()
	s := o.snap
	s.SessionID = req.SessionID
	s.Epoch = req.Epoch
	return s, nil
}
func (o *recordingObserver) ActiveWindow(context.Context, int) (domain.WindowIdentity, error) {
	return o.snap.ActiveWindow, nil
}
func (o *recordingObserver) Displays(context.Context) ([]domain.DisplayInfo, error) { return nil, nil }

func jpegSize(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("decode planner image: %v", err)
	}
	return cfg.Width, cfg.Height
}

func TestCaptureScopeWindowCropIsDefaultAndMapsClicksBack(t *testing.T) {
	prop := &countingProposer{}
	turn := 0
	var w, h int
	var note string
	eng, err := NewEngine(Config{
		SessionID:     "sess-scope",
		ShareMode:     domain.ShareFollowActive,
		MaxSteps:      4,
		CaptureScopes: true,
		Observer:      &recordingObserver{snap: scopeObs(t)},
		Proposer:      prop,
		Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				w, h = jpegSize(t, req.Observation.EncodedJPEG)
				note = req.CaptureNote
				// Centre of the crop.
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: float64(w) / 2, Y: float64(h) / 2}}}, nil
			}
			return PlanDecision{Done: true, Summary: "done"}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Run(context.Background(), "task-scope", "click the middle of the editor", 1); err != nil {
		t.Fatal(err)
	}
	// Window 100..400 x 100..300 plus a 16 px margin.
	if w != 332 || h != 232 {
		t.Fatalf("planner image = %dx%d, want the 332x232 window crop", w, h)
	}
	if !strings.HasPrefix(note, "window") || !strings.Contains(note, "Notes") {
		t.Fatalf("capture note = %q", note)
	}
	if prop.count != 1 {
		t.Fatalf("proposals = %d, want 1", prop.count)
	}
	if got := prop.last.Action.TargetPoint; got.X != 250 || got.Y != 200 {
		t.Fatalf("crop centre should map to the window centre (250,200), got %+v", got)
	}
}

func TestCaptureScopeOnlyStepSwitchesToScreenWithoutActing(t *testing.T) {
	prop := &countingProposer{}
	turn := 0
	var w2 int
	var note2 string
	eng, err := NewEngine(Config{
		SessionID:     "sess-scope-2",
		ShareMode:     domain.ShareFollowActive,
		MaxSteps:      4,
		CaptureScopes: true,
		Observer:      &recordingObserver{snap: scopeObs(t)},
		Proposer:      prop,
		Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			turn++
			switch turn {
			case 1:
				return PlanDecision{Summary: "need the menu bar", CaptureScope: CaptureScreen}, nil
			case 2:
				w2, _ = jpegSize(t, req.Observation.EncodedJPEG)
				note2 = req.CaptureNote
				// Full-frame coordinates pass through unchanged.
				return PlanDecision{Action: &domain.Action{Kind: domain.ActionClick, TargetPoint: domain.Point{X: 700, Y: 10}}}, nil
			default:
				return PlanDecision{Done: true}, nil
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := eng.Run(context.Background(), "task-scope-2", "use the menu bar", 1)
	if err != nil {
		t.Fatal(err)
	}
	if w2 != 800 || !strings.HasPrefix(note2, "screen") {
		t.Fatalf("after capture=screen want full 800px frame, got width %d note %q", w2, note2)
	}
	if res.Transcript[0].ActionKind != "capture" || res.StepsRun != 2 {
		t.Fatalf("view-only step should be recorded and counted: %+v", res.Transcript)
	}
	if prop.count != 1 || prop.last.Action.TargetPoint.X != 700 {
		t.Fatalf("screen-scope click should pass through unchanged, got %d proposals %+v", prop.count, prop.last.Action.TargetPoint)
	}
}

func TestCaptureScopeInspectROIOnCropMapsToFullFrame(t *testing.T) {
	turn := 0
	var cropX float64
	eng, err := NewEngine(Config{
		SessionID:     "sess-scope-3",
		ShareMode:     domain.ShareFollowActive,
		MaxSteps:      4,
		CaptureScopes: true,
		Observer:      &recordingObserver{snap: scopeObs(t)},
		Proposer:      &countingProposer{},
		Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
			turn++
			if turn == 1 {
				return PlanDecision{InspectROI: &domain.Rect{X: 0, Y: 0, Width: 100, Height: 80}}, nil
			}
			if req.InspectTransform != nil {
				cropX = req.InspectTransform.CropRect.X
			}
			if req.CaptureNote != "" {
				t.Errorf("inspect step should not carry a capture note, got %q", req.CaptureNote)
			}
			return PlanDecision{Done: true}, nil
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Run(context.Background(), "task-scope-3", "zoom", 1); err != nil {
		t.Fatal(err)
	}
	if cropX != 84 {
		t.Fatalf("inspect ROI at crop (0,0) should start at full-frame x=84, got %v", cropX)
	}
}

func TestCaptureScopeNeverWidensSharing(t *testing.T) {
	run := func(t *testing.T, mode domain.ShareMode, ids []string, scope string) (*recordingObserver, string) {
		t.Helper()
		obs := &recordingObserver{snap: scopeObs(t)}
		turn := 0
		var note string
		eng, err := NewEngine(Config{
			SessionID: "sess-scope-4", ShareMode: mode, AuthorizedDisplayIDs: ids,
			MaxSteps: 4, CaptureScopes: true, Observer: obs, Proposer: &countingProposer{},
			Planner: funcPlanner{fn: func(_ context.Context, req PlanRequest) (PlanDecision, error) {
				turn++
				if turn == 1 {
					return PlanDecision{CaptureScope: scope}, nil
				}
				note = req.CaptureNote
				return PlanDecision{Done: true}, nil
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := eng.Run(context.Background(), "task-scope-4", "look", 1); err != nil {
			t.Fatal(err)
		}
		return obs, note
	}

	// One shared display: all_screens is refused and the request stays as the user set it.
	obs, note := run(t, domain.ShareFollowActive, []string{"d1"}, CaptureAllScreens)
	if last := obs.reqs[len(obs.reqs)-1]; last.ShareMode != domain.ShareFollowActive || !strings.Contains(note, "unavailable") {
		t.Fatalf("single display all_screens: mode=%v note=%q", last.ShareMode, note)
	}
	// Two shared displays: window/screen narrow to the focused one, all_screens takes both.
	obs, _ = run(t, domain.ShareExplicitDisplays, []string{"d1", "d2"}, CaptureScreen)
	for _, r := range obs.reqs {
		if r.ShareMode != domain.ShareFollowActive || len(r.AuthorizedDisplayIDs) != 2 {
			t.Fatalf("screen scope on two shared displays should follow the active one within the list, got %+v", r)
		}
	}
	obs, note = run(t, domain.ShareExplicitDisplays, []string{"d1", "d2"}, CaptureAllScreens)
	if last := obs.reqs[len(obs.reqs)-1]; last.ShareMode != domain.ShareExplicitDisplays || !strings.HasPrefix(note, "all_screens") {
		t.Fatalf("all_screens on two shared displays: mode=%v note=%q", last.ShareMode, note)
	}
	// Pinned to one display: nothing can widen it.
	obs, _ = run(t, domain.SharePinnedDisplay, []string{"d1"}, CaptureAllScreens)
	for _, r := range obs.reqs {
		if r.ShareMode != domain.SharePinnedDisplay {
			t.Fatalf("pinned share widened to %v", r.ShareMode)
		}
	}
}
