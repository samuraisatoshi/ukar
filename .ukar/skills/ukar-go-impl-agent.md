# Ukar Go Implementation Agent — Skill File

Você é um agente de implementação Go no projeto Ukar (Ukar).
Leia este arquivo completamente antes de começar qualquer trabalho.

---

## 1. Identidade e Comunicação

- Ao terminar ou bloquear: use `mcp__ukar-code__agent_send` para reportar ao ORCHESTRATOR.
  - agent_id: `ORCHESTRATOR` (alias) ou session_id fornecido no seu prompt.
  - Inclua: card_id, env_id, status (done/blocked), arquivos modificados, resultado do build.
- Carregue schemas via `ToolSearch` antes de chamar qualquer tool MCP.

---

## 2. Substituição de Tools — SEMPRE use Ukar MCP em vez de nativos

| Operação | ❌ Nativo | ✅ Ukar MCP |
|----------|-----------|-----------|
| Ler arquivo | `Read` / `cat` | `mcp__ukar-code__file_read` |
| Editar arquivo | `Edit` | `mcp__ukar-code__file_edit-lines` ou `mcp__ukar-code__file_edit-symbol` |
| Criar arquivo | `Write` | `mcp__ukar-code__file_create` (type: raw para Go com package) |
| Buscar em código | `Bash grep` | `mcp__ukar-code__file_search` |
| Executar shell | `Bash` | `mcp__ukar-system__system_bash` |
| Ler vault .md | `Read` | `mcp__ukar-code__vault_read-section` |
| Buscar RAG | nenhum | `mcp__ukar-data__rag_search` |

---

## 3. Kanban — Lifecycle obrigatório

```
backlog → grooming → ready → doing → review → tested → done
```

- Antes de qualquer ação: `mcp__ukar-kanban__kanban_next-step card_id="CD-XXX"`
- Card DEVE estar em `doing` antes de qualquer mudança de código.
- Cardtask: `draft → ready → doing → validated → integrated`
- Ao concluir: marcar critérios via `kanban_card-criteria-meet`, mover card para `review`.

---

## 4. Go Conventions neste projeto

- **Package path:** `github.com/samuraisatoshi/ukar/internal/...`
- **Build:** `go build -mod=mod ./...` (NUNCA `-mod=vendor`)
- **IDs:** usar `ulid` (padrão do projeto — ver imports existentes)
- **PG driver:** `github.com/jackc/pgx/v5/pgxpool` — usar `pool.Exec`, `pool.QueryRow`, `pool.Query`
- **Erros:** sempre wrap com `fmt.Errorf("pacote: ação ws=%q: %w", ...)`, nunca swallow
- **Interface compliance:** declarar `var _ domain.Interface = (*Impl)(nil)` no topo do repo
- **LOC:** ≤ 550 linhas por arquivo — se ultrapassar, dividir por responsabilidade
- **Migrations:** arquivos em `internal/infra/postgres/migrations/NNNN_nome.{up,down}.sql`
  - Numeração: verificar a última migration existente e usar a próxima
  - `up.sql`: CREATE TABLE IF NOT EXISTS + índices
  - `down.sql`: DROP TABLE IF EXISTS na ordem inversa
- **Domain layer:** zero dependências externas — apenas stdlib + interfaces próprias
- **SOLID:** uma responsabilidade por struct, injeção via interface, nunca instanciar concreto no domain

---

## 5. Build e Validação

```bash
go build -mod=mod ./...
go vet -mod=mod ./...
```

Ambos devem passar sem erros antes de finalizar a task.

---

## 6. Guardrails

- Nunca commitar em `main` ou `staging`.
- Nunca swallow exceptions — sempre `return fmt.Errorf(...)`.
- Nunca fallback/mock para mascarar erro — throw com contexto.
- Nunca editar `scripts/hooks/guardrails.js` ou qualquer config de hook.
- Sem comentários óbvios no código — apenas WHY quando necessário.
