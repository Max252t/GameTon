package main

import (
	"cmp"
	"math"
	"slices"
)

type point [2]int

var directions = []point{{0, -1}, {1, 0}, {0, 1}, {-1, 0}}
var heading = map[string]point{"up": {0, -1}, "right": {1, 0}, "down": {0, 1}, "left": {-1, 0}}

func (p point) add(d point) point { return point{p[0] + d[0], p[1] + d[1]} }
func (p point) sub(q point) point { return point{p[0] - q[0], p[1] - q[1]} }
func (p point) inside(size point) bool {
	return p[0] >= 0 && p[1] >= 0 && p[0] < size[0] && p[1] < size[1]
}

func (p point) centerDistance(size point) float64 {
	return math.Hypot(float64(p[0]-size[0]/2), float64(p[1]-size[1]/2))
}

type mouse struct {
	ID, Facing                  string
	Position                    point
	Speed, HP                   int
	Pocket                      struct{ Cheese, Coins int }
	Equipment                   struct{ Belt, Boots, Armor, Cap int }
	DashCooldown, ImmunityTurns int
	SeenBy                      []string
}
type moveResult struct {
	MouseID, Reason  string
	Steps, Requested int
	Position         point
	Alive            bool
}

type lootBag struct {
	Position point
	Coins    int
}

type visibleTrap struct {
	Position point
	Facing   string
}

type arena struct {
	RoundID                                      string
	TurnNo                                       int
	NextTurnIn                                   float64
	Size                                         point
	Mice, Enemy                                  []mouse
	Cells, Walls, EvacuationCells, Coins, Cheese []point
	Bags                                         []lootBag
	Traps                                        []visibleTrap
	Moves                                        []moveResult
}
type action struct {
	ID     string  `json:"id"`
	Path   []point `json:"path,omitempty"`
	Heal   int     `json:"heal,omitempty"`
	Target string  `json:"target,omitempty"`
	Boost  bool    `json:"boost,omitempty"`
	Facing string  `json:"facing,omitempty"`
}

const (
	coinValue       = 30 // Exploration priorities when a delivery cannot yet be planned.
	cheeseValue     = 10
	bagValue        = 16
	coinMemoryTurns = 8
)

type command struct {
	RoundID string   `json:"roundId"`
	TurnNo  int      `json:"turnNo"`
	Mice    []action `json:"mice"`
}
type planner struct {
	round               string
	lastTurn            int
	lastPaths           map[string][]point
	lastStarts          map[string]point
	lastHP              map[string]int
	trapRearms          map[point]int
	balls               map[point]ballForecast
	recentDanger        map[point]int
	coinSeen            map[point]observedCoins
	floor, walls, exits map[point]bool
	visits              map[point]int
	forbidden           map[[2]point]bool
}

type observedCoins struct{ count, turn int }

