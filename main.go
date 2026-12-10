package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxOutput = 6000 // caracteres enviados ao modelo (fim do output)

const systemPrompt = `Você é um assistente de terminal para desenvolvedores.
Receberá um comando, seu output de erro e o contexto do projeto.
Responda em português, de forma curta e direta, neste formato:

**O que aconteceu:** (1-2 frases)
**Causa provável:** (1-2 frases)
**Como corrigir:** (comandos ou mudanças concretas, em blocos de código)

Se não tiver certeza, diga o que verificar. Não invente.`

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}

	var cmdline, output string

	stat, _ := os.Stdin.Stat()
	piped := stat != nil && (stat.Mode()&os.ModeCharDevice) == 0

	switch {
	case len(args) > 0:
		cmdline = strings.Join(args, " ")
		var code int
		output, code = run(args)
		if code == 0 {
			return // sucesso, nada a explicar
		}
		fmt.Fprintf(os.Stderr, "\n✗ saiu com código %d, analisando...\n\n", code)
	case piped:
		b, _ := io.ReadAll(os.Stdin)
		output = string(b)
		cmdline = "(recebido via pipe)"
	default:
		fmt.Fprintln(os.Stderr, "uso:\n  explain <comando...>\n  comando 2>&1 | explain")
		os.Exit(2)
	}

	if len(output) > maxOutput {
		output = "...(truncado)...\n" + strings.ToValidUTF8(output[len(output)-maxOutput:], "")
	}

	prompt := fmt.Sprintf("Comando: %s\n\nContexto:\n%s\n\nOutput:\n%s",
		cmdline, projectContext(), output)

	if err := ask(systemPrompt, prompt); err != nil {
		fmt.Fprintln(os.Stderr, "✗", err)
		os.Exit(1)
	}
}

// run executa o comando, mostra o output em tempo real e também o captura.
func run(args []string) (string, int) {
	var buf bytes.Buffer
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = io.MultiWriter(os.Stdout, &buf)
	cmd.Stderr = io.MultiWriter(os.Stderr, &buf)

	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return buf.String(), ee.ExitCode()
		}
		return err.Error(), 127 // comando não encontrado etc.
	}
	return buf.String(), 0
}

// projectContext reúne informações baratas que ajudam muito o modelo.
func projectContext() string {
	var b strings.Builder
	wd, _ := os.Getwd()
	fmt.Fprintf(&b, "OS: %s/%s\nShell: %s\nDiretório: %s\n",
		runtime.GOOS, runtime.GOARCH, os.Getenv("SHELL"), wd)

	var found []string
	for _, f := range []string{"go.mod", "package.json", "Cargo.toml",
		"pyproject.toml", "requirements.txt", "Dockerfile", "Makefile", "docker-compose.yml"} {
		if _, err := os.Stat(f); err == nil {
			found = append(found, f)
		}
	}
	if len(found) > 0 {
		fmt.Fprintf(&b, "Arquivos do projeto: %s\n", strings.Join(found, ", "))
	}

	if out, err := exec.Command("git", "status", "--short", "--branch").Output(); err == nil {
		fmt.Fprintf(&b, "Git:\n%s", out)
	}
	return b.String()
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// spinner mostra "aguardando modelo (Ns)" até a função retornada ser chamada.
func spinner(model string) func() {
	done := make(chan struct{})
	finished := make(chan struct{})
	start := time.Now()
	go func() {
		defer close(finished)
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			fmt.Fprintf(os.Stderr, "\r⏳ aguardando %s... %ds (Ctrl+C cancela)",
				model, int(time.Since(start).Seconds()))
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\033[K")
				return
			case <-t.C:
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(done); <-finished })
	}
}

// ask fala com qualquer API compatível com OpenAI e imprime a resposta em streaming.
func ask(system, user string) error {
	base := env("EXPLAIN_BASE_URL", "http://localhost:11434/v1")
	model := env("EXPLAIN_MODEL", "qwen2.5-coder:1.5b")
	secs, err := strconv.Atoi(env("EXPLAIN_TIMEOUT", "120"))
	if err != nil || secs <= 0 {
		secs = 120
	}

	body, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature": 0.2,
		"stream":      true,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "POST", base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := os.Getenv("EXPLAIN_API_KEY"); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	stop := spinner(model)
	defer stop()

	// o timeout vale só até o primeiro token chegar
	timer := time.AfterFunc(time.Duration(secs)*time.Second, cancel)
	defer timer.Stop()

	timeoutErr := fmt.Errorf("sem resposta em %ds. O modelo pode ser pesado demais pro aparelho: "+
		"use um menor (EXPLAIN_MODEL), uma API na nuvem, ou aumente EXPLAIN_TIMEOUT", secs)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		stop()
		if ctx.Err() != nil {
			return timeoutErr
		}
		return fmt.Errorf("não consegui conectar em %s (o servidor está rodando? tente: ollama serve &)", base)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		raw, _ := io.ReadAll(resp.Body)
		stop()
		if resp.StatusCode == 404 {
			return fmt.Errorf("modelo %q não encontrado. Rode: ollama pull %s (ou defina EXPLAIN_MODEL)", model, model)
		}
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, raw)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	got := false
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil || len(chunk.Choices) == 0 {
			continue
		}
		text := chunk.Choices[0].Delta.Content
		if text == "" {
			continue
		}
		if !got {
			got = true
			timer.Stop()
			stop()
		}
		fmt.Print(text)
	}
	stop()
	if !got {
		if ctx.Err() != nil {
			return timeoutErr
		}
		return fmt.Errorf("o modelo não devolveu nenhuma resposta")
	}
	fmt.Println()
	return nil
}
