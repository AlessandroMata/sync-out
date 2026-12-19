# Contrato Sync ↔ sync-out: tribunais, reservas e bloqueios

Rotas novas do gateway de saídas. Autenticação por `Authorization: Bearer <token>`:

| Token (env)                | Acessa                                                        |
|----------------------------|---------------------------------------------------------------|
| `RESIN_ADMIN_TOKEN`        | tudo                                                          |
| `SYNC_OUT_TOKEN_CENTRAL`   | `reservas`, `reservas/lote`, `bloqueios`, `GET tribunais`     |
| `SYNC_OUT_TOKEN_DEPLOY`    | `GET`/`PUT tribunais/config`, `POST`/`PATCH`/`DELETE tribunais[/{chave}]`, `GET tribunais/{chave}/historico` e `/estatisticas` |

Sem cabeçalho → `401`. Token errado ou de outro escopo → `403`. A comparação é em tempo constante.
Token de escopo vazio (env não definida) nunca autentica.

Outras envs: `SYNC_OUT_PROXY_URL_INTERNO` (padrão `http://sync-out:2260`) e `SYNC_OUT_MAQUINA` (padrão: hostname).

## Semântica

- **Reserva** = (chave, conta) ocupa 1 vaga em 1 saída (node). Idempotente: repetir devolve a mesma saída e renova `expira_em`.
  Atômica: nunca há mais de `vagas_por_ip` reservas ativas no mesmo node para a chave.
- **Candidatos**: nodes saudáveis (circuito fechado, outbound pronto, `egress_ip` conhecido, habilitado), com `priority <= saidas.prioridade_max`
  (se definido), sem bloqueio ativo (node, chave), uso do dia (node, chave) `< teto_diario_por_ip` (0 = sem teto; dia em `America/Sao_Paulo`)
  e vagas livres. Escolha: menor `priority`; pesos iguais → node menos ocupado; pesos diferentes → sorteio por `weight`.
- **Tipo da saída**: `tipo` ∈ `vpn | datacenter | residencial | isp`. Padrão vem da subscription (campo `tipo`; sem valor: `source_type: nordvpn` → `vpn`,
  senão `datacenter`) e pode ser sobrescrito por node com `PATCH /api/v1/nodes/{hash} {"tipo": "isp"}` (guardado junto de priority/weight; `""` remove o
  override; valor inválido → `400`). O `tipo` efetivo aparece em `NodeSummary.tipo`.
- **`tipos_aceitos`** vem **só da config** (por chave; ausente ou vazio = qualquer tipo). A reserva só considera nodes de tipo aceito; se não houver nenhum
  no ar do tipo → `409 sem_saida_do_tipo`. Enviar `tipos_aceitos` em `POST /reservas` ou `/reservas/lote` → `400 {"codigo":"campo_nao_aceito","campo":"tipos_aceitos"}`
  (no lote, o pedido inteiro é recusado).
- **`mesma_saida: true`**: se a conta já tem reserva (qualquer chave), usa o mesmo node; se não couber → `409 sem_vaga_na_saida`.
- **Lease**: a reserva cria/força a lease sticky da plataforma `publica` (criada se não existir) para a conta, apontando ao node reservado.
  O proxy com usuário `publica.<conta>` (sem senha) sai por esse node. `DELETE` remove a lease (se a conta ainda tiver outra
  reserva, a lease passa para a mais longa). TTL vencido: reserva e lease somem (varredura a cada 5 s).
- **Bloqueio** de (node, chave) tira o node dos candidatos da chave até `ate`. Persistido (sobrevive a restart), assim como o uso diário e a config.
- **Blacklist** = a própria tabela de bloqueios (fonte única; o Sync central envia suas barreiras por `POST /bloqueios`). Cada bloqueio guarda
  `ip` (egress medido no momento do bloqueio), `origem` (`sync-out | central | manual`; padrão `central` com o token central e `manual` com o admin),
  `evidencia` e `inicio`. **Histórico**: ao vencer ou ser liberado o bloqueio não é apagado, só marcado (`liberado_em`, `liberado_por`
  = `sistema | central | admin`, `motivo_liberacao` = `vencido | desbloqueio | <texto>`); o histórico é podado após **30 dias**.
