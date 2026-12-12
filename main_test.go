package main

import (
	"bytes"
	"log"
	"testing"
	"time"
)

func TestPausedConsoleKeepsLatestTurns(t *testing.T) {
	lines := make(consoleQueue, 2)
	logger := log.New(lines, "", 0)
	done := make(chan struct{})
	go func() {
		for i := 1; i <= 900; i++ {
			logger.Printf("turn %d", i)
		}
		close(lines)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("logger blocked while the console was paused")
	}
	var output bytes.Buffer
	lines.drain(&output)
	if got := output.String(); got != "turn 899\nturn 900\n" {
		t.Fatal(got)
	}
}
