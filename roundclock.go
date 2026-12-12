package main

import (
	"math"
	"time"
)

type roundSchedule struct {
	Now    time.Time
	Rounds []struct {
		Name, Status string
		StartAt      time.Time
		EndAt        time.Time
	}
}

type roundClock struct {
	name, roundID    string
	end, refresh     time.Time
	start            time.Time
	serverAhead      time.Duration
	done             bool
	previousBoundary time.Time
	previousTurn     int
	period           time.Duration
}

func (c *roundClock) update(s roundSchedule, received time.Time, latency time.Duration) {
	c.name, c.end, c.start = "", time.Time{}, time.Time{}
	c.done = false
	c.refresh = received.Add(30 * time.Second)
	if s.Now.IsZero() {
		return
	}
	c.done = len(s.Rounds) > 0
	for _, round := range s.Rounds {
		if round.Status != "finished" {
			c.done = false
		}
		if round.Status == "active" && round.EndAt.After(s.Now) {
			c.name = round.Name
			c.start = round.StartAt
			c.serverAhead = s.Now.Sub(received.Add(-latency / 2))
			c.end = received.Add(round.EndAt.Sub(s.Now) - latency/2)
			c.refresh = c.end
			return
		}
	}
}

func (c *roundClock) observe(a arena, boundary time.Time) int {
	if c.roundID != a.RoundID {
		c.roundID = a.RoundID
		c.previousBoundary = time.Time{}
		c.period = 1500 * time.Millisecond
	}
	if delta := a.TurnNo - c.previousTurn; delta > 0 && !c.previousBoundary.IsZero() {
		period := boundary.Sub(c.previousBoundary) / time.Duration(delta)
		if period >= 250*time.Millisecond && period <= 5*time.Second {
			c.period = (c.period*4 + period) / 5
		}
	}
	c.previousTurn, c.previousBoundary = a.TurnNo, boundary
	if c.end.IsZero() || !c.end.After(boundary.Add(-c.period)) {
		return 0
	}
	afterBoundary := c.end.Sub(boundary) - 80*time.Millisecond
	return max(1, 1+int(math.Ceil(float64(afterBoundary)/float64(c.period))))
}