- `POST /bloqueios` aceita `ate` (RFC3339, futuro) no lugar de `minutos` (os dois juntos → `400`) e `saida` como `<lista>/<tag>`, hash **ou IP de egress**
  (resolve para a saída cujo egress atual é esse IP; IP desconhecido → `404 saida_desconhecida`). **Idempotente**: se (saída, chave) já tem bloqueio
  ativo, só **estende** o fim quando o novo for maior (nunca encurta, nunca duplica) e atualiza `motivo`/`evidencia` quando enviados. Origem inválida → `400`.
- `GET /blacklist` lista os bloqueios ativos por `fim` crescente (filtros `?chave=&motivo=&tipo=`, iguais exatos). `vezes_7d` = bloqueios daquele IP
  naquela chave nos últimos 7 dias (inclui o atual). `resumo.chaves_sem_saida` = chaves em que **todas** as saídas elegíveis (no ar, tipo aceito,
  dentro de `prioridade_max`) estão barradas (chave sem nenhuma elegível não entra). O resumo ignora os filtros.
- `POST /blacklist/{id}/liberar {"motivo": "..."}` (admin): motivo obrigatório (`400`), id inexistente/já liberado → `404`, sucesso → `204`.
  Mesmo efeito do `DELETE /bloqueios`, mas gravando `liberado_por=admin` e o motivo.
- `proxima_vaga_em`: menor `expira_em` entre as reservas que ocupam as vagas, ou fim do bloqueio, ou meia-noite (`teto_diario`).

Config (YAML) — campos omitidos herdam de `padrao`:

```yaml
padrao: {vagas_por_ip: 1, teto_diario_por_ip: 500, descanso_minutos: 15, intervalo_s: 5}
tribunais:
  - {chave: "8.05:PJE", rotulo: "TJBA-PJe", hosts: ["*.tjba.jus.br"], vagas_por_ip: 2,
     teto_diario_por_ip: 800, descanso_minutos: 15, intervalo_s: 3,
     saidas: {prioridade_max: 10}, tipos_aceitos: [residencial, isp]}
```

Validação: `chave` ~ `^\d\.\d\d:[A-Z0-9_]+$`; `hosts` como `dominio.tld` ou `*.dominio.tld`; `vagas_por_ip >= 1`; demais números `>= 0`; chaves únicas; `tipos_aceitos` só com `vpn|datacenter|residencial|isp` (também no `dry_run`); campos desconhecidos são rejeitados.

## Edição por chave, histórico e estatísticas

A fonte de verdade dos limites é a tabela `tribunais_config` do SQLite local (`state.db`). O Sync central a popula via `PUT /tribunais/config`;
o painel (tela **Tribunais**) edita por chave. Token admin ou deploy; o token central recebe `403`.

| Rota | Corpo / query | Resposta |
|------|---------------|----------|
| `POST /api/v1/tribunais` | `{chave, rotulo?, hosts?, vagas_por_ip?, teto_diario_por_ip?, descanso_minutos?, intervalo_s?, tipos_aceitos?, ativo?, motivo, autor?}` | `201` com a chave criada; `409 chave_existente` |
| `PATCH /api/v1/tribunais/{chave}` | campos parciais acima (sem `chave`) + `motivo`, `autor?`, `origem?` | `200` com a chave; `404 chave_desconhecida` |
| `DELETE /api/v1/tribunais/{chave}?motivo=` | — | `204` |
| `GET /api/v1/tribunais/{chave}/historico?limite=100` | `limite` 1–1000 | `{"items":[{id,chave,campo,antes,depois,motivo,autor,origem,quando}]}` (mais recente primeiro; `quando` = epoch s) |
| `GET /api/v1/tribunais/{chave}/estatisticas?janela=24h\|7d` | — | série por hora (zeros incluídos) + `totais` |

- A validação é a mesma do `PUT config` (`400 config_invalida`). `motivo` é obrigatório em POST/PATCH/DELETE (`400 motivo_obrigatorio`).
- `ativo: false` recusa novas reservas da chave com `409 tribunal_inativo` (omitido = ativo). `GET /tribunais` passa a trazer `ativo`.
- O PATCH/POST/DELETE regrava o YAML da config (comentários do YAML original se perdem); o `PUT config` guarda o YAML como enviado.
- **Histórico** (`tribunais_historico`): uma linha por campo alterado (`rotulo`, `hosts`, `vagas_por_ip`, `teto_diario_por_ip`, `descanso_minutos`,
  `intervalo_s`, `tipos_aceitos`, `ativo`, `prioridade_max`), mais `campo: "chave"` (`criada`/`removida`); `padrao` é a chave dos limites padrão.
  Campo opcional ausente aparece como `""` (herda do padrão).

  | Rota | `origem` | `autor` | `motivo` |
  |------|----------|---------|----------|
  | `PUT config` | `deploy` | `sync-central` | campo `motivo:` do YAML (opcional) ou `deploy` |
  | `PATCH`/`POST`/`DELETE` | `manual` | `admin` ou `deploy` conforme o token (ou `autor` do corpo) | obrigatório |
  | `PATCH` com `"origem":"regra"` | `regra` | idem | obrigatório; só com o token deploy (`403 origem_regra_so_deploy`) |

  O YAML do `PUT config` aceita `motivo: "texto"` no nível raiz (ignorado pela lógica de limites).
