package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

type corridorTrial struct {
	start, width, exit, turns, visibility int
	coins                                 []point
}

type corridorResult struct {
	picked, banked, exited, left int
	firstCoin, firstExit, bankAt int
	wallStops, turns             int
	plan                         time.Duration
}

// This fixture runs commands against a fresh corridor. Sight is supplied by
// the fixture. The server rules exercised are cardinal steps, speed, pickup
// on the final cell, survival and evacuation on the final cell.
func (s corridorTrial) run(t *testing.T, mode strategyMode) corridorResult {
	t.Helper()
	m := mouse{ID: "one", Position: point{s.start, 0}, Speed: 8, HP: 100}
	pending := slices.Clone(s.coins)
	result := corridorResult{firstCoin: -1, firstExit: -1, bankAt: -1}
	b := planner{strategy: mode}
	for turn := 0; turn < s.turns; turn++ {
		a := arena{RoundID: "fixture", Size: point{s.width, 1}, TurnNo: turn,
			TurnsRemaining: s.turns - turn, Mice: []mouse{m}}
		low, high := max(0, m.Position[0]-s.visibility), min(s.width-1, m.Position[0]+s.visibility)
		for x := low; x <= high; x++ {
			a.Cells = append(a.Cells, point{x, 0})
		}
		for _, coin := range pending {
			if coin[0] >= low && coin[0] <= high {
				a.Coins = append(a.Coins, coin)
			}
		}
		if s.exit >= low && s.exit <= high {
			a.EvacuationCells = []point{{s.exit, 0}}
			if result.firstExit == -1 {
				result.firstExit = turn
			}
		}
		start := time.Now()
		cmd := b.plan(a)
		result.plan += time.Since(start)
		result.turns++
		path := cmd.Mice[0].Path
		if len(path) > m.Speed {
			t.Fatalf("%s turn %d exceeds speed: %v", mode, turn, path)
		}
		for _, p := range path {
			if p[1] != 0 || p[0] < 0 || p[0] >= s.width {
				result.wallStops++
				break
			}
			if delta := p[0] - m.Position[0]; delta != 1 && delta != -1 {
				t.Fatalf("%s noncardinal path from %v to %v", mode, m.Position, p)
			}
			m.Position = p
		}
		pending = slices.DeleteFunc(pending, func(p point) bool {
			if p != m.Position || m.Pocket.Coins == 5 {
				return false
			}
			m.Pocket.Coins++
			result.picked++
			if result.firstCoin == -1 {
				result.firstCoin = turn + 1
			}
			return true
		})
		if m.Position == (point{s.exit, 0}) {
			after := arena{RoundID: a.RoundID, TurnNo: turn + 1,
				Moves: []moveResult{{MouseID: m.ID, Position: m.Position, Alive: true, Action: "move"}}}
			events := cargoTransitions(a, after, b.exits)
			if len(events) != 1 || events[0].Kind != "evacuated" || events[0].Coins != m.Pocket.Coins {
				t.Fatalf("evacuation evidence: %+v", events)
			}
			result.exited, result.banked, result.bankAt = 1, m.Pocket.Coins, turn+1
			return result
		}
	}
	result.left = m.Pocket.Coins
	return result
}

func TestStrategyComparison(t *testing.T) {
	tests := []struct {
		name  string
		trial corridorTrial
		want  [3]int
	}{
		{"coin_before_unexplored_frontier", corridorTrial{65, 257, 128, 9, 22, []point{{64, 0}}}, [3]int{0, 1, 1}},
		{"three_pickups_on_route", corridorTrial{21, 33, 2, 4, 33, []point{{19, 0}, {13, 0}, {9, 0}}}, [3]int{3, 1, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i, mode := range []strategyMode{baselineStrategy, directStrategy, deliveryStrategy} {
				r := tt.trial.run(t, mode)
				points := 15 * r.banked
				if r.exited > 0 && r.banked == 0 {
					points = 1
				}
				t.Logf("%s: picked=%d banked=%d evac=%d points=%d first_pickup=%d first_exit_seen=%d first_bank=%d cargo_left=%d wall_stops=%d plan_avg_ms=%.3f",
					mode, r.picked, r.banked, r.exited, points, r.firstCoin, r.firstExit, r.bankAt, r.left, r.wallStops, milliseconds(r.plan)/float64(r.turns))
				if r.banked != tt.want[i] {
					t.Errorf("%s banked %d coins, want %d", mode, r.banked, tt.want[i])
				}
			}
		})
	}
}

