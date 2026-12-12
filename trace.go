package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"time"
)

type mouseIntent struct {
	Kind   string `json:"kind"`
	Target *point `json:"target,omitempty"`
	ETA    int    `json:"eta,omitempty"`
}

type cargoEvent struct {
	Kind     string `json:"kind"`
	MouseID  string `json:"mouseId"`
	Position point  `json:"position"`
	Coins    int    `json:"coins"`
	Reason   string `json:"reason,omitempty"`
}

type turnTrace struct {
	Arena              arena                  `json:"arena"`
	Round              string                 `json:"round,omitempty"`
	Strategy           strategyMode           `json:"strategy"`
	TurnsRemaining     int                    `json:"turnsRemaining"`
	KnownExits         int                    `json:"knownExits"`
	LoadedWithoutRoute int                    `json:"loadedWithoutRoute"`
	PlanMs             float64                `json:"planMs"`
	SubmitMs           float64                `json:"submitMs,omitempty"`
	Submission         string                 `json:"submission"`
	HTTP               int                    `json:"http,omitempty"`
	Code               int                    `json:"code,omitempty"`
	Command            command                `json:"command"`
	Intent             map[string]mouseIntent `json:"intent,omitempty"`
	Events             []cargoEvent           `json:"events,omitempty"`
	ServerEvents       []serverEvent          `json:"serverEvents,omitempty"`
}

// Restore observed map memory and accepted paths. Old commands are never sent.
func resumeTrace(path string, b *planner) (arena, error) {
	in, err := os.Open(path)
	if err != nil {
		return arena{}, err
	}
	defer in.Close()
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var previous arena
	for line := 1; scanner.Scan(); line++ {
		var row turnTrace
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return arena{}, fmt.Errorf("resume line %d: %w", line, err)
		}
		a := row.Arena
		if a.RoundID == "" || a.RoundID == previous.RoundID && a.TurnNo <= previous.TurnNo {
			continue
		}
		b.deadline = time.Now()
		b.plan(a)
		restoreRecordedTurn(b, row)
		previous = a
	}
	b.deadline = time.Time{}
	return previous, scanner.Err()
}

func restoreRecordedTurn(b *planner, row turnTrace) {
	clear(b.lastPaths)
	for _, m := range row.Arena.Mice {
		b.lastStarts[m.ID], b.lastHP[m.ID] = m.Position, m.HP
	}
	if row.Submission == "accepted" {
		for _, act := range row.Command.Mice {
			path := act.Path
			if act.Target != "" && len(path) > 0 {
				path = path[:len(path)-1]
			}
			b.lastPaths[act.ID] = path
		}
	}
	for _, event := range row.ServerEvents {
		b.rememberServerEvent(event)
	}
	for _, event := range row.Events {
		if event.Kind == "evacuated" {
			b.evacObserved = true
		}
	}
}

// Arena reports survivors before evacuation in Moves. Missing mice without
// a corresponding result do not establish either a death or an evacuation.
func cargoTransitions(before, after arena, exits map[point]bool) []cargoEvent {
	var events []cargoEvent
	current := make(map[string]mouse, len(after.Mice))
	results := make(map[string]moveResult, len(after.Moves))
	for _, m := range after.Mice {
		current[m.ID] = m
	}
	for _, r := range after.Moves {
		results[r.MouseID] = r
	}
	consecutive := before.RoundID == after.RoundID && before.TurnNo+1 == after.TurnNo
	for _, old := range before.Mice {
		if !consecutive {
			if before.RoundID != after.RoundID && old.Pocket.Coins > 0 {
				events = append(events, cargoEvent{"cargo_at_last_round_snapshot", old.ID, old.Position, old.Pocket.Coins, ""})
			}
			continue
		}
		if m, ok := current[old.ID]; ok {
			if gained := m.Pocket.Coins - old.Pocket.Coins; gained > 0 {
				events = append(events, cargoEvent{"pickup", m.ID, m.Position, gained, ""})
			}
		} else if r, ok := results[old.ID]; ok && !r.Alive {
			events = append(events, cargoEvent{"death", old.ID, r.Position, old.Pocket.Coins, r.Reason})
		} else if ok && exits[r.Position] && r.Reason != "recalled" && r.Action != "recall" {
			events = append(events, cargoEvent{"evacuated", old.ID, r.Position, old.Pocket.Coins, ""})
		} else {
			events = append(events, cargoEvent{"unresolved_disappearance", old.ID, old.Position, old.Pocket.Coins, ""})
		}
	}
	return events
}