- **Estatísticas** (`tribunais_estatistica_hora`): por (chave, hora UTC) `reservas` concedidas (inclui renovações), `recusas` por código (`sem_vaga`,
  `teto_diario`, `bloqueado`, `sem_vaga_na_saida`, `sem_saida_do_tipo`, `tribunal_inativo`), `bloqueios` criados e `conexoes` do proxy da plataforma
  `publica` (conta → chave pela reserva ativa; conta sem reserva não conta). Acúmulo em memória, gravado a cada 60 s (e ao consultar/encerrar);
  retenção de 30 dias. Resposta: `{"chave","janela","serie":[{"hora","reservas","recusas":{},"bloqueios","conexoes"}],"totais":{"reservas","recusas":{},"recusas_total","bloqueios","conexoes"}}`.

## OpenAPI 3

```yaml
openapi: 3.0.3
info: {title: sync-out — tribunais, reservas e bloqueios, version: "1.0"}
servers: [{url: "http://sync-out:2260"}]
security: [{bearer: []}]
components:
  securitySchemes:
    bearer: {type: http, scheme: bearer}
  schemas:
    Pedido:
      type: object
      required: [chave, conta, ttl_segundos]
      properties:
        chave: {type: string, example: "8.05:PJE"}
        conta: {type: string, example: "c1"}
        ttl_segundos: {type: integer, minimum: 1, example: 600}
        mesma_saida: {type: boolean, default: false}
    Reserva:
      type: object
      properties:
        chave: {type: string}
        conta: {type: string}
        saida: {type: string, description: node_hash}
        saida_tag: {type: string}
        ip: {type: string}
        expira_em: {type: string, format: date-time}
        proxy_url: {type: string, example: "http://publica.c1@sync-out:2260"}
        maquina: {type: string}
        vagas_por_ip: {type: integer}
        intervalo_s: {type: integer}
        tipo: {$ref: "#/components/schemas/TipoSaida"}
    Conflito:
      type: object
      properties:
        codigo: {type: string, enum: [sem_vaga, bloqueado, teto_diario, sem_vaga_na_saida, sem_saida_do_tipo]}
        proxima_vaga_em: {type: string, format: date-time, nullable: true}
    Erro:
      type: object
      properties:
        codigo: {type: string, enum: [invalido, campo_nao_aceito, chave_desconhecida, saida_desconhecida, config_invalida, interno]}
        mensagem: {type: string}
        campo: {type: string, description: "só em campo_nao_aceito (tipos_aceitos)"}
    ItemLote:
      oneOf:
        - allOf: [{$ref: "#/components/schemas/Reserva"}, {type: object, properties: {ok: {type: boolean, enum: [true]}}}]
        - allOf: [{$ref: "#/components/schemas/Conflito"}, {type: object, properties: {ok: {type: boolean, enum: [false]}, mensagem: {type: string}}}]
    BloqueioPedido:
      type: object
      required: [saida, chave]
      properties:
        saida: {type: string, description: "node_hash, tag (<lista>/<tag>) ou IP de egress atual"}
        chave: {type: string}
        minutos: {type: integer, minimum: 0, description: omitido/0 = descanso_minutos da chave; não vem junto de ate}
        ate: {type: string, format: date-time, description: fim do bloqueio (futuro); alternativa a minutos}
        origem: {type: string, enum: [sync-out, central, manual], description: padrão central (manual com token admin)}
        motivo: {type: string}
        evidencia: {type: string}
    Bloqueio:
      type: object
      properties:
        saida: {type: string}
        chave: {type: string}
        ip: {type: string}
        ate: {type: string, format: date-time}
    TipoSaida: {type: string, enum: [vpn, datacenter, residencial, isp]}
    Saida:
      type: object
      properties:
        saida: {type: string, description: "id estável \"<subscription>/<tag do node>\""}
        hash: {type: string}
        tipo: {$ref: "#/components/schemas/TipoSaida"}
        provedor: {type: string, description: source_type da subscription}
        maquina: {type: string, description: env SYNC_OUT_MAQUINA}
        ip: {type: string, description: egress medido}
        estado: {type: string, enum: [no_ar, caiu, bloqueado], description: caiu = circuito aberto ou sem egress; bloqueado = bloqueio ativo em alguma chave}
        desde: {type: string, format: date-time, description: quando entrou no estado atual (só quando há dado)}
        reservas_ativas: {type: integer}
        bloqueios:
          type: array
          items:
            type: object
            properties:
              chave: {type: string}
              ate: {type: string, format: date-time}
              segundos_restantes: {type: integer}
              motivo: {type: string}
    DiffConfig:
      type: object
      properties:
        adicionados: {type: array, items: {type: string}}
        removidos: {type: array, items: {type: string}}
        alterados: {type: array, items: {type: string}}
        padrao_alterado: {type: boolean}
        aplicado: {type: boolean}
    Tribunal:
      type: object
      properties:
        chave: {type: string}
        rotulo: {type: string}
        hosts: {type: array, items: {type: string}}
        limites:
          type: object
          properties:
            vagas_por_ip: {type: integer}
            teto_diario_por_ip: {type: integer}
            descanso_minutos: {type: integer}
            intervalo_s: {type: integer}
        prioridade_max: {type: integer, nullable: true}
        tipos_aceitos: {type: array, items: {$ref: "#/components/schemas/TipoSaida"}, description: vazio = qualquer tipo}
        saidas_elegiveis: {type: integer, description: saídas no ar de tipo aceito e sem bloqueio nesta chave}
        ocupacao:
          type: object
          properties:
            ativas: {type: integer}
            total: {type: integer, description: vagas_por_ip × nodes elegíveis}
        uso_diario:
          type: array
          items:
            type: object
            properties: {saida: {type: string}, saida_tag: {type: string}, ip: {type: string}, usos: {type: integer}}
        bloqueios:
          type: array
          items:
            type: object
            properties:
              saida: {type: string}
              saida_tag: {type: string}
              ip: {type: string}
              ate: {type: string, format: date-time}
              segundos_restantes: {type: integer}
              motivo: {type: string}
        reservas:
          type: array
          items:
            type: object
            properties: {conta: {type: string}, saida_tag: {type: string}, expira_em: {type: string, format: date-time}}
paths:
  /api/v1/reservas:
    post:
      summary: Reserva (ou renova) uma vaga. Escopo central.
      requestBody: {required: true, content: {application/json: {schema: {$ref: "#/components/schemas/Pedido"}}}}
      responses:
        "201": {description: reservada, content: {application/json: {schema: {$ref: "#/components/schemas/Reserva"}}}}
        "400": {description: pedido inválido, content: {application/json: {schema: {$ref: "#/components/schemas/Erro"}}}}
        "404": {description: chave desconhecida, content: {application/json: {schema: {$ref: "#/components/schemas/Erro"}}}}
        "409": {description: sem vaga, content: {application/json: {schema: {$ref: "#/components/schemas/Conflito"}}}}
        "401": {description: sem token}
        "403": {description: token errado / sem escopo}
  /api/v1/reservas/lote:
    post:
      summary: Várias reservas; cada item tem ok true/false. Escopo central.
      requestBody: {required: true, content: {application/json: {schema: {type: array, items: {$ref: "#/components/schemas/Pedido"}}}}}
      responses:
        "200": {description: resultado por item, na ordem do pedido, content: {application/json: {schema: {type: array, items: {$ref: "#/components/schemas/ItemLote"}}}}}
  /api/v1/reservas/{chave}/{conta}:
    delete:
      summary: Libera a reserva (idempotente) e remove/realinha a lease. Escopo central.
      parameters:
        - {name: chave, in: path, required: true, schema: {type: string}}
        - {name: conta, in: path, required: true, schema: {type: string}}
      responses: {"204": {description: sempre}}
  /api/v1/bloqueios:
    post:
      summary: Bloqueia (saída, chave). Escopo central.
      requestBody: {required: true, content: {application/json: {schema: {$ref: "#/components/schemas/BloqueioPedido"}}}}
      responses:
        "201": {description: bloqueado, content: {application/json: {schema: {$ref: "#/components/schemas/Bloqueio"}}}}
        "404": {description: chave ou saída desconhecida, content: {application/json: {schema: {$ref: "#/components/schemas/Erro"}}}}
  /api/v1/bloqueios/{saida}/{chave}:
    delete:
      summary: Remove o bloqueio (idempotente). saida = node_hash ou tag. Escopo central.
      parameters:
        - {name: saida, in: path, required: true, schema: {type: string}}
        - {name: chave, in: path, required: true, schema: {type: string}}
      responses: {"204": {description: sempre}}
  /api/v1/blacklist:
    get:
      summary: Bloqueios ativos (fim asc) + resumo. Escopo central (ou admin).
      parameters:
        - {name: chave, in: query, schema: {type: string}}
        - {name: motivo, in: query, schema: {type: string}}
        - {name: tipo, in: query, schema: {type: string}}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  items:
                    type: array
                    items:
                      type: object
                      properties:
                        id: {type: integer}
                        ip: {type: string}
                        saida: {type: string, description: node_hash}
                        saida_tag: {type: string}
                        tipo: {type: string}
                        chave: {type: string}
                        rotulo: {type: string}
                        motivo: {type: string}
                        evidencia: {type: string}
                        origem: {type: string, enum: [sync-out, central, manual]}
                        inicio: {type: string, format: date-time, description: "vazio em bloqueios anteriores à migração 21"}
                        fim: {type: string, format: date-time}
                        segundos_restantes: {type: integer}
                        vezes_7d: {type: integer}
                  resumo:
                    type: object
                    properties:
                      ips_barrados: {type: integer}
                      tribunais: {type: integer}
                      chaves_sem_saida: {type: array, items: {type: string}}
  /api/v1/blacklist/{id}/liberar:
    post:
      summary: Libera o bloqueio ativo (mantém no histórico). Só token admin.
      parameters:
        - {name: id, in: path, required: true, schema: {type: integer}}
      requestBody: {required: true, content: {application/json: {schema: {type: object, required: [motivo], properties: {motivo: {type: string}}}}}}
      responses:
        "204": {description: liberado}
        "400": {description: motivo ausente, content: {application/json: {schema: {$ref: "#/components/schemas/Erro"}}}}
        "404": {description: bloqueio ativo não encontrado, content: {application/json: {schema: {$ref: "#/components/schemas/Erro"}}}}
  /api/v1/saidas:
    get:
      summary: Todas as saídas com tipo, estado, reservas e bloqueios. Escopo central (ou admin).
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: object, properties: {items: {type: array, items: {$ref: "#/components/schemas/Saida"}}}}}}}
  /api/v1/nodes/{hash}:
    patch:
      summary: Ajusta priority, weight e tipo do node (token admin).
      parameters:
        - {name: hash, in: path, required: true, schema: {type: string}}
      requestBody: {required: true, content: {application/json: {schema: {type: object, properties: {priority: {type: integer}, weight: {type: integer}, tipo: {$ref: "#/components/schemas/TipoSaida"}}}}}}
      responses:
        "200": {description: NodeSummary atualizado (inclui tipo efetivo)}
        "400": {description: tipo/priority/weight inválido}
  /api/v1/tribunais:
    get:
      summary: Estado por chave. Escopo central.
      responses:
        "200": {description: ok, content: {application/json: {schema: {type: array, items: {$ref: "#/components/schemas/Tribunal"}}}}}
  /api/v1/tribunais/config:
    get:
      summary: Config YAML vigente. Escopo deploy.
      responses:
        "200": {description: YAML, content: {application/yaml: {schema: {type: string}}}}
    put:
      summary: Aplica a config YAML e responde a diferença. Escopo deploy.
      parameters:
        - {name: dry_run, in: query, schema: {type: string, enum: ["1", "true"]}, description: só mostra a diferença, não aplica}
      requestBody: {required: true, content: {application/yaml: {schema: {type: string}}}}
      responses:
        "200": {description: diferença, content: {application/json: {schema: {$ref: "#/components/schemas/DiffConfig"}}}}
        "400": {description: config inválida, content: {application/json: {schema: {$ref: "#/components/schemas/Erro"}}}}
```

