package main

import (
	"slices"
	"testing"
)

func TestExploreTowardUnseenExit(t *testing.T) {
	m := mouse{ID: "scout", HP: 100, Speed: 8}
	a := testCorridor(129, 64, m)
	a.EvacuationCells = nil
	var b planner
	for turn := 0; turn < 8; turn++ {
		a.TurnNo = turn
		path := b.plan(a).Mice[0].Path
		if len(path) == 0 {
			t.Fatal("scout stalled", turn)
		}
		a.Mice[0].Position = path[len(path)-1]
	}
	if got := a.Mice[0].Position; got != (point{64, 0}) {
		t.Fatalf("after eight turns reached %v", got)
	}
}

func TestBacktrackToUnexploredPassage(t *testing.T) {
	// The only unexplored cell adjacent to the corridor is 48 steps behind
	// the mouse. Moving toward the center leads straight into a wall.
	m := mouse{ID: "scout", Position: point{56, 0}, Speed: 8, HP: 100}
	a := arena{RoundID: "r", Size: point{129, 1}, Mice: []mouse{m}, Walls: []point{{57, 0}}}
	for x := 9; x <= 56; x++ {
		a.Cells = append(a.Cells, point{x, 0})
	}
	var b planner
	for turn := 0; turn < 6; turn++ {
		a.TurnNo = turn
		path := b.plan(a).Mice[0].Path
		if len(path) != m.Speed || path[len(path)-1] != (point{56 - (turn+1)*8, 0}) {
			t.Fatalf("turn %d: path %v", turn, path)
		}
		a.Mice[0].Position = path[len(path)-1]
	}
}

func TestCoinOutOfSight(t *testing.T) {
	m := mouse{ID: "scout", Position: point{24, 0}, Speed: 8, HP: 100}
	a := testCorridor(129, 64, m)
	a.EvacuationCells = nil
	a.Coins = []point{{15, 0}}
	var b planner
	path := b.plan(a).Mice[0].Path
	if len(path) != 8 || path[7] != (point{16, 0}) {
		t.Fatal("missed visible coin", path)
	}
	a.Mice[0].Position = path[7]
	a.TurnNo++
	a.Coins = nil
	a.Cells = []point{{16, 0}}
	path = b.plan(a).Mice[0].Path
	if len(path) != 1 || path[0] != (point{15, 0}) {
		t.Fatal("forgot coin beyond current vision", path)
	}
	a.TurnNo++
	a.Cells = append(a.Cells, point{15, 0})
	path = b.plan(a).Mice[0].Path
	if len(path) == 0 || path[0] != (point{17, 0}) {
		t.Fatal("returned to a visibly empty cell", path)
	}
}

func testCorridor(width, exit int, mice ...mouse) arena {
	a := arena{RoundID: "round", Size: point{width, 1}, Mice: mice, EvacuationCells: []point{{exit, 0}}}
	for x := 0; x < width; x++ {
		a.Cells = append(a.Cells, point{x, 0})
	}
	return a
}

func TestTrapMemoryAndCooldown(t *testing.T) {
	m := mouse{ID: "runner", Speed: 8, HP: 100}
	for _, reason := range []string{"teleport", "trap"} {
		var b planner
		a := testCorridor(17, 8, m)
		a.Coins = []point{{8, 0}}
		a.EvacuationCells = nil
		a.TurnNo = 20
		first := b.plan(a).Mice[0].Path
		if len(first) != 8 {
			t.Fatal(first)
		}
		// The teleport lands elsewhere after taking the final requested step.
		entrance := first[7]
		position := entrance
		if reason == "teleport" {
			position = point{2, 0}
		}
		a.TurnNo++
		a.Mice[0].Position = position
		a.Moves = []moveResult{{MouseID: m.ID, Reason: reason, Steps: 8, Position: position, Alive: true}}
		b.plan(a)
		if len(b.trapRearms) != 1 || b.trapRearms[entrance] != 26 {
			t.Fatalf("%s: %v", reason, b.trapRearms)
		}
		a.Moves = nil
		a.Mice[0].Position = point{0, 0}
		for _, turn := range []int{24, 25, 26} {
			a.TurnNo = turn
			path := b.plan(a).Mice[0].Path
			onTrap := len(path) > 0 && path[len(path)-1] == entrance
			if onTrap != (turn == 24) {
				t.Fatalf("%s turn %d path %v", reason, turn, path)
			}
		}
		a.RoundID = "new"
		b.plan(a)
		if len(b.trapRearms) != 0 {
			t.Fatal("old trap carried into new round")
		}
	}
}

