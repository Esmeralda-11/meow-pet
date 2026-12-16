package main

import (
	"image"
	"math"
	"reflect"
	"testing"
	"time"
)

func cloneCatActorForPurityCheck(src *CatActor) CatActor {
	cp := *src
	if src.holdSamples != nil {
		cp.holdSamples = append([]holdSample(nil), src.holdSamples...)
	}
	if src.Particles != nil {
		cp.Particles = append([]PetParticle(nil), src.Particles...)
	}
	return cp
}

func makeFullCapTestAtlas(id string) *SpriteAtlas {
	cell, _ := makeTestCatCellPNG(48, 144)
	alt, _ := makeTestCatCellPNG(36, 152)
	poses := map[string]*image.NRGBA{
		"idle_open": cell, "idle_blink": alt,
		"walk_right_0": cell, "walk_right_1": alt, "walk_left_0": alt, "walk_left_1": cell,
		"wave": alt, "jump_rise": cell, "jump_hop": alt, "jump_apex": cell, "jump_fall": alt, "jump_land": cell,
		"hold": alt, "tilt": alt, "sleep": alt,
		"yarn_0": cell, "yarn_1": alt, "read": alt,
		"gaze_up": alt, "gaze_right": cell, "gaze_down": alt, "gaze_left": cell,
	}
	raw, _ := encodePNGBytes(BuildProgressive8x11Sheet(poses))
	provided := make([]string, 0, len(poses))
	for k := range poses {
		provided = append(provided, k)
	}
	a := NewSpriteAtlas(PetVariant{
		ID: id, Name: id, Layout: "codex-v2-8x11", Cols: 8, Rows: 11,
		FrameWidth: StandardCellW, FrameHeight: StandardCellH, PoseSchema: 2, ProvidedPoses: provided,
	}, raw)
	a.HasHoldSwayLeft, a.HasHoldSwayRight = true, true
	return a
}

func TestCatActorTopLevelFieldsAndFourValueStructs(t *testing.T) {
	rt := reflect.TypeOf(CatActor{})
	if rt.NumField() > 20 {
		t.Fatalf("CatActor top-level field count=%d exceeds 20-field budget", rt.NumField())
	}
	for _, sub := range []string{"Kinematics", "DragState", "IdlePlanner", "GazeBlink"} {
		sf, ok := rt.FieldByName(sub)
		if !ok {
			t.Fatalf("CatActor missing consolidated sub-struct %s", sub)
		}
		if sf.Type.Kind() != reflect.Struct {
			t.Fatalf("CatActor.%s must be a non-pointer value struct, got %v", sub, sf.Type.Kind())
		}
	}
	if _, hasDoubleFilter := reflect.TypeOf(DragState{}).FieldByName("HoldSmoothVX"); hasDoubleFilter {
		t.Fatal("DragState must eliminate double low-pass HoldSmoothVX field")
	}
}

func TestCatActorSelectCellZeroSideEffectsAcrossStates(t *testing.T) {
	atlas := makeFullCapTestAtlas("purity-cat")

	cases := []struct {
		name  string
		now   float64
		temp  string
		setup func(a *CatActor)
	}{
		{
			name: "active-gaze-uninitialized-prev-sector",
			now:  10.0,
			temp: "daily",
			setup: func(a *CatActor) {
				a.State = StateResting
				a.CursorX, a.CursorY, a.CursorUpdatedAt = a.X+120, a.Y-90, 9.8
				a.PrevGazeSector, a.BlinkStartAt = -1, 9.9
			},
		},
		{
			name: "mid-blink-and-expired-blink",
			now:  20.0,
			temp: "daily",
			setup: func(a *CatActor) {
				a.State = StateResting
				a.ElapsedT, a.BlinkStartAt, a.BlinkNextAt = 12.0, 5.0, 6.0
			},
		},
		{
			name: "active-work-coding",
			now:  15.0,
			temp: "lively",
			setup: func(a *CatActor) {
				a.State = StateResting
				a.ExternalStatus, a.StatusElapsed = "CODING", 2.4
			},
		},
		{
			name: "held-sway-left",
			now:  8.0,
			temp: "daily",
			setup: func(a *CatActor) {
				a.State = StateHeld
				a.HoldVX = 95.0
			},
		},
		{
			name: "airborne-leap-and-hop",
			now:  6.0,
			temp: "daily",
			setup: func(a *CatActor) {
				a.State, a.Flight, a.VY, a.VX = StateAirborne, FlightLeap, -260.0, -45.0
			},
		},
		{
			name: "companion-crouch",
			now:  300.0,
			temp: "daily",
			setup: func(a *CatActor) {
				a.State, a.ExternalStatus, a.RelaxElapsed = StateResting, "IDLE", 140.0
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			actor := NewCatActor("purity/"+tc.name, atlas, 0, 0, 1440, 900, 1.0, 720, false)
			tc.setup(actor)
			before := cloneCatActorForPurityCheck(actor)

			r1, c1, m1 := actor.selectCell(tc.now, tc.temp)
			afterFirst := cloneCatActorForPurityCheck(actor)
			r2, c2, m2 := actor.selectCell(tc.now, tc.temp)
			afterSecond := cloneCatActorForPurityCheck(actor)

			if r1 != r2 || c1 != c2 || m1 != m2 {
				t.Fatalf("consecutive selectCell returned different cells: (%d,%d,%v) vs (%d,%d,%v)", r1, c1, m1, r2, c2, m2)
			}
			if !reflect.DeepEqual(before, afterFirst) || !reflect.DeepEqual(afterFirst, afterSecond) {
				t.Fatalf("selectCell mutated CatActor state!\nbefore=%+v\nafter=%+v", before, afterSecond)
			}
		})
	}

	actor := NewCatActor("purity/step-advance", atlas, 0, 0, 1440, 900, 1.0, 720, false)
	actor.CursorX, actor.CursorY, actor.CursorUpdatedAt = actor.X+130, actor.Y-80, 9.9
	actor.Step(0.016, 10.0, "stay", "daily")
	if actor.PrevGazeSector < 0 {
		t.Fatalf("expected Step -> advanceGazeBlink to update PrevGazeSector, got %d", actor.PrevGazeSector)
	}
}

