# Ofertas-relâmpago — backend local

Veja o [roteiro completo local](../../docs/local.md), o [contrato HTTP](../../docs/offers-contract.md), a [especificação OpenAPI](openapi.yaml), o [MCP local somente leitura](../../demo-mcp/README.md) e os [limites sandbox](../../docs/sandbox.md). Para validar o fluxo em schemas isolados sem reset, execute `python3 tooling/run_offers_smoke.py` da raiz após subir o PostgreSQL.

O operador também pode emitir uma sessão local de checkout sem QR em `POST /v1/operator/orders/{order_id}/checkout`, com `Idempotency-Key` e sem corpo, e consultar seu status correlacionado em `GET /v1/operator/orders/{order_id}/checkout`. A credencial curta de cliente permite somente `GET /v1/checkout-sessions/{checkout_id}`; não é checkout Pix SDK completo. Detalhes, estados e limites no contrato.

Novas reservas em `POST /v1/orders` recebem capability de pedido uma única vez (`order_access_token`, `order_token_expires_at`), hash persistido atomicamente com a reserva e TTL de vinte minutos. Esse Bearer consulta `/v1/customer/orders/{order_id}` e emite `/checkout`, sem ser operador. BFF web guarda capability em cookie HttpOnly. Não a imprima/coloque em URL/histórico; GET público legado não reemite token. Isso é posse local da reserva, não login de produção.

Demo educativa de checkout para uma oferta de estoque limitado. Por padrão, o banco e o simulador são locais e não há credencial nem chamada para Woovi. Um adapter merchant opcional existe atrás de configuração server-side (`WOOVI_APP_ID`); habilitá-lo pode criar cobranças reais na conta configurada. Não defina essa variável nem habilite o checkout sem autorização separada para cada teste de pagamento.

## Requisitos

- Go 1.27.1
- Docker Compose
- `curl`
- `jq` para projetar apenas campos públicos nos exemplos de terminal

## Executar

Inicie PostgreSQL e API no primeiro terminal. O worker roda em processo independente no segundo terminal.

```sh
docker compose -p woovi-offers up -d --wait postgres
export DATABASE_URL='postgres://offers:offers-local-only@127.0.0.1:55440/offers?sslmode=disable'
export TEST_DATABASE_URL="$DATABASE_URL"
export DEMO_MODE=true
export DEMO_OPERATOR_TOKEN="$(openssl rand -hex 32)" # secreto local; nunca commitar
mise exec -- go run ./cmd/offers
```

No segundo terminal, use o mesmo `DATABASE_URL` e `DEMO_MODE`; não é necessário compartilhar o token de operador:

```sh
cd ofertas-relampago/backend
export DATABASE_URL='postgres://offers:offers-local-only@127.0.0.1:55440/offers?sslmode=disable'
export DEMO_MODE=true
mise exec -- go run ./cmd/offers-worker
```

A API fica em `http://127.0.0.1:8080`; simulador em `http://127.0.0.1:8081`. Ajuste `API_ADDR`/`SIMULATOR_ADDR` se essas portas estiverem ocupadas. Use `:0` para obter portas efêmeras (os endereços escolhidos aparecem nos logs e o próprio processo configura o endereço interno da API para o simulador). A oferta seed `demo-offer` tem uma unidade. O modo demo habilita rotas `/dev`; não as habilite em deployments reais. API, simulador e worker são processos independentes; todos usam o mesmo banco local e permanecem isolados do restante do monorepo. O Dockerfile inclui `/offers` e `/offers-worker`, com a API como entrypoint padrão; para o worker, substitua o entrypoint por `/offers-worker`.
A API e o simulador exigem `DEMO_MODE=true` e só aceitam bind em IP loopback (`127.0.0.1` ou `::1`); não suportam deployment. Sem `WOOVI_APP_ID`, as rotas merchant ficam desabilitadas e nenhuma chamada PSP é feita. Quando configurado, `WOOVI_API_BASE_URL` aceita somente host HTTPS oficial ou HTTP loopback para fixtures; sem override, o cliente usa a API oficial de produção. **Isso pode movimentar dinheiro**: mantenha a configuração ausente durante desenvolvimento e testes locais. Não registre AppID no mobile, browser, documentação ou logs.

