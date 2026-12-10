# explain

Rodou um comando e deu erro? O `explain` executa, captura o erro e pede para uma IA
dizer **o que quebrou e como corrigir**, direto no terminal.

```bash
explain npm run build
cargo test 2>&1 | explain
```

> Status: MVP. Funciona bem com erros simples. A qualidade depende do modelo usado.

## Instalação

Com Go:

```bash
go install github.com/recex/explain@latest
```

## Configuração

Por padrão usa o [Ollama](https://ollama.com) local (privado, grátis):

```bash
ollama pull qwen2.5-coder:1.5b
```

Qualquer API compatível com OpenAI funciona (OpenAI, Groq, OpenRouter...):

| Variável | Padrão | Descrição |
|---|---|---|
| `EXPLAIN_BASE_URL` | `http://localhost:11434/v1` | URL da API |
| `EXPLAIN_MODEL` | `qwen2.5-coder:1.5b` | Modelo |
| `EXPLAIN_API_KEY` | (vazio) | Chave da API, se houver |
| `EXPLAIN_TIMEOUT` | `120` | Segundos até a primeira resposta |

Exemplo com Groq:

```bash
export EXPLAIN_BASE_URL=https://api.groq.com/openai/v1
export EXPLAIN_API_KEY=sua_chave
export EXPLAIN_MODEL=llama-3.3-70b-versatile
```

## Privacidade

Com Ollama, nada sai da sua máquina. Com APIs na nuvem, o output do comando e
informações do projeto (SO, shell, diretório, arquivos conhecidos, git status) são
enviados ao provedor. Logs podem conter segredos, então revise antes de usar.

## Roadmap

- [ ] Filtro de segredos antes do envio
- [ ] Hook de shell (`explain` sem repetir o comando)
- [ ] Ler o arquivo e a linha citados no erro
- [ ] Sugerir patch e aplicar com confirmação
- [ ] Saída `--json` e servidor MCP
- [ ] Markdown colorido no terminal

## Licença

MIT