func replayTrace(path string, strategy strategyMode, out io.Writer) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(out)
	b := planner{strategy: strategy}
	for line := 1; scanner.Scan(); line++ {
		var recorded turnTrace
		if err := json.Unmarshal(scanner.Bytes(), &recorded); err != nil {
			return fmt.Errorf("trace line %d: %w", line, err)
		}
		if recorded.Arena.RoundID == "" {
			return fmt.Errorf("trace line %d: missing arena round", line)
		}
		a := recorded.Arena
		a.TurnsRemaining = recorded.TurnsRemaining
		start := time.Now()
		cmd := b.plan(a)
		result := turnTrace{
			Arena: a, Round: recorded.Round, Strategy: strategy, TurnsRemaining: b.timeLeft(a),
			KnownExits: len(b.exits), LoadedWithoutRoute: b.loadedWithoutRoute,
			PlanMs: milliseconds(time.Since(start)), Submission: "replay",
			Command: cmd, Intent: b.intents,
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
		restoreRecordedTurn(&b, recorded)
	}
	return scanner.Err()
}

type roundTraceSummary struct {
	Round              string         `json:"round"`
	FirstTurn          int            `json:"firstTurn"`
	LastTurn           int            `json:"lastTurn"`
	ActiveTurns        int            `json:"activeTurns"`
	FirstCoinSight     *int           `json:"firstCoinSight,omitempty"`
	FirstPickup        *int           `json:"firstPickup,omitempty"`
	FirstExitSight     *int           `json:"firstExitSight,omitempty"`
	FirstEvacuation    *int           `json:"firstEvacuation,omitempty"`
	Picked             int            `json:"picked"`
	Evacuated          int            `json:"evacuated"`
	BankedCoins        int            `json:"bankedCoinsAtLeast"`
	CargoLostToDeath   int            `json:"cargoLostToDeath"`
	CargoLatest        int            `json:"cargoOnLastSnapshot"`
	Deaths             map[string]int `json:"deaths"`
	Unresolved         int            `json:"unresolvedDisappearances"`
	LoadedWithoutRoute int            `json:"loadedWithoutRouteMouseTurns"`
	Submissions        map[string]int `json:"submissions"`
	PlanP95Ms          float64        `json:"planP95Ms"`
	times              []float64
}

func summarizeTrace(path string, out io.Writer) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	summaries := make(map[string]*roundTraceSummary)
	var rounds []string
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for line := 1; scanner.Scan(); line++ {
		var row turnTrace
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return fmt.Errorf("trace line %d: %w", line, err)
		}
		a := row.Arena
		s, ok := summaries[a.RoundID]
		if !ok {
			name := row.Round
			if name == "" {
				name = a.RoundID
			}
			s = &roundTraceSummary{Round: name, FirstTurn: a.TurnNo, Deaths: map[string]int{}, Submissions: map[string]int{}}
			summaries[a.RoundID] = s
			rounds = append(rounds, a.RoundID)
		}
		s.LastTurn, s.CargoLatest = a.TurnNo, 0
		s.times = append(s.times, row.PlanMs)
		s.Submissions[row.Submission]++
		s.LoadedWithoutRoute += row.LoadedWithoutRoute
		if len(a.Mice) > 0 {
			s.ActiveTurns++
		}
		for _, m := range a.Mice {
			s.CargoLatest += m.Pocket.Coins
		}
		if s.FirstCoinSight == nil && len(a.Coins) > 0 {
			s.FirstCoinSight = &a.TurnNo
		}
		if s.FirstExitSight == nil && row.KnownExits > 0 {
			s.FirstExitSight = &a.TurnNo
		}
		for _, e := range row.Events {
			switch e.Kind {
			case "pickup":
				s.Picked += e.Coins
				if s.FirstPickup == nil {
					s.FirstPickup = &a.TurnNo
				}
			case "evacuated":
				s.Evacuated++
				s.BankedCoins += e.Coins
				if s.FirstEvacuation == nil {
					s.FirstEvacuation = &a.TurnNo
				}
			case "death":
				reason := e.Reason
				if reason == "" {
					reason = "unspecified"
				}
				s.Deaths[reason]++
				s.CargoLostToDeath += e.Coins
			case "unresolved_disappearance":
				s.Unresolved++
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	for _, round := range rounds {
		s := summaries[round]
		slices.Sort(s.times)
		s.PlanP95Ms = s.times[int(math.Ceil(0.95*float64(len(s.times))))-1]
		if err := enc.Encode(s); err != nil {
			return err
		}
	}
	return nil
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