## Fluxo HTTP

```sh
curl -s http://127.0.0.1:8080/v1/offers
curl -sS -X POST http://127.0.0.1:8080/v1/orders \
  -H 'content-type: application/json' -d '{"offer_id":"demo-offer"}' | jq '{id,amount_cents,state}'
# use o ID retornado (ORDER_ID); valor é congelado no servidor
curl -i -X POST http://127.0.0.1:8081/v1/charges \
  -H 'content-type: application/json' -d '{"order_id":"ORDER_ID"}'
curl -i -X POST http://127.0.0.1:8081/v1/charges/ORDER_ID/pay
curl -s http://127.0.0.1:8080/v1/operator/orders/ORDER_ID \
  -H "authorization: Bearer $DEMO_OPERATOR_TOKEN"
curl -s http://127.0.0.1:8080/v1/operator/orders \
  -H "authorization: Bearer $DEMO_OPERATOR_TOKEN"
# após confirmação local, emita token de retirada e valide-o uma única vez:
curl -i -X POST http://127.0.0.1:8080/v1/operator/orders/ORDER_ID/pickup-token \
  -H "authorization: Bearer $DEMO_OPERATOR_TOKEN"
curl -i -X POST http://127.0.0.1:8080/v1/operator/orders/ORDER_ID/pickup \
  -H "authorization: Bearer $DEMO_OPERATOR_TOKEN" -H 'content-type: application/json' \
  -d '{"pickup_token":"TOKEN_RETORNADO"}'
```

Todas as rotas HTTP usam prefixo `/v1`. Campos JSON e parâmetros usam `snake_case`. Erros seguem `{ "message", "error_code", "extra"? }`; lógica cliente usa `error_code` estável. `400 MALFORMED_REQUEST` é para request malformada; `413 PAYLOAD_TOO_LARGE` indica corpo acima do limite; `422 INVALID_PARAMS` inclui `extra.validation_errors[]` para payload semanticamente inválido; 404/409 usam códigos específicos (`409` cobre também transição em conflito com estado atual), 412 fica reservado a pré-condições de negócio não satisfeitas, 502 classifica falha local e 500 sempre `UNEXPECTED_ERROR` genérico. Cenários de webhook/pagamento só são registrados com `DEMO_MODE=true`; API e leitura/criação da cobrança sintética local seguem disponíveis no modo local.

Consulta por ID sem credencial foi encerrada: `GET /v1/orders/{order_id}` é agora alias de `/v1/customer/orders/{order_id}`, ambos exigem capability de pedido e retornam 401 para ausência/expiração/outro pedido. Operador usa `GET /v1/operator/orders/{order_id}`, inclusive para pedidos antigos/sem capability; essa consulta não emite token de cliente. Todas essas consultas são `no-store`. O exemplo de terminal projeta só campos públicos da reserva com `jq`; não imprima credenciais. Para possuir o pedido como cliente, prefira web/mobile ou tooling que mantém a capability em armazenamento apropriado.

Simulator `/v1/charges` deriva o valor do pedido pelo backend e persiste a cobrança no PostgreSQL; é idempotente por `order_id`, inclusive após reinício. `pay` atualiza o status e envia evento pago ao endpoint local; o backend persiste e deduplica o evento antes do HTTP 202 e um worker processa o evento. O worker reserva eventos com lease durável, recupera leases vencidos e agenda retry exponencial limitado para falhas transitórias. Há também um job periódico de expiração. Para exercitar webhook duplicado, repetir `POST /v1/dev/webhooks/paid` com o mesmo `event_key`; reusar a chave em outro pedido conflita. `POST /v1/dev/scenarios/duplicate_paid/ORDER_ID` simula reenvio do evento pago; `POST /v1/dev/webhooks/ORDER_ID/late_paid` simula notificação tardia. Cenários `/v1/dev` só funcionam com `DEMO_MODE=true`. Falta de estoque usa `412 OFFER_UNAVAILABLE`; repetição de transição terminal usa `409 ORDER_NOT_ELIGIBLE`.

