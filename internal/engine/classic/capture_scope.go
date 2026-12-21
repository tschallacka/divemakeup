package classic

import (
	"fmt"
	"math"
	"runtime"
	"strings"

	"github.com/web-casa/divemakeup/internal/decision/grounding"
	"github.com/web-casa/divemakeup/internal/domain"
	"github.com/web-casa/divemakeup/internal/ports"
)

// Capture scopes a planner may ask for with "capture" when Config.CaptureScopes is on. The scope
// chosen in one step applies to the screenshot of the next step and stays until changed.
// None of them can widen sharing beyond what the user authorized in Settings.
const (
	// CaptureWindow crops the frame to the focused window (the default).
	CaptureWindow = "window"
	// CaptureScreen sends the whole display that holds the focused window.
	CaptureScreen = "screen"
	// CaptureAllScreens sends every display the user shared, composed into one image.
	CaptureAllScreens = "all_screens"

	// windowCropMarginPx keeps menus and tooltips that hang just outside the window visible.
	windowCropMarginPx = 16
	// windowCropMaxShare skips cropping when the window already fills nearly the whole frame.
	windowCropMaxShare = 0.9
)

// NormalizeCaptureScope returns the canonical scope for s, or "" when s names none.
func NormalizeCaptureScope(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "window", "focused_window", "active_window":
		return CaptureWindow
	case "screen", "display", "active_screen":
		return CaptureScreen
	case "all_screens", "all", "all_displays", "screens":
		return CaptureAllScreens
	default:
		return ""
	}
}

// captureRequestForScope builds the observer request for scope within the user's share settings.
// fallback is the plain request to retry with when the scoped one names no authorized display.
func (e *Engine) captureRequestForScope(epoch uint64, scope string) (req, fallback ports.CaptureRequest, note string) {
	base := ports.CaptureRequest{
		SessionID:            e.cfg.SessionID,
		Epoch:                epoch,
		ShareMode:            e.cfg.ShareMode,
		AuthorizedDisplayIDs: e.cfg.AuthorizedDisplayIDs,
	}
	if !e.cfg.CaptureScopes {
		return base, base, ""
	}
	multi := len(e.cfg.AuthorizedDisplayIDs) >= 2
	switch scope {
	case CaptureAllScreens:
		if e.cfg.ShareMode == domain.ShareExplicitDisplays || (e.cfg.ShareMode == domain.ShareFollowActive && multi) {
			all := base
			all.ShareMode = domain.ShareExplicitDisplays
			return all, base, "all_screens (every display shared in Settings, side by side)"
		}
		return base, base, "screen (all_screens is unavailable: only one display is shared in Settings)"
	default:
		if e.cfg.ShareMode == domain.ShareExplicitDisplays && multi {
			// Only the shared display that holds the focused window; the ID list still bounds it.
			one := base
			one.ShareMode = domain.ShareFollowActive
			return one, base, ""
		}
		return base, base, ""
	}
}

