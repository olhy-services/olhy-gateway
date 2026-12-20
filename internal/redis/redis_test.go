package redis

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeRedis struct {
	ln       net.Listener
	mu       sync.Mutex
	commands [][]string
	values   map[string]string
	counts   map[string]int64
	ttls     map[string]string
	zsets    map[string]map[string]float64
}

func startFakeRedis(t *testing.T) *fakeRedis {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRedis{ln: ln, values: map[string]string{}, counts: map[string]int64{}, ttls: map[string]string{}, zsets: map[string]map[string]float64{}}
	go f.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

func (f *fakeRedis) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeRedis) handle(conn net.Conn) {
	defer conn.Close()
	br := bufio.NewReader(conn)
	for {
		args, err := readCommand(br)
		if err != nil {
			return
		}
		f.mu.Lock()
		f.commands = append(f.commands, args)
		f.mu.Unlock()
		if len(args) == 0 {
			continue
		}
		cmd := strings.ToUpper(args[0])
		switch cmd {
		case "AUTH":
			if len(args) == 3 && args[1] == "user" && args[2] == "pass" {
				_, _ = io.WriteString(conn, "+OK\r\n")
			} else {
				_, _ = io.WriteString(conn, "-ERR invalid password\r\n")
			}
		case "SELECT":
			_, _ = io.WriteString(conn, "+OK\r\n")
		case "PING":
			_, _ = io.WriteString(conn, "+PONG\r\n")
		case "SET":
			f.mu.Lock()
			f.values[args[1]] = args[2]
			f.mu.Unlock()
			_, _ = io.WriteString(conn, "+OK\r\n")
		case "GET":
			f.mu.Lock()
			v, ok := f.values[args[1]]
			f.mu.Unlock()
			if !ok {
				_, _ = io.WriteString(conn, "$-1\r\n")
				continue
			}
			_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(v), v)
		case "EVAL":
			if len(args) != 5 {
				_, _ = io.WriteString(conn, "-ERR wrong args\r\n")
				continue
			}
			key := args[3]
			f.mu.Lock()
			f.counts[key]++
			n := f.counts[key]
			if n == 1 {
				f.ttls[key] = args[4]
			}
			f.mu.Unlock()
			_, _ = fmt.Fprintf(conn, ":%d\r\n", n)
		case "DEL":
			f.mu.Lock()
			n := 0
			for _, key := range args[1:] {
				if _, ok := f.values[key]; ok {
					delete(f.values, key)
					n++
				}
			}
			f.mu.Unlock()
			_, _ = fmt.Fprintf(conn, ":%d\r\n", n)
		case "ZADD":
			score, _ := strconv.ParseFloat(args[2], 64)
			f.mu.Lock()
			if f.zsets[args[1]] == nil {
				f.zsets[args[1]] = map[string]float64{}
			}
			_, existed := f.zsets[args[1]][args[3]]
			f.zsets[args[1]][args[3]] = score
			f.mu.Unlock()
			if existed {
				_, _ = io.WriteString(conn, ":0\r\n")
			} else {
				_, _ = io.WriteString(conn, ":1\r\n")
			}
		case "ZREM":
			f.mu.Lock()
			_, existed := f.zsets[args[1]][args[2]]
			delete(f.zsets[args[1]], args[2])
			f.mu.Unlock()
			if existed {
				_, _ = io.WriteString(conn, ":1\r\n")
			} else {
				_, _ = io.WriteString(conn, ":0\r\n")
			}
		case "ZREMRANGEBYSCORE":
			min, max := parseScoreBound(args[2]), parseScoreBound(args[3])
			f.mu.Lock()
			n := 0
			for member, score := range f.zsets[args[1]] {
				if score >= min && score <= max {
					delete(f.zsets[args[1]], member)
					n++
				}
			}
			f.mu.Unlock()
			_, _ = fmt.Fprintf(conn, ":%d\r\n", n)
		case "ZSCORE":
			f.mu.Lock()
			score, ok := f.zsets[args[1]][args[2]]
			f.mu.Unlock()
			if !ok {
				_, _ = io.WriteString(conn, "$-1\r\n")
				continue
			}
			raw := strconv.FormatFloat(score, 'f', -1, 64)
			_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(raw), raw)
		case "ZRANGEBYSCORE":
			min, max := parseScoreBound(args[2]), parseScoreBound(args[3])
			withScores := len(args) > 4 && strings.ToUpper(args[4]) == "WITHSCORES"
			f.mu.Lock()
			type item struct {
				member string
				score  float64
			}
			var items []item
			for member, score := range f.zsets[args[1]] {
				if score >= min && score <= max {
					items = append(items, item{member, score})
				}
			}
			f.mu.Unlock()
			for i := 0; i < len(items); i++ {
				for j := i + 1; j < len(items); j++ {
					if items[j].score < items[i].score || (items[j].score == items[i].score && items[j].member < items[i].member) {
						items[i], items[j] = items[j], items[i]
					}
				}
			}
			count := len(items)
			if withScores {
				count *= 2
			}
			_, _ = fmt.Fprintf(conn, "*%d\r\n", count)
			for _, it := range items {
				_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(it.member), it.member)
				if withScores {
					raw := strconv.FormatFloat(it.score, 'f', -1, 64)
					_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(raw), raw)
				}
			}
		default:
			_, _ = io.WriteString(conn, "-ERR unknown command\r\n")
		}
	}
}

