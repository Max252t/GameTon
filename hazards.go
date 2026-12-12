package main

// Balls move on a straight line. We only carry forecasts across turns while
// the intervening track is known, since an unseen wall can reverse a ball.
type ballState struct {
	position, direction point
}

func (b *planner) roll(ball ballState, size point, path map[point]bool) (ballState, bool) {
	path[ball.position] = true
	if ball.direction == (point{}) {
		return ball, false
	}
	known := true
	for step := 0; step < 6; step++ {
		next := ball.position.add(ball.direction)
		if !next.inside(size) || b.walls[next] {
			ball.direction = point{}.sub(ball.direction)
			next = ball.position.add(ball.direction)
			if !next.inside(size) || b.walls[next] {
				break
			}
		}
		if known && !b.floor[next] {
			// Cover the possible early rebound at the first unobserved cell.
			back := ball.position
			for i := step; i < 6; i++ {
				back = back.sub(ball.direction)
				if !back.inside(size) || b.walls[back] {
					break
				}
				path[back] = true
			}
			known = false
		}
		ball.position = next
		path[next] = true
	}
	return ball, known
}

func (b *planner) ballPaths(a arena) []map[point]bool {
	// A fresh observation overrides a prediction, including a visibly empty tile.
	for _, p := range a.Cells {
		delete(b.balls, p)
	}
	for _, trap := range a.Traps {
		b.floor[trap.Position] = true
		b.balls[trap.Position] = ballForecast{heading[trap.Facing], a.TurnNo}
	}
	balls := make(map[point]ballForecast)
	for pos, forecast := range b.balls {
		if a.TurnNo-forecast.seen > 3 || b.walls[pos] {
			continue
		}
		balls[pos] = forecast
	}
	clear(b.balls)
	var paths []map[point]bool
	for phase := 0; phase < ballForecastTurns && len(balls) != 0; phase++ {
		ballPath := make(map[point]bool)
		next := make(map[point]ballForecast)
		for pos, forecast := range balls {
			end, known := b.roll(ballState{pos, forecast.direction}, a.Size, ballPath)
			if known {
				next[end.position] = ballForecast{end.direction, forecast.seen}
			}
		}
		// Keep only the next position in memory. Later phases inform the
		// current route estimate and will be recalculated from the next arena.
		if phase == 0 {
			b.balls = next
		}
		paths = append(paths, ballPath)
		balls = next
	}
	return paths
}

type ballForecast struct {
	direction point
	seen      int
}

// A lethal "trap" result can mean a hatch or a ball. A loss of 75 HP
// suggests a ball, but the arena does not give the exact impact point.
func (b *planner) rememberDanger(a arena) {
	for _, r := range a.Moves {
		if r.Reason == "trap" && !r.Alive {
			b.recentDanger[r.Position] = a.TurnNo + 8
		}
	}
	for _, m := range a.Mice {
		if b.lastHP[m.ID]-m.HP != 75 {
			continue
		}
		for _, r := range a.Moves {
			if r.MouseID != m.ID || r.Steps <= 0 || r.Steps > len(b.lastPaths[m.ID]) {
				continue
			}
			for _, p := range b.lastPaths[m.ID][:r.Steps] {
				b.recentDanger[p] = max(b.recentDanger[p], a.TurnNo+3)
			}
		}
	}
}