func TestDragStateSingleStageFilterAndThrowPhysics(t *testing.T) {
	atlas := makeFullCapTestAtlas("drag-cat")
	actor := NewCatActor("drag/cat", atlas, 0, 0, 1440, 900, 1.0, 400, false)

	t0 := 100.0
	actor.PointerDown(400, 820, t0)
	actor.PointerMove(430, 760, t0+0.016)
	actor.PointerMove(431, 759, t0+0.0162)
	vxAfterMove := actor.HoldVX
	actor.Step(0.016, t0+0.0162, "stay", "daily")
	if math.Abs(actor.HoldVX-vxAfterMove) > 1e-6 {
		t.Fatalf("same-timestamp Step must not double-filter HoldVX: move=%.2f step=%.2f", vxAfterMove, actor.HoldVX)
	}

	actor.PointerMove(520, 680, t0+0.032)
	actor.PointerMove(620, 610, t0+0.048)
	actor.PointerUp(620, 610, t0+0.050)
	if actor.State != StateAirborne || actor.Flight != FlightToss || actor.VX <= 200 {
		t.Fatalf("expected crisp rightward toss after single-stage drag, got state=%v flight=%v vx=%.1f", actor.State, actor.Flight, actor.VX)
	}

	actor.PointerDown(actor.X, actor.Y, t0+1.0)
	actor.PointerMove(500, 480, t0+1.02)
	actor.PointerMove(540, 460, t0+1.04)
	actor.PointerUp(540, 460, t0+1.25)
	if actor.State != StateAirborne || actor.Flight != FlightDrop || math.Abs(actor.VX) > 1e-6 {
		t.Fatalf("paused release must drop straight down, got state=%v flight=%v vx=%.2f", actor.State, actor.Flight, actor.VX)
	}
}

func TestStageDirectorSharedOrchestrationAndHUDHelper(t *testing.T) {
	if isHUDViewVisible(HUDViewModel{Variant: HUDVariantHidden}) {
		t.Fatal("isHUDViewVisible must reject HUDVariantHidden")
	}
	if !isHUDViewVisible(HUDViewModel{Variant: HUDVariantBubble}) || !isHUDViewVisible(HUDViewModel{Variant: HUDVariantPill}) || !isHUDViewVisible(HUDViewModel{Variant: HUDVariantAttention}) {
		t.Fatal("isHUDViewVisible must accept Pill, Bubble, and Attention variants")
	}

	atlasA := makeFullCapTestAtlas("stage-a")
	atlasB := makeFullCapTestAtlas("stage-b")
	sd := newStageDirector(nil)

	disps := []DisplayRect{{ID: "d1", Left: 0, Top: 0, Right: 1440, Bottom: 900, Primary: true}}
	sig := formatDisplaysSignature(disps)
	st := DefaultPetSettings()
	st.MainScale = 1.0
	st.GeekCompanionEnabled = true
	st.ActiveCats = []ActiveCatPlacement{
		{PackID: "p", VariantID: "a", Primary: true, DisplayID: "d1", AnchorX: 0.8, AnchorY: 1.0},
		{PackID: "p", VariantID: "b", Primary: false, DisplayID: "d1", AnchorX: 0.4, AnchorY: 1.0},
	}

	loader := func(_, vid string) *SpriteAtlas {
		if vid == "b" {
			return atlasB
		}
		return atlasA
	}
	if !sd.NeedsReconcile(st, sig, false, nil) {
		t.Fatal("initial StageDirector must require reconcile")
	}
	sd.ReconcileFleet(st, disps, sig, "CODING", loader)
	if sd.NeedsReconcile(st, sig, false, func(_, vid string, prev *SpriteAtlas) bool { return prev == loader("p", vid) }) {
		t.Fatal("unchanged fleet settings/displays/atlases must not require reconcile")
	}
	if got := sd.ResolveTrayAtlas(AppStateSnapshot{Settings: st}, loader); got != atlasA {
		t.Fatal("ResolveTrayAtlas must return primary member's loaded atlas")
	}
	if sd.fleet.Member("p/a").Actor.ExternalStatus != "CODING" || sd.fleet.Member("p/b").Actor.ExternalStatus != "IDLE" {
		t.Fatal("only primary cat should receive geek companion status CODING")
	}

	nowT := time.Now()
	rs := RenderSnapshot{Settings: st, Status: "IDLE"}
	ivDrag, renderDrag, _ := sd.EvalTickCadence(rs, nowT, true)
	if ivDrag != 16 || !renderDrag {
		t.Fatalf("dragging cadence expected 16ms/render=true, got %dms/%v", ivDrag, renderDrag)
	}
}