## Exemplos

```bash
# reserva
curl -s -X POST http://sync-out:2260/api/v1/reservas -H "Authorization: Bearer $SYNC_OUT_TOKEN_CENTRAL" \
  -d '{"chave":"8.05:PJE","conta":"c1","ttl_segundos":600}'
# 201
# {"chave":"8.05:PJE","conta":"c1","saida":"3f9a…","saida_tag":"nord-br-12","ip":"203.0.113.7",
#  "expira_em":"2026-12-18T15:10:00Z","proxy_url":"http://publica.c1@sync-out:2260","maquina":"sync-out-1",
#  "vagas_por_ip":2,"intervalo_s":3}

# 409
# {"codigo":"teto_diario","proxima_vaga_em":"2026-12-19T03:00:00Z"}

# lote misto → 200
# [{"ok":true,"chave":"8.26:ESAJ","conta":"a","saida":"3f9a…", …},
#  {"ok":false,"codigo":"sem_vaga","proxima_vaga_em":"2026-12-18T15:01:00Z"},
#  {"ok":false,"codigo":"chave_desconhecida","mensagem":"chave não configurada: 9.99:XXX"}]

# bloqueio (minutos omitido = descanso_minutos da chave)
curl -s -X POST http://sync-out:2260/api/v1/bloqueios -H "Authorization: Bearer $SYNC_OUT_TOKEN_CENTRAL" \
  -d '{"saida":"nord-br-12","chave":"8.05:PJE","minutos":30,"motivo":"captcha"}'
# 201 {"saida":"3f9a…","chave":"8.05:PJE","ip":"203.0.113.7","ate":"2026-12-18T15:30:00Z"}

# bloqueio por IP de egress, com fim absoluto e origem (idempotente: repetir só estende)
curl -s -X POST http://sync-out:2260/api/v1/bloqueios -H "Authorization: Bearer $SYNC_OUT_TOKEN_CENTRAL" \
  -d '{"saida":"203.0.113.7","chave":"8.05:PJE","ate":"2026-12-18T16:00:00Z","motivo":"captcha","origem":"central"}'

# blacklist (admin ou central) e liberação (admin)
curl -s "http://sync-out:2260/api/v1/blacklist?chave=8.05:PJE" -H "Authorization: Bearer $SYNC_OUT_TOKEN_CENTRAL"
curl -s -X POST http://sync-out:2260/api/v1/blacklist/42/liberar -H "Authorization: Bearer $RESIN_ADMIN_TOKEN" \
  -d '{"motivo":"falso positivo"}'   # 204

# config: dry-run, depois aplica
curl -s -X PUT "http://sync-out:2260/api/v1/tribunais/config?dry_run=1" -H "Authorization: Bearer $SYNC_OUT_TOKEN_DEPLOY" \
  -H "Content-Type: application/yaml" --data-binary @tribunais.yaml
# {"adicionados":["8.19:PROJUDI"],"removidos":[],"alterados":["8.05:PJE"],"padrao_alterado":false,"aplicado":false}
```

