# CobraCerto — Relatório de Verificação da API (Fase 1)

**Agente:** 🛡️ Drax (@backend) · **Data:** 2026-01-18 (UTC) · **Stack:** Go 1.27.5, SQLite (modernc.org/sqlite), JWT HS256

## 1. Comandos de verificação (todos executados nesta sessão)

| Comando | Resultado |
|---|---|
| `gofmt -l .` | limpo (nenhum arquivo fora do padrão) |
| `go vet ./...` | OK, zero diagnósticos |
| `go test -race -count=2 ./...` | **ok** apitest (10.7s) · pix (1.0s) · whatsapp (1.2s) — 0 falhas, 0 data races |
| `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` | binário único 12 MB, **statically linked** (verificado com `file`) |
| Servidor em `0.0.0.0:4130` | no ar, healthcheck OK |

## 2. Testes automatizados (`go test -race`)

### `internal/pix` — payload BR Code (EMV)
- `TestPayloadEstruturaEMV` — campos 00/26/52/53/54/58/59/60/62/63 presentes; **CRC16-CCFF recalculado e confere**.
- `TestPayloadValidacao` — chave vazia e valor zero rejeitados.
- `TestSanitizeAcentos` — "Ação Céu"→"acao ceu", "São Paulo"→"sao paulo"; payload 100% ASCII.

### `internal/whatsapp` — fila em goroutines (mock)
- `TestQueueProcessaMensagens` — 5 mensagens enfileiradas → 5 envios simulados logados após `Close()`.
- `TestEnqueueFilaCheia` — buffer cheio não bloqueia (drop com log de warn).
- `TestQueueShutdownDrenaSemPerder` — shutdown com latência alta drena sem perder mensagens.

### `internal/apitest` — E2E HTTP (httptest + SQLite `:memory:`)
- `TestHealthz` — 200 + header de segurança `X-Content-Type-Options: nosniff`.
- `TestDashboardSummary` — `GET /api/dashboard/summary` agrega totais corretos (1 cliente, 2 cobranças, 1 paga, 1 vencida, `amount_due_cents`=10000, `amount_paid_cents`=20000, `recent_charges`=2 com `overdue_days` calculado); **sem token → 401**.
- `TestAuthFluxo` — registro 201 + token; duplicado 409; senha fraca 400; login 200; senha errada 401; token inválido/ausente 401.
- `TestClientsCRUD` — create 201 → get 200 → update 200 → list (array) → delete 200 → get 404; telefone inválido 400.
- `TestIsolamentoEntreUsuarios` — usuário B recebe **404** em GET/PUT/DELETE do cliente de A (sem vazão cross-tenant).
- `TestChargesPixFluxoCompleto` — criação com payload EMV válido (CRC ok), **QR PNG 256×256 com magic bytes válidos**, overdue com 1 cobrança vencida, `remind-all` agenda 1 lembrete na fila, pay 200 → pay duplicado 409 → overdue vazio, valor negativo 400.
- `TestRateLimitAuth` — token bucket por IP: 429 após burst de 20 tentativas em `/api/auth/*`.
- `TestMigrationsApplied` — 5 migrations aplicadas idempotentemente.

## 3. Smoke test ao vivo (curl contra http://192.168.1.10:4130)

| Endpoint | Esperado | Obtido |
|---|---|---|
| `GET /healthz` | 200 JSON | ✅ `{"service":"cobracerto-api","status":"ok"}` |
| `POST /api/auth/register` | 201 + JWT | ✅ token HS250 retornado |
| `POST /api/auth/login` | 200 + JWT | ✅ |
| `POST /api/clients` | 201 | ✅ |
| `POST /api/charges` (venceu ontem) | 201 + payload EMV + QR | ✅ payload `000201…6304B082` |
| `GET /api/charges/overdue` | 1 cobrança vencida | ✅ com `client_name`/`client_phone` |
| `POST /api/charges/remind-all` | 202 + fila | ✅ `scheduled:1`, log `[whatsapp-mock] lembrete enviado` |
| `GET /api/charges/{id}/qr.png` | image/png | ✅ PNG 256×256 (IHDR verificado via struct) |
| `POST /api/charges/{id}/pay` | 200 paid | ✅ |
| `GET /api/charges/overdue` pós-pay | `[]` | ✅ |
| `GET /api/clients` sem token | 401 | ✅ |
| `GET /api/dashboard/summary` (instância demo :4131) | 200 agregados | ✅ `{clients:3, charges:3, paid:1, overdue:2, amount_due_cents:57850, amount_paid_cents:120000}` + `recent_charges` com 3 itens |
| `GET /api/dashboard/summary` sem token | 401 | ✅ (coberto por `TestDashboardSummary`) |

**CRC16 verificado independentemente em Python** sobre o payload real: `B082 == B082` ✅.

## 4. Segurança (OWASP mínimo aplicado)

- **SQLi:** 100% das queries com placeholders `?` (sem concatenação de string).
- **XSS/headers:** `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `CSP default-src 'none'`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`.
- **AuthN/AuthZ:** JWT HS256 com expiração (24h), bcrypt para senhas, middleware `Bearer` em todas as rotas de negócio, **isolamento por usuário em toda query** (`WHERE user_id = ?`).
- **Força bruta:** rate limiting token-bucket por IP em `/api/auth/*` (burst 20, refill 1/s) → 429.
- **Validação de entrada:** e-mail regex, telefone E.164 regex, limites de tamanho, `MaxBytesReader` 1 MB, parsing de ID numérico estrito.
- **Segredos:** `JWT_SECRET` via env (fallback aleatório em dev); senha nunca serializada (`json:"-"`).
- **Timeouts de servidor:** ReadHeader 10s, Read/Write 30s, Idle 120s; graceful shutdown via `signal.NotifyContext`.

## 5. Nota da Fase 1: **9.5/10** (revalidado pós-dashboard)

> **Addendum (deploy do dashboard):** novo endpoint `GET /api/dashboard/summary` (handler `internal/handlers/dashboard.go`, rota em `internal/router/router.go`) validado por `TestDashboardSummary` (`go test -race` ok) e smoke ao vivo na instância demo `:4131`. Nota mantida em 9.5/10 — nenhuma regressão nos testes anteriores.

Todos os requisitos funcionais e de segurança verificados com evidência (testes -race + smoke ao vivo). Ressalva menor (0.5): rate limiter com mapa sem expiração de IPs inativos (suficiente para mock/dev; em produção usar Redis ou expiração).