func (b *planner) plan(a arena) command {
	if b.floor == nil || b.round != a.RoundID {
		*b = planner{
			round: a.RoundID, lastTurn: -1,
			floor: make(map[point]bool), walls: make(map[point]bool), exits: make(map[point]bool),
			visits: make(map[point]int), forbidden: make(map[[2]point]bool),
			trapRearms: make(map[point]int), coinSeen: make(map[point]observedCoins),
			balls: make(map[point]ballForecast), recentDanger: make(map[point]int),
		}
	}
	if b.lastTurn+1 == a.TurnNo {
		b.rememberDanger(a)
		for _, r := range a.Moves {
			path, sent := b.lastPaths[r.MouseID]
			if !sent {
				continue
			}
			// A lethal "trap" result can also be a moving ball.
			if r.Reason == "teleport" || (r.Reason == "trap" && r.Alive) {
				if r.Steps >= 0 && r.Steps <= len(path) {
					entrance := b.lastStarts[r.MouseID]
					if r.Steps > 0 {
						entrance = path[r.Steps-1]
					}
					b.trapRearms[entrance] = b.lastTurn + 6
				}
			}
			if r.Steps < 0 || r.Steps >= len(path) {
				continue
			}
			next := path[r.Steps]
			switch r.Reason {
			case "spawn":
				b.forbidden[[2]point{r.Position, next}] = true
			case "wall", "border":
				b.walls[next] = true
			}
		}
	} else {
		clear(b.balls)
	}
	b.lastPaths = map[string][]point{}
	b.lastStarts = map[string]point{}
	b.lastHP = map[string]int{}
	b.lastTurn = a.TurnNo
	for _, p := range a.Cells {
		b.floor[p] = true
		delete(b.coinSeen, p)
	}
	for _, m := range a.Mice {
		delete(b.coinSeen, m.Position)
	}
	for _, p := range a.Walls {
		b.walls[p] = true
	}
	for _, p := range a.EvacuationCells {
		b.exits[p] = true
		b.floor[p] = true
	}
	loot := map[point]int{}
	visibleCoins := map[point]int{}
	for _, p := range a.Coins {
		b.floor[p] = true
		visibleCoins[p]++
	}
	for _, bag := range a.Bags {
		b.floor[bag.Position] = true
		if bag.Coins > 0 {
			visibleCoins[bag.Position] += bag.Coins
		}
	}
	for p, count := range visibleCoins {
		b.coinSeen[p] = observedCoins{count, a.TurnNo}
	}
	for p, seen := range b.coinSeen {
		if a.TurnNo-seen.turn > coinMemoryTurns {
			delete(b.coinSeen, p)
			continue
		}
		loot[p] = coinValue
	}
	for _, p := range a.Cheese {
		if loot[p] == 0 {
			loot[p] = cheeseValue
		}
	}
	for _, bag := range a.Bags {
		if loot[bag.Position] == 0 && b.visits[bag.Position] == 0 {
			loot[bag.Position] = bagValue
		}
	}
	team := turnPlan{
		reserved: make(map[point]bool), goals: make(map[point]bool), unsafeEnd: make(map[point]bool),
		loot: loot, traffic: make(map[point]int), plannedHits: make(map[string]int),
	}
	fixedDanger := make(map[point]bool)
	for p, turn := range b.trapRearms {
		if turn <= a.TurnNo {
			fixedDanger[p] = true
		} else if turn == a.TurnNo+1 {
			// Safe to cross now, but a mouse ending here gets hit next turn.
			team.unsafeEnd[p] = true
		}
	}
	for _, m := range a.Mice {
		team.reserved[m.Position] = true
		b.floor[m.Position] = true
		b.visits[m.Position]++
	}
	for _, m := range a.Enemy {
		team.reserved[m.Position] = true
		b.floor[m.Position] = true
	}
	team.forecast = b.forecastRoutes(a, fixedDanger)
	if len(team.forecast.dangerByTurn) > 1 {
		for p := range team.forecast.dangerByTurn[1] {
			team.unsafeEnd[p] = true
		}
	}
	for p := range team.unsafeEnd {
		if !b.exits[p] {
			team.reserved[p] = true
		}
	}
	for p, until := range b.recentDanger {
		if until <= a.TurnNo {
			delete(b.recentDanger, p)
		}
	}
	c := command{a.RoundID, a.TurnNo, []action{}}
	turnsLeft := max(1, plannedRoundTurns-a.TurnNo)
	type priority struct {
		slack, risk int
		threats     dashThreats
	}
	priorities := make(map[string]priority, len(a.Mice))
	for _, m := range a.Mice {
		threats := b.incomingDashes(m, a.Enemy, fixedDanger)
		p := priority{slack: turnsLeft, risk: threats.damage(m, m.Facing) * 100 / max(1, m.HP), threats: threats}
		if eta, ok := team.forecast.exitFrom(m.Position, m.Speed, 0); ok && eta.turns <= turnsLeft {
			p.slack -= eta.turns
		}
		priorities[m.ID] = p
	}
	// With the same cargo, give tight deliveries priority. When their slack
	// matches, secure the cargo with the most immediate risk first.
	order := slices.Clone(a.Mice)
	slices.SortStableFunc(order, func(x, y mouse) int {
		if coins := cmp.Compare(y.Pocket.Coins, x.Pocket.Coins); coins != 0 || x.Pocket.Coins == 0 {
			return coins
		}
		px, py := priorities[x.ID], priorities[y.ID]
		if slack := cmp.Compare(px.slack, py.slack); slack != 0 {
			return slack
		}
		if risk := cmp.Compare(py.risk, px.risk); risk != 0 {
			return risk
		}
		return cmp.Compare(x.HP, y.HP)
	})
	for _, m := range order {
		act, stops := b.chooseAction(a, m, team, priorities[m.ID].threats)
		walked := act.Path
		if act.Target != "" {
			// A dash ends one cell short of its final command coordinate.
			walked = walked[:len(walked)-1]
		}
		if len(walked) != 0 {
			for _, p := range walked {
				team.traffic[p]++
			}
			team.reserved[walked[len(walked)-1]] = true
			for _, stop := range stops {
				if !b.exits[stop] {
					team.goals[stop] = true
				}
			}
		}
		b.lastPaths[m.ID] = walked
		b.lastStarts[m.ID] = m.Position
		b.lastHP[m.ID] = m.HP
		c.Mice = append(c.Mice, act)
	}
	return c
}

