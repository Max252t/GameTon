package main

import "testing"

func TestDashRangeAndPersonalVision(t *testing.T) {
	for _, tc := range []struct {
		name                string
		stop, boots, cheese int
		wantDash, wantBoost bool
	}{
		{"adjacent", 0, 0, 0, true, false},
		{"normal", 11, 0, 0, true, false},
		{"too far", 12, 0, 0, false, false},
		{"boots", 13, 1, 0, true, false},
		{"boost", 14, 0, 1, true, true},
		{"boots and boost", 16, 1, 1, true, true},
		{"beyond boosted range", 17, 1, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := mouse{ID: "a", Speed: 8 + 2*tc.boots, Facing: "right", HP: 100}
			m.Equipment.Boots = tc.boots
			m.Pocket.Cheese = tc.cheese
			a := testCorridor(81, 40, m)
			a.Enemy = []mouse{{ID: "b", HP: 50, Position: point{tc.stop + 1, 0}, Facing: "right", SeenBy: []string{"a"}}}
			var b planner
			act := b.plan(a).Mice[0]
			if (act.Target == "b") != tc.wantDash || act.Boost != tc.wantBoost {
				t.Fatal(act)
			}
			if tc.wantDash {
				if len(act.Path) != tc.stop+1 || len(b.lastPaths[m.ID]) != tc.stop {
					t.Fatal(act)
				}
				for i, p := range act.Path {
					if p != (point{i + 1, 0}) {
						t.Fatal(act)
					}
				}
			}
		})
	}
}

func TestDashRestrictions(t *testing.T) {
	for _, change := range []func(*arena){
		func(a *arena) { a.Mice[0].DashCooldown = 1 },
		func(a *arena) { a.Enemy[0].ImmunityTurns = 1 },
		func(a *arena) { a.Enemy[0].Equipment.Armor = 1 },
		func(a *arena) { a.Enemy[0].SeenBy = []string{"other"} },
		func(a *arena) { a.Walls = []point{{2, 0}} },
		func(a *arena) { a.Mice[0].ImmunityTurns = 1 },
		func(a *arena) { a.Mice[0].Pocket.Coins = 2 },
	} {
		a := testCorridor(81, 40, mouse{ID: "a", HP: 100, Speed: 8, Facing: "right"})
		a.Enemy = []mouse{{ID: "b", HP: 100, Facing: "right", Position: point{4, 0}, SeenBy: []string{"a"}}}
		change(&a)
		var b planner
		if act := b.plan(a).Mice[0]; act.Target != "" || act.Boost {
			t.Fatal(act)
		}
	}
}

func TestProtectCarrierFromRearHit(t *testing.T) {
	m := mouse{ID: "carrier", Position: point{6, 0}, Facing: "right", HP: 50, Speed: 8}
	m.Pocket.Coins = 4
	a := testCorridor(81, 40, m)
	a.Enemy = []mouse{{ID: "rival", Position: point{1, 0}, Facing: "right", HP: 100}}
	var b planner
	act := b.plan(a).Mice[0]
	if act.Facing != "left" || len(act.Path) > 0 || act.Target != "" || act.Heal != 0 {
		t.Fatal(act)
	}
	a.TurnNo++
	a.Enemy[0].DashCooldown = 3
	if act = b.plan(a).Mice[0]; act.Facing != "" || len(act.Path) == 0 {
		t.Fatal(act)
	}
}

func TestDefendOnlyAgainstReachableLethalDashWhenExitIsOpen(t *testing.T) {
	for _, behindWall := range []bool{false, true} {
		m := mouse{ID: "carrier", Position: point{6, 0}, Facing: "right", HP: 50, Speed: 8}
		m.Pocket.Coins = 4
		a := testCorridor(17, 8, m)
		a.Enemy = []mouse{{ID: "rival", Position: point{1, 0}, Facing: "right", HP: 100}}
		if behindWall {
			a.Walls = []point{{3, 0}}
		}
		var b planner
		act := b.plan(a).Mice[0]
		if behindWall {
			if act.Facing != "" || len(act.Path) != 2 || act.Path[1] != (point{8, 0}) {
				t.Fatalf("evacuate while the opponent is behind a wall: %+v", act)
			}
		} else if act.Facing != "left" || len(act.Path) != 0 {
			t.Fatalf("walking would lose the carrier before they reach the exit: %+v", act)
		}
	}
}

func TestDashReservesLanding(t *testing.T) {
	a := testCorridor(81, 40, mouse{ID: "a", Speed: 8, HP: 100, Facing: "right"}, mouse{ID: "b", Speed: 8, HP: 100, Facing: "right", Position: point{1, 0}})
	a.Enemy = []mouse{{ID: "target", Position: point{5, 0}, Facing: "right", HP: 100, SeenBy: []string{"a", "b"}}}
	var b planner
	cmd := b.plan(a)
	if cmd.Mice[0].Target != "target" || cmd.Mice[1].Target != "" {
		t.Fatal(cmd)
	}
	if path := cmd.Mice[1].Path; len(path) > 0 && path[len(path)-1] == (point{4, 0}) {
		t.Fatal(cmd)
	}
}
