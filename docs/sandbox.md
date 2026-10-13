# Sandbox: requisitos e estado real

**A validação sandbox é posterior ao aceite local, não uma pendência do plano local.** O backend de Ofertas agora contém um adapter merchant opt-in. Sem `WOOVI_APP_ID`, as rotas merchant ficam desabilitadas e as demos não chamam Woovi. Configurar AppID sem override usa a API oficial de produção e pode criar cobranças reais; não faça isso. Nenhum AppID deve ir ao app Flutter ou a um artefato versionado. O endpoint webhook desta demo é loopback-only e não pode receber callback externo de sandbox; validação atual permanece em fixture HTTP local.

## Sem acesso ao sandbox

Use o [roteiro local](local.md) para o fluxo de ofertas, e o [simulador Woovi existente](simulators.md) para o contrato create/get. Não exige cadastro, CPF/CNPJ nem credenciais externas. Isso não equivale a validar o PSP real.

## Depois do plano local: validar o exemplo SDK separado

Este roteiro externo não substitui nem bloqueia os testes locais. Só prossiga quando os gates locais estiverem completos e com conta própria/autorizada; qualquer escrita no sandbox ainda requer aprovação explícita.

O repositório **woovi-pix-flutter-sdk**, não estas demos, já possui implementação e [passo a passo sandbox](https://github.com/lucaswilliameufrasio/woovi-pix-flutter-sdk/blob/main/docs/pt-br/sandbox.md). No checkout local, leia `docs/pt-br/sandbox.md`.

1. Use conta sandbox própria/autorizada, separada da produção. Não invente documentos nem reutilize conta, CNPJ ou keys de outro projeto/empresa.
2. Confirme os requisitos atuais de cadastro em [app.woovi-sandbox.com](https://app.woovi-sandbox.com/). Se não possui os dados autorizados exigidos, consulte suporte Woovi; o simulador permite continuar localmente.
3. Gere AppID com permissões mínimas no painel sandbox. Informe por prompt oculto/configuração protegida **somente ao backend**; nunca chat, config MCP, Flutter, URL/query ou arquivo público.
4. Execute o guia do SDK com banco isolado e portas livres. Não misture `ENABLE_DEMO_PSP` com sandbox. Preserve a chave de idempotência em erro/restart.
5. Crie a cobrança apenas após autorização explícita para escrita nessa conta. Confirme pelo mecanismo de pagamento de teste do painel, nunca pelo seu app bancário real.
6. Verifique valor, correlação, estado e eventual reconciliação; callback da UI não autoriza entrega.
7. Não distribua o APK do exemplo com token de sessão de teste embutido. Não exponha servidor ou webhook/túnel sem revisar autenticação e autorização separadamente.

O guia SDK documenta configuração; **sandbox real e iOS ainda não foram executados neste trabalho**. São validações pós-plano. Consulte as instruções da versão efetivamente obtida, não presuma que documentos remotos acompanham seu checkout.

## Estado local antes de qualquer validação sandbox

- O backend de Ofertas autoriza pelo capability do pedido, usa preço armazenado, limita o host da API e persiste attempt/correlationID antes de no máximo um POST.
- Timeout e respostas incertas reconciliam por GET; 404 nunca reautoriza POST. Repetição de chave mapeia para a mesma attempt e só expiração confirmada admite nova attempt.
- Sessões curtas/restritas e conexão opcional ao SDK estão implementadas. Só `brCode` recebido do provedor pode chegar à sessão pending; testes rejeitam payload pending ausente. A renderização/consulta de QR pagável não foi exercitada sem uma cobrança autorizada.
- Webhook valida assinatura RSA-SHA256 sobre os bytes brutos, carrega as chaves públicas oficiais com cache/rotação e persiste/deduplica antes do ACK. Valor, correlação, evento e status são verificados; o worker mantém a transição de pedido/late payment.
- O simulador local segue sem Pix pagável, e o roteiro MCP continua read-only. Testes do adapter/webhook usam HTTP fixture e PostgreSQL descartável; não houve chamada ao PSP.
- Esta API permanece loopback-only: não pode receber callback externo de sandbox/produção nem serve como segurança/identidade de produção. Revisão de segurança, autenticação humana, exposição de webhook e operação real exigem escopo novo.

Os gates locais do adapter e webhook passaram em 12/10/2026; isso não é validação sandbox aprovada. Sandbox ainda não foi executado e requer conta própria/autorizada, configuração protegida e aprovação explícita para cada escrita, após o restante do aceite local.

## Fontes oficiais

- [Ambiente de teste](https://developers.woovi.com/en/docs/test-environment)
- [Configuração sandbox](https://developers.woovi.com/en/docs/sdk/node/how-to-configure-for-sandbox)
- [Conta bancária de teste](https://developers.woovi.com/en/docs/test-environment/test-account/flow-company-bank-test)
- [Pagar uma cobrança de teste](https://developers.woovi.com/en/docs/test-environment/test-account/test-pay-pix)

Fontes não autorizam operação financeira, cadastro com dados fictícios ou uso de credencial de terceiros.