## Rotação de IP (NordVPN) e eventos

### `POST /api/v1/saidas/{saida}/actions/trocar-ip` (token admin)

`{saida}` é `<lista>/<tag>` (barra codificada como `%2F`) ou o hash do node. Só vale para nodes de fonte `nordvpn`
(`400 saida_nao_nordvpn` caso contrário; `404 saida_desconhecida`). Busca na API de recomendações da NordVPN um
servidor que nenhum node usa, troca servidor/endpoint/`public_key` mantendo a **mesma tag** (o id `<lista>/<tag>` não
muda), sobe o túnel e mede o egress novo. O túnel antigo cai antes de o novo subir (nunca passa de `max_connections`).
Se o túnel novo não sobe, volta ao servidor antigo. Se a API da NordVPN falha, nada é alterado.

```json
200 {"saida":"lista/br12","ip_antigo":"1.2.3.4","ip_novo":"5.6.7.8","servidor_antigo":"1.1.1.1","servidor_novo":"2.2.2.2"}
502 {"codigo":"troca_falhou","mensagem":"..."}
```

O hash interno do node muda. Migram para o hash novo: leases de todas as plataformas (inclusive as da conta
`publica.<conta>`), reservas ativas, bloqueios, uso diário e prioridade/peso/tipo do node (bloqueios, uso e node_routing
numa transação SQLite). `GET /saidas` devolve o hash novo no campo `hash`; o campo `saida` não muda.

