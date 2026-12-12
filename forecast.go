package main

import "maps"

const ballForecastTurns = 3

type ballState struct {
	cell, heading point
}

type routeForecast struct {
	fixed, current map[point]bool
	dangerByTurn   []map[point]bool
	openExit       map[point]int
	exitByTurn     []map[point]int
}

func (b *planner) forecastRoutes(a arena, fixed map[point]bool) routeForecast {
	f := routeForecast{fixed: fixed, current: fixed, openExit: b.distanceToExits(fixed)}
	if len(a.Traps) == 0 {
		return f
	}
	balls := make([]ballState, 0, len(a.Traps))
	for _, trap := range a.Traps {
		balls = append(balls, ballState{trap.Position, heading[trap.Facing]})
	}
	blocked := func(p point) bool {
		return p[0] < 0 || p[1] < 0 || p[0] >= a.Size[0] || p[1] >= a.Size[1] || b.walls[p]
	}
	for range ballForecastTurns {
		danger := maps.Clone(fixed)
		for i := range balls {
			ball := &balls[i]
			danger[ball.cell] = true
			for range 6 {
				next := ball.cell.add(ball.heading)
				if blocked(next) {
					ball.heading = point{-ball.heading[0], -ball.heading[1]}
					next = ball.cell.add(ball.heading)
					if blocked(next) {
						break
					}
				}
				ball.cell = next
				danger[ball.cell] = true
			}
		}
		f.dangerByTurn = append(f.dangerByTurn, danger)
		f.exitByTurn = append(f.exitByTurn, b.distanceToExits(danger))
	}
	f.current = f.dangerByTurn[0]
	return f
}

type travelEstimate struct {
	turns, steps int
}

// Compare a detour in each forecast snapshot with waiting at a safe cell
// until the pass opens. Re-plan on the next actual arena snapshot.
func (f routeForecast) travelFrom(start point, speed, offset int, distance func(int) (int, bool)) (travelEstimate, bool) {
	var best travelEstimate
	found := false
	for phase := offset; ; phase++ {
		if phase < len(f.dangerByTurn) && f.dangerByTurn[phase][start] {
			break
		}
		if steps, ok := distance(phase); ok {
			option := travelEstimate{turns: phase - offset + moveTurns(steps, speed), steps: steps}
			if !found || option.turns < best.turns || option.turns == best.turns && option.steps < best.steps {
				best, found = option, true
			}
		}
		if phase >= len(f.dangerByTurn) {
			break
		}
	}
	return best, found
}

func (f routeForecast) exitFrom(start point, speed, offset int) (travelEstimate, bool) {
	base, known := f.openExit[start]
	if !known || speed <= 0 {
		return travelEstimate{}, false
	}
	if base == 0 {
		return travelEstimate{}, true
	}
	return f.travelFrom(start, speed, offset, func(phase int) (int, bool) {
		if phase >= len(f.exitByTurn) {
			return base, true
		}
		steps, ok := f.exitByTurn[phase][start]
		return steps, ok
	})
}