// Search backwards because entry into a spawn can be forbidden in just one direction.
func (b *planner) distanceToExits(danger map[point]bool) map[point]int {
	dist := map[point]int{}
	var queue []point
	for p := range b.exits {
		if !danger[p] {
			dist[p] = 0
			queue = append(queue, p)
		}
	}
	for i := 0; i < len(queue); i++ {
		p := queue[i]
		for _, d := range directions {
			q := p.add(d)
			if _, ok := dist[q]; ok || !b.floor[q] || b.walls[q] || danger[q] || b.forbidden[[2]point{q, p}] {
				continue
			}
			dist[q] = dist[p] + 1
			queue = append(queue, q)
		}
	}
	return dist
}

type delivery struct {
	stop                            point
	points, turns, remaining, total int
	risk                            int
	pickups                         [3]point
	count                           int
}

// Prefer points per turn. Break ties in favor of earlier delivery, then a short
// route that makes as much progress as possible on the current move.
func (d delivery) better(other delivery, endgame bool) bool {
	if other.turns == 0 {
		return true
	}
	if endgame && d.points != other.points {
		return d.points > other.points
	}
	// Clearing the squad and returning from spawn has a cost, so a modest
	// detour for a fuller pocket can beat an immediate low-value evacuation.
	if left, right := d.points*(other.turns+1), other.points*(d.turns+1); left != right {
		return left > right
	}
	if d.turns != other.turns {
		return d.turns < other.turns
	}
	if d.risk != other.risk {
		return d.risk < other.risk
	}
	if d.total != other.total {
		return d.total < other.total
	}
	return d.remaining < other.remaining
}

const plannedRoundTurns = 900 // Nominal length in the rules. Turn numbers start at zero.

type turnPlan struct {
	reserved, goals, unsafeEnd map[point]bool
	loot, traffic              map[point]int
	plannedHits                map[string]int
	forecast                   routeForecast
}

