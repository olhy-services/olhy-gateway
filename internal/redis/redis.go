// Package redis implements a small RESP2 client used by the gateway for shared
// rate limiting and response caching. It depends only on the standard library.
package redis

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Error is an error reply sent by the server. The connection stays usable.
type Error string

func (e Error) Error() string { return string(e) }

// Client is a small connection pool.
type Client struct {
	addr     string
	username string
	password string
	db       int
	timeout  time.Duration
	tls      *tls.Config

	pool   chan *conn
	closed atomic.Bool
}

type conn struct {
	c  net.Conn
	br *bufio.Reader
	bw *bufio.Writer
}

// Dial connects to a redis:// or rediss:// URL, optionally overriding the
// password and database. It pings the server before returning.
func Dial(ctx context.Context, rawURL, password string, db, poolSize int, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	if poolSize <= 0 {
		poolSize = 32
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("redis: invalid url: %w", err)
	}
	if u.Scheme != "redis" && u.Scheme != "rediss" {
		return nil, fmt.Errorf("redis: unsupported scheme %q", u.Scheme)
	}
	addr := u.Host
	if !strings.Contains(addr, ":") {
		addr += ":6379"
	}
	username := ""
	if u.User != nil {
		username = u.User.Username()
		if password == "" {
			password, _ = u.User.Password()
		}
	}
	if db == 0 && u.Path != "" && u.Path != "/" {
		if n, err := strconv.Atoi(strings.TrimPrefix(u.Path, "/")); err == nil {
			db = n
		}
	}
	c := &Client{
		addr:     addr,
		username: username,
		password: password,
		db:       db,
		timeout:  timeout,
		pool:     make(chan *conn, poolSize),
	}
	if u.Scheme == "rediss" {
		host := addr
		if h, _, err := net.SplitHostPort(addr); err == nil {
			host = h
		}
		c.tls = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	}

	pingCtx, cancel := context.WithTimeout(ctx, timeout+time.Second)
	defer cancel()
	if err := c.Ping(pingCtx); err != nil {
		return nil, fmt.Errorf("redis: ping: %w", err)
	}
	return c, nil
}

// Close closes idle connections.
func (c *Client) Close() error {
	if !c.closed.CompareAndSwap(false, true) {
		return nil
	}
	for {
		select {
		case cn := <-c.pool:
			_ = cn.c.Close()
		default:
			return nil
		}
	}
}

// Ping checks connectivity.
func (c *Client) Ping(ctx context.Context) error {
	reply, err := c.Do(ctx, "PING")
	if err != nil {
		return err
	}
	if s, ok := reply.(string); ok && strings.EqualFold(s, "PONG") {
		return nil
	}
	return fmt.Errorf("redis: unexpected ping reply %v", reply)
}

// Do runs one command.
func (c *Client) Do(ctx context.Context, args ...any) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("redis: empty command")
	}
	if c.closed.Load() {
		return nil, errors.New("redis: client closed")
	}
	cn, err := c.get(ctx)
	if err != nil {
		return nil, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		if cn == nil {
			cn, err = c.dial(ctx)
			if err != nil {
				return nil, err
			}
		}
		deadline := time.Now().Add(c.timeout)
		_ = cn.c.SetDeadline(deadline)
		if err := writeCommand(cn.bw, args); err != nil {
			_ = cn.c.Close()
			cn = nil
			continue
		}
		if err := cn.bw.Flush(); err != nil {
			_ = cn.c.Close()
			cn = nil
			continue
		}
		reply, err := readReply(cn.br)
		if err != nil {
			var re Error
			if errors.As(err, &re) {
				c.put(cn)
				return nil, re
			}
			_ = cn.c.Close()
			cn = nil
			continue
		}
		c.put(cn)
		return reply, nil
	}
	return nil, fmt.Errorf("redis: connection failed after retry: %w", err)
}

func (c *Client) get(ctx context.Context) (*conn, error) {
	select {
	case cn := <-c.pool:
		return cn, nil
	default:
		return c.dial(ctx)
	}
}

