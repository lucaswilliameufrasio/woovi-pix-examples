# Woovi Pix Examples — roteiro de implementação local

Este roadmap reúne implementação e validação abrangente **local** das três demos. É uma sequência proposta, sem datas ou estimativas. Só itens locais impedem concluir este plano; validações dependentes de plataformas/serviços externos ficam documentadas para depois e não são critérios de aceite local. O checklist de evidências fica em [status.md](status.md); contratos e limites estão em [offers-contract.md](offers-contract.md), [sandbox.md](sandbox.md) e [simulators.md](simulators.md).

## Regras de execução

- Manter Ofertas, Click & collect e Reservas como aplicações independentes, inclusive backend e banco.
- Backend continua dono de preço, pagamento, reserva/agenda e autorização de retirada. IDs e histórico local nunca autenticam.
- Usar simuladores e fixtures locais para concluir e testar o plano, sem chamar PSP nem criar payload Pix fictício.
- Validação hosted, iOS/macOS, sandbox e produção é uma etapa posterior à conclusão local. Qualquer chamada/escrita no sandbox, publicação ou deploy exige autorização própria; nada disso bloqueia o aceite local.
- Preservar idempotência e resultado incerto após timeout; não repetir criação às cegas. Pagamento tardio e fulfillment permanecem estados separados.

## 1. Ofertas — concluir integração merchant

**Estado:** fluxo local com PostgreSQL, simulador, worker independente, BFF web e app mobile existe. O adapter merchant Woovi e webhook estão integrados como opt-in ao backend de Ofertas; a UI mobile consegue iniciar e acompanhar uma sessão merchant, mas a affordance vem desligada por padrão. A sessão do simulador local continua sem payload Pix e nunca é convertida em sessão SDK.

- [x] Definir contrato merchant/authorization: capability do pedido autoriza o fluxo; preço vem do pedido no servidor e nenhum preço/recebedor é escolhido pelo cliente.
- [x] Implementar adapter isolado de criação/consulta, host oficial HTTPS (ou loopback fixture), attempt/correlationID persistidos antes do POST, uma única tentativa de create e idempotency key estável no merchant.
- [x] Testar contra HTTP fixtures e PostgreSQL real: timeout pós-criação, reconciliação GET sem segundo POST, duplicatas/keys concorrentes, resultado incerto, webhook inválido/duplicado, valor/correlação/status, expiração e fila de pagamento tardio. PSP permanece fora das suítes.
- [x] Implementar verificação RSA-SHA256 do body bruto, rotação/cache das chaves oficiais, persistência/deduplicação antes do ACK e processamento autoritativo pelo worker.
- [x] Conectar a affordance SDK mobile a sessão merchant válida, protegida por opt-in duplo; ausência de `brCode` para status pending é rejeitada. Não há payload Pix fictício e o simulador local segue sem Pix pagável.
- [x] Atualizar contrato/OpenAPI, documentação e revisão local de ameaças; registrar limites de configuração e procedimento sandbox futuro sem credenciais.
- [x] Flutter: format, analyze, suíte widget/API e APK Android debug passaram com FVM. A fronteira merchant rejeita pending sem `brCode`; QR merchant em dispositivo não foi exercitado porque exigiria payload genuíno autorizado, nunca fabricado. O E2E Android do fluxo local já existente está registrado em `docs/status.md`.

**Aceite local desta fatia:** testes do adapter com servidor de protocolo local e PostgreSQL real validam correlação, replay/idempotência do merchant, timeout/reconciliação, estado/persistência do webhook e a fronteira do SDK; nenhum caminho de cliente escolhe preço/recebedor ou autoriza retirada. Payload de cobrança/QR real e sandbox não foram testados. Os gates E2E e RC locais estão concluídos; walkthrough por outra pessoa é recomendável, mas não bloqueia o aceite.

**Validação posterior ao plano local:** o sandbox só poderá ser usado depois de implementado e aprovado localmente o adapter merchant/webhook; requer conta/credenciais próprias e autorização explícita para cada escrita. Ver procedimento em [sandbox.md](sandbox.md). Não é critério de conclusão local nem autoriza produção.

## 2. Contratos HTTP, OpenAPI e MCP

