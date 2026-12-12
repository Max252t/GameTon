package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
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
	http    *http.Client
	token   string
	next    time.Time
	started time.Time
}

func (c *client) request(method, path string, body []byte, out any) (int, error) {
	return c.requestBefore(time.Time{}, method, path, body, out)
}

var errTurnTooLate = errors.New("turn deadline passed before submission")

func (c *client) requestBefore(deadline time.Time, method, path string, body []byte, out any) (int, error) {
	if !deadline.IsZero() && !maxTime(time.Now(), c.next).Before(deadline) {
		return 0, errTurnTooLate
	}
	time.Sleep(time.Until(c.next))
	ctx := context.Background()
	if !deadline.IsZero() {
		if !time.Now().Before(deadline) {
			return 0, errTurnTooLate
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, deadline)
		defer cancel()
	}
	c.started = time.Now()
	c.next = c.started.Add(340 * time.Millisecond)
	req, err := http.NewRequestWithContext(ctx, method, server+path, bytes.NewReader(body))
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
		return res.StatusCode, fmt.Errorf("%s %s", path, res.Status)
	}
	return res.StatusCode, json.NewDecoder(res.Body).Decode(out)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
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

func gameHTTPClient(connectIP string) (*http.Client, error) {
	c := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	if connectIP == "" {
		return c, nil
	}
	ip := net.ParseIP(connectIP)
	if ip == nil {
		return nil, errors.New("GAMETON_CONNECT_IP должен содержать IP-адрес")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	dial := transport.DialContext
	origin := net.JoinHostPort(strings.TrimPrefix(server, "https://"), "443")
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == origin {
			// Override only the socket address. The URL still supplies the TLS hostname.
			addr = net.JoinHostPort(ip.String(), "443")
		}
		return dial(ctx, network, addr)
	}
	c.Transport = transport
	return c, nil
}

