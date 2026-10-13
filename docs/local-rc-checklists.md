# Checklists locais de release candidate

Estes checklists definem a evidência necessária para um RC **local/didático**; não autorizam publicação, deploy, PSP, sandbox ou pagamentos reais. Só marcar um item após executar o gate na versão de código em revisão e registrar resultado em `docs/status.md`. Cada demo usa seu backend, PostgreSQL e fixtures próprios.

## Ofertas-relâmpago

- [x] Processo API/worker e PostgreSQL separados; portas loopback e token de operador local.
- [x] Smoke Chromium integrado passou com DB temporário/schema isolado após a mudança merchant (12/10/2026).
- [x] OpenAPI e cobertura das rotas API/simulador/merchant verificadas (26 rotas).
- [x] Limites HTTP locais cobertos por teste unitário (header, leitura, escrita, keep-alive e tamanho do header).
- [x] Suíte Go completa 3x, com PostgreSQL real, `-race`, build, vet, gofmt e golangci-lint após as mudanças atuais (12/10/2026).
- [x] Matriz de integração local: falha/timeout e retry após reabrir Store, expiração/late payment, webhook duplicado, concorrência e recuperação de lease pelo worker reaberto; PostgreSQL isolado, sem sleeps frágeis (12/10/2026).
- [x] Confirmar contrato oficial create/get e ausência de garantia de idempotência; provar o adapter contra fixture HTTP e PostgreSQL, sem escrita remota.
- [x] Testar assinatura sobre bytes brutos, rotação de chaves, replay/deduplicação, valor/correlação e evento com fixture local; nenhum webhook PSP real.
- [x] Conectar UI SDK somente a sessão merchant autorizada; sessão pending sem `pix_copy_paste` é rejeitada e nenhum payload é inventado. QR pagável não validado.
- [x] Flutter format/analyze/test/APK debug passaram; fluxo local Android existente validado. QR merchant em dispositivo segue fora do aceite local até haver payload legítimo autorizado; nenhum brCode foi inventado e o checkout irmão do SDK não foi modificado.
- Walkthrough por pessoa nova é recomendado como feedback pós-RC, mas não bloqueia implementação/validação local; não executado nesta sessão.

## Click & collect

- [x] Backend/worker/PostgreSQL independentes, bind loopback, preço autoritativo e capabilities/código de retirada escopados.
- [x] Suíte PostgreSQL concorrente, Chromium E2E e Android físico local têm evidência registrada em `docs/status.md`.
- [x] OpenAPI e cobertura de rotas verificadas; MCP consulta apenas API autorizada, sem mutação.
- [x] Gates Go/web/Flutter e smoke integrado: Go/PostgreSQL repetido nesta revisão; Flutter analyze/test/APK e Chromium integrado passaram; gates web sem alterações também aprovados nesta revisão (12/10/2026).
- [x] Matriz local coberta por PostgreSQL/API, Chromium e cliente Flutter: timeout incerto sem POST repetido, expiração/late payment, concorrência, restart de pool/worker, restore de credencial em novo cliente e retirada única. Go `-race -count=3` passou com paralelismo padrão e schemas por teste (12/10/2026).
- Walkthrough por pessoa nova é recomendado como feedback pós-RC, mas não bloqueia implementação/validação local; não executado nesta sessão.

## Reservas

- [x] Backend/worker/PostgreSQL independentes; disponibilidade, timezone, hold, preço e estados pertencem ao backend.
- [x] Suite PostgreSQL, Chromium E2E e Android físico local têm evidência registrada em `docs/status.md`.
- [x] OpenAPI e cobertura de rotas verificadas; MCP só consulta disponibilidade/fila autorizada.
- [x] Gates Go/web/Flutter e smoke integrado: Go/PostgreSQL repetido nesta revisão; Flutter analyze/test/APK e Chromium integrado passaram; gates web sem alterações também aprovados nesta revisão (12/10/2026).
- [x] Matriz local coberta por PostgreSQL/API, Chromium e Flutter: timeout incerto sem retry de hold, expiração/late payment, concorrência de agenda e restart de pool/worker; Go `-race -count=3` passou com paralelismo padrão e schemas por teste (12/10/2026).
- Walkthrough por pessoa nova é recomendado como feedback pós-RC, mas não bloqueia implementação/validação local; não executado nesta sessão.

## MCP local compartilhado

- [x] Uma demo por processo, destino loopback validado, cliente sem redirects/proxy e tools somente GET.
- [x] Testes de autorização, resposta limitada, redaction e execução stdio real registrados em `docs/status.md`.
- [x] Binário MCP stdio iniciado com cada uma das três configurações; fixtures HTTP verificam rota GET e header de operador correto. Jornadas Chromium das APIs reais passaram; tools não têm mutação nem PSP (12/10/2026).
- [x] Nenhuma configuração MCP versionada contém token; o CI gera segredo local no ambiente. Testes de erro cobrem redaction; tokens de fixture são exclusivamente sintéticos.

## Gate comum

- [x] Rodar `python3 tooling/run_all_demos_smoke.py` após o último ajuste: três jornadas Chromium passaram com bancos independentes temporários (12/10/2026).
- [x] Quality gates locais registrados para as três demos; Go/PostgreSQL repetido com race e paralelismo padrão, web/Flutter/builds, tooling, OpenAPI e smokes Chromium independentes passaram nesta revisão.
- [x] Conferir `git diff --check`, cobertura OpenAPI/rotas e atualizar `docs/local-security-review.md` para o adapter merchant opt-in.
- [x] Declarar explicitamente limitações de iOS/Keychain e CI hosted como validações posteriores, não como gates locais executados. actionlint v1.7.7 passou via Go run; hosted CI não executada.