- [x] Publicar OpenAPI versionado para todas as rotas registradas das três demos, incluindo erros, autenticação, idempotência, limites e estados terminais.
- [x] Implementar MCP do domínio começando por consulta de cobrança correlacionada; cada processo seleciona uma demo e consulta sua API autenticada existente.
- [x] Impedir criação direta de cobrança pelo MCP: todas as tools atuais são GET/read-only; bearer/capability não aparecem nos outputs/logs e nenhum segredo do cliente é repassado.
- [x] Testar protocolo MCP real via cliente em memória e binário stdio contra fixtures HTTP locais; cobrir seleção/escopo, autorização, falha sanitizada, correlação de checkout, redirects e limites de input. Não há tools mutáveis.

**Aceite local:** `openapi-spec-validator==0.7.2` passou nos três contratos; checker compara exatamente handlers registrados: Ofertas 26, Click & collect 11, Reservas 8 rotas (inclui as rotas merchant/webhook opt-in). Job/step correspondentes foram adicionados ao CI. A rota Ofertas de consulta de checkout também passou PostgreSQL real `-race -count=3`; tools MCP passaram `go test -race -count=2`, incluindo stdio. **Validação pós-plano:** o workflow hosted ainda não rodou nesta revisão.

## 3. Matriz de testes, isolamento e CI

- [x] Ampliar a matriz integrada de Ofertas: falha/timeout, reserva concorrente, expiração/late paid, webhook duplicado, retry após reabrir Store/API, lease após worker reaberto, perda/expiração de capability, restore mobile e retirada repetida. Evidências em `docs/status.md` e testes Go/Flutter; não depende de sleeps frágeis.
- [x] Investigar execução paralela e isolar cada teste PostgreSQL em schema próprio nas três demos; suítes Go `-race -count=3` passaram com paralelismo padrão nesta revisão.
- [x] Manter browser Chromium e Android nativo como fluxos distintos. A corrida de restore identificada em 06/10/2026 foi corrigida e passou 10 execuções locais; as três jornadas Chromium integradas também passaram.
- [x] E2E Android dos fluxos locais sem Pix pagável e jobs reproduzíveis por demo estão registrados em `docs/status.md`. O fluxo merchant que exibe QR permanece uma validação posterior, dependente de payload provider-issued autorizado; não fabricar payload nem chamar PSP no aceite local.
- [x] Criar workflow de validação por demo/path: lint/format, unit, integração com PostgreSQL real, builds suportados e E2E isolado; sem etapa de deploy.

**Aceite:** suítes repetíveis com dados isolados e cleanup seguro; falhas não são escondidas por retry automático; CI dá evidência para cada aplicação tocada sem misturar bancos ou segredos.

## 4. Click & collect — demo vertical independente

### Base de domínio para o MVP

- **Cliente:** vê o catálogo, reserva exatamente uma unidade, acompanha pelo acesso privado retornado na reserva e apresenta código de retirada depois que o pedido estiver pronto. ID/histórico local não autorizam consulta.
- **Operador da loja:** usa autenticação local de demo para consultar a fila, iniciar preparo, marcar pronto e conferir/consumir a retirada uma única vez. Isto não representa login humano de produção.
- **Simulador/worker:** confirma somente pagamentos sintéticos via evento persistido; não cria Pix ou chama PSP.
- **Escopo inicial:** uma loja e um produto físico seedado; uma unidade por pedido; estoque e banco exclusivos desta demo. Catálogo permanente e preparo diferenciam este fluxo das ofertas-relâmpago.
- **Estados separados:** pagamento (`pending`, `paid`, `expired`, `cancelled`, `payment_exception`) não se mistura com fulfillment (`awaiting_payment`, `preparing`, `ready_for_pickup`, `picked_up`). Só pagamento confirmado permite iniciar preparo; só `ready_for_pickup` permite retirada. Pagamento tardio não reabre estoque nem autoriza entrega automaticamente.
- **Cancelamento MVP:** cliente cancela somente enquanto o pagamento estiver pendente; a transação libera estoque uma vez. Repetir cancelamento é idempotente. Pagamento após cancelamento/expiração vira `payment_exception`; não há cancelamento nem estorno automático de pedido já pago.
- **Módulos:** domínio/transições; PostgreSQL e reserva/expiração transacionais; API `/v1`; adapter de simulador local + processamento durável; web/BFF server-only; cliente Flutter com capability em armazenamento seguro; operações de loja protegidas.
- **Ordem vertical:** (1) migration/seed, reserva concorrente, capability e estados; (2) API/simulador, eventos e worker/retirada; (3) web/BFF cliente + fila de loja; (4) Flutter cliente e consulta privada; (5) E2E isolado, documentação e CI.
- **Critério de conclusão local:** em uma fixture real de PostgreSQL, cliente reserva → simulador confirma → operador prepara/marca pronto → cliente acompanha → retirada ocorre uma vez; pedidos, estoque e processos não usam Ofertas.