func TestCargoTraceDistinguishesDeathAndEvacuation(t *testing.T) {
	loc := point{5, 0}
	units := []mouse{{ID: "evac"}, {ID: "death"}, {ID: "unknown"}, {ID: "pickup"}}
	units[0].Pocket.Coins, units[1].Pocket.Coins = 3, 2
	before := arena{RoundID: "game", TurnNo: 10, Mice: units}
	collector := units[3]
	collector.Pocket.Coins = 1
	after := arena{RoundID: "game", TurnNo: 11, Mice: []mouse{collector}, Moves: []moveResult{
		{MouseID: "evac", Position: loc, Alive: true},
		{MouseID: "death", Position: loc, Reason: "trap"},
	}}
	events := cargoTransitions(before, after, map[point]bool{loc: true})
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, fmt.Sprintf("%s:%d", e.Kind, e.Coins))
	}
	if !slices.Equal(kinds, []string{"evacuated:3", "death:2", "unresolved_disappearance:0", "pickup:1"}) {
		t.Fatal(kinds)
	}
}

func TestRoundClockUsesActualDeadlineAndCadence(t *testing.T) {
	var clock roundClock
	now := time.Now()
	clock.end = now.Add(6 * time.Second)
	if got := clock.observe(arena{RoundID: "real", TurnNo: 22}, now.Add(1500*time.Millisecond)); got != 4 {
		t.Fatalf("schedule is shorter than nominal: want four turns, got %d", got)
	}
	if got := clock.observe(arena{RoundID: "real", TurnNo: 25}, now.Add(6*time.Second)); got != 1 {
		t.Fatalf("want final playable turn, got %d", got)
	}
}

func TestFragileCarrierCollectsCheeseBeforeExploring(t *testing.T) {
	m := mouse{ID: "carrier", Position: point{65, 0}, Speed: 8, HP: 50}
	m.Pocket.Coins = 4
	a := arena{RoundID: "fragile", Size: point{257, 1}, Mice: []mouse{m}, Cheese: []point{{64, 0}}}
	for x := 64; x <= 87; x++ {
		a.Cells = append(a.Cells, point{x, 0})
	}
	old := planner{strategy: baselineStrategy}
	next := planner{strategy: deliveryStrategy}
	oldPath := old.plan(a).Mice[0].Path
	if len(oldPath) == 0 || oldPath[len(oldPath)-1][0] <= m.Position[0] {
		t.Fatalf("baseline should head to the frontier, got %v", oldPath)
	}
	newPath := next.plan(a).Mice[0].Path
	if !slices.Equal(newPath, []point{{64, 0}}) {
		t.Fatalf("carrier should pick up cheese before entering untested cells, got %v", newPath)
	}
	a.TurnNo++
	a.Mice[0].Position, a.Mice[0].Pocket.Cheese = point{64, 0}, 1
	if got := next.plan(a).Mice[0]; got.Heal != 1 {
		t.Fatalf("carrier should heal before returning to exploration: %+v", got)
	}
}

func TestServerLogSeparatesHatchesFromBalls(t *testing.T) {
	b := planner{floor: map[point]bool{}, trapRearms: map[point]int{}}
	now := time.Now()
	clock := roundClock{start: now.Add(-time.Minute), previousBoundary: now.Add(1500 * time.Millisecond), period: 1500 * time.Millisecond}
	a := arena{TurnNo: 20}
	messages := []serverMessage{
		{now, "mouse 56f1d1cc-e2f4-4eb3-b222-bc44ef07c16c fell into a hatch at [547 587] and died (HP 50 of 100, at or below half max)"},
		{now.Add(time.Nanosecond), "mouse 56f1d1cc-e2f4-4eb3-b222-bc44ef07c16c hit by rolling ball at [559 571], damage 75 (HP 25/100)"},
	}
	events, watermark := classifyServerEvents(&b, a, clock, messages, time.Time{})
	if len(events) != 2 || events[0].Kind != "hatch" || events[1].Kind != "rolling_ball" ||
		b.trapRearms[point{547, 587}] != 25 || b.trapRearms[point{559, 571}] != 0 {
		t.Fatalf("events=%+v traps=%v", events, b.trapRearms)
	}
	if events, _ := classifyServerEvents(&b, a, clock, messages, watermark); len(events) != 0 {
		t.Fatal("duplicate server events", events)
	}
}

func TestTwoCarriersUseOneExitOnSuccessiveTurns(t *testing.T) {
	first := mouse{ID: "full", Position: point{7, 0}, Speed: 8, HP: 100}
	second := mouse{ID: "light", Position: point{9, 0}, Speed: 8, HP: 100}
	first.Pocket.Coins, second.Pocket.Coins = 5, 2
	exit := point{8, 0}
	a := testCorridor(17, 8, second, first)
	a.TurnsRemaining = 2
	b := planner{strategy: deliveryStrategy}
	for _, action := range b.plan(a).Mice {
		stop := len(action.Path) > 0 && action.Path[len(action.Path)-1] == exit
		if stop != (action.ID == first.ID) {
			t.Fatalf("first exit slot: %+v", action)
		}
		if action.ID == second.ID && len(action.Path) > 0 {
			second.Position = action.Path[len(action.Path)-1]
		}
	}
	a.TurnNo++
	a.TurnsRemaining = 1
	a.Mice = []mouse{second}
	if path := b.plan(a).Mice[0].Path; len(path) == 0 || path[len(path)-1] != exit {
		t.Fatal("second carrier did not use the reopened slot", path)
	}
}