func TestTwoTurnCoinDeliveries(t *testing.T) {
	const width, exit, speed = 17, 8, 8
	for start := 0; start < width; start++ {
		for coin := 0; coin < width; coin++ {
			if start == exit || coin == exit || coin == start {
				continue
			}
			m := mouse{ID: "collector", HP: 100, Speed: speed, Position: point{start, 0}}
			a := testCorridor(width, exit, m)
			a.Coins = []point{{coin, 0}}
			// All cells are within one move of the central exit. The only
			// way to bank 15 points is to end the first move on the coin.
			want := 1
			if start-coin <= speed && coin-start <= speed {
				want = 15
			}
			var b planner
			got := 0
			for turn := plannedRoundTurns - 2; turn < plannedRoundTurns; turn++ {
				a.TurnNo = turn
				move := b.plan(a).Mice[0]
				if len(move.Path) > speed {
					t.Fatalf("path exceeds speed: %v", move)
				}
				if len(move.Path) > 0 {
					a.Mice[0].Position = move.Path[len(move.Path)-1]
				}
				x := a.Mice[0].Position[0]
				if x == coin && len(a.Coins) > 0 {
					a.Mice[0].Pocket.Coins++
					a.Coins = nil
				}
				if x == exit {
					got = max(1, 15*a.Mice[0].Pocket.Coins)
					break
				}
			}
			if got != want {
				t.Fatalf("start %d, coin %d: banked %d, want %d", start, coin, got, want)
			}
		}
	}
}

func TestContestedExitPrioritizesWoundedCarrier(t *testing.T) {
	empty := mouse{ID: "empty", HP: 100, Speed: 8}
	carrier := mouse{ID: "carrier", Position: point{9, 0}, HP: 50, Speed: 8}
	carrier.Pocket.Coins, carrier.Pocket.Cheese = 5, 1
	for _, order := range [][]mouse{{empty, carrier}, {carrier, empty}} {
		var b planner
		a := testCorridor(17, 8, order...)
		for _, act := range b.plan(a).Mice {
			exits := len(act.Path) > 0 && act.Path[len(act.Path)-1] == (point{8, 0})
			if exits != (act.ID == "carrier") {
				t.Fatalf("incorrect exit reservation: %+v", act)
			}
		}
	}
}

func TestDeliveryBeforeRoundEnds(t *testing.T) {
	m := mouse{ID: "carrier", HP: 100, Speed: 8}
	m.Pocket.Coins = 2
	for _, tc := range []struct{ turn, stop int }{{plannedRoundTurns - 2, 4}, {plannedRoundTurns - 1, 8}} {
		var b planner
		a := testCorridor(17, 8, m)
		a.TurnNo = tc.turn
		a.Coins = []point{{4, 0}}
		path := b.plan(a).Mice[0].Path
		if len(path) == 0 || path[len(path)-1] != (point{tc.stop, 0}) {
			t.Fatalf("turn %d: %v", tc.turn, path)
		}
	}
}

func TestCrossBallChokepointBeforeItCloses(t *testing.T) {
	m := mouse{ID: "carrier", HP: 100, Speed: 8}
	m.Pocket.Coins = 1
	a := testCorridor(15, 9, m)
	a.Size[1] = 8
	a.Coins = []point{{4, 0}}
	for y := 1; y < a.Size[1]; y++ {
		a.Cells = append(a.Cells, point{7, y})
	}
	a.Traps = append(a.Traps, struct {
		Position point
		Facing   string
	}{point{7, 7}, "up"})

	for _, tc := range []struct{ turnsLeft, want int }{{2, 8}, {3, 4}} {
		a.TurnNo = plannedRoundTurns - tc.turnsLeft
		var b planner
		path := b.plan(a).Mice[0].Path
		if len(path) == 0 || path[len(path)-1] != (point{tc.want, 0}) {
			t.Fatalf("%d turns left: want safe stop %d, got %v", tc.turnsLeft, tc.want, path)
		}
	}
}

