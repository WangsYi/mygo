//go:build windows && (amd64 || arm64)

package text

import "testing"

func TestDWriteSmoothingModesAndRDP(t *testing.T) {
	origRemote := remoteSessionFn
	defer func() { remoteSessionFn = origRemote }()

	e, err := newDWrite()
	if err != nil {
		t.Fatalf("newDWrite: %v", err)
	}
	defer e.close()

	fYaHei := e.font(Style{Family: "Microsoft YaHei UI", Size: 13})
	fSegoe := e.font(Style{Family: "Segoe UI", Size: 13})
	if fYaHei == nil || fSegoe == nil {
		t.Skip("Microsoft YaHei UI or Segoe UI unavailable")
	}

	assertSmooth2D := func(label string, f *Font, subpixel bool) {
		t.Helper()
		mode, gridFit := e.mode(f, 1.0)
		if mode != renderingModeNaturalSymmetric && mode != renderingModeDownsampled {
			t.Fatalf("%s: mode = %d, want NaturalSymmetric(%d) or Downsampled(%d)", label, mode, renderingModeNaturalSymmetric, renderingModeDownsampled)
		}
		if mode == renderingModeNaturalSymmetric && gridFit != gridFitModeDefault {
			t.Fatalf("%s: gridFit = %d, want Default(%d)", label, gridFit, gridFitModeDefault)
		}
		if n, _ := e.positions(f, 1.0, subpixel); n < 4 && mode != renderingModeDownsampled {
			t.Fatalf("%s: positions = %d, want >= 4", label, n)
		}
	}

	// auto (local)
	t.Setenv("MYGO_TEXT_SMOOTHING", "auto")
	remoteSessionFn = func() bool { return false }
	_, _ = e.textParams()
	assertSmooth2D("auto-local yahei", fYaHei, e.clearType)
	assertSmooth2D("auto-local segoe", fSegoe, e.clearType)

	// auto (RDP): never aliased, grayscale 2D AA (no 3x1 ClearType fringes).
	vBefore := e.settingsVersion()
	remoteSessionFn = func() bool { return true }
	_, sub := e.textParams()
	if sub {
		t.Fatalf("auto-rdp: expected subpixel=false")
	}
	if e.aliased {
		t.Fatalf("auto-rdp: expected aliased=false")
	}
	if e.settingsVersion() <= vBefore {
		t.Fatalf("auto-rdp: expected settingsVersion bump")
	}
	assertSmooth2D("auto-rdp yahei", fYaHei, false)
	assertSmooth2D("auto-rdp segoe", fSegoe, false)

	// Render a sample Chinese glyph in auto-rdp and confirm intermediate alpha coverage (real AA).
	lines := e.shape([]rune("斜体设置"), Style{Family: "Microsoft YaHei UI", Size: 13}, nil, 0, false, false)
	if len(lines) == 0 || len(lines[0].runs) == 0 || len(lines[0].runs[0].glyphs) == 0 {
		t.Fatalf("failed to shape sample CJK text")
	}
	g := lines[0].runs[0].glyphs[0]
	bm := e.glyph(g.Font, g.ID, 1.0, 0, 0, false)
	if bm.subpixel || bm.w <= 0 || bm.h <= 0 {
		t.Fatalf("auto-rdp glyph unexpected bitmap: subpixel=%v size=%dx%d", bm.subpixel, bm.w, bm.h)
	}
	hasIntermediate := false
	for _, a := range bm.pix {
		if a > 0 && a < 255 {
			hasIntermediate = true
			break
		}
	}
	if !hasIntermediate {
		t.Fatalf("auto-rdp glyph has no intermediate alpha values (looks 1-bit aliased)")
	}

	// grayscale (local): disables ClearType even when not in RDP.
	t.Setenv("MYGO_TEXT_SMOOTHING", "grayscale")
	remoteSessionFn = func() bool { return false }
	_, sub = e.textParams()
	if sub || e.aliased {
		t.Fatalf("grayscale: got subpixel=%v aliased=%v, want false/false", sub, e.aliased)
	}
	assertSmooth2D("grayscale yahei", fYaHei, false)

	// cleartype (even under RDP if user forces it).
	t.Setenv("MYGO_TEXT_SMOOTHING", "cleartype")
	remoteSessionFn = func() bool { return true }
	_, _ = e.textParams()
	if e.aliased {
		t.Fatalf("cleartype: expected aliased=false")
	}
	assertSmooth2D("cleartype segoe", fSegoe, e.clearType)

	// system mode keeps e.smoothingMode == "system".
	t.Setenv("MYGO_TEXT_SMOOTHING", "system")
	_, _ = e.textParams()
	if e.smoothingMode != "system" {
		t.Fatalf("system: smoothingMode = %q, want system", e.smoothingMode)
	}
}

func TestSystemTextParamsInvalidatesCacheOnSmoothingChange(t *testing.T) {
	origRemote := remoteSessionFn
	defer func() { remoteSessionFn = origRemote }()

	s := New()
	defer s.CloseEngine()
	t.Setenv("MYGO_TEXT_SMOOTHING", "auto")
	remoteSessionFn = func() bool { return false }
	_ = s.TextParams()

	s.mu.Lock()
	f := s.font(Style{Family: "Segoe UI", Size: 13})
	if f == nil {
		s.mu.Unlock()
		t.Skip("Segoe UI unavailable")
	}
	s.glyphs[glyphKey{font: f, id: 1, scale: 256}] = &atlasEntry{}
	s.places[placeKey{font: f, scale: 256}] = placement{n: 4, round: true}
	s.mu.Unlock()

	t.Setenv("MYGO_TEXT_SMOOTHING", "grayscale")
	_ = s.TextParams()

	s.mu.Lock()
	gLen, pLen := len(s.glyphs), len(s.places)
	s.mu.Unlock()
	if gLen != 0 || pLen != 0 {
		t.Fatalf("expected caches cleared on MYGO_TEXT_SMOOTHING change, got glyphs=%d places=%d", gLen, pLen)
	}
}