func TestScoutOpensHatchForCarrier(t *testing.T) {
	carrier := mouse{ID: "carrier", Position: point{2, 0}, Speed: 8, HP: 50}
	carrier.Pocket.Coins = 4
	scout := mouse{ID: "scout", Position: point{1, 0}, Speed: 8, HP: 100}
	a := testCorridor(17, 8, scout, carrier)
	a.TurnNo = 20
	b := planner{strategy: deliveryStrategy}
	b.plan(a)
	hatch := point{4, 0}
	b.rememberServerEvent(serverEvent{Kind: "hatch", Position: &hatch, Turn: 0})

	a.TurnNo++
	for _, action := range b.plan(a).Mice {
		touchesHatch := slices.Contains(action.Path, hatch)
		if touchesHatch != (action.ID == scout.ID) {
			t.Fatalf("only the unladen scout opens the hatch: %+v", action)
		}
	}
	a.TurnNo++
	a.Mice[0].Position, a.Mice[0].HP = hatch, 50
	a.Moves = []moveResult{{MouseID: scout.ID, Reason: "trap", Alive: true, Steps: 3, Position: hatch}}
	cmd := b.plan(a)
	if path := cmd.Mice[0].Path; cmd.Mice[0].ID != carrier.ID || len(path) == 0 || path[len(path)-1] != (point{8, 0}) {
		t.Fatalf("carrier should cross the hatch during cooldown and evacuate: %+v", cmd)
	}
}

func TestCarrierReplansAfterAcceptedMoveCollides(t *testing.T) {
	carrier := mouse{ID: "carrier", Position: point{0, 1}, Speed: 8, HP: 100}
	carrier.Pocket.Coins = 5
	a := arena{RoundID: "collision", Size: point{6, 2}, Mice: []mouse{carrier},
		Enemy: []mouse{{ID: "rival", Position: point{1, 1}, HP: 100}}, EvacuationCells: []point{{4, 1}}}
	for x := 0; x < a.Size[0]; x++ {
		a.Cells = append(a.Cells, point{x, 0}, point{x, 1})
	}
	b := planner{strategy: deliveryStrategy}
	if path := b.plan(a).Mice[0].Path; len(path) != 4 || path[0] != (point{1, 1}) {
		t.Fatal("the nominal rules allow crossing occupied cells", path)
	}
	a.TurnNo++
	a.Moves = []moveResult{{MouseID: carrier.ID, Action: "move", Position: carrier.Position, Reason: "collision", Alive: true}}
	if path := b.plan(a).Mice[0].Path; len(path) != 6 || path[0] != (point{0, 0}) || path[5] != (point{4, 1}) ||
		slices.Contains(path, point{1, 1}) {
		t.Fatal("expected to evacuate via the detour after collision", path)
	}
	a.TurnNo++
	a.Moves, a.Enemy = nil, nil
	if path := b.plan(a).Mice[0].Path; len(path) != 4 || path[0] != (point{1, 1}) {
		t.Fatal("expected to reuse the corridor once clear", path)
	}
}

func TestFirstPointAllowsSafeEmptyExitWhileCarriersSearch(t *testing.T) {
	m := mouse{ID: "scout", Position: point{11, 0}, Speed: 8, HP: 100}
	a := testCorridor(21, 10, m)
	b := planner{strategy: deliveryStrategy}
	if path := b.plan(a).Mice[0].Path; !slices.Equal(path, []point{{10, 0}}) {
		t.Fatal("wanted a safe first point for the team", path)
	}
	a.TurnNo++
	a.Coins = []point{{15, 0}}
	b.evacObserved = true
	if path := b.plan(a).Mice[0].Path; len(path) == 0 || path[len(path)-1] != (point{15, 0}) {
		t.Fatal("after first delivery, empty mice should keep collecting", path)
	}
}

func TestFragileCarrierRemembersCheeseOutsideTeamView(t *testing.T) {
	m := mouse{ID: "carrier", Position: point{65, 0}, Speed: 8, HP: 50}
	m.Pocket.Coins = 4
	a := arena{RoundID: "cheese", Size: point{257, 1}, Mice: []mouse{m}, Cheese: []point{{64, 0}}}
	b := planner{strategy: deliveryStrategy}
	b.plan(a)
	a.TurnNo++
	a.Cheese = nil
	a.Cells = []point{{65, 0}, {66, 0}}
	if path := b.plan(a).Mice[0].Path; !slices.Equal(path, []point{{64, 0}}) {
		t.Fatal("wanted the last known cheese position", path)
	}
	a.TurnNo++
	a.Cells = append(a.Cells, point{64, 0})
	if path := b.plan(a).Mice[0].Path; slices.Contains(path, point{64, 0}) {
		t.Fatal("returned to a visibly empty cheese cell", path)
	}
}