func TestWaitForBallThenUseReopenedChokepoint(t *testing.T) {
	m := mouse{ID: "carrier", Position: point{6, 0}, HP: 100, Speed: 8}
	m.Pocket.Coins = 3
	a := testCorridor(15, 8, m)
	a.Size[1] = 9
	a.TurnNo = plannedRoundTurns - 2
	for y := 1; y < a.Size[1]; y++ {
		a.Cells = append(a.Cells, point{7, y})
	}
	a.Traps = append(a.Traps, struct {
		Position point
		Facing   string
	}{point{7, 0}, "down"})

	var b planner
	if path := b.plan(a).Mice[0].Path; len(path) != 0 {
		t.Fatalf("hold in the safe cell until the passage opens, got %v", path)
	}
	a.TurnNo++
	a.Traps[0].Position = point{7, 6}
	path := b.plan(a).Mice[0].Path
	if len(path) != 2 || path[1] != (point{8, 0}) {
		t.Fatalf("take the passage after it opens, got %v", path)
	}
}

func TestReserveSharedBagAtSecondStop(t *testing.T) {
	first := mouse{ID: "loaded", HP: 100, Speed: 8}
	first.Pocket.Coins = 2
	second := mouse{ID: "empty", Position: point{20, 0}, HP: 100, Speed: 8}
	a := testCorridor(23, 12, first, second)
	a.EvacuationCells = append(a.EvacuationCells, point{11, 0})
	a.Coins = []point{{4, 0}, {21, 0}}
	// The first mouse plans 4 -> shared bag at 10 -> 12. Without reserving
	// the second stop, the other mouse starts at 13 and cannot still detour
	// to 21 and evacuate before the round ends.
	a.Bags = []lootBag{{Position: point{10, 0}, Coins: 2}, {Position: point{13, 0}, Coins: 2}}
	var b planner
	banked := 0
	for a.TurnNo = plannedRoundTurns - 3; a.TurnNo < plannedRoundTurns; a.TurnNo++ {
		cmd := b.plan(a)
		remaining := a.Mice[:0]
		for _, m := range a.Mice {
			for _, act := range cmd.Mice {
				if act.ID == m.ID && len(act.Path) != 0 {
					m.Position = act.Path[len(act.Path)-1]
				}
			}
			a.Coins = slices.DeleteFunc(a.Coins, func(p point) bool {
				if m.Position != p {
					return false
				}
				m.Pocket.Coins++
				return true
			})
			a.Bags = slices.DeleteFunc(a.Bags, func(bag lootBag) bool {
				if m.Position != bag.Position {
					return false
				}
				m.Pocket.Coins += bag.Coins
				return true
			})
			if slices.Contains(a.EvacuationCells, m.Position) {
				banked += m.Pocket.Coins
			} else {
				remaining = append(remaining, m)
			}
		}
		a.Mice = remaining
	}
	if banked != 8 {
		t.Fatalf("want 8 coins evacuated across both mice, got %d", banked)
	}
}

func TestContestedExitPrioritizesRiskAtEqualCargo(t *testing.T) {
	healthy := mouse{ID: "healthy", Position: point{7, 0}, HP: 100, Speed: 8}
	wounded := mouse{ID: "wounded", Position: point{9, 0}, HP: 25, Speed: 8}
	healthy.Pocket.Coins, wounded.Pocket.Coins = 3, 3
	a := testCorridor(17, 8, healthy, wounded)
	var b planner
	for _, act := range b.plan(a).Mice {
		exits := len(act.Path) != 0 && act.Path[len(act.Path)-1] == (point{8, 0})
		if exits != (act.ID == "wounded") {
			t.Fatalf("wounded carrier should take the only exit first: %+v", act)
		}
	}
}

