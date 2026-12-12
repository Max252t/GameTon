package main

import "slices"

func dashRange(m mouse) int {
	return 11 + 2*m.Equipment.Boots
}

func hitDamage(attacker, defender string) int {
	if attacker == defender {
		return 50
	}
	if heading[attacker].add(heading[defender]) == (point{}) {
		return 20
	}
	return 30
}

// Walking happens after hits. A turn in place can change a fatal hit
// into a frontal hit before the opponent's dash resolves.
func (b *planner) defensiveTurn(m mouse, enemies []mouse) string {
	if m.ImmunityTurns > 0 || m.Equipment.Armor > 0 || m.HP <= 20 || m.HP > 50 {
		return ""
	}
	opposite := map[string]string{"up": "down", "down": "up", "left": "right", "right": "left"}
	for _, enemy := range enemies {
		if enemy.DashCooldown > 0 || hitDamage(enemy.Facing, m.Facing) < m.HP {
			continue
		}
		d, ok := heading[enemy.Facing]
		offset := m.Position.sub(enemy.Position)
		if !ok || offset[0]*d[0]+offset[1]*d[1] < 0 {
			continue
		}
		stop := m.Position.sub(d)
		if !b.floor[stop] || b.walls[stop] {
			continue
		}
		delta := stop.sub(enemy.Position)
		reach := dashRange(enemy)
		if enemy.Pocket.Cheese > 0 {
			reach += 3
		}
		if max(delta[0], -delta[0])+max(delta[1], -delta[1]) <= reach {
			return opposite[enemy.Facing]
		}
	}
	return ""
}

// dist contains routes through known corridors, with predicted hazards removed.
// The final target coordinate is a marker, so only the preceding steps cost range.
func (b *planner) chooseDash(m mouse, enemies []mouse, dist map[point]int, team turnPlan) (action, point) {
	d, ok := heading[m.Facing]
	if !ok || m.DashCooldown != 0 {
		return action{}, point{}
	}
	var best action
	var landing point
	var bestScore, bestDamage int
	for _, enemy := range enemies {
		if enemy.ImmunityTurns > 0 || enemy.Equipment.Armor > 0 || enemy.ID == "" || !slices.Contains(enemy.SeenBy, m.ID) {
			continue
		}
		stop := enemy.Position.sub(d)
		steps, reachable := dist[stop]
		if !reachable || !b.floor[stop] || (team.reserved[stop] && stop != m.Position) {
			continue
		}
		if stop == m.Position && (team.danger[stop] || team.unsafeEnd[stop]) {
			continue
		}
		previous, alreadyHit := team.plannedHits[enemy.ID]
		if previous >= enemy.HP {
			continue
		}
		damage := hitDamage(m.Facing, enemy.Facing)
		lethal := previous+damage >= enemy.HP
		if !lethal && (m.Pocket.Coins > 0 || m.ImmunityTurns > 0) {
			continue
		}
		boost := steps > dashRange(m)
		if boost && (!lethal || m.Pocket.Cheese == 0 || steps > dashRange(m)+3) {
			continue
		}
		score := damage - steps
		if lethal {
			score += 100
		}
		if alreadyHit {
			score += 20
		}
		if score > bestScore {
			bestScore, bestDamage = score, damage
			landing = stop
			best = action{ID: m.ID, Target: enemy.ID, Boost: boost, Path: []point{enemy.Position}}
		}
	}
	if best.Target != "" {
		team.plannedHits[best.Target] += bestDamage
	}
	return best, landing
}