func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("unexpected line %q", line)
	}
	n, err := strconv.Atoi(strings.TrimPrefix(line, "*"))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		lenLine, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		lenLine = strings.TrimSuffix(lenLine, "\r\n")
		l, err := strconv.Atoi(strings.TrimPrefix(lenLine, "$"))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, l+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:l]))
	}
	return args, nil
}

func parseScoreBound(raw string) float64 {
	switch raw {
	case "-inf":
		return -1e300
	case "+inf":
		return 1e300
	}
	v, _ := strconv.ParseFloat(raw, 64)
	return v
}

func TestSortedSetOperations(t *testing.T) {
	f := startFakeRedis(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "redis://"+f.ln.Addr().String(), "", 0, 4, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.ZAdd(ctx, "z", 100, "a"); err != nil {
		t.Fatal(err)
	}
	if err := c.ZAdd(ctx, "z", 200, "b"); err != nil {
		t.Fatal(err)
	}
	score, ok, err := c.ZScore(ctx, "z", "a")
	if err != nil || !ok || score != 100 {
		t.Fatalf("zscore = %v %v %v", score, ok, err)
	}
	items, err := c.ZRangeByScoreWithScores(ctx, "z", 50)
	if err != nil || len(items) != 2 || items[0].Member != "a" || items[1].Member != "b" {
		t.Fatalf("zrange = %+v, %v", items, err)
	}
	n, err := c.ZRemRangeByScore(ctx, "z", 0, 150)
	if err != nil || n != 1 {
		t.Fatalf("zremrange = %d, %v", n, err)
	}
	if _, ok, _ := c.ZScore(ctx, "z", "a"); ok {
		t.Fatal("expired member remained")
	}
	if n, err := c.ZRem(ctx, "z", "b"); err != nil || n != 1 {
		t.Fatalf("zrem = %d, %v", n, err)
	}
}

func TestClientAuthSelectCommandsAndAtomicWindow(t *testing.T) {
	f := startFakeRedis(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, "redis://user:pass@"+f.ln.Addr().String()+"/2", "", 0, 4, time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := c.Set(ctx, "k", []byte("value"), time.Minute); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.Get(ctx, "k")
	if err != nil || !ok || string(got) != "value" {
		t.Fatalf("get = %q %v %v", got, ok, err)
	}
	n1, err := c.IncrWindow(ctx, "rl:key", time.Minute)
	if err != nil || n1 != 1 {
		t.Fatalf("incr1 = %d, %v", n1, err)
	}
	n2, err := c.IncrWindow(ctx, "rl:key", time.Minute)
	if err != nil || n2 != 2 {
		t.Fatalf("incr2 = %d, %v", n2, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ttls["rl:key"] != "60000" {
		t.Fatalf("ttl = %q, want 60000", f.ttls["rl:key"])
	}
	var sawAuth, sawSelect, sawEval bool
	for _, args := range f.commands {
		if len(args) >= 3 && args[0] == "AUTH" && args[1] == "user" && args[2] == "pass" {
			sawAuth = true
		}
		if len(args) == 2 && args[0] == "SELECT" && args[1] == "2" {
			sawSelect = true
		}
		if len(args) >= 2 && args[0] == "EVAL" {
			sawEval = true
		}
	}
	if !sawAuth || !sawSelect || !sawEval {
		t.Fatalf("commands missing auth=%v select=%v eval=%v", sawAuth, sawSelect, sawEval)
	}
}
