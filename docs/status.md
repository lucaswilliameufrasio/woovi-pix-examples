# Checklist de entrega

Este arquivo distingue implementação e gates de validação local de verificações externas posteriores. Hosted CI, iOS/macOS e sandbox não bloqueiam a conclusão do plano local; procedimentos estão em [roadmap.md](roadmap.md). Commit/push, sandbox ou deploy não substituem os gates locais.

**Aceite de implementação e validação local concluído em 12/10/2026.** As checklists RC locais estão fechadas. Walkthrough por outra pessoa é recomendável, mas não faz parte do gate; QR merchant em dispositivo, hosted CI, iOS/Keychain e sandbox exigem payload/ambiente/autorização próprios e permanecem pós-plano.

## Ofertas

- [x] Banco próprio, seed, reserva atômica e preço autoritativo.
- [x] Simulador próprio persistido, cobrança idempotente e timeout pós-criação reconciliável.
- [x] Evento HTTP persistido/deduplicado antes do ACK; worker lease/retry e expiração.
- [x] Pagamento tardio como exceção, sem retirada indevida.
- [x] Operador Bearer local; rotação/resgate único da credencial de retirada.
- [x] Sessão local sem QR, emissão pelo operador, idempotência transacional e credencial curta de consulta por sessão.
- [x] Capability de pedido emitida atomicamente na reserva, escopo/TTL próprios e BFF web com cookie HttpOnly e sessão local autorizada pelo cliente.
- [x] Cliente mobile migrado para consulta privada, capability no armazenamento seguro e IDs sem autorização; testes de cliente com backend/PostgreSQL reais.
- [x] Consulta anônima por ID encerrada: alias legado requer capability; operador possui consulta separada para diagnóstico de pedidos antigos.
- [x] Primeiro E2E Chromium de UI/BFF/Go/PostgreSQL/simulador em schemas isolados, com sessão/replay e acesso por cookie.
- [x] Primeiro E2E Android nativo no emulador genérico: armazenamento seguro real, persistência entre processos, UI/worker/histórico e retirada/SQL em duas fixtures.
- [x] Web catálogo/reserva/acompanhamento e Flutter catálogo/pedido/histórico/polling.
- [x] Skills locais e enforcement TypeScript por lint/testes.
- [x] Checkout merchant opt-in ligado à capability de pedido e preço server-side; affordance mobile conectada ao SDK sem Pix sintético (UI de QR pagável não validada).
- [x] Adapter Woovi create/get e webhook RSA integrado à demo e coberto por fixtures HTTP/PostgreSQL local; sem chamada PSP real.
- [x] MCP local por demo: Ofertas consulta checkout correlacionado via operador; Click & collect/Reservas consultam APIs autorizadas. Todas as tools são read-only, sem mutações ou PSP.
- [x] Primeiros E2E Playwright e Flutter Android contra backend/DB em schemas isolados (não cobrem a matriz completa).
- [x] Matriz local de falhas/timeout, expiração/late payment, concorrência, deduplicação, restart de API/worker/pool e restore mobile coberta por PostgreSQL, HTTP fixtures, Flutter e jornadas browser; QR merchant em dispositivo fica para validação posterior com payload genuíno autorizado.
- [x] Isolamento PostgreSQL por teste nas três demos; Ofertas, Click & collect e Reservas passaram `-race -count=3` com paralelismo padrão nesta revisão (12/10/2026).
- [x] Worker independente de eventos/expiração para a demo ofertas; validação PostgreSQL e smoke de processos separados.
- [x] OpenAPI cobre todas as rotas HTTP registradas de Ofertas, Click & collect e Reservas; specs passaram `openapi-spec-validator==0.7.2` e `tooling/check_openapi_routes.py` compara cobertura exata (26/11/8 rotas).
- [x] Job MCP e validação OpenAPI/route coverage adicionados ao workflow; actionlint v1.7.7 passou via `mise exec -- go run ...` nesta revisão. O workflow hosted ainda não rodou e não bloqueia o aceite local.
- [x] Smoke Chromium raiz passou nas três demos usando PostgreSQL descartáveis isolados e cleanup dos projetos temporários; repetido após a fatia merchant em 12/10/2026.