func (c *Client) put(cn *conn) {
	if cn == nil {
		return
	}
	select {
	case c.pool <- cn:
	default:
		_ = cn.c.Close()
	}
}

func (c *Client) dial(ctx context.Context) (*conn, error) {
	dialer := &net.Dialer{Timeout: c.timeout}
	raw, err := dialer.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return nil, err
	}
	if c.tls != nil {
		tc := tls.Client(raw, c.tls)
		if err := tc.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, err
		}
		raw = tc
	}
	cn := &conn{c: raw, br: bufio.NewReaderSize(raw, 16<<10), bw: bufio.NewWriterSize(raw, 16<<10)}
	_ = cn.c.SetDeadline(time.Now().Add(c.timeout))
	if c.password != "" {
		authArgs := []any{"AUTH", c.password}
		if c.username != "" {
			authArgs = []any{"AUTH", c.username, c.password}
		}
		if err := writeCommand(cn.bw, authArgs); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if err := cn.bw.Flush(); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if _, err := readReply(cn.br); err != nil {
			_ = raw.Close()
			return nil, err
		}
	}
	if c.db != 0 {
		if err := writeCommand(cn.bw, []any{"SELECT", c.db}); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if err := cn.bw.Flush(); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if _, err := readReply(cn.br); err != nil {
			_ = raw.Close()
			return nil, err
		}
	}
	return cn, nil
}

// Get returns a value and whether it existed.
func (c *Client) Get(ctx context.Context, key string) ([]byte, bool, error) {
	reply, err := c.Do(ctx, "GET", key)
	if err != nil {
		return nil, false, err
	}
	switch v := reply.(type) {
	case nil:
		return nil, false, nil
	case []byte:
		return v, true, nil
	case string:
		return []byte(v), true, nil
	default:
		return nil, false, fmt.Errorf("redis: unexpected GET reply %T", reply)
	}
}

// Set stores a value with an optional TTL.
func (c *Client) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	args := []any{"SET", key, value}
	if ttl > 0 {
		args = append(args, "PX", ttl.Milliseconds())
	}
	_, err := c.Do(ctx, args...)
	return err
}

// SetNX stores a value only if the key does not exist.
func (c *Client) SetNX(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	args := []any{"SET", key, value, "NX"}
	if ttl > 0 {
		args = append(args, "PX", ttl.Milliseconds())
	}
	reply, err := c.Do(ctx, args...)
	if err != nil {
		return false, err
	}
	return reply != nil, nil
}

// Del removes keys.
func (c *Client) Del(ctx context.Context, keys ...string) (int64, error) {
	args := make([]any, 0, len(keys)+1)
	args = append(args, "DEL")
	for _, k := range keys {
		args = append(args, k)
	}
	reply, err := c.Do(ctx, args...)
	if err != nil {
		return 0, err
	}
	n, _ := reply.(int64)
	return n, nil
}

// Incr increments a counter and returns its new value.
func (c *Client) Incr(ctx context.Context, key string) (int64, error) {
	reply, err := c.Do(ctx, "INCR", key)
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("redis: unexpected INCR reply %T", reply)
	}
	return n, nil
}

// Expire sets a TTL in milliseconds.
func (c *Client) Expire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	reply, err := c.Do(ctx, "PEXPIRE", key, ttl.Milliseconds())
	if err != nil {
		return false, err
	}
	n, _ := reply.(int64)
	return n == 1, nil
}

// ZAdd adds or updates a member in a sorted set.
func (c *Client) ZAdd(ctx context.Context, key string, score int64, member string) error {
	_, err := c.Do(ctx, "ZADD", key, score, member)
	return err
}

// ZRem removes a member from a sorted set.
func (c *Client) ZRem(ctx context.Context, key, member string) (int64, error) {
	reply, err := c.Do(ctx, "ZREM", key, member)
	if err != nil {
		return 0, err
	}
	n, _ := reply.(int64)
	return n, nil
}

// ZRemRangeByScore removes sorted-set members with score within [min, max].
func (c *Client) ZRemRangeByScore(ctx context.Context, key string, min, max int64) (int64, error) {
	reply, err := c.Do(ctx, "ZREMRANGEBYSCORE", key, min, max)
	if err != nil {
		return 0, err
	}
	n, _ := reply.(int64)
	return n, nil
}

