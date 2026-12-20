// Command olhyctl is a small client for the Olhy Gateway admin API.
package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const usage = `olhyctl — cliente do Olhy Gateway

Uso:
  olhyctl [flags] <comando>

Comandos:
  status                      estado do gateway
  overview                    resumo com métricas
  routes                      rotas compiladas
  services                    serviços
  upstreams                   upstreams e alvos
  consumers                   consumidores
  plugins                     plugins disponíveis e em uso
  errors [-status N] [-q texto] [-limit N]   erros capturados
  config get                  configuração em YAML
  config apply [-f arquivo]   valida, aplica e persiste
  config validate [-f arq]    valida sem aplicar
  config reload               recarrega do arquivo no servidor
  ui -title X -logo Y -accent #RRGGBB
  token rotate                gera um novo token administrativo
  version                     versão do gateway

Flags globais:
  -url     endereço do painel (padrão: OLHY_ADMIN_URL ou http://127.0.0.1:8001)
  -token   token administrativo (padrão: OLHY_ADMIN_TOKEN)
  -insecure ignore a verificação TLS do painel (apenas para teste local)
  -o       "json" (padrão) ou "raw" para texto puro
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "olhyctl:", err)
		os.Exit(1)
	}
}

type client struct {
	base  string
	token string
	http  *http.Client
}

func run() error {
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}
	// Allow flags before or after the command by pulling known global flags
	// from the argument list first.
	global := flag.NewFlagSet("olhyctl", flag.ContinueOnError)
	global.SetOutput(io.Discard)
	baseURL := global.String("url", envOr("OLHY_ADMIN_URL", "http://127.0.0.1:8001"), "")
	token := global.String("token", envOr("OLHY_ADMIN_TOKEN", ""), "")
	insecure := global.Bool("insecure", false, "")
	format := global.String("o", "json", "")
	positional, err := parseInterspersed(global, args)
	if err != nil {
		return err
	}
	if len(positional) == 0 {
		fmt.Print(usage)
		return nil
	}

	c := &client{
		base:  strings.TrimSuffix(*baseURL, "/"),
		token: *token,
		http: &http.Client{
			Timeout: 30 * time.Second,
			Transport: &http.Transport{
				// #nosec G402 -- explicit -insecure CLI flag for local testing only.
				TLSClientConfig: &tls.Config{InsecureSkipVerify: *insecure, MinVersion: tls.VersionTLS12},
			},
		},
	}

	command := positional[0]
	rest := positional[1:]
	switch command {
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "version":
		var resp map[string]any
		if err := c.get("/api/v1/status", &resp); err != nil {
			return err
		}
		fmt.Println(resp["version"])
		return nil
	case "status":
		return c.printJSON("/api/v1/status", *format)
	case "health":
		var resp map[string]any
		if err := c.get("/health", &resp); err != nil {
			return err
		}
		fmt.Println("ok")
		return nil
	case "overview":
		return c.printJSON("/api/v1/overview", *format)
	case "routes":
		return c.printJSON("/api/v1/routes", *format)
	case "services":
		return c.printJSON("/api/v1/services", *format)
	case "upstreams":
		return c.printJSON("/api/v1/upstreams", *format)
	case "consumers":
		return c.printJSON("/api/v1/consumers", *format)
	case "plugins":
		return c.printJSON("/api/v1/plugins", *format)
	case "errors":
		return c.errors(rest, *format)
	case "config":
		return c.config(rest)
	case "ui":
		return c.ui(rest)
	case "token":
		if len(rest) == 0 || rest[0] != "rotate" {
			return errors.New("uso: olhyctl token rotate")
		}
		var resp map[string]any
		if err := c.do(http.MethodPost, "/api/v1/admin/token/rotate", nil, "application/json", &resp); err != nil {
			return err
		}
		fmt.Println(resp["token"])
		return nil
	default:
		return fmt.Errorf("comando desconhecido %q\n\n%s", command, usage)
	}
}

func (c *client) printJSON(path, format string) error {
	var raw json.RawMessage
	if err := c.get(path, &raw); err != nil {
		return err
	}
	if format == "raw" {
		var buf bytes.Buffer
		if err := json.Indent(&buf, raw, "", "  "); err != nil {
			return err
		}
		fmt.Println(buf.String())
		return nil
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return err
	}
	fmt.Println(buf.String())
	return nil
}

func (c *client) errors(args []string, format string) error {
	fs := flag.NewFlagSet("errors", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	status := fs.Int("status", 0, "")
	query := fs.String("q", "", "")
	limit := fs.Int("limit", 50, "")
	level := fs.String("level", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	params := url.Values{}
	if *status != 0 {
		params.Set("status", strconv.Itoa(*status))
	}
	if *query != "" {
		params.Set("q", *query)
	}
	if *limit > 0 {
		params.Set("limit", strconv.Itoa(*limit))
	}
	if *level != "" {
		params.Set("level", *level)
	}
	path := "/api/v1/telemetry/errors"
	if len(params) > 0 {
		path += "?" + params.Encode()
	}
	return c.printJSON(path, format)
}

func (c *client) config(args []string) error {
	if len(args) == 0 {
		return errors.New("uso: olhyctl config get|apply|validate|reload")
	}
	action := args[0]
	switch action {
	case "get":
		fs := flag.NewFlagSet("config get", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		secrets := fs.Bool("secrets", false, "inclui token administrativo e senha do redis")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		path := "/api/v1/config/export"
		if *secrets {
			path += "?secrets=1"
		}
		body, err := c.getRaw(path)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(body)
		return err
	case "reload":
		var resp map[string]any
		if err := c.do(http.MethodPost, "/api/v1/config/reload", nil, "application/json", &resp); err != nil {
			return err
		}
		return printResult(resp, "configuração recarregada")
	case "apply", "validate":
		fs := flag.NewFlagSet("config "+action, flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		file := fs.String("f", "", "arquivo YAML (padrão: stdin)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		body, err := readInput(*file)
		if err != nil {
			return err
		}
		path := "/api/v1/config"
		if action == "validate" {
			path = "/api/v1/config/validate"
		}
		var resp map[string]any
		if err := c.do(http.MethodPost, path, body, "application/yaml", &resp); err != nil {
			return err
		}
		if action == "validate" {
			return printResult(resp, "configuração válida")
		}
		if pending, ok := resp["pending"].(bool); ok && pending {
			fmt.Printf("mudança pendente de aprovação (change_id=%v, proposto por %v)\n", resp["change_id"], resp["proposed_by"])
			return nil
		}
		msg := "configuração aplicada"
		if warnings, ok := resp["warnings"].([]any); ok && len(warnings) > 0 {
			msg += fmt.Sprintf(" (%d aviso(s); reinicie para aplicar mudanças de listener)", len(warnings))
		}
		return printResult(resp, msg)
	default:
		return fmt.Errorf("ação desconhecida %q", action)
	}
}

func (c *client) ui(args []string) error {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	title := fs.String("title", "", "")
	logo := fs.String("logo", "", "")
	accent := fs.String("accent", "", "")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *title == "" && *logo == "" && *accent == "" {
		return errors.New("informe ao menos -title, -logo ou -accent")
	}
	payload := map[string]string{}
	if *title != "" {
		payload["title"] = *title
	}
	if *logo != "" {
		payload["logo_text"] = *logo
	}
	if *accent != "" {
		payload["accent"] = *accent
	}
	body, _ := json.Marshal(payload)
	var resp map[string]any
	if err := c.do(http.MethodPost, "/api/v1/ui", body, "application/json", &resp); err != nil {
		return err
	}
	return printResult(resp, "aparência atualizada")
}

func (c *client) get(path string, dst any) error {
	return c.do(http.MethodGet, path, nil, "", dst)
}

func (c *client) getRaw(path string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, err
	}
	c.auth(req)
	// #nosec G704 -- the target URL is supplied by the operator via -url/env.
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, networkError(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, apiError(resp.StatusCode, body)
	}
	return body, nil
}

func (c *client) do(method, path string, body []byte, contentType string, dst any) error {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")
	c.auth(req)
	// #nosec G704 -- the target URL is supplied by the operator via -url/env.
	resp, err := c.http.Do(req)
	if err != nil {
		return networkError(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return apiError(resp.StatusCode, data)
	}
	if dst == nil || len(data) == 0 {
		return nil
	}
	if raw, ok := dst.(*json.RawMessage); ok {
		*raw = append((*raw)[:0], data...)
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("resposta inválida do servidor: %w", err)
	}
	return nil
}

func (c *client) auth(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

func apiError(status int, body []byte) error {
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && payload.Error != "" {
		return fmt.Errorf("%s (HTTP %d)", payload.Error, status)
	}
	text := strings.TrimSpace(string(body))
	if len(text) > 400 {
		text = text[:400] + "…"
	}
	if text == "" {
		text = http.StatusText(status)
	}
	return fmt.Errorf("%s (HTTP %d)", text, status)
}

func networkError(err error) error {
	return fmt.Errorf("não foi possível falar com o gateway: %w\nverifique -url, se o painel está ativo e se o token está correto", err)
}

func printResult(resp map[string]any, message string) error {
	if resp != nil {
		if warnings, ok := resp["warnings"].([]any); ok && len(warnings) > 0 {
			fmt.Println(message)
			for _, warning := range warnings {
				fmt.Println("  aviso:", warning)
			}
			return nil
		}
	}
	fmt.Println(message)
	return nil
}

func readInput(path string) ([]byte, error) {
	if path == "" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil, errors.New("nenhum conteúdo recebido em stdin")
		}
		return data, nil
	}
	if strings.HasPrefix(path, "-") {
		return nil, fmt.Errorf("arquivo inválido %q", path)
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	// #nosec G304,G703 -- file path comes from the operator's CLI flag.
	return os.ReadFile(path)
}

func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		remaining := fs.Args()
		if len(remaining) == 0 {
			return positional, nil
		}
		// Stop at first non-flag token, then keep it and continue parsing the
		// rest so global flags may appear after the command.
		positional = append(positional, remaining[0])
		args = remaining[1:]
	}
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