### Ofertas merchant Woovi — validação local (12/10/2026)

O backend merchant é opt-in por `WOOVI_APP_ID`; o build mobile também exige `WOOVI_MERCHANT_CHECKOUT_ENABLED=true`. Sem AppID, as rotas merchant/webhook nem são registradas. Configurar AppID sem endpoint fixture usa a API oficial de produção e pode cobrar dinheiro; nenhum AppID foi usado nesta validação. Criação persiste attempt/correlationID antes de um único POST; timeout/resultado incerto usa somente GET. Webhook verifica assinatura RSA sobre body bruto, chaves com cache/rotação, deduplica e persiste antes do ACK. SDK recebe somente `brCode` emitido pelo provedor para sessão pending; QR pagável não foi exercitado.

Gates desta revisão: Ofertas PostgreSQL isolado por teste, `go test -race -count=3 ./...` com paralelismo padrão, build, vet, gofmt e golangci-lint; Click & collect e Reservas também passaram PostgreSQL real `-race -count=3` em paralelo; MCP passou stdio para as três configurações, `-race -count=2`, vet, build e golangci-lint; teste Flutter Click & collect acrescentou timeout sem retry e restore após reinício do cliente, seguido de analyze/test/APK debug. Tooling (12 testes, Ruff/format/compileall), OpenAPI (26/11/8), actionlint e smoke Chromium das três demos passaram. Web/Flutter das demais demos têm gates aprovados e registrados nas seções correspondentes. Nenhuma chamada PSP/sandbox, pagamento, deploy ou publicação foi feita. O aceite local está concluído; QR merchant em dispositivo depende de payload genuíno autorizado e foi explicitamente movido para validação posterior.

## Click & collect

- [x] Backend Go e PostgreSQL independentes, seed, ledger de migrations, preço autoritativo e reserva concorrente sem oversell.
- [x] Capability de pedido/código de retirada armazenados como hash no backend; acesso da web em cookie HttpOnly por pedido e mobile em Flutter Secure Storage.
- [x] Cancelamento pendente idempotente, expiração em lote, evento/cobrança local duráveis, worker após restart e exceção para confirmação tardia sem reabrir estoque/retirada.
- [x] Web/BFF e painel local da loja; Flutter cliente local; pagamento sintético explícito, sem payload Pix/PSP.
- [x] Contrato OpenAPI estático em `click-collect/backend/openapi.yaml`; documentação e roteiro independentes em `click-collect/README.md`, `click-collect/backend/README.md` e `docs/click-collect-local.md`.
- [x] Testes PostgreSQL `-race -count=5`, HTTP/worker, browser Chromium duas execuções sequenciais e Flutter analyze/test/APK debug.
- Workflow hosted e teste iOS/Keychain em macOS são validações pós-plano documentadas no roadmap, não pendências locais.
- [x] MCP local read-only consulta catálogo/fila via API loopback e token de operador; não pode criar pedido/pagamento, iniciar preparo ou consumir retirada.
- [x] Revisar localmente limites, falhas, exposição de dados e operação do MVP; achados em [local-security-review.md](local-security-review.md). Login humano de produção, observabilidade/backups de serviço real e implantação não pertencem ao escopo loopback desta demo.

Validação final local desta fatia: Go `-race -count=5` contra PostgreSQL real; Browser Chromium + API Go + worker + DB real passou duas execuções consecutivas, cada uma em schema efêmero. Web: format, check (0 warnings), lint, 4 testes, build e audit passaram. Flutter: format, analyze, 5 testes e APK debug passaram; teste de integração `flutter drive` passou em aparelho físico Samsung SM-A146M (Android 15), com PostgreSQL descartável, servidor loopback e `adb reverse` temporário. O primeiro ciclo identificou que a fixture não rolava até controles fora da viewport e que `go run` órfão mantinha listener antigo; fixture foi corrigida para rolar e aguardar renderização, e repetição com binário gerenciado terminou verde. Tooling Python: Ruff/format, compileall e 9 testes passaram. Contrato OpenAPI mantido no repositório; actionlint no workflow passou; `git diff --check` passou. O emulador continuou indisponível (`-6`), mas o aparelho físico validou o fluxo. Nenhuma CI hosted foi disparada, pois não houve push/commit.