Retirada local: rotas `/v1/operator/*` exigem `Authorization: Bearer $DEMO_OPERATOR_TOKEN`; configure segredo aleatório de pelo menos 32 caracteres antes de iniciar (`openssl rand -hex 32`). Não há valor padrão. O operador emite `POST /v1/operator/orders/{order_id}/pickup-token` somente após pagamento confirmado. O token aleatório é retornado uma vez, apenas seu hash fica armazenado e emitir outro substitui o anterior. `POST /v1/operator/orders/{order_id}/pickup` consome o token atomicamente e marca `picked_up_at`; token inválido, pedido não pago e retirada repetida são recusados. Rotas de operador são gated por `DEMO_MODE` e o serviço permanece loopback-only; ainda é um protótipo sem gestão de identidade/usuários, não use em produção.

Para simular timeout incerto após a cobrança ser criada, use `POST /v1/dev/scenarios/timeout?order_id=ORDER_ID` (retorna 504, mas persiste a cobrança). Reconcilie consultando `GET /v1/charges/ORDER_ID` ou repetindo `POST /v1/charges/ORDER_ID/retry`; ambos retornam a mesma cobrança por referência idempotente. Rotas que simulam pagamento, retry ou webhooks e cenários `/v1/dev` só são registradas quando `DEMO_MODE=true`; fora desse modo retornam 404. Esse fluxo é apenas do simulador local.

## Testes

Com PostgreSQL real disponível:

```sh
TEST_DATABASE_URL="$DATABASE_URL" mise exec -- go test -race -count=3 ./...
go build ./...
go build ./cmd/offers-worker
gofmt -l .
golangci-lint run ./...
```

Cada teste de integração exige `TEST_DATABASE_URL` loopback e cria seu próprio schema descartável, removido ao final; filas de eventos e migrações não são compartilhadas entre testes. Isso permite o paralelismo padrão entre pacotes. O teste concorrente libera 24 clientes juntos contra a última unidade e verifica um pedido vencedor no PostgreSQL. Também testa expiração, corrida entre expiração e pagamento, recuperação de lease em um Store reaberto e deduplicação HTTP/evento.

O schema de cada teste fica isolado do banco principal e das demais suítes. Sem `TEST_DATABASE_URL`, os testes PostgreSQL são ignorados; não conte um skip como validação de integração.

## Limites desta fatia

Autenticação de operador é um Bearer secret local, sem gestão de identidade/usuários. O adapter merchant e a verificação de webhook são opcionais e permanecem loopback-only, sem identidade humana de produção nem exposição pública para callbacks. O servidor MCP local oferece apenas consultas e não cria cobrança nem substitui autorização merchant. O simulador persiste cobranças sintéticas no banco local e nunca é um adapter PSP. Esta demo não é uma integração de pagamentos pronta para produção. O simulador inclui cenários básicos para timeout/rate limit/atraso e timeout pós-criação reconciliável localmente por referência.

## Interfaces da demo

A interface web fica em `../web` (SvelteKit) e o app em `../mobile` (Flutter/FVM). Ambos consultam este backend local. As telas públicas apenas listam ofertas e criam pedidos; não iniciam pagamento. Inicie API e banco seguindo este README antes de executar qualquer interface.

O app mobile referencia o package `woovi_pix_flutter` do checkout irmão `../woovi-pix-flutter-sdk`. Por padrão, segue no simulador local sem Pix. O opt-in de UI `WOOVI_MERCHANT_CHECKOUT_ENABLED=true` só habilita o botão no build; a API também precisa ser iniciada separadamente com `WOOVI_APP_ID` no backend. Essa combinação pode criar cobrança real no host padrão, então requer autorização própria. O adapter persiste tentativa/correlationID antes de um único POST e, em timeout, reconcilia apenas com GET; webhook RSA é verificado sobre o body raw e eventos são deduplicados antes do ACK. A credencial de pedido continua sendo capability local, não identidade de cliente de produção. Nunca use AppID no Flutter, nunca invente `pix_copy_paste`, e não configure pagamentos durante smoke/testes locais. Consulte `docs/offers-contract.md` e `docs/sandbox.md` para limites e decisões pendentes.
