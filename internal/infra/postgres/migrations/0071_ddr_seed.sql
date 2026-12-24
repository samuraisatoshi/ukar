INSERT INTO ddr (id, workspace_id, title, decision, alternatives_rejected, rationale, confidence, created_at, updated_at)
VALUES
  (
    'ddr-httpapi-flat-package',
    'default',
    'httpapi flat package layout',
    'Manter handlers em httpapi/ flat ao invés de sub-pacotes por domínio para cada handler file.',
    ARRAY['sub-pacotes por domínio (httpapi/kanban/, httpapi/deploy/)','pacotes separados por feature'],
    'Sub-pacotes introduzem dependências circulares entre domínios e aumentam o boilerplate de imports sem ganho real de encapsulamento. Flat layout mantém coesão e simplicidade de navegação.',
    0.9,
    now(),
    now()
  ),
  (
    'ddr-workspace-id-namespacing',
    'default',
    'workspace_id como scoping primário (EP-074)',
    'Usar workspace_id como namespace primário em todas as entidades kanban para evitar colisão de PK cross-workspace.',
    ARRAY['PK global única sem namespace','sequencial por workspace sem campo workspace_id','UUID global sem binding'],
    'PKs globais causam colisão quando workspaces distintos criam entidades com IDs similares (ex: CD-001 em dois workspaces). Scoping por workspace_id resolve ambiguidade e permite sharding futuro.',
    0.95,
    now(),
    now()
  ),
  (
    'ddr-async-domainmap-job',
    'default',
    'job assíncrono para domainmap.analyze',
    'Executar domainmap.analyze de forma assíncrona via job para evitar timeout HTTP em repositórios grandes.',
    ARRAY['execução síncrona com timeout estendido','streaming SSE inline','cache estático sem re-análise'],
    'Repos grandes (>50k LOC) levam >30s para análise. Timeout HTTP padrão (30s) não é configurável pelo cliente MCP. Job assíncrono com polling de status resolve o problema sem alterar o contrato HTTP.',
    0.88,
    now(),
    now()
  )
ON CONFLICT (id) DO NOTHING;