## Outras demos

### Reservas

- [x] Backend Go e PostgreSQL independentes; agenda em fuso IANA, disponibilidade 14 dias, resource seedado e preço autoritativo.
- [x] Exclusion constraint GiST para intervalo ocupado com buffer, criação transacional de hold/pagamento sintético, capabilities privadas armazenadas como hash.
- [x] Worker persistente para evento pago e expiração; pagamento após deadline vira `payment_exception`, mesmo se o worker de expiração ainda não marcou a reserva, sem reabrir/reivindicar slot.
- [x] API HTTP `/v1`, autenticação separada de capability/operator/simulator, contrato OpenAPI canônico e referência Scalar em `/api-reference`.
- [x] Web/BFF cliente e operador local; cookie HttpOnly path-scoped e segredos de operador/simulador server-only.
- [x] Flutter próprio com `flutter_secure_storage`, sem retry automático de POST com resultado incerto; cleartext Android limitado a loopback.
- [x] Go/PostgreSQL `-race -p=1 -count=3`, vet e build; cobertura concorrência, adjacência, falha tardia, cancelamento, capability, restart de pool e migration repetida.
- [x] Chromium E2E contra Postgres real/schema isolado: Scalar renderiza o OpenAPI canônico; agenda → hold → evento sintético → worker → operador.
- [x] Web format/lint/check/build/audit; Flutter format/analyze/4 testes/APK debug; timeout móvel validado como resultado incerto sem retry; Ruff/compile do runner.
- [x] MCP local read-only da demo (consulta de disponibilidade e fila autorizada; sem mutações).
- [x] Threat review local ampliada; veja [local-security-review.md](local-security-review.md).
- CI hosted e validação iOS/Keychain em macOS são etapas posteriores, não pendências de conclusão local.

Validação local Reservas: Chromium passou (2 testes) em schema PostgreSQL efêmero; browser E2E confirmou Scalar renderizando o OpenAPI canônico servido em `/openapi.yaml` e a jornada de reserva. Android físico Samsung SM-A146M/Android 15 passou a jornada de hold privado e cancelamento usando PostgreSQL/API temporários, secure storage e `adb reverse` removido no cleanup. A suíte Go `-race -p=1 -count=3`, vet, build e golangci-lint passou novamente após a regressão de pagamento após deadline; web format/lint/check/build e `npm audit --audit-level=high`, Flutter format/analyze/test/APK e Ruff/compile do runner passaram. MCP read-only agora está implementado; Hosted CI não foi disparada. A auditoria ainda reporta seis advisories de baixa severidade em dependências transitivas do Scalar. O aviso `adapter-auto` informa que não há target de deploy configurado — consistente com a restrição loopback, sem implantação autorizada.

### OpenAPI e MCP local — implementação em 12/10/2026

As três specs OpenAPI passaram `openapi-spec-validator==0.7.2`; o checker de cobertura encontra exatamente 26 rotas Ofertas (API + simulador + merchant/webhook opt-in), 11 Click & collect e 8 Reservas. O CI local agora executa esse gate; o run hosted desta revisão não foi realizado e fica registrado como validação posterior. O servidor MCP Go registra somente tools GET de uma demo selecionada, com origem IP loopback estrita, autenticação do operador quando necessária, redirects/proxy desabilitados, timeout/resposta limitados e erros sem conteúdo sensível. Nesta revisão, o binário stdio iniciou com cada `DEMO_NAME` e validou rota/header GET via fixtures; `go test -race -count=2 ./...`, vet, build e golangci-lint passaram. Nenhum commit/push, PSP, sandbox ou deploy foi realizado.

O smoke raiz `python3 tooling/run_all_demos_smoke.py` passou Chromium para Ofertas, Click & collect e Reservas em três PostgreSQL efêmeros/projetos Compose separados; o runner limpou seus próprios projetos e volumes. O smoke de ofertas e Click & collect usa duas execuções de browser conforme os runners de cada demo.

