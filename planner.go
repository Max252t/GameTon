package main

import (
	"cmp"
	"math"
	"slices"
	"time"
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
	MouseID, Reason, Action string
	Steps, Requested        int
	Position                point
	Alive                   bool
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
	TurnsRemaining                               int `json:"-"`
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
	strategy            strategyMode
	deadline            time.Time
	intents             map[string]mouseIntent
	loadedWithoutRoute  int
	scout               string
	evacObserved        bool
	round               string
	lastTurn            int
	lastPaths           map[string][]point
	lastStarts          map[string]point
	lastHP              map[string]int
	trapRearms          map[point]int
	hatches             map[point]bool
	balls               map[point]ballForecast
	recentDanger        map[point]int
	coinSeen            map[point]observedCoins
	cheeseSeen          map[point]int
	floor, walls, exits map[point]bool
	visits              map[point]int
	traversed           map[point]bool
	forbidden           map[[2]point]bool
	collisions          map[[2]point]collisionBlock
}

type observedCoins struct{ count, turn int }

type collisionBlock struct {
	until    int
	occupied bool
	enemy    bool
}

func (b *planner) plan(a arena) command {
	if b.floor == nil || b.round != a.RoundID {
		*b = planner{
			strategy: b.strategy, deadline: b.deadline,
			round: a.RoundID, lastTurn: -1,
			floor: make(map[point]bool), walls: make(map[point]bool), exits: make(map[point]bool),
			visits: make(map[point]int), forbidden: make(map[[2]point]bool),
			trapRearms: make(map[point]int), coinSeen: make(map[point]observedCoins),
			cheeseSeen: make(map[point]int),
			hatches:    make(map[point]bool),
			balls:      make(map[point]ballForecast), recentDanger: make(map[point]int),
			traversed:  make(map[point]bool),
			collisions: make(map[[2]point]collisionBlock),
		}
	}
	positions := make(map[point]bool, len(a.Mice)+len(a.Enemy))
	enemies := make(map[point]bool, len(a.Enemy))
	for _, m := range a.Mice {
		positions[m.Position] = true
	}
	for _, m := range a.Enemy {
		positions[m.Position] = true
		enemies[m.Position] = true
	}
	for edge, block := range b.collisions {
		if block.occupied && !positions[edge[1]] || !block.occupied && block.until <= a.TurnNo ||
			block.enemy && !enemies[edge[1]] {
			delete(b.collisions, edge)
		}
	}
	if b.lastTurn+1 == a.TurnNo {
		b.rememberDanger(a)
		for _, r := range a.Moves {
			path, sent := b.lastPaths[r.MouseID]
			if !sent {
				continue
			}
			if r.Steps > 0 && r.Steps <= len(path) {
				for _, p := range path[:r.Steps] {
					b.traversed[p] = true
					if b.strategy.valid() && b.strategy != baselineStrategy {
						b.floor[p] = true
					}
				}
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
			case "collision":
				if transition := next.sub(r.Position); slices.Contains(directions, transition) {
					b.collisions[[2]point{r.Position, next}] = collisionBlock{
						until: a.TurnNo + 2, occupied: positions[next], enemy: enemies[next],
					}
				}
			}
		}
	} else {
		clear(b.balls)
	}
	b.lastPaths = map[string][]point{}
	b.lastStarts = map[string]point{}
	b.lastHP = map[string]int{}
	b.intents = make(map[string]mouseIntent, len(a.Mice))
	b.lastTurn = a.TurnNo
	for _, p := range a.Cells {
		b.floor[p] = true
		delete(b.coinSeen, p)
		delete(b.cheeseSeen, p)
	}
	for _, m := range a.Mice {
		delete(b.coinSeen, m.Position)
		delete(b.cheeseSeen, m.Position)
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
		b.floor[p] = true
		b.cheeseSeen[p] = a.TurnNo
		if loot[p] == 0 {
			loot[p] = cheeseValue
		}
	}
	for p, turn := range b.cheeseSeen {
		if a.TurnNo-turn > 30 {
			delete(b.cheeseSeen, p)
		} else if b.strategy == deliveryStrategy && loot[p] == 0 {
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
		opening: make(map[point]bool), blockedCells: make(map[point]bool),
		firstExitClaimed: b.evacObserved,
	}
	for edge, block := range b.collisions {
		if block.enemy {
			team.blockedCells[edge[1]] = true
		}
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
		b.traversed[m.Position] = true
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
	turnsLeft := b.timeLeft(a)
	type priority struct {
		slack, risk int
		threats     dashThreats
	}
	priorities := make(map[string]priority, len(a.Mice))
	b.loadedWithoutRoute = 0
	for _, m := range a.Mice {
		threats := b.incomingDashes(m, a.Enemy, fixedDanger)
		p := priority{slack: turnsLeft, risk: threats.damage(m, m.Facing) * 100 / max(1, m.HP), threats: threats}
		if eta, ok := team.forecast.exitFrom(m.Position, m.Speed, 0); ok && eta.turns <= turnsLeft {
			p.slack -= eta.turns
		} else if m.Pocket.Coins > 0 {
			b.loadedWithoutRoute++
		}
		priorities[m.ID] = p
	}
	// With the same cargo, give tight deliveries priority. When their slack
	// matches, secure the cargo with the most immediate risk first.
	order := slices.Clone(a.Mice)
	// Keep one mouse looking inward while the rest convert nearby sightings
	// into actual pickups. Once we have an exit all mice can collect.
	if b.strategy.valid() && b.strategy != baselineStrategy && len(b.exits) == 0 && len(order) > 1 {
		bestDistance := math.Inf(1)
		for _, m := range order {
			if m.Pocket.Coins != 0 || m.HP <= 25 {
				continue
			}
			if m.ID == b.scout {
				team.scout = m.ID
				break
			}
			if distance := m.Position.centerDistance(a.Size); distance < bestDistance {
				team.scout, bestDistance = m.ID, distance
			}
		}
	}
	b.scout = team.scout
	team.carriersNeedPassage = b.loadedWithoutRoute > 0
	slices.SortStableFunc(order, func(x, y mouse) int {
		if coins := cmp.Compare(y.Pocket.Coins, x.Pocket.Coins); coins != 0 {
			return coins
		}
		if x.Pocket.Coins == 0 {
			return cmp.Compare(scoutPriority(x.ID, team.scout), scoutPriority(y.ID, team.scout))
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
		if b.outOfTime() {
			break
		}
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
			if b.exits[walked[len(walked)-1]] {
				team.firstExitClaimed = true
			}
			for _, stop := range stops {
				if !b.exits[stop] {
					team.goals[stop] = true
				}
			}
			if intent := b.intents[m.ID]; intent.Kind == "explore" && intent.Target != nil {
				team.frontiers = append(team.frontiers, *intent.Target)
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
	opening                    map[point]bool
	blockedCells               map[point]bool
	loot, traffic              map[point]int
	plannedHits                map[string]int
	forecast                   routeForecast
	scout                      string
	frontiers                  []point
	carriersNeedPassage        bool
	firstExitClaimed           bool
}

func (b *planner) chooseAction(a arena, m mouse, team turnPlan, threats dashThreats) (action, []point) {
	act := action{ID: m.ID}
	improved := b.strategy.valid() && b.strategy != baselineStrategy
	forecast := team.forecast
	danger := forecast.current
	canStay := !danger[m.Position] && !team.unsafeEnd[m.Position]
	vulnerable := m.HP <= 50 || m.HP <= 75 && m.Equipment.Cap == 0
	needsHeal := vulnerable && m.Pocket.Cheese > 0 && canStay
	turnsLeft := b.timeLeft(a)
	localRange := max(64, 8*m.Speed)
	parent := map[point]point{m.Position: m.Position}
	dist := map[point]int{m.Position: 0}
	penalty := make(map[point]int)
	queue := []point{m.Position}
	best, score := m.Position, math.Inf(-1)
	hasTarget := false
	bestClass := 0
	var bank delivery
	var pickups []pickup
	var hatch, hatchFrom point
	hatchRank := math.Inf(1)
	_, hasExitRoute := forecast.openExit[m.Position]
	canOpenHatch := b.strategy == deliveryStrategy && m.Pocket.Coins == 0 &&
		(m.Equipment.Cap > 0 || m.HP > 50) &&
		(m.ID == team.scout || team.carriersNeedPassage && !hasExitRoute && len(b.exits) > 0)
	free := max(0, 5+2*m.Equipment.Belt-m.Pocket.Coins)
	if len(forecast.dangerByTurn) != 0 && m.Pocket.Coins > 0 && !needsHeal && canStay {
		if eta, ok := forecast.exitFrom(m.Position, m.Speed, 1); ok && eta.turns+1 <= turnsLeft {
			bank = delivery{stop: m.Position, points: 15 * m.Pocket.Coins, turns: eta.turns + 1, remaining: eta.steps, total: eta.steps}
		}
	}
	// Continue beyond the local range to get out of explored cul-de-sacs.
	// Bound work on large open maps even when there is no reachable frontier.
	for i := 0; i < len(queue) && i < 8192 && m.Speed > 0; i++ {
		if i%64 == 0 && b.outOfTime() {
			break
		}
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
			if seen && oldSteps < steps || !q.inside(a.Size) || b.walls[q] || b.forbidden[[2]point{p, q}] {
				continue
			}
			if improved && steps <= m.Speed {
				if _, blocked := b.collisions[[2]point{p, q}]; blocked || team.blockedCells[q] {
					continue
				}
			}
			if danger[q] {
				if canOpenHatch && steps <= m.Speed && q != m.Position && b.hatches[q] &&
					forecast.fixed[q] && !team.opening[q] {
					rank := q.centerDistance(a.Size) + float64(steps)
					if rank < hatchRank {
						hatch, hatchFrom, hatchRank = q, p, rank
					}
				}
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
			if improved && m.Pocket.Coins > 0 && m.HP <= 75 && m.Equipment.Cap == 0 && !b.traversed[q] {
				cost += 2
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
			if b.strategy == deliveryStrategy && m.Pocket.Coins > 0 && !hasExitRoute &&
				(team.loot[q] == coinValue || team.loot[q] == bagValue) {
				value, coins = 0, 0
			}
			remaining, canExit := forecast.openExit[q]
			earlyEmptyExit := b.strategy == deliveryStrategy && !team.firstExitClaimed && remaining == 0
			if canExit && steps <= m.Speed && (m.Pocket.Coins > 0 || (turnsLeft <= 2 || earlyEmptyExit) && remaining == 0) {
				eta, reachable := forecast.exitFrom(q, m.Speed, 1)
				turns := 1 + eta.turns
				if reachable && turns <= turnsLeft && (!needsHeal || turns == 1) {
					option := delivery{stop: q, points: max(1, 15*m.Pocket.Coins), turns: turns, remaining: eta.steps, total: steps + eta.steps, risk: cost}
					better := option.better(bank, turnsLeft <= 4)
					if improved && m.Pocket.Coins > 0 && bank.turns > 0 && turns != bank.turns {
						better = turns < bank.turns
					}
					if better {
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
			class := 0
			if target {
				class = 1
			}
			if improved && m.Pocket.Coins == 0 &&
				(m.ID != team.scout || b.strategy == directStrategy && steps <= m.Speed) &&
				(coins > 0 || team.loot[q] == bagValue && steps <= 2*m.Speed) {
				class = 2
			}
			if improved && m.Pocket.Coins > 0 && m.HP <= 50 && m.Pocket.Cheese == 0 &&
				team.loot[q] == cheeseValue && steps <= 4*m.Speed {
				class = 3
			}
			if class < bestClass {
				continue
			}
			// On the outer ring, running along the circumference can reduce
			// Manhattan distance without actually moving inward.
			rank := float64(value-cost) - 0.5*float64(steps) - 2*q.centerDistance(a.Size) - 4*float64(b.visits[q])
			if improved && m.Pocket.Coins == 0 && value == 12 && !b.floor[q] {
				rank -= nearbyFrontierPenalty(q, team.frontiers)
			}
			if class > bestClass || rank > score {
				best, score = q, rank
				bestClass = class
				hasTarget = target
			}
		}
	}
	if !b.outOfTime() && (!improved || b.strategy == deliveryStrategy || m.Pocket.Coins == 0 && bank.turns == 0) {
		bank = b.planPickups(m, pickups, parent, penalty, team, turnsLeft, bank)
	}
	if canStay {
		if defense := threats.defensiveAction(m); defense.ID != "" {
			b.intents[m.ID] = mouseIntent{Kind: "survive_incoming_dash"}
			return defense, nil
		}
	}
	if bank.turns == 0 && !needsHeal && !math.IsInf(hatchRank, 1) &&
		(bestClass < 2 && (b.floor[best] || best.centerDistance(a.Size) >= hatch.centerDistance(a.Size))) {
		act.Path = append(route(parent, m.Position, hatchFrom), hatch)
		team.opening[hatch] = true
		b.intents[m.ID] = mouseIntent{Kind: "open_hatch", Target: &hatch}
		return act, nil
	}
	if bank.turns == 0 && team.loot[best] != coinValue && !needsHeal &&
		(!improved || m.Pocket.Coins == 0 && m.ID != team.scout && team.loot[best] != bagValue && team.loot[best] != cheeseValue) {
		if dash, stop := b.chooseDash(m, a.Enemy, dist, team); dash.Target != "" {
			dash.Path = append(route(parent, m.Position, stop), dash.Path...)
			b.intents[m.ID] = mouseIntent{Kind: "dash", Target: &stop}
			return dash, nil
		}
	}
	stops := []point{best}
	intent := mouseIntent{Kind: "explore", Target: &stops[0]}
	if bank.turns > 0 {
		best = bank.stop
		stops = bank.pickups[:bank.count]
		intent = mouseIntent{Kind: "deliver", Target: &bank.stop, ETA: bank.turns}
		if bank.count > 0 {
			intent.Kind, intent.Target = "collect_then_deliver", &stops[0]
		}
	} else if needsHeal {
		act.Heal = 1
		b.intents[m.ID] = mouseIntent{Kind: "heal"}
		return act, nil
	} else if team.loot[best] == coinValue || team.loot[best] == bagValue {
		intent.Kind = "collect"
	}
	path := route(parent, m.Position, best)
	path = path[:min(len(path), m.Speed)]
	for len(path) > 0 && (team.reserved[path[len(path)-1]] || team.goals[path[len(path)-1]]) {
		path = path[:len(path)-1]
	}
	if improved && m.ID == team.scout && intent.Kind == "explore" && len(path) > 0 && m.HP > 50 {
		landing := path[len(path)-1]
		if !b.floor[landing] {
			from := m.Position
			if len(path) > 1 {
				from = path[len(path)-2]
			}
			direction := landing.sub(from)
			for i := 0; i < 3 && len(path) < m.Speed; i++ {
				next := landing.add(direction)
				if !next.inside(a.Size) || b.walls[next] || danger[next] ||
					team.reserved[next] || team.goals[next] || b.forbidden[[2]point{landing, next}] {
					break
				}
				path = append(path, next)
				landing = next
			}
		}
	}
	act.Path = path
	b.intents[m.ID] = intent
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
