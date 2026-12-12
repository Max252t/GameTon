package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode"
)

const server = "https://games.datsteam.dev"

var errNoActiveGame = errors.New("there is no active game")

// Selecting text in a Windows console can block writes for many turns.
// log.Logger serializes calls to Write, so there is only one producer.
type consoleQueue chan []byte

func (q consoleQueue) Write(p []byte) (int, error) {
	line := bytes.Clone(p)
	select {
	case q <- line:
	default:
		// Prefer recent turns if the console was paused for a long time.
		select {
		case <-q:
		default:
		}
		q <- line
	}
	return len(p), nil
}

func (q consoleQueue) drain(w io.Writer) {
	for line := range q {
		_, _ = w.Write(line)
	}
}

type client struct {
	http  *http.Client
	token string
	next  time.Time
}

func (c *client) request(method, path string, body []byte, out any) (int, error) {
	time.Sleep(time.Until(c.next))
	c.next = time.Now().Add(340 * time.Millisecond)
	req, err := http.NewRequest(method, server+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Auth-Token", c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		if path == "/api/arena" && res.StatusCode == http.StatusBadRequest && bytes.Contains(msg, []byte(errNoActiveGame.Error())) {
			return res.StatusCode, errNoActiveGame
		}
		return res.StatusCode, fmt.Errorf("%s %s: %s", path, res.Status, msg)
	}
	return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
}

func logTurn(info *log.Logger, a arena, b *planner) {
	steps, requested, blocked, coins := 0, 0, 0, 0
	closest := -1
	reasons := make(map[string]int)
	for _, move := range a.Moves {
		steps += move.Steps
		requested += move.Requested
		if move.Reason != "" {
			blocked++
			reasons[move.Reason]++
		}
	}
	for _, mouse := range a.Mice {
		coins += mouse.Pocket.Coins
		distance := int(mouse.Position.centerDistance(a.Size))
		if closest == -1 || distance < closest {
			closest = distance
		}
	}
	proximity := ""
	if closest >= 0 {
		proximity = fmt.Sprintf(", до центра по прямой ~%d, соперников видно %d", closest, len(a.Enemy))
	}
	info.Printf("Раунд %s, ход %d: мышей %d, монет в грузах %d, монет на виду %d, известных клеток выхода %d, изучено клеток %d, шагов за прошлый ход %d из %d, прерванных действий %d %v%s",
		a.RoundID, a.TurnNo, len(a.Mice), coins, len(a.Coins), len(b.exits), len(b.floor), steps, requested, blocked, reasons, proximity)
}

func teamToken(raw string) (string, error) {
	token := strings.TrimSpace(raw)
	if token == "" {
		return "", errors.New("задайте DATSESCAPE_TOKEN в .env или в переменных окружения")
	}
	if strings.IndexFunc(token, unicode.IsControl) >= 0 {
		return "", errors.New("DATSESCAPE_TOKEN содержит управляющий символ. Скопируйте токен одной строкой")
	}
	return token, nil
}

func loadTeamToken() (string, error) {
	data, err := os.ReadFile(".env")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("чтение .env: %w", err)
	}
	// Prefer the project token over stale values in the launching shell.
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\uFEFF"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "DATSESCAPE_TOKEN" {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[0] == value[len(value)-1] {
			value = value[1 : len(value)-1]
		}
		return teamToken(value)
	}
	return teamToken(os.Getenv("DATSESCAPE_TOKEN"))
}

func main() {
	token, err := loadTeamToken()
	if err != nil {
		log.Fatal(err)
	}
	c := client{http: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, token: token}
	lines := make(consoleQueue, 128)
	go lines.drain(os.Stderr)
	info := log.New(lines, "", log.LstdFlags)
	info.Printf("Подключаемся к %s", server)
	var b planner
	waitingForRound := false
	for {
		var a arena
		status, err := c.request("GET", "/api/arena", nil, &a)
		if errors.Is(err, errNoActiveGame) || (err == nil && a.RoundID == "") {
			if !waitingForRound {
				info.Print("Перерыв между раундами. Жду начала игры.")
			}
			waitingForRound = true
			time.Sleep(time.Second)
			continue
		}
		if err != nil {
			if status == 401 || status == 403 {
				log.Fatal(err)
			}
			info.Print(err)
			time.Sleep(2 * time.Second)
			continue
		}
		waitingForRound = false
		received := time.Now()
		deadline := received.Add(time.Duration(a.NextTurnIn * float64(time.Second)))
		if a.RoundID != b.round || a.TurnNo != b.lastTurn {
			cmd := b.plan(a)
			logTurn(info, a, &b)
			if len(cmd.Mice) > 0 && c.next.Before(deadline) && time.Now().Before(deadline) {
				body, err := json.Marshal(cmd)
				if err != nil {
					log.Fatal(err)
				}
				var reply struct {
					Code   int
					Errors []string
				}
				status, err = c.request("POST", "/api/move", body, &reply)
				if status == 401 || status == 403 {
					log.Fatal(err)
				}
				if err != nil || reply.Code != 0 || len(reply.Errors) > 0 {
					info.Printf("turn %d: %v code=%d errors=%v", a.TurnNo, err, reply.Code, reply.Errors)
					b.lastPaths = nil
					if len(reply.Errors) > 0 || status == http.StatusBadRequest {
						continue
					}
				} else {
					dashes, turns := 0, 0
					for _, act := range cmd.Mice {
						if act.Target != "" {
							dashes++
						}
						if act.Facing != "" {
							turns++
						}
					}
					info.Printf("Ход %d: сервер принял команды для %d мышей, рывков %d, защитных поворотов %d", a.TurnNo, len(cmd.Mice), dashes, turns)
				}
			} else {
				b.lastPaths = nil
				elapsed := time.Since(received)
				if len(cmd.Mice) > 0 {
					info.Printf("Ход %d: времени на отправку не хватило, оставалось %.3f с, расчёт занял %v", a.TurnNo, a.NextTurnIn, elapsed)
				}
			}
		}
		time.Sleep(time.Until(deadline.Add(15 * time.Millisecond)))
	}
}