// ZScore returns the score of member when present.
func (c *Client) ZScore(ctx context.Context, key, member string) (float64, bool, error) {
	reply, err := c.Do(ctx, "ZSCORE", key, member)
	if err != nil {
		return 0, false, err
	}
	if reply == nil {
		return 0, false, nil
	}
	var raw string
	switch v := reply.(type) {
	case []byte:
		raw = string(v)
	case string:
		raw = v
	default:
		return 0, false, fmt.Errorf("redis: unexpected ZSCORE reply %T", reply)
	}
	score, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, false, err
	}
	return score, true, nil
}

// ScoredMember is one sorted-set member and its score.
type ScoredMember struct {
	Member string
	Score  float64
}

// ZRangeByScoreWithScores returns members with score >= min, ordered by score.
func (c *Client) ZRangeByScoreWithScores(ctx context.Context, key string, min int64) ([]ScoredMember, error) {
	reply, err := c.Do(ctx, "ZRANGEBYSCORE", key, min, "+inf", "WITHSCORES")
	if err != nil {
		return nil, err
	}
	items, ok := reply.([]any)
	if !ok {
		if reply == nil {
			return nil, nil
		}
		return nil, fmt.Errorf("redis: unexpected ZRANGEBYSCORE reply %T", reply)
	}
	out := make([]ScoredMember, 0, len(items)/2)
	for i := 0; i+1 < len(items); i += 2 {
		member := anyToString(items[i])
		score, err := strconv.ParseFloat(anyToString(items[i+1]), 64)
		if err != nil {
			continue
		}
		out = append(out, ScoredMember{Member: member, Score: score})
	}
	return out, nil
}

func anyToString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return fmt.Sprint(v)
	}
}

// incrWindowScript atomically increments a counter and sets its expiration on
// first use, avoiding a key that never expires if the process dies between
// INCR and PEXPIRE.
const incrWindowScript = `local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return n`

// IncrWindow atomically increments key and sets a millisecond TTL when the key
// is created.
func (c *Client) IncrWindow(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	reply, err := c.Do(ctx, "EVAL", incrWindowScript, 1, key, ttl.Milliseconds())
	if err != nil {
		return 0, err
	}
	n, ok := reply.(int64)
	if !ok {
		return 0, fmt.Errorf("redis: unexpected EVAL reply %T", reply)
	}
	return n, nil
}

func writeCommand(w *bufio.Writer, args []any) error {
	if _, err := fmt.Fprintf(w, "*%d\r\n", len(args)); err != nil {
		return err
	}
	for _, arg := range args {
		var b []byte
		switch v := arg.(type) {
		case string:
			b = []byte(v)
		case []byte:
			b = v
		case int:
			b = strconv.AppendInt(nil, int64(v), 10)
		case int64:
			b = strconv.AppendInt(nil, v, 10)
		case float64:
			b = strconv.AppendFloat(nil, v, 'f', -1, 64)
		default:
			b = []byte(fmt.Sprint(v))
		}
		if _, err := fmt.Fprintf(w, "$%d\r\n", len(b)); err != nil {
			return err
		}
		if _, err := w.Write(b); err != nil {
			return err
		}
		if _, err := w.WriteString("\r\n"); err != nil {
			return err
		}
	}
	return nil
}

func readReply(r *bufio.Reader) (any, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if len(line) < 3 || line[len(line)-2] != '\r' {
		return nil, fmt.Errorf("redis: malformed reply %q", line)
	}
	prefix := line[0]
	body := strings.TrimSuffix(line[1:], "\r\n")
	switch prefix {
	case '+':
		return body, nil
	case '-':
		return nil, Error(body)
	case ':':
		return strconv.ParseInt(body, 10, 64)
	case '$':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		return buf[:n], nil
	case '*':
		n, err := strconv.Atoi(body)
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, 0, n)
		for i := 0; i < n; i++ {
			item, err := readReply(r)
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("redis: unknown reply prefix %q", prefix)
	}
}