func main() {
	check := flag.Bool("check", false, "Проверить подключение и токен без игровых команд")
	strategyName := flag.String("strategy", string(deliveryStrategy), "Стратегия: baseline, direct, delivery")
	tracePath := flag.String("trace", "", "Записать снимки и результаты ходов в JSONL")
	replay := flag.String("replay", "", "Вычислить команды по JSONL без запросов к серверу")
	summary := flag.String("summary", "", "Посчитать метрики записанной игры по раундам")
	resume := flag.String("resume", "", "Восстановить карту и память опасностей из предыдущего JSONL")
	flag.Parse()
	strategy := strategyMode(*strategyName)
	if !strategy.valid() {
		log.Fatal("неизвестная стратегия")
	}
	if *replay != "" {
		if err := replayTrace(*replay, strategy, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *summary != "" {
		if err := summarizeTrace(*summary, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	token, err := loadTeamToken()
	if err != nil {
		log.Fatal(err)
	}
	httpClient, err := gameHTTPClient(os.Getenv("GAMETON_CONNECT_IP"))
	if err != nil {
		log.Fatal(err)
	}
	c := client{http: httpClient, token: token}
	if *check {
		var schedule roundSchedule
		if _, err := c.request("GET", "/api/rounds", nil, &schedule); err != nil {
			log.Fatal(err)
		}
		active := 0
		for _, round := range schedule.Rounds {
			if round.Status == "active" {
				active++
			}
		}
		fmt.Printf("Сервер доступен, токен принят. Активных раундов: %d.\n", active)
		return
	}
	lines := make(consoleQueue, 128)
	go lines.drain(os.Stderr)
	info := log.New(lines, "", log.LstdFlags)
	info.Printf("Подключаемся к %s, стратегия %s", server, strategy)
	var enc *json.Encoder
	if *tracePath != "" {
		file, err := os.OpenFile(*tracePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			log.Fatal(err)
		}
		defer file.Close()
		enc = json.NewEncoder(file)
	}
	b := planner{strategy: strategy}
	var clock roundClock
	var previous arena
	if *resume != "" {
		previous, err = resumeTrace(*resume, &b)
		if err != nil {
			log.Fatal(err)
		}
		info.Printf("Восстановлено клеток: %d", len(b.floor))
	}
	var eventsSince time.Time
	lastEventRound := ""
	waitingForRound := false
	conflicts := 0
	for {
		if !time.Now().Before(clock.refresh) {
			var schedule roundSchedule
			start := time.Now()
			_, err := c.request("GET", "/api/rounds", nil, &schedule)
			received := time.Now()
			clock.update(schedule, received, received.Sub(start))
			if err != nil {
				info.Print("Расписание недоступно, использую резервную оценку")
			}
		}
		var a arena
		status, err := c.request("GET", "/api/arena", nil, &a)
		received := time.Now()
		if errors.Is(err, errNoActiveGame) || (err == nil && a.RoundID == "") {
			if clock.done {
				info.Print("Все раунды завершены.")
				return
			}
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
		latency := max(15*time.Millisecond, min(160*time.Millisecond, received.Sub(c.started)/2))
		boundary := received.Add(time.Duration(a.NextTurnIn * float64(time.Second))).Add(-latency)
		if a.RoundID != b.round || a.TurnNo != b.lastTurn {
			if a.RoundID != lastEventRound {
				eventsSince = time.Time{}
				lastEventRound = a.RoundID
			}
			a.TurnsRemaining = clock.observe(a, boundary)
			planStart := time.Now()
			b.deadline = boundary.Add(-latency - 12*time.Millisecond)
			if budget := planStart.Add(220 * time.Millisecond); budget.Before(b.deadline) {
				b.deadline = budget
			}
			cmd := b.plan(a)
			entry := turnTrace{
				Arena: a, Round: clock.name, Strategy: strategy, TurnsRemaining: b.timeLeft(a),
				PlanMs: milliseconds(time.Since(planStart)), KnownExits: len(b.exits),
				LoadedWithoutRoute: b.loadedWithoutRoute, Command: cmd, Intent: b.intents,
				Submission: "no_mice",
			}
			if previous.RoundID != "" {
				entry.Events = cargoTransitions(previous, a, b.exits)
				for _, event := range entry.Events {
					if event.Kind == "evacuated" {
						b.evacObserved = true
					}
				}
			}
			previous = a
			logTurn(info, a, &b)
			if len(cmd.Mice) > 0 {
				body, err := json.Marshal(cmd)
				if err != nil {
					log.Fatal(err)
				}
				var reply struct {
					Code   int
					Errors []string
				}
				start := time.Now()
				status, err = c.requestBefore(boundary, "POST", "/api/move", body, &reply)
				entry.SubmitMs, entry.HTTP, entry.Code = milliseconds(time.Since(start)), status, reply.Code
				if status == 401 || status == 403 {
					log.Fatal(err)
				}
				if err != nil || reply.Code != 0 || len(reply.Errors) > 0 {
					entry.Submission = "rejected"
					if errors.Is(err, errTurnTooLate) {
						entry.Submission = "missed_deadline"
					} else if err != nil && status == 0 {
						entry.Submission = "unconfirmed"
					}
					for _, message := range reply.Errors {
						if strings.Contains(message, "command already submitted") {
							entry.Submission = "conflict"
							conflicts++
							break
						}
					}
					info.Printf("Ход %d: %s (%d, код %d)", a.TurnNo, entry.Submission, status, reply.Code)
					b.lastPaths = nil
				} else {
					conflicts = 0
					entry.Submission = "accepted"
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
				if len(a.Mice) > 0 {
					entry.Submission = "missed_deadline"
				}
			}
			pollEvents := a.TurnNo%12 == 0
			for _, move := range a.Moves {
				if move.Reason == "trap" {
					pollEvents = true
					break
				}
			}
			for _, event := range entry.Events {
				if event.Kind == "evacuated" {
					pollEvents = true
					break
				}
			}
			if pollEvents && (enc != nil || strategy == deliveryStrategy) &&
				maxTime(time.Now(), c.next).Add(100*time.Millisecond).Before(boundary) {
				var messages []serverMessage
				if _, err := c.requestBefore(boundary, "GET", "/api/logs", nil, &messages); err == nil {
					entry.ServerEvents, eventsSince = classifyServerEvents(&b, a, clock, messages, eventsSince)
				}
			}
			if enc != nil {
				if err := enc.Encode(entry); err != nil {
					log.Fatal(err)
				}
			}
			if conflicts >= 2 {
				info.Print("Остановка после двух конфликтов команд")
				return
			}
		}
		time.Sleep(time.Until(boundary.Add(latency + 15*time.Millisecond)))
	}
}
