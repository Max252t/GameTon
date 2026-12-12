package main

import "time"

type strategyMode string

const (
	baselineStrategy strategyMode = "baseline"
	directStrategy   strategyMode = "direct"
	deliveryStrategy strategyMode = "delivery"
)

func (s strategyMode) valid() bool {
	return s == baselineStrategy || s == directStrategy || s == deliveryStrategy
}

func (b *planner) timeLeft(a arena) int {
	if a.TurnsRemaining > 0 {
		return a.TurnsRemaining
	}
	return max(1, plannedRoundTurns-a.TurnNo)
}

func (b *planner) outOfTime() bool {
	return !b.deadline.IsZero() && !time.Now().Before(b.deadline)
}

func scoutPriority(id, scout string) int {
	if id == scout {
		return 0
	}
	return 1
}

func nearbyFrontierPenalty(p point, chosen []point) float64 {
	penalty := 0.0
	for _, goal := range chosen {
		d := p.sub(goal)
		steps := max(d[0], -d[0]) + max(d[1], -d[1])
		penalty = max(penalty, float64(3*max(0, 12-steps)))
	}
	return penalty
}

func allowDeliveryDetour(m mouse, direct, option delivery, turnsLeft int) bool {
	if direct.turns == 0 || m.Pocket.Coins == 0 {
		return true
	}
	// Protect already collected coins. A healthy carrier can take one extra
	// turn only if the detour has spare time and no additional path risk.
	if option.points <= direct.points || option.risk > direct.risk {
		return false
	}
	if option.turns <= direct.turns {
		return true
	}
	return m.HP > 75 && option.turns == direct.turns+1 &&
		option.turns+2 <= turnsLeft && option.points-direct.points >= 30
}