- [x] Confirmar linguagem de domínio, atores e estados: catálogo/produto, pedido, preparo, pronto e retirado; definir cancelamento, indisponibilidade e pagamento tardio.
- [x] Criar backend e schema PostgreSQL próprios, preço autoritativo, reserva de estoque concorrente e autorização server-side para transições.
- [x] Criar web/BFF e app Flutter próprios; manter secrets fora do browser e credenciais de pedido no armazenamento apropriado do mobile.
- [x] Implementar worker/outbox somente conforme necessidade comprovada; qualquer confirmação de pagamento deve ser persistida e idempotente.
- [x] Criar simulador sem Pix pagável e E2E que cobre concorrência, transições fora de ordem, restart e retirada única; ver evidências recentes em `docs/status.md`.
- [x] Publicar contrato OpenAPI desta demo; a spec não oferece operação que ignore transições do domínio.
- [x] Adicionar MCP desta demo sem permitir que ferramenta pule pedido, pagamento ou preparo; tools somente leem API local autenticada.

**Checkpoint histórico (09/10/2026):** domínio, backend/API/PostgreSQL, worker durável, simulador local, BFF/web, app Flutter e guia local tinham sido implementados. Naquele checkpoint faltavam smoke/E2E, CI, OpenAPI/MCP e revisão operacional; as evidências e o estado atualizado estão abaixo/em `docs/status.md`.

**Atualização local (12/10/2026):** OpenAPI/route coverage já passa e MCP read-only desta demo está implementado. A evidência de browser/Android está discriminada em `docs/status.md`. Revisão local de ameaças permanece no plano; login humano de produção é fora do MVP loopback. Hosted run e iOS/Keychain são validações posteriores, não pendências do aceite local.

**Aceite:** uma fixture local percorre pedido → preparo → pronto → retirada exatamente uma vez em cada cliente; seu banco, processos e testes não dependem do schema de Ofertas.

## 5. Reservas — demo vertical independente

- **Base MVP didática registrada (09/10/2026; não é política comercial):** um recurso seedado, “Sala de atendimento”; sessão de 30 min, buffer de 15 min, grade de início a cada 15 min; seg–sex 09:00–17:00 em `America/Sao_Paulo`; disponibilidade até 14 dias; hold de 5 min; preço de seed R$ 120,00 controlado pelo backend. Sem feriados, múltiplos recursos ou refund automático.
- **Atores/jornadas:** cliente lista horários autoritativos → adquire hold atomicamente → usa capability privada para consultar, confirmar simulação local ou cancelar enquanto held; worker confirma evento, expira hold e marca pagamentos tardios como exceção; operador local pode consultar reservas pagas e marcar conclusão, sem representar identidade de produção.
- **Estados independentes:** reserva `held → confirmed → completed`, ou `held → expired/cancelled`; pagamento `pending → paid/expired/cancelled/payment_exception`. Pagamento depois da liberação não readquire horário nem troca a reserva de outro cliente.
- **Fuso/DST:** instantes wire em RFC3339/UTC; resposta inclui offset/local label e IANA zone. Enumerar instantes pela linha do tempo UTC para cada dia local, omitir horários inexistentes e distinguir ocorrências repetidas no fold. Cliente só pode submeter start retornado e backend sempre recalcula elegibilidade.
- **Concorrência:** Postgres é árbitro final com exclusion constraint para intervalo ocupado `[starts_at, ends_at + buffer)` em holds/confirmadas; slots adjacentes são válidos quando intervalo ocupado anterior termina no instante em que o seguinte começa. Hold e pagamento são gravados transacionalmente; expiração libera exatamente uma vez.
- **Módulos/rotas:** agenda/serviço e projeção de disponibilidade; store/transições; API `/v1`; simulador local + worker/outbox; BFF web com cookie HttpOnly; Flutter com credenciais em secure storage; operador local separado.
- **Sequência vertical:** (1) migrations/seed/timezone/gerador de slots/exclusion + reservas concorrentes; (2) capabilities, cancelamento, simulador, evento/worker/expiração/reconciliação; (3) HTTP/OpenAPI e web/BFF jornada cliente; (4) Flutter jornada cliente; (5) operador/retirada de manutenção, E2E Chromium + Android físico e CI/docs.
- [x] Validar base do domínio e implementar geração de disponibilidade, DST, holds, buffers e políticas acima.
- [x] Criar backend/schema próprios que previnam overlap/duplo booking no banco, inclusive chamadas concorrentes e slots adjacentes.
- [x] Construir disponibilidade e reserva em web/BFF e Flutter; backend calcula preço e janela disponível, clientes não decidem horário elegível.
- [x] Separar estados de reserva e pagamento; definir o efeito de pagamento tardio após liberação do slot sem reassociar silenciosamente a outra reserva.
- [x] Implementar expiração/reconciliação e simulador local; integrar PSP somente depois de contrato merchant autorizado.
- [x] Criar testes de mesma janela concorrente, adjacência, timezone/DST, timeout, expiração, late paid e restart; contrato OpenAPI restrito a horários elegíveis.
- [x] Adicionar MCP restrito ao domínio; tools consultam disponibilidade e lista de operador sem hold, conclusão, capability ou estado de pagamento mutável.

