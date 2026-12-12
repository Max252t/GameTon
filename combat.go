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

type dashThreats []string

func (b *planner) incomingDashes(m mouse, enemies []mouse, fixedDanger map[point]bool) dashThreats {
	if m.ImmunityTurns > 0 {
		return nil
	}
	var threats dashThreats
	for _, enemy := range enemies {
		if enemy.DashCooldown > 0 || fixedDanger[enemy.Position] {
			continue
		}
		d, ok := heading[enemy.Facing]
		offset := m.Position.sub(enemy.Position)
		if !ok || offset[0]*d[0]+offset[1]*d[1] < 0 {
			continue
		}
		stop := m.Position.sub(d)
		if !b.floor[stop] || b.walls[stop] || fixedDanger[stop] {
			continue
		}
		delta := stop.sub(enemy.Position)
		reach := dashRange(enemy)
		if enemy.Pocket.Cheese > 0 {
			reach += 3
		}
		if max(delta[0], -delta[0])+max(delta[1], -delta[1]) > reach {
			continue
		}
		if _, reachable := b.knownDistancesFrom(enemy.Position, reach, fixedDanger)[stop]; reachable {
			threats = append(threats, enemy.Facing)
		}
	}
	return threats
}

func (t dashThreats) damage(m mouse, facing string) int {
	total, weakest := 0, 50
	for _, attacker := range t {
		damage := hitDamage(attacker, facing)
		total += damage
		weakest = min(weakest, damage)
	}
	if len(t) != 0 && m.Equipment.Armor > 0 {
		total -= weakest
	}
	return total
}

// Heal and turn resolve before hits, while ordinary movement and evacuation
// resolve afterwards. Only give up a move if the defense prevents death.
func (t dashThreats) defensiveAction(m mouse) action {
	damage := t.damage(m, m.Facing)
	if damage < m.HP {
		return action{}
	}
	for cheese := 1; cheese <= m.Pocket.Cheese; cheese++ {
		if min(100, m.HP+50*cheese) > damage {
			return action{ID: m.ID, Heal: cheese}
		}
	}
	bestFace, bestDamage := "", m.HP
	for _, facing := range []string{"up", "right", "down", "left"} {
		if damage := t.damage(m, facing); damage < bestDamage {
			bestFace, bestDamage = facing, damage
		}
	}
	if bestFace != "" {
		return action{ID: m.ID, Facing: bestFace}
	}
	return action{}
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
		if !reachable || !b.floor[stop] || ((team.reserved[stop] || team.goals[stop]) && stop != m.Position) {
			continue
		}
		if stop == m.Position && (team.forecast.current[stop] || team.unsafeEnd[stop]) {
			continue
		}
		previous, alreadyHit := team.plannedHits[enemy.ID]
		if previous >= enemy.HP {
			continue
		}
		damage := hitDamage(m.Facing, enemy.Facing)
		lethal := previous+damage >= enemy.HP
		if !lethal && (b.strategy == deliveryStrategy || m.Pocket.Coins > 0 || m.ImmunityTurns > 0) {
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
