# Woovi Pix Examples

Repositório público com demos independentes de Pix. Ferramentas são fixadas por projeto: Go/Node via mise, Flutter via FVM e dependências via gerenciador nativo de cada stack. Go 1.27.1 e Node 24.21.0 estão fixados em `mise.toml`; Flutter 3.47.6 está fixado via FVM nos projetos mobile já iniciados.

`ofertas-relampago/backend`, `ofertas-relampago/web` e `ofertas-relampago/mobile` compõem a demo de Ofertas. Click & collect e Reservas também têm backend, PostgreSQL, web/BFF e app Flutter independentes. Todos os fluxos de pagamento são sintéticos: não geram cobrança Pix nem movimentam dinheiro.

## Comece aqui

- [Executar e testar sem sandbox](docs/local.md): API, PostgreSQL, web/mobile, confirmação simulada e retirada.
- [Sandbox: requisitos e limites atuais](docs/sandbox.md): o que já pode ser testado no SDK e o que falta integrar nestas demos.
- [Simuladores e repositórios relacionados](docs/simulators.md): diferenças entre o simulador persistido de ofertas, o simulador HTTP Woovi e o checkout exemplo do SDK.
- [Contrato e estados de ofertas](docs/offers-contract.md): rotas, autoridade do backend, erros e estados.
- [Revisão de segurança local](docs/local-security-review.md): controles, riscos aceitos e limites do MVP loopback.
- [Checklists RC locais](docs/local-rc-checklists.md): gates separados por demo e MCP, com itens locais ainda pendentes.
- [Servidor MCP local](demo-mcp/README.md): tools estritamente de leitura, uma demo por processo e configuração loopback.
- [Checklist de entrega](docs/status.md): implementado, validações realizadas e pendências.

| Demo              | Estado atual                                                                                                                                        |
| ----------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| Ofertas-relâmpago | Backend/worker/PostgreSQL, web/BFF e Flutter locais; checkout merchant ainda não conectado; sem login humano de produção (fora do escopo loopback). |
| Click & collect   | Backend/worker/PostgreSQL, web/BFF e Flutter independentes; pagamento sintético e retirada local; sem PSP ou login humano de produção.              |
| Reservas          | Backend/worker/PostgreSQL, web/BFF e Flutter independentes; agenda/hold e pagamento sintético; sem PSP ou login humano de produção.                 |

**A implementação local ainda está em andamento; não é um produto pronto para produção.** Restam gates locais ampliados, revisão de ameaças e validação da documentação por uma pessoa desenvolvedora nova. CI hosted, iOS/macOS e sandbox são verificações posteriores ao aceite local, não bloqueios do plano. Não use comprovante/callback da interface como autorização de entrega. Não pague códigos demonstrativos em banco real.