### Troca automática

Ao registrar `POST /bloqueios`: se **todas** as saídas `tipo=vpn` elegíveis para a chave (saudáveis, tipo aceito,
`prioridade_max`) estão bloqueadas nela, troca o IP de **uma** saída `nordvpn` (a de bloqueio mais antigo, aproximado
pelo menor `inicio` do bloqueio; sem `inicio`, pelo menor `ate`). Nunca troca saída que não seja `nordvpn`. Uma troca por vez (mutex; se há troca em curso a
verificação é ignorada). Depois de medir o IP novo e ele ser diferente do antigo, o bloqueio da saída trocada
**naquela chave** é removido (os de outras chaves migram para o hash novo).

Tetos: no máx. 1 troca por node a cada `RESIN_ROTACAO_POR_NODE_MIN` min (30) e `RESIN_ROTACAO_POR_HORA` (3) por hora no
total. Os tetos contam toda `rotacao_iniciada` (manual ou automática) e sobrevivem a restart (lidos da tabela
`eventos`). Acima do teto, ou sem saída nordvpn para trocar, não troca e grava `tribunal_parado`
(motivo `teto_por_hora`, `teto_por_node` ou `sem_saida_nordvpn`). A troca manual não é limitada pelos tetos.

| Variável | Padrão | Efeito |
|---|---|---|
| `RESIN_ROTACAO_AUTO` | `true` | liga a troca automática |
| `RESIN_ROTACAO_POR_NODE_MIN` | `30` | intervalo mínimo entre trocas do mesmo node |
| `RESIN_ROTACAO_POR_HORA` | `3` | máximo de trocas por hora |
| `RESIN_EVENTOS_WEBHOOK_URL` | vazio | recebe `POST` JSON de cada evento (timeout 5 s, sem retry) |