Scalar é carregado sob demanda somente na rota `/api-reference`; a geração do build ainda reporta um chunk grande nessa rota. A versão fixada mantém seis advisories `low` transitivos de AI chat; o gate configurado em `high` passa.

## Documentação e validação

- [x] Roteiro local com requisitos, portas, comandos, estados esperados e troubleshooting.
- [x] Comparação dos simuladores e limites do reaproveitamento.
- [x] Guia sandbox distingue o adapter merchant opt-in de Ofertas, o exemplo SDK separado e as validações externas ainda não executadas.
- Walkthrough independente por pessoa desenvolvedora nova, usando somente a documentação, é recomendado como feedback pós-conclusão e não é gate local.
- [x] Revisão local de ameaças para as três demos; veja [local-security-review.md](local-security-review.md).
- [x] Checklists locais de release candidate separados por demo/MCP em [local-rc-checklists.md](local-rc-checklists.md); critérios de validação não executados continuam pendentes.

### Validações posteriores à conclusão local — fora do plano

- CI hosted das alterações atuais: registrar SHA/URL e resultado depois de publicação autorizada; não é gate do aceite local.
- iOS/Keychain: executar build e jornada nativa em macOS, quando disponível.
- Sandbox PSP: só após implementação e validação local do adapter; exige conta própria/autorizada e autorização explícita para chamadas/escritas. Seguir `docs/sandbox.md`; sem credenciais ou payloads fictícios.
- Produção/deploy e identidade humana: não fazem parte destas demos loopback; requerem escopo, threat review e autorização separados.

### Worker independente — validação local

Os loops de pagamento e expiração foram extraídos do processo HTTP para `cmd/offers-worker`. API e worker compartilham o store/migração existente, rodam como processos distintos e recebem context cancellation em SIGINT/SIGTERM; o token de operador não é repassado ao worker pelo harness. O Dockerfile contém os dois executáveis, com API como entrypoint padrão.

Validação desta fatia: PostgreSQL real, suíte Go `-race -p=1 -count=3`, build, vet, gofmt, golangci-lint 0 issues e Docker build passaram. Smokes `--browser`, `--web` e `--mobile` passaram duas fixtures cada com processos API+worker distintos e schemas isolados. A corrida Android descrita abaixo foi encontrada durante esta validação. Testes verificam shutdown, modo local obrigatório e ausência do token operador no ambiente do worker. Checkout não foi publicado nesta etapa; Actions verde anterior é SHA `1e4af23`, antes destas mudanças.

### Correção da corrida Android restore — 06/10/2026

Falha reproduzida: abrir “Meus pedidos” durante a carga iniciada pelo `initState` fazia `_loadOrderHistory()` retornar imediatamente quando `_loadingHistory` já era true; o modal então era construído antes da carga concorrente terminar, podendo ficar vazio e fazer o E2E falhar na fase `restore`. Um widget test com resposta HTTP adiada reproduziu a falha antes da correção. Agora chamadas simultâneas compartilham/aguardam a mesma `Future`; o modal abre depois da carga. O runner também reporta um resumo allowlistado e sanitizado das falhas Flutter, sem imprimir IDs longos, bearer tokens ou URLs.

Após a correção passaram: widget regression + teste single-flight existente, suíte Flutter completa (18 testes, um teste backend omitido pelo comando padrão), analyze/format e APK debug; Android `medium_phone` com API/worker/PostgreSQL reais, 10 execuções consecutivas completas (20 fases create/restore), cada uma em schema isolado; cliente mobile/PostgreSQL em duas fixtures; tooling Python 9 testes/Ruff. Isso valida a corrida observada neste emulador genérico, não iOS, aparelho físico, Android CI ou a matriz global.

As suites existentes de Go/PostgreSQL, web e Flutter são executadas antes de registrar cada entrega. Smoke HTTP complementa, não substitui testes de UI. Confira o resultado mais recente no relatório da execução; não interprete checkboxes como evidência de sandbox ou dispositivo.

### Validação deste ajuste documental — 04/10/2026

