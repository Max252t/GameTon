package main

import (
	"slices"
	"testing"
)

func TestBallAfterLeavingVision(t *testing.T) {
	m := mouse{ID: "one", HP: 100, Speed: 1, Position: point{16, 0}}
	a := testCorridor(21, 10, m)
	a.Traps = []visibleTrap{{Position: point{0, 0}, Facing: "right"}}
	var b planner
	path := b.plan(a).Mice[0].Path
	if len(path) != 1 || path[0] != (point{15, 0}) {
		t.Fatal("expected progress on the first turn", path)
	}
	a.TurnNo++
	a.Mice[0].Position = path[0]
	a.Mice[0].Speed = 8
	a.Cells = []point{{15, 0}}
	a.Traps = nil
	path = b.plan(a).Mice[0].Path
	for _, p := range path {
		if p[0] <= 12 {
			t.Fatal("walked through a ball that just left vision", path)
		}
	}
	if _, ok := b.balls[point{12, 0}]; !ok {
		t.Fatal("lost track on a known corridor")
	}
	a.TurnNo++
	a.Cells = []point{{12, 0}}
	b.plan(a)
	if len(b.balls) != 0 {
		t.Fatal("kept a prediction contradicted by direct observation")
	}
}

func TestBallBouncesBeforeUnknownWall(t *testing.T) {
	b := planner{floor: map[point]bool{}, walls: map[point]bool{}}
	for x := 0; x <= 8; x++ {
		b.floor[point{x, 0}] = true
	}
	start := ballState{point{6, 0}, point{1, 0}}
	danger := make(map[point]bool)
	_, certain := b.roll(start, point{20, 1}, danger)
	if certain || !danger[point{4, 0}] || !danger[point{12, 0}] {
		t.Fatal("expected protection against both rebound and forward motion", danger)
	}
	b.walls[point{9, 0}] = true
	danger = make(map[point]bool)
	end, certain := b.roll(start, point{20, 1}, danger)
	if !certain || end.position != (point{4, 0}) || end.direction != (point{-1, 0}) || danger[point{9, 0}] {
		t.Fatal("incorrect rebound", end, danger)
	}
}

func TestAvoidEndingOnNextBallPath(t *testing.T) {
	m := mouse{ID: "one", Speed: 8, HP: 100, Position: point{19, 0}}
	a := testCorridor(21, 10, m)
	a.Traps = []visibleTrap{{Position: point{0, 0}, Facing: "right"}}
	var b planner
	path := b.plan(a).Mice[0].Path
	if len(path) == 0 || path[len(path)-1] != (point{13, 0}) {
		t.Fatal("expected to stop just before next turn's track", path)
	}
	// A carrier reaching the exit now will already be gone next turn.
	a.Mice[0].Position = point{15, 0}
	a.Mice[0].Pocket.Coins = 1
	var closer planner
	path = closer.plan(a).Mice[0].Path
	if len(path) != 5 || path[4] != (point{10, 0}) {
		t.Fatal("missed safe immediate evacuation", path)
	}
}

func TestEmptyMouseKeepsCollectingNearExit(t *testing.T) {
	m := mouse{ID: "one", HP: 100, Speed: 8, Position: point{11, 0}}
	a := testCorridor(21, 10, m)
	a.Coins = []point{{15, 0}}
	var b planner
	path := b.plan(a).Mice[0].Path
	if len(path) == 0 || path[len(path)-1] != (point{15, 0}) {
		t.Fatal("wanted a coin stop before evacuation", path)
	}
}

func TestSquadUsesSeparateLanes(t *testing.T) {
	a := arena{RoundID: "lanes", Size: point{9, 3}, Mice: []mouse{
		{ID: "first", HP: 100, Speed: 8, Position: point{0, 0}},
		{ID: "second", HP: 100, Speed: 8, Position: point{0, 1}},
	}, Coins: []point{{6, 0}, {7, 0}}}
	for x := 0; x < 9; x++ {
		for y := 0; y < 3; y++ {
			a.Cells = append(a.Cells, point{x, y})
		}
	}
	var b planner
	cmd := b.plan(a)
	first, second := cmd.Mice[0].Path, cmd.Mice[1].Path
	if len(first) == 0 || len(second) == 0 || first[len(first)-1] != (point{6, 0}) || second[len(second)-1] != (point{7, 0}) {
		t.Fatal(cmd)
	}
	for _, p := range first {
		if slices.Contains(second, p) {
			t.Fatalf("shared exposed lane at %v: %v", p, cmd)
		}
	}
}

func TestSpreadRoutesAroundRisk(t *testing.T) {
	// Two equally short routes to the coin. The upper one just cost 75 HP.
	m := mouse{ID: "runner", Position: point{0, 1}, Speed: 8, HP: 100}
	a := arena{RoundID: "risk", Size: point{5, 3}, Mice: []mouse{m}, Coins: []point{{4, 1}}, Walls: []point{{2, 1}}}
	for x := 0; x < 5; x++ {
		a.Cells = append(a.Cells, point{x, 0}, point{x, 2})
	}
	a.Cells = append(a.Cells, point{0, 1}, point{1, 1}, point{3, 1}, point{4, 1})
	var b planner
	b.plan(a)
	b.lastHP["scout"] = 100
	b.lastPaths["scout"] = []point{{2, 0}, {3, 0}}
	a.Moves = []moveResult{{MouseID: "scout", Steps: 1, Alive: true, Position: point{2, 0}}}
	a.Mice = append(a.Mice, mouse{ID: "scout", HP: 25, Position: point{2, 0}, Speed: 8})
	a.TurnNo++
	path := b.plan(a).Mice[0].Path
	if !slices.Contains(path, point{2, 2}) || path[len(path)-1] != (point{4, 1}) {
		t.Fatal("expected safer lane to coin", path)
	}
	if _, ok := b.recentDanger[point{3, 0}]; ok {
		t.Fatal("flagged an unexecuted step")
	}
}

func TestHealBeforeLethalBallDamage(t *testing.T) {
	m := mouse{ID: "one", HP: 75, Speed: 8}
	m.Pocket.Cheese = 1
	a := testCorridor(81, 40, m)
	var b planner
	if act := b.plan(a).Mice[0]; act.Heal != 1 || len(act.Path) != 0 {
		t.Fatal(act)
	}
}