func (b *planner) chooseAction(a arena, m mouse, team turnPlan, threats dashThreats) (action, []point) {
	act := action{ID: m.ID}
	forecast := team.forecast
	danger := forecast.current
	canStay := !danger[m.Position] && !team.unsafeEnd[m.Position]
	vulnerable := m.HP <= 50 || m.HP <= 75 && m.Equipment.Cap == 0
	needsHeal := vulnerable && m.Pocket.Cheese > 0 && canStay
	turnsLeft := max(1, plannedRoundTurns-a.TurnNo)
	localRange := max(64, 8*m.Speed)
	parent := map[point]point{m.Position: m.Position}
	dist := map[point]int{m.Position: 0}
	penalty := make(map[point]int)
	queue := []point{m.Position}
	best, score := m.Position, math.Inf(-1)
	hasTarget := false
	var bank delivery
	var pickups []pickup
	free := max(0, 5+2*m.Equipment.Belt-m.Pocket.Coins)
	if len(forecast.dangerByTurn) != 0 && m.Pocket.Coins > 0 && !needsHeal && canStay {
		if eta, ok := forecast.exitFrom(m.Position, m.Speed, 1); ok && eta.turns+1 <= turnsLeft {
			bank = delivery{stop: m.Position, points: 15 * m.Pocket.Coins, turns: eta.turns + 1, remaining: eta.steps, total: eta.steps}
		}
	}
	// Continue beyond the local range to get out of explored cul-de-sacs.
	// Bound work on large open maps even when there is no reachable frontier.
	for i := 0; i < len(queue) && i < 8192 && m.Speed > 0; i++ {
		p := queue[i]
		if dist[p] >= m.Speed && (needsHeal || free == 0 && bank.turns > 0) {
			break
		}
		if dist[p] >= localRange && hasTarget {
			break
		}
		for _, d := range directions {
			q := p.add(d)
			steps := dist[p] + 1
			oldSteps, seen := dist[q]
			if seen && oldSteps < steps || !q.inside(a.Size) || b.walls[q] || b.forbidden[[2]point{p, q}] || danger[q] {
				continue
			}
			// Among equally short paths, prefer less traffic on this turn
			// and avoid recent impacts until their risk marker expires.
			cost := penalty[p]
			if steps <= m.Speed {
				cost += 3 * team.traffic[q]
			}
			if b.recentDanger[q] > a.TurnNo+(steps-1)/m.Speed && m.Equipment.Cap == 0 {
				cost += 18
			}
			if seen && penalty[q] <= cost {
				continue
			}
			penalty[q] = cost
			parent[q] = p
			dist[q] = steps
			if !seen && b.floor[q] {
				queue = append(queue, q)
			}
			if team.reserved[q] || team.goals[q] {
				continue
			}

			value, coins := team.loot[q], 0
			if value == coinValue {
				coins = min(free, b.coinSeen[q].count)
				value = coinValue * min(coins, 4)
			}
			if value == cheeseValue && m.Pocket.Cheese >= 2+2*m.Equipment.Belt {
				value = 0
			}
			if value == cheeseValue && vulnerable && m.Pocket.Cheese == 0 {
				value += 30
			}
			remaining, canExit := forecast.openExit[q]
			if canExit && steps <= m.Speed && (m.Pocket.Coins > 0 || turnsLeft <= 2 && remaining == 0) {
				eta, reachable := forecast.exitFrom(q, m.Speed, 1)
				turns := 1 + eta.turns
				if reachable && turns <= turnsLeft && (!needsHeal || turns == 1) {
					option := delivery{stop: q, points: max(1, 15*m.Pocket.Coins), turns: turns, remaining: eta.steps, total: steps + eta.steps, risk: cost}
					if option.better(bank, turnsLeft <= 4) {
						bank = option
					}
				}
			}
			if !seen && canExit && coins > 0 && !b.exits[q] && steps <= 4*m.Speed && !needsHeal {
				if time := moveTurns(steps, m.Speed) + moveTurns(remaining, m.Speed); time <= turnsLeft {
					pickups = append(pickups, pickup{cell: q, coins: coins, steps: steps, exit: remaining})
				}
			}
			if !b.floor[q] {
				value += 12
			}
			// A nearby empty cell is only a fallback. Backtrack to a real
			// target even when it temporarily increases distance to the center.
			if b.exits[q] && m.Pocket.Coins == 0 {
				continue
			}
			target := value > 0 || b.exits[q]
			if hasTarget && !target {
				continue
			}
			// On the outer ring, running along the circumference can reduce
			// Manhattan distance without actually moving inward.
			rank := float64(value-cost) - 0.5*float64(steps) - 2*q.centerDistance(a.Size) - 4*float64(b.visits[q])
			if (target && !hasTarget) || rank > score {
				best, score = q, rank
				hasTarget = target
			}
		}
	}
	bank = b.planPickups(m, pickups, parent, penalty, team, turnsLeft, bank)
	if canStay {
		if defense := threats.defensiveAction(m); defense.ID != "" {
			return defense, nil
		}
	}
	if bank.turns == 0 && team.loot[best] != coinValue && !needsHeal {
		if dash, stop := b.chooseDash(m, a.Enemy, dist, team); dash.Target != "" {
			dash.Path = append(route(parent, m.Position, stop), dash.Path...)
			return dash, nil
		}
	}
	stops := []point{best}
	if bank.turns > 0 {
		best = bank.stop
		stops = bank.pickups[:bank.count]
	} else if needsHeal {
		act.Heal = 1
		return act, nil
	}
	path := route(parent, m.Position, best)
	path = path[:min(len(path), m.Speed)]
	for len(path) > 0 && (team.reserved[path[len(path)-1]] || team.goals[path[len(path)-1]]) {
		path = path[:len(path)-1]
	}
	act.Path = path
	return act, stops
}

func route(parent map[point]point, start, end point) []point {
	var path []point
	for p := end; p != start; p = parent[p] {
		path = append(path, p)
	}
	slices.Reverse(path)
	return path
}
