package main

import (
	"cmp"
	"slices"
)

type pickup struct {
	cell               point
	coins, steps, exit int
}

func moveTurns(steps, speed int) int { return (steps + speed - 1) / speed }

// Evaluate up to three collection stops. Coins are picked up only when a
// mouse ends its move on the loot, so each leg has its own turn cost.
func (b *planner) planPickups(m mouse, pickups []pickup, parent map[point]point, penalty map[point]int, team turnPlan, turnsLeft int, best delivery) delivery {
	if len(pickups) == 0 {
		return best
	}
	slices.SortFunc(pickups, func(a, c pickup) int {
		aTurns := moveTurns(a.steps, m.Speed) + moveTurns(a.exit, m.Speed)
		cTurns := moveTurns(c.steps, m.Speed) + moveTurns(c.exit, m.Speed)
		if order := cmp.Compare(c.coins*(aTurns+1), a.coins*(cTurns+1)); order != 0 {
			return order
		}
		return cmp.Compare(a.steps, c.steps)
	})
	pickups = pickups[:min(len(pickups), 10)]
	free := 5 + 2*m.Equipment.Belt - m.Pocket.Coins
	direct := best
	maxStops := 3
	if b.strategy == directStrategy {
		maxStops = 1
	}
	forecast := team.forecast
	type legStart struct {
		cell  point
		phase int
	}
	legs := make(map[legStart]map[point]int)
	travel := func(start, goal point, offset, limit int) (travelEstimate, bool) {
		return forecast.travelFrom(start, m.Speed, offset, func(phase int) (int, bool) {
			phase = min(phase, len(forecast.dangerByTurn))
			key := legStart{start, phase}
			dist, ready := legs[key]
			if !ready {
				danger := forecast.fixed
				if phase < len(forecast.dangerByTurn) {
					danger = forecast.dangerByTurn[phase]
				}
				dist = b.knownDistancesFrom(start, 3*m.Speed, danger)
				legs[key] = dist
			}
			steps, reachable := dist[goal]
			return steps, reachable && steps <= limit
		})
	}

	for i, first := range pickups {
		if b.outOfTime() {
			break
		}
		path := route(parent, m.Position, first.cell)
		prefix := min(len(path), m.Speed)
		for prefix > 0 && (team.reserved[path[prefix-1]] || team.goals[path[prefix-1]] || b.exits[path[prefix-1]]) {
			prefix--
		}
		if prefix == 0 {
			continue
		}
		firstStop := path[prefix-1]
		firstLeg := travelEstimate{steps: prefix, turns: 1}
		if prefix < len(path) {
			rest, reachable := travel(firstStop, first.cell, 1, 3*m.Speed)
			if !reachable {
				continue
			}
			firstLeg.steps += rest.steps
			firstLeg.turns += rest.turns
		}
		var stops [3]point
		var consider func(int, int, int, int, uint16, int)
		consider = func(index, coins, turns, steps int, visited uint16, count int) {
			if turns >= turnsLeft {
				return
			}
			last := pickups[index]
			stops[count-1] = last.cell
			if eta, reachable := forecast.exitFrom(last.cell, m.Speed, turns); reachable && turns+eta.turns <= turnsLeft {
				option := delivery{
					stop: firstStop, points: 15 * (m.Pocket.Coins + coins),
					turns: turns + eta.turns, remaining: eta.steps, total: steps + eta.steps,
					risk: penalty[firstStop], pickups: stops, count: count,
				}
				if (b.strategy != deliveryStrategy || allowDeliveryDetour(m, direct, option, turnsLeft)) &&
					option.better(best, turnsLeft <= 4) {
					best = option
				}
			}
			if coins >= free || count >= maxStops {
				return
			}
			for j, next := range pickups {
				bit := uint16(1) << j
				if visited&bit != 0 {
					continue
				}
				if leg, reachable := travel(last.cell, next.cell, turns, 2*m.Speed); reachable {
					consider(j, min(free, coins+next.coins), turns+leg.turns, steps+leg.steps, visited|bit, count+1)
				}
			}
		}
		consider(i, first.coins, firstLeg.turns, firstLeg.steps, uint16(1)<<i, 1)
	}
	return best
}

func (b *planner) knownDistancesFrom(start point, limit int, danger map[point]bool) map[point]int {
	dist := map[point]int{start: 0}
	queue := []point{start}
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		if dist[p] == limit {
			continue
		}
		for _, d := range directions {
			q := p.add(d)
			if _, seen := dist[q]; seen || !b.floor[q] || b.walls[q] || danger[q] || b.forbidden[[2]point{p, q}] {
				continue
			}
			dist[q] = dist[p] + 1
			queue = append(queue, q)
		}
	}
	return dist
}
