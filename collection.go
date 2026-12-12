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
func (b *planner) planPickups(m mouse, pickups []pickup, parent map[point]point, reserved, danger map[point]bool, turnsLeft int, best delivery) delivery {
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
	legs := make([]map[point]int, len(pickups))
	if free > 1 && len(pickups) > 1 {
		for i, target := range pickups {
			legs[i] = b.pickupDistances(target.cell, 2*m.Speed, danger)
		}
	}

	for i, first := range pickups {
		path := route(parent, m.Position, first.cell)
		prefix := min(len(path), m.Speed)
		for prefix > 0 && (reserved[path[prefix-1]] || b.exits[path[prefix-1]]) {
			prefix--
		}
		if prefix == 0 {
			continue
		}
		firstTurns := 1 + moveTurns(first.steps-prefix, m.Speed)
		var consider func(int, int, int, int, uint16, int)
		consider = func(index, coins, turns, steps int, visited uint16, stops int) {
			last := pickups[index]
			totalTurns := turns + moveTurns(last.exit, m.Speed)
			if totalTurns > turnsLeft {
				return
			}
			option := delivery{
				stop: path[prefix-1], goal: first.cell, points: 15 * (m.Pocket.Coins + coins),
				turns: totalTurns, remaining: last.exit, total: steps + last.exit,
			}
			if option.better(best, turnsLeft <= 4) {
				best = option
			}
			if coins >= free || stops == 3 {
				return
			}
			for j, next := range pickups {
				bit := uint16(1) << j
				leg, reachable := legs[index][next.cell]
				if visited&bit == 0 && reachable {
					consider(j, min(free, coins+next.coins), turns+moveTurns(leg, m.Speed), steps+leg, visited|bit, stops+1)
				}
			}
		}
		consider(i, first.coins, firstTurns, first.steps, uint16(1)<<i, 1)
	}
	return best
}

func (b *planner) pickupDistances(start point, limit int, danger map[point]bool) map[point]int {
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
