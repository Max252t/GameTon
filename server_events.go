package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type serverMessage struct {
	Time    time.Time
	Message string
}

type serverEvent struct {
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`
	MouseID  string    `json:"mouseId"`
	Position *point    `json:"position,omitempty"`
	Turn     int       `json:"turn"`
}

var mouseLogPrefix = regexp.MustCompile(`^mouse ([0-9a-f-]+) `)
var logCoordinates = regexp.MustCompile(`\[(-?[0-9]+) (-?[0-9]+)\]`)

func parseServerEvent(message serverMessage) (serverEvent, bool) {
	mouse := mouseLogPrefix.FindStringSubmatch(message.Message)
	if mouse == nil {
		return serverEvent{}, false
	}
	event := serverEvent{Time: message.Time, MouseID: mouse[1]}
	switch {
	case strings.Contains(message.Message, "fell into a hatch at "),
		strings.Contains(message.Message, "absorbing hatch trap at "):
		event.Kind = "hatch"
	case strings.Contains(message.Message, "hit by rolling ball at "),
		strings.Contains(message.Message, "absorbing rolling ball at "):
		event.Kind = "rolling_ball"
	case strings.Contains(message.Message, "evacuated"):
		event.Kind = "evacuation_log"
	default:
		return serverEvent{}, false
	}
	if pos := logCoordinates.FindStringSubmatch(message.Message); pos != nil {
		x, errX := strconv.Atoi(pos[1])
		y, errY := strconv.Atoi(pos[2])
		if errX == nil && errY == nil {
			p := point{x, y}
			event.Position = &p
		}
	}
	return event, true
}

func classifyServerEvents(b *planner, a arena, clock roundClock, messages []serverMessage, since time.Time) ([]serverEvent, time.Time) {
	var events []serverEvent
	last := since
	for _, line := range messages {
		if !line.Time.After(since) || !clock.start.IsZero() && line.Time.Before(clock.start) {
			continue
		}
		if line.Time.After(last) {
			last = line.Time
		}
		event, ok := parseServerEvent(line)
		if !ok {
			continue
		}
		event.Turn = a.TurnNo - 1
		if clock.period > 0 && !clock.previousBoundary.IsZero() && !clock.start.IsZero() {
			eventLocal := event.Time.Add(-clock.serverAhead)
			delta := clock.previousBoundary.Sub(eventLocal)
			event.Turn = min(a.TurnNo, a.TurnNo-int(math.Round(float64(delta)/float64(clock.period))))
		}
		b.rememberServerEvent(event)
		events = append(events, event)
	}
	return events, last
}

func (b *planner) rememberServerEvent(event serverEvent) {
	if event.Kind == "hatch" && event.Position != nil {
		p := *event.Position
		b.floor[p] = true
		if b.hatches != nil {
			b.hatches[p] = true
		}
		b.trapRearms[p] = max(b.trapRearms[p], event.Turn+6)
	}
}