- Smoke de ofertas executado duas vezes por rodada em schemas exclusivos, incluindo leitura SQL de pedido retirado, evento processado e cobrança paga.
- Simulador Woovi do checkout MCP: criação/consulta HTTP reais passaram. Como as portas fixas estavam ocupadas, foi compilado com overlay temporário apenas para bind efêmero, sem editar o checkout irmão.
- Go/PostgreSQL real: `go test -race -p=1 -count=3 ./...`, build, vet, gofmt e golangci-lint passaram.
- Tooling Python: cinco testes de segurança/startup, Ruff 0.14.10 lint/format e compilação dos módulos.
- Documentação: formatação e links locais verificados.
- Nenhum código web/Flutter alterado; suas suites não foram reexecutadas neste ajuste documental. E2E UI, sandbox e iOS continuam pendentes.
- A instância Docker antiga apresentou falha de runtime no startup; não foi removida/recriada. A validação usou um novo projeto PostgreSQL de teste e manteve seus dados.

### Slice seguinte — sessão local sem QR

Implementado contrato autenticado de emissão/consulta, sem Pix inventado e sem modificar SDK. Testes PostgreSQL/HTTP em schemas exclusivos cobrem concorrência (mesma chave, chaves diferentes e mesma chave em pedidos distintos), hashes/TTL, isolamento de credenciais, replay após reabertura/migração, preço autoritativo, worker, prazo e pagamento tardio. Smoke com processo real agora inclui emissão/replay/consulta da sessão e verifica sessão/chave únicas no SQL. Isso não conclui checkout Pix, ownership de cliente ou integração de UI.

Gates do slice: seis testes novos de contrato (quatro com PostgreSQL isolado), suíte Go completa com `-race -p=1 -count=3`, build/vet/gofmt/golangci-lint, smoke de processo completo em dois schemas, cinco testes do tooling Python, Ruff lint/format e Prettier passaram. Reset/revogação foi testado apenas em schema descartável exclusivo do teste, sem tocar pedidos externos. Web/Flutter não tiveram alteração de código nem validação de UI neste slice.

### Slice seguinte — cliente local e BFF privado

Capability de vinte minutos emitida uma vez com a reserva, hash no banco, consulta privada e emissão de checkout com revalidação após locks. BFF mantém token em cookie HttpOnly/SameSite/path; resposta de reserva e action/load não o serializam. Fluxo HTTP/SSR com processos SvelteKit/Go e PostgreSQL reais passou em dois schemas, incluindo cookie privado, ausência de token no HTML, acesso só por ID negado, sessão idempotente, worker/status e retirada única. Não é Playwright/JavaScript E2E. API pública legada/mobile ainda loopback-only; SDK Pix, identidade completa e demais demos continuam pendentes.

Gates: quatro testes novos de autorização/rollback (três PostgreSQL isolado), suíte Go completa `-race -p=1 -count=3`, build/vet/gofmt/golangci-lint; web 59 testes, lint/check/format/build, autofixer Svelte sem problemas; tooling cinco testes e Ruff; smoke HTTP direto e BFF em dois schemas cada. Gitleaks nos diretórios de código/testes tocados sem leaks. Build web mantém aviso `adapter_missing`; nenhum deploy, browser/dispositivo ou sandbox real validado.

### Mobile por capability — 05/10/2026

Mobile usa GET privado com capability escopada por origem/pedido e TTL do backend; `flutter_secure_storage` 11.2.0, nunca token em shared_preferences. Sem acesso ou com prazo vencido: nenhuma consulta pública; 401 encerra polling/remove estado anterior como confirmação. Falha de escrita mantém reserva e acesso em memória com aviso de perda após restart. Parsing/URLs/redirects/deadlines defensivos e POST sem retry. Android sem backup/transferência de shared preferences; iOS acessibilidade Keychain restrita ao aparelho.

Runner `--mobile`: cliente Flutter real → backend Go → PostgreSQL em dois schemas, reserva única/estoque/preço/consulta privada/restart de cliente comprovados; armazenamento nativo é substituído. Build APK debug passou com aviso de SDK XML incompatível entre ferramentas locais. **E2E UI em dispositivo e Keystore/Keychain nativos ainda pendentes**, assim como Pix/SDK, outras demos e sandbox. Consulta pública legada da API permanece por compatibilidade de tooling, não usada por web/mobile novos.