// windowCropRect returns the focused window's rectangle in encoded frame pixels, with a margin,
// or ok=false when there is no real window, it is off the shared displays, or it fills the frame.
func windowCropRect(obs domain.ObservationSnapshot) (domain.Rect, bool) {
	w := obs.ActiveWindow
	switch w.WindowID {
	case "", "desktop", "off-display":
		return domain.Rect{}, false
	}
	if !w.Bounds.Valid() || len(obs.Layout.Tiles) == 0 || !obs.Layout.EncodedSize.Valid() {
		return domain.Rect{}, false
	}
	physical := domain.DesktopUsesPhysicalCoords(runtime.GOOS)
	center := domain.Point{X: w.Bounds.X + w.Bounds.Width/2, Y: w.Bounds.Y + w.Bounds.Height/2}
	var tile *domain.DisplayTransform
	for i := range obs.Layout.Tiles {
		if obs.Layout.Tiles[i].ContainsDesktopPoint(center, physical) {
			tile = &obs.Layout.Tiles[i]
			break
		}
	}
	if tile == nil {
		return domain.Rect{}, false
	}
	// Clip the window to its display so both corners map inside the tile.
	db := tile.LogicalBounds
	if physical && tile.PhysicalBounds.Valid() {
		db = tile.PhysicalBounds
	}
	x1 := math.Max(w.Bounds.X, db.X)
	y1 := math.Max(w.Bounds.Y, db.Y)
	// Stay a hair inside the half-open display bounds.
	x2 := math.Min(w.Bounds.X+w.Bounds.Width, db.X+db.Width) - 0.01
	y2 := math.Min(w.Bounds.Y+w.Bounds.Height, db.Y+db.Height) - 0.01
	if x2 <= x1 || y2 <= y1 {
		return domain.Rect{}, false
	}
	p1, err1 := obs.Layout.MapDesktopPointToModel(tile.DisplayID, domain.Point{X: x1, Y: y1}, physical)
	p2, err2 := obs.Layout.MapDesktopPointToModel(tile.DisplayID, domain.Point{X: x2, Y: y2}, physical)
	if err1 != nil || err2 != nil {
		return domain.Rect{}, false
	}
	// Rotated displays can swap the corners.
	ew, eh := obs.Layout.EncodedSize.Width, obs.Layout.EncodedSize.Height
	left := math.Max(0, math.Min(p1.X, p2.X)-windowCropMarginPx)
	top := math.Max(0, math.Min(p1.Y, p2.Y)-windowCropMarginPx)
	right := math.Min(ew, math.Max(p1.X, p2.X)+windowCropMarginPx)
	bottom := math.Min(eh, math.Max(p1.Y, p2.Y)+windowCropMarginPx)
	r := domain.Rect{X: left, Y: top, Width: right - left, Height: bottom - top}
	if !r.Valid() || r.Width*r.Height >= windowCropMaxShare*ew*eh {
		return domain.Rect{}, false
	}
	return r, true
}

// cropToFocusedWindow crops obs's frame to the focused window. The frame was already privacy
// filtered (sensitive regions masked), and the crop only shows a subset of it, so no further
// sensitive-region check is needed here, unlike an upscaling inspect zoom.
func cropToFocusedWindow(obs domain.ObservationSnapshot) ([]byte, *grounding.ZoomTransform, string, bool) {
	if len(obs.EncodedJPEG) == 0 {
		return nil, nil, "", false
	}
	rect, ok := windowCropRect(obs)
	if !ok {
		return nil, nil, "", false
	}
	crop, zt, err := grounding.CropAndZoomJPEG(obs.EncodedJPEG, rect, nil, 1.0)
	if err != nil {
		return nil, nil, "", false
	}
	note := fmt.Sprintf("window (only the focused window %q plus a small margin, %dx%d px)",
		sanitizePlannerText(obs.ActiveWindow.Title), zt.OutputWidth, zt.OutputHeight)
	return crop, &zt, note, true
}

// mapRectCropToFull maps a rectangle given in a scope crop's pixels back to full-frame pixels,
// clipping it to the crop first. An unusable result is returned as-is for the caller's own
// validation (CropAndZoomJPEG rejects invalid or too-small ROIs).
func mapRectCropToFull(r domain.Rect, zt grounding.ZoomTransform) domain.Rect {
	clip := func(v, hi float64) float64 { return math.Max(0, math.Min(v, hi)) }
	ow, oh := float64(zt.OutputWidth), float64(zt.OutputHeight)
	p1, err1 := zt.MapCropToFull(domain.Point{X: clip(r.X, ow), Y: clip(r.Y, oh)})
	p2, err2 := zt.MapCropToFull(domain.Point{X: clip(r.X+r.Width, ow), Y: clip(r.Y+r.Height, oh)})
	if err1 != nil || err2 != nil {
		return domain.Rect{}
	}
	return domain.Rect{X: p1.X, Y: p1.Y, Width: p2.X - p1.X, Height: p2.Y - p1.Y}
}

// CaptureScopeInstructions is appended to the system prompt of planners run with Config.CaptureScopes on.
const CaptureScopeInstructions = `Screenshot scope: by default you see only the focused window (cropped). Set "capture" to "window", "screen" (the whole display with the focused window) or "all_screens" (every display the user shared) to choose what the NEXT screenshot shows; it stays until you change it. Ask for "screen" or "all_screens" only when you need something outside the window, such as the menu bar, the Dock or taskbar, another window, a dialog, or a notification, and go back to "window" afterwards. To only change the view, return {"done":false,"summary":"...","capture":"screen"} with no action. Coordinates always refer to the screenshot you were given.`
