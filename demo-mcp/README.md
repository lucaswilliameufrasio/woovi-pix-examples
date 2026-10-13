# MCP local das demos Woovi

Servidor MCP stdio, configurado para **uma** demo por processo. A implementação expõe somente consultas `GET` à API local escolhida: catálogo/status de Ofertas, produtos/fila do Click & collect ou disponibilidade/reservas de Reservas. Não cria pedidos ou reservas, não confirma pagamentos, não altera preparo/retirada, não delega operações de pagamento a outros MCPs ou PSPs e não acessa PostgreSQL diretamente.

## Configuração

Configure no ambiente do processo MCP:

- `DEMO_NAME`: `offers`, `click-collect` ou `reservations`.
- `DEMO_API_BASE_URL`: origem HTTP com IP loopback literal e porta, por exemplo `http://127.0.0.1:8080`. Host remoto, HTTPS, path, query e credenciais na URL são recusados.
- `DEMO_OPERATOR_TOKEN`: o token local já usado pela demo, com pelo menos 32 caracteres. O processo envia Bearer para Ofertas/Reservas e `X-Demo-Token` para a fila Click & collect. Mantenha-o no gerenciador de segredos do cliente MCP; não grave em JSON versionado, argv, prompt ou log.

Execute a partir da raiz do repositório:

```sh
DEMO_NAME=offers \
DEMO_API_BASE_URL=http://127.0.0.1:8080 \
DEMO_OPERATOR_TOKEN="$DEMO_OPERATOR_TOKEN" \
mise exec -- go run ./demo-mcp/cmd/demo-mcp
```

O backend correspondente deve estar ativo e em loopback. Troque a seleção e a URL para uma instância própria de cada demo; nunca aponte uma configuração para rede, sandbox ou produção. Cada processo cria ferramentas só para a demo configurada.

## Ferramentas

| Demo            | Tool                                      | Acesso                                                 |
| --------------- | ----------------------------------------- | ------------------------------------------------------ |
| Ofertas         | `offers_list_catalog`                     | Catálogo público local                                 |
| Ofertas         | `offers_get_order`                        | Pedido por rota de operador autenticada                |
| Ofertas         | `offers_get_local_checkout`               | Sessão de simulação correlacionada, sem Pix/capability |
| Click & collect | `click_collect_list_products`             | Catálogo local                                         |
| Click & collect | `click_collect_list_store_orders`         | Fila de loja autenticada e limitada pelo backend       |
| Reservas        | `reservations_get_availability`           | Disponibilidade calculada pelo backend para `date`     |
| Reservas        | `reservations_list_operator_reservations` | Lista local de operador autenticada e limitada         |

Todas as ferramentas são marcadas read-only e implementadas com `GET` fixo; não há ferramenta genérica de HTTP. O client recusa redirecionamentos, limita resposta a 1 MiB e requests a cinco segundos, desativa proxies e retorna erros sem corpo da API, token ou detalhes de transporte. IDs e datas são validados antes da chamada.

## Validação

```sh
cd demo-mcp
mise exec -- go test -race ./...
mise exec -- go vet ./...
mise exec -- go build ./...
```

Os testes cobrem cliente MCP contra as tools de cada demo, allowlist de rotas, autenticação, rejeição de hosts externos/inputs inválidos, erros sanitizados e execução real do binário via stdio com as três configurações (`DEMO_NAME`), validando GET e header de operador sem mutações.