func TestEqualCargoPrioritizesSmallerDeliverySlack(t *testing.T) {
	near := mouse{ID: "near", Position: point{7, 0}, HP: 25, Speed: 3}
	far := mouse{ID: "far", HP: 100, Speed: 3}
	near.Pocket.Coins, far.Pocket.Coins = 3, 3
	a := testCorridor(17, 8, near, far)
	a.TurnNo = plannedRoundTurns - 3
	var b planner
	if first := b.plan(a).Mice[0]; first.ID != "far" {
		t.Fatalf("prioritize the three-turn delivery with exactly three turns left: %+v", first)
	}
}

func TestCollectThreeStopsAndEvacuateBeforeRoundEnds(t *testing.T) {
	m := mouse{ID: "collector", HP: 100, Speed: 8, Position: point{21, 0}}
	a := testCorridor(33, 2, m)
	a.Coins = []point{{19, 0}, {13, 0}, {9, 0}}
	var b planner
	for i, want := range []point{{19, 0}, {13, 0}, {9, 0}, {2, 0}} {
		a.TurnNo = plannedRoundTurns - 4 + i
		path := b.plan(a).Mice[0].Path
		if len(path) == 0 || path[len(path)-1] != want {
			t.Fatalf("turn %d: wanted stop %v, got %v", a.TurnNo, want, path)
		}
		a.Mice[0].Position = want
		if i < 3 {
			a.Mice[0].Pocket.Coins++
			a.Coins = a.Coins[1:]
		}
	}
}

func TestChooseCoinBagOverSingleCoin(t *testing.T) {
	m := mouse{ID: "collector", HP: 100, Speed: 8, Position: point{4, 0}}
	a := testCorridor(17, 8, m)
	a.TurnNo = plannedRoundTurns - 2
	a.Coins = []point{{5, 0}}
	a.Bags = []lootBag{{Position: point{3, 0}, Coins: 4}}
	var b planner
	path := b.plan(a).Mice[0].Path
	if len(path) != 1 || path[0] != (point{3, 0}) {
		t.Fatalf("should collect the four-coin bag to bank 60 points, got %v", path)
	}
}

func TestCarrierFollowsKnownExitFromBeyondLocalRange(t *testing.T) {
	m := mouse{ID: "collector", HP: 100, Speed: 8}
	m.Pocket.Coins = 5
	a := testCorridor(129, 100, m)
	var b planner
	path := b.plan(a).Mice[0].Path
	if len(path) != 8 || path[7] != (point{8, 0}) || b.distanceToExits(nil)[m.Position] != 100 {
		t.Fatalf("carrier did not take the known route to exit: %v", path)
	}
}

func TestCarrierStopsOnExit(t *testing.T) {
	m := mouse{ID: "one", Speed: 3, Position: point{0, 0}, HP: 100}
	m.Pocket.Coins = 2
	a := arena{RoundID: "r", TurnNo: 8, Size: point{4, 1}, Mice: []mouse{m}, Cells: []point{{1, 0}, {2, 0}, {3, 0}}, EvacuationCells: []point{{2, 0}}, Coins: []point{{3, 0}}}
	var b planner
	cmd := b.plan(a)
	path := cmd.Mice[0].Path
	if cmd.TurnNo != 8 || cmd.RoundID != "r" || len(path) != 2 || path[0] != (point{1, 0}) || path[1] != (point{2, 0}) {
		t.Fatal(cmd)
	}
}

func TestMouseAvoidsBlockedSpawnEdge(t *testing.T) {
	a := arena{RoundID: "r", Size: point{3, 1}, Cells: []point{{1, 0}, {2, 0}}, Coins: []point{{2, 0}}, Mice: []mouse{{ID: "one", Speed: 1, HP: 100}}}
	var b planner
	if path := b.plan(a).Mice[0].Path; len(path) != 1 {
		t.Fatal(path)
	}
	a.TurnNo++
	a.Moves = append(a.Moves, moveResult{MouseID: "one", Reason: "spawn", Position: point{0, 0}})
	if path := b.plan(a).Mice[0].Path; len(path) != 0 {
		t.Fatal(path)
	}
}
