Ativar o sistema de memória contextual do Ukar (EP-098/099/100).

Verifica saúde do ukar-core antes de reiniciar. Se já estiver saudável, apenas confirma o status e reindexar vault RAG. Reinicia APENAS quando necessário — via launchctl (não via start-ukar.sh que mata sessões ativas).

## Workflow

### Passo 1 — Verificar saúde atual

Usar mcp__ukar-system__healthcheck. Se status for `healthy` ou `degraded` com broker ok → ukar-core está rodando. **Ir direto ao Passo 3 (reindex).**

Se healthcheck falhar com network error → ukar-core está down → continuar para Passo 2.

### Passo 2 — Reiniciar via launchctl (somente se down)

**NÃO usar start-ukar.sh — mata todas as sessões Claude ativas.**

Usar launchctl kickstart que usa o plist com PATH e env vars corretos:

```
launchctl kickstart -k "gui/$(id -u)/dev.ukar.core"
```

Se launchctl falhar (serviço não instalado), ENTÃO usar start-ukar.sh como fallback:
```
./scripts/start-ukar.sh --daemon
```

Aguardar até 10s:
```
for i in $(seq 1 20); do sleep 0.5; curl -sf --max-time 1 http://127.0.0.1:6583/ >/dev/null 2>&1 && echo "ready" && break; done
```

### Passo 3 — Reindexar vault RAG

Usar mcp__ukar-data__rag_vault-reindex.
Se o tool não estiver disponível, usar ToolSearch primeiro.
O reindex é assíncrono para vaults grandes — retorna job_id se demorar.

### Passo 4 — Verificar Ollama

```
curl -s --max-time 3 http://localhost:11434/api/tags >/dev/null 2>&1 && echo "ok" || echo "down"
```

### Passo 5 — Reportar status

| Componente | Status | Detalhe |
|---|---|---|
| ukar-core | ✅/❌ | PID, porta 6583 |
| vault RAG | ✅/⏳ | indexado ou em progresso |
| Ollama | ✅/⚠️ | necessário para distilação KB |

**Já estava ativo:** "Sistema de memória ativo (sem restart necessário)."
**Reiniciado:** "Sistema de memória reiniciado e ativo."
**Ollama down:** "Sistema parcialmente ativo. Distilação requer Ollama em localhost:11434."
**ukar-core falhou:** mostrar `tail -20 /tmp/ukar-core.log` e verificar se launchctl service está instalado.