**Checkpoint histórico (10/10/2026):** backend Go/PostgreSQL, BFF/customer+operator web, Flutter, OpenAPI, Scalar, documentação e CI próprios tinham sido implementados e os testes descritos passaram. Naquele checkpoint pendiam revisão de limites/ameaças, MCP, CI hosted, iOS/Keychain e roteiro integrado; estado atualizado está abaixo/em `docs/status.md`.

**Atualização local (12/10/2026):** MCP read-only desta demo está implementado; contrato OpenAPI foi validado e seu conjunto de rotas comparado aos handlers. Revisão local de ameaças compartilhada pelas três demos concluída em `docs/local-security-review.md`; checklist RC e walkthrough por pessoa nova permanecem no plano. CI hosted e iOS/Keychain são validações posteriores.

**Aceite:** banco garante ausência de reservas sobrepostas sob concorrência real; horários e transições permanecem corretos ao reiniciar API/worker e atravessar mudanças de fuso.

## 6. Validação integrada e release candidate

- [x] Automatizar um roteiro raiz que inicia e valida as três demos sem compartilhar DB/schema, portas secretas ou estado de teste.
- Walkthrough por pessoa desenvolvedora independente usando apenas a documentação é uma revisão recomendada pós-conclusão, não um gate de implementação/validação local; ainda não executado.
- [x] Revisar ameaças do MVP local: autorização/capabilities, tokens e redaction de segredos, webhooks/rotas sintéticas, logs, retenção, rate limits, binds loopback e isolamento de dados; achados e limites em [local-security-review.md](local-security-review.md).
- [x] Produzir e fechar checklists RC locais independentes por demo e MCP em [local-rc-checklists.md](local-rc-checklists.md); as validações externas estão separadas como pós-plano.

**Saída do plano local — concluída em 12/10/2026:** três demos reproduzíveis, isoladas, documentadas e aprovadas pela validação local abrangente: PostgreSQL real, suítes repetidas, fluxos browser/mobile disponíveis, segurança e tooling. Não depende de walkthrough por outra pessoa, hosted CI, iOS/macOS, sandbox ou produção.

**Validação do smoke raiz (12/10/2026):** `python3 tooling/run_all_demos_smoke.py` iniciou três PostgreSQL Compose separados em projetos/portas temporários, passou Ofertas, Click & collect e Reservas em Chromium e removeu apenas os projetos/volumes temporários próprios. Nenhum banco padrão, PSP, sandbox ou serviço remoto foi usado.

## 7. Validações posteriores à conclusão local (fora do plano)

Estas etapas não são pendências nem critérios de conclusão do plano local. Devem ser executadas e registradas **depois** do aceite local, cada uma com autorização e recursos próprios:

1. **CI hosted:** depois de uma publicação autorizada, executar o workflow no GitHub e registrar SHA/URL e resultado; o run não substitui os gates locais.
2. **iOS/Keychain:** em macOS, executar build, análise e jornada nativa com Keychain; registrar versão/ambiente e limitações.
3. **Sandbox PSP:** somente após o adapter local estar implementado e validado; usar conta e credenciais próprias autorizadas e aprovação explícita antes de qualquer escrita. Seguir [sandbox.md](sandbox.md), nunca inventar documentos/Pix nem usar produção.
4. **QR merchant em dispositivo:** somente com payload Pix genuíno emitido pelo provider, dispositivo autorizado e consentimento explícito para a validação; não gerar payload sintético.
5. **Deploy/produção:** fora do escopo deste plano; exige novo plano, revisão operacional e autorização específica.