### `GET /api/v1/eventos?desde=<id>&limite=<n>[&tipo=<tipo>]` (token central ou admin)

Eventos com `id > desde` (exclusivo), em ordem crescente de `id` (`limite` padrão 100, máx. 1000).

```json
{"items":[{"id":7,"tipo":"rotacao_concluida","saida":"lista/br12","saida_tag":"br12","chave":"8.26:ESAJ",
           "motivo":"tribunal_sem_saida_vpn","ip_antigo":"1.2.3.4","ip_novo":"5.6.7.8",
           "hash_antigo":"ab12…","hash_novo":"cd34…","quando":"2026-12-18T15:00:00Z"}]}
```

Tipos: `rotacao_iniciada` (gravado **antes** de trocar), `rotacao_concluida`, `rotacao_falhou` (`motivo` = erro; o node
antigo segue no ar), `tribunal_parado` (`saida` vazia). `saida` = `<lista>/<tag>`, `saida_tag` = só a tag; `hash_*` = hash do node antes/depois da troca (vazios em `tribunal_parado`; `hash_novo` vazio em `rotacao_iniciada`/`rotacao_falhou`). `motivo` da troca: `manual` ou `tribunal_sem_saida_vpn`.
O webhook recebe o mesmo objeto de cada item. Tabela `eventos` (migração 000019).

## Chave técnica `0.00:PONTE`
Fixação de ponte, não é tribunal: o painel a mostra como "fixação de ponte" (`rotulo`; `tecnica: true` em `GET /tribunais`
e nas estatísticas), ela fica fora de `resumo.tribunais`, `resumo.ips_barrados` e `resumo.chaves_sem_saida` da blacklist
e **nunca** dispara a rotação automática nem `tribunal_parado`.

## Número fixo por saída e pools

### Número (`numero`)

Cada saída (node) recebe um inteiro estável: 1, 2, 3… na ordem de criação. Nunca é reutilizado, sobrevive a restart e reconexão e **acompanha a saída na troca de IP da NordVPN** (o hash muda, o número não). Aparece como `numero` em `GET /saidas`, `GET /blacklist` (itens), `GET /eventos`, nas reservas (`POST /reservas`, `reservas[]` de `GET /tribunais`) e em `GET /api/v1/nodes`. Em eventos sem saída (ex.: `tribunal_parado`) ou de saída removida, `numero` é `0`.

No painel: coluna `#` (ordenável, `sort_by=numero`); a busca por palavra-chave aceita `12` ou `#12`.

### Pools

Grupo nomeado de saídas. Uma saída pertence a 0 ou 1 pool. O pool efetivo é o do node (`PATCH /nodes/{hash} {"pool": "<nome>"}`) ou, sem override, o default da subscription (`pool` em POST/PATCH `/subscriptions`) — mesma regra do `tipo`. `""` remove o override.

Admin, base `/api/v1`:

| Método | Rota | Corpo | Resposta |
|---|---|---|---|
| GET | `/pools` | – | `{items:[{id,nome,descricao,cor,nodes,no_ar,caiu}]}` |
| POST | `/pools` | `{nome,descricao,cor}` (`nome`: `[a-z0-9_-]{1,32}`, `cor`: `#RRGGBB`) | 201; 409 se já existe |
| PATCH | `/pools/{nome}` | `{descricao?,cor?}` (o nome é imutável) | 200 |
| DELETE | `/pools/{nome}[?forcar=1]` | – | 204; **409** se há nodes, a menos que `forcar=1` (desassocia nodes e defaults de subscription) |
| POST | `/pools/{nome}/nodes` | `{hashes:[...]}` | `{alterados:n}` |
| DELETE | `/pools/{nome}/nodes` | `{hashes:[...]}` | `{alterados:n}` (só remove nodes com override para este pool) |

`GET /saidas` e `GET /tribunais`/`GET /blacklist` expõem `pool` (saída) e `pools_aceitos` (tribunal).

### Uso por tribunal (`pools_aceitos`)

```yaml
tribunais:
  - {chave: "8.05:PJE", rotulo: "TJBA-PJe", pools_aceitos: [domestico]}
```

- Ausente/vazio = qualquer pool, inclusive saída sem pool. Combina em AND com `tipos_aceitos` e `saidas.prioridade_max`.
- Pool inexistente no `PUT /tribunais/config` (também `dry_run`) ou no `PATCH` => 400 `config_invalida`.
- `POST /reservas` filtra por pool além de tipo. Sem saída no ar dos pools aceitos => **409 `sem_saida_do_pool`** (`sem_saida_do_tipo` tem precedência quando nenhuma saída tem o tipo). Pool cheio => `sem_vaga` como antes.
- `saidas_elegiveis` (`GET /tribunais`) e `chaves_sem_saida` (`GET /blacklist`) consideram o pool.
- Exemplo: pool `domestico` com as casas residenciais + tribunal com `pools_aceitos: [domestico]`.

## IP de saída instável: vaga por node, `ips_vistos`

As estações NordVPN saem por **mais de um IP** (o probe vê `.86.51`, a conta vê `.86.57` no mesmo node). Ninguém de fora pode confiar num IP único por node. Decisão:

- **Vaga, teto diário e bloqueio são por NODE (estação)**, não por IP. Isso reverte a soma por IP de `fix/ip-duplicado`: dois nodes com o mesmo IP atual têm cada um as suas `vagas_por_ip` vagas. O **teto real por IP fica com o Sync central**, que mede de dentro da conta.
- **`ips_vistos`**: cada node guarda os IPs de egress medidos nas últimas 24 h (cada probe acrescenta; 3 probes extras, 20 s de intervalo, após reconectar ou trocar IP). Persistido em `state.db` (`node_ips_vistos`, migração 26).
  - `GET /saidas` e `GET /api/v1/nodes` expõem `ips_vistos: [{ip, visto_em}]` e `ip` (o último medido).
  - `POST /api/v1/bloqueios` com `saida` = IP casa com o IP atual **e** com qualquer IP em `ips_vistos`. Se casar com mais de um node, bloqueia todos; a resposta mantém os campos do primeiro e traz `bloqueados: [{saida, chave, ip, ate}, …]` com a lista completa. `DELETE /api/v1/bloqueios/{saida}/{chave}` com IP libera todos eles.
- **IP repetido** (`ip_compartilhado_com`, evento `ip_duplicado` e a troca por `ip_duplicado`) considera **só o IP atual medido no mesmo instante**, nunca `ips_vistos` (evita falso positivo).

## Lease segue a reserva

A reserva é a fonte; a lease das contas da plataforma `publica` sempre segue a reserva ativa (a de maior validade da conta).

- Varredura a cada 30 s: lease ≠ node da reserva → se o node está no ar, a lease é religada a ele; se caiu (o roteador moveu a lease), a **reserva é realocada** para outro node elegível com vaga (mesmas regras de tipo, pool, bloqueio e teto; prefere o menos ocupado), reserva e lease juntas, com o evento `reserva_realocada` (`conta`, `chave`, `saida_antiga`, `saida_nova` = hashes, `motivo = saida_indisponivel`).
- Sem vaga em outro node: a lease fica onde o roteador pôs, a reserva fica marcada `sem_vaga` e sai um único evento `reserva_realocada` com `motivo = sem_vaga`.
- `GET /api/v1/reservas` (central ou admin): `[{chave, conta, saida, numero, ip, lease_saida, coerente, sem_vaga?, expira_em}]`, para auditoria; `coerente` = a lease da conta aponta para o node da reserva.

- Exemplo: pool `domestico` com os nodes residenciais + tribunal com `pools_aceitos: [domestico]`.