Formatação Dart/Go/Prettier/Ruff aplicada aos códigos alterados e checada, conforme pedido. Suíte mobile cobre também 401 encerrando polling/retirando confirmação antiga; teste com backend real é executado separadamente pelo runner, não contado como aprovado quando omitido no comando padrão.

### Fechamento do alias legado — 05/10/2026

Snapshots anteriores acima descrevem o estado de seus slices. Estado atual: GET `/v1/orders/{order_id}` exige a mesma capability da rota customer, com TTL/401/no-store, e não é público. GET `/v1/operator/orders/{order_id}` permite diagnóstico pelo operador sem reemitir token cliente. Smoke/roteiros migrados. Pedido sem capability não ganha acesso por ID; autenticação humana completa e produção ainda pendentes.

Regressão demonstrou a falha original (200 anônimo) antes da correção; depois, suíte Go/PostgreSQL completa passou `-race -p=1 -count=3`, mais build/vet/gofmt/golangci-lint. Smokes API/BFF/mobile passaram duas vezes por modo em schemas independentes. Tooling: cinco testes, Ruff/format; Gitleaks backend/docs sem leaks. Nenhum sandbox/pagamento real/deploy/publicação.

### Primeiro E2E Chromium — após publicação cf03359

`@playwright/test` 1.63.0 fixado, modo `--browser` com duas fixtures isoladas, sem retries/reset. Teste de interface cobre reserva, HttpOnly/SameSite/TTL, ausência de credenciais no DOM/JS, contexto anônimo negado, restart de contexto com estado somente em memória, sessão idempotente e confirmação local/worker/retirada. PostgreSQL confirma pedido/evento/cobrança/sessão/chave únicos e dois grants. Sem segredo operacional no processo web/Chromium/página; traces/screenshots/vídeos/storageState em arquivo desabilitados. Primeiro fluxo E2E de navegador, **não toda a matriz** de concorrência/timeout/expiração/restart de backend. Keystore/Keychain e E2E mobile nativo pendentes; nenhum dispositivo conectado na inspeção local, emulador Android genérico disponível. Playwright usa fallback Ubuntu no host atual. Estas mudanças são posteriores ao commit publicado e não foram commitadas/pushadas novamente.

Gates finais: 59 testes web, lint/check/format/build/audit; cinco testes Python/Ruff; smokes BFF/mobile 2x e Chromium 2x após esperar navegação explícita no replay. Houve uma falha intermitente de browser em execução paralela e um timeout inicial de ESLint sob carga alta do host; cinco execuções sequenciais de browser e a execução final passaram, assim como repetição unitária sem aumentar timeout. Causa do incidente paralelo não comprovada; estabilidade sob carga continua a investigar, não ocultada por retry automático.

### Android nativo — após publicação e421466

Runner `--android-device` exige serial explícito do perfil genérico `medium_phone`, portas loopback efêmeras via adb reverse e schema PostgreSQL próprio. Integração SDK Flutter com fases `create`/`restore` executadas em processos distintos, armazenamento seguro Android real, sem mock/operador no app. Reserva por UI, confirmação no simulador/worker, estado/histórico depois de restart; retirada única feita pelo harness, SQL de pedido/evento/cobrança/grant únicos conferido, zero sessões SDK. Passou em duas fixtures independentes. Não valida iOS/Keychain, dispositivo físico, checkout Pix nem toda matriz de falhas.

Startup gráfico do emulador falhou por Qt/xcb sem display; mesmo perfil iniciou com `-no-window`, sem modificar/wipe do AVD. Restore inicial falhou porque `flutter test` desinstala app por padrão; `--no-uninstall` preserva instalação/dados e a regressão nativa passou. Testes Python verificam esse argumento, ausência de tokens/DB em dart-defines e recusa de serial/perfil inválido; tooling agora tem sete testes. Dados do app/AVD e schemas preservados. Novas alterações nativas ainda não publicadas; commit mais recente enviado é e421466.
