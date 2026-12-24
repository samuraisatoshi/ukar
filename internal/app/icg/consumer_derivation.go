package icgapp

// consumer_derivation.go — CD-SHARED-RESOURCE-REGISTRY. Deriva as arestas
// `uses` do grafo de infra a partir do que os manifests JÁ declaram: todo
// serviço que referencia um secret é consumer do Secret Manager daquele env;
// toda env var que é parâmetro do registry é consumo do Parameter Manager.
//
// A alternativa seria pedir declaração manual serviço a serviço — foi
// exatamente o que manteve o modelo de ownership vazio (zero manifests
// platform-owned no banco inteiro) e os checks inertes. Aqui o grafo se
// popula do dado que já existe.
//
// Idempotente por construção: ids são chave natural (<env>:<tipo>:<nome>) e o
// store faz upsert. Reexecutar produz o mesmo grafo.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// Tipos e relação do grafo usados pela derivação.
const (
	TypeService     = "service"
	TypeSecret      = "secret"
	TypeConfigParam = "config_param"
	RelationUses    = "uses"
	// SourceManifest marca a entidade criada por ESTA derivação: declarada
	// por manifest, ainda não observada na cloud. É o que permite ao
	// shared-resource-missing distinguir "declarado" de "existe".
	SourceManifest = "manifest"
)

// maskedRefRe reconhece a máscara que a API devolve na leitura de secret.
// Uma referência mascarada NÃO vira entidade: é finding, não dado.
var maskedRefRe = regexp.MustCompile(`^\*+$`)

// ServiceConsumption é a visão mínima do que um serviço consome num env.
// Tipo próprio (ISP): a derivação não conhece deploy.Manifest — a composition
// root traduz.
type ServiceConsumption struct {
	// Service é o nome lógico do serviço.
	Service string
	// Workload é o workload_type do manifest (vazio = cloud-run). Decide o tipo da entidade (ManifestEntityType).
	Workload string
	// SecretRefs são as referências CRUAS do manifest ("nome" ou "nome:versão").
	SecretRefs []string
	// ParamKeys são as env var keys que existem no registry de parâmetros.
	ParamKeys []string
}

// ConsumptionSource fornece o consumo declarado pelos manifests de um env.
type ConsumptionSource interface {
	Consumptions(ctx context.Context, env string) ([]ServiceConsumption, error)
}

// DerivationReport é o resultado determinístico de uma derivação.
type DerivationReport struct {
	Env      string `json:"env"`
	Services int    `json:"services"`
	Entities int    `json:"entities"`
	Edges    int    `json:"edges"`
	// Skipped conta chaves de config que NÃO correspondem a um recurso de
	// plataforma no grafo — informação, não erro: a maioria das env vars é
	// configuração de deploy, não parâmetro compartilhado.
	Skipped  int      `json:"skipped,omitempty"`
	Findings []string `json:"findings,omitempty"`
}

// ConsumerDerivationService popula o grafo a partir dos manifests.
type ConsumerDerivationService struct {
	graph *Service
	src   ConsumptionSource
}

// NewConsumerDerivationService constrói o serviço.
func NewConsumerDerivationService(graph *Service, src ConsumptionSource) *ConsumerDerivationService {
	return &ConsumerDerivationService{graph: graph, src: src}
}

// Derive garante entidades e arestas do env dentro de workspaceID. Não
// escreve em cloud e nunca lê valor de secret — só a referência.
func (d *ConsumerDerivationService) Derive(ctx context.Context, workspaceID, env string) (DerivationReport, error) {
	if strings.TrimSpace(env) == "" {
		return DerivationReport{}, errors.New("icg: derivation requires env")
	}
	if strings.TrimSpace(workspaceID) == "" {
		return DerivationReport{}, errors.New("icg: derivation requires workspace_id")
	}
	consumptions, err := d.src.Consumptions(ctx, env)
	if err != nil {
		return DerivationReport{}, fmt.Errorf("icg: fonte de consumo: %w", err)
	}

	rep := DerivationReport{Env: env, Services: len(consumptions)}
	sort.Slice(consumptions, func(i, j int) bool { return consumptions[i].Service < consumptions[j].Service })

	for _, c := range consumptions {
		if strings.TrimSpace(c.Service) == "" {
			rep.Findings = append(rep.Findings, "consumo sem nome de serviço — ignorado")
			continue
		}
		// CD-DEPLOY-DERIVE-STATIC-SITE: the type of the entity follows the workload type of the manifest.
		svcType := ManifestEntityType(c.Workload)
		svcID := EntityID(env, svcType, c.Service)
		created, err := d.ensureEntity(ctx, workspaceID, svcID, svcType, env, c.Service)
		if err != nil {
			return DerivationReport{}, err
		}
		rep.Entities += created

		for _, name := range dedupeSorted(c.SecretRefs) {
			ref := SecretRefName(name)
			if ref == "" {
				continue
			}
			if maskedRefRe.MatchString(ref) {
				rep.Findings = append(rep.Findings, fmt.Sprintf(
					"%s: referência de secret mascarada (%s) — o manifest perdeu o nome do secret; corrija na origem antes de derivar", c.Service, ref))
				continue
			}
			n, e, err := d.link(ctx, workspaceID, env, svcID, TypeSecret, ref)
			if err != nil {
				return DerivationReport{}, err
			}
			rep.Entities += n
			rep.Edges += e
		}

		for _, key := range dedupeSorted(c.ParamKeys) {
			if strings.TrimSpace(key) == "" {
				continue
			}
			// Parâmetro NÃO é criado pela derivação, só ligado quando já existe
			// no grafo (isto é: quando a descoberta o viu no Parameter Manager).
			// O registry de config guarda DUAS coisas — chaves de configuração
			// de deploy (GOOGLE_CLOUD_PROJECT) e parâmetros de plataforma
			// (mo-d-*) — e só as segundas são recurso compartilhado. Criar
			// entidade a partir da chave produziria um parâmetro fantasma que
			// nenhuma descoberta jamais confirmaria: falso "ausente" para
			// sempre.
			e, err := d.linkExisting(ctx, workspaceID, env, svcID, TypeConfigParam, key)
			if err != nil {
				return DerivationReport{}, err
			}
			if e == 0 {
				rep.Skipped++
				continue
			}
			rep.Edges += e
		}
	}
	return rep, nil
}

// linkExisting liga o serviço a um recurso que JÁ existe no grafo. Devolve 0
// quando o recurso não existe — sem inventar entidade, porque não há evidência
// de que aquela chave seja um recurso de plataforma.
func (d *ConsumerDerivationService) linkExisting(ctx context.Context, workspaceID, env, svcID, typeID, name string) (int, error) {
	resID := EntityID(env, typeID, name)
	if _, err := d.graph.GetEntity(ctx, workspaceID, resID); err != nil {
		if errors.Is(err, icg.ErrEntityNotFound) {
			return 0, nil
		}
		return 0, fmt.Errorf("icg: leitura da entidade %s: %w", resID, err)
	}
	edge := icg.Edge{ID: EdgeID(svcID, RelationUses, resID), WorkspaceID: workspaceID, FromID: svcID, ToID: resID, RelationType: RelationUses}
	if _, err := d.graph.LinkEdge(ctx, edge); err != nil {
		return 0, fmt.Errorf("icg: aresta %s: %w", edge.ID, err)
	}
	return 1, nil
}

// link garante a entidade do recurso e a aresta uses do serviço para ela.
func (d *ConsumerDerivationService) link(ctx context.Context, workspaceID, env, svcID, typeID, name string) (entities, edges int, err error) {
	resID := EntityID(env, typeID, name)
	created, err := d.ensureEntity(ctx, workspaceID, resID, typeID, env, name)
	if err != nil {
		return 0, 0, err
	}
	edge := icg.Edge{ID: EdgeID(svcID, RelationUses, resID), WorkspaceID: workspaceID, FromID: svcID, ToID: resID, RelationType: RelationUses}
	if _, err := d.graph.LinkEdge(ctx, edge); err != nil {
		return 0, 0, fmt.Errorf("icg: aresta %s: %w", edge.ID, err)
	}
	return created, 1, nil
}

// ensureEntity cria a entidade se ela ainda não existe. Uma entidade
// PREEXISTENTE não é tocada: sobrescrever rebaixaria para "declarada por
// manifest" um recurso que a descoberta já viu na cloud, e o
// shared-resource-missing passaria a acusar recurso que existe.
func (d *ConsumerDerivationService) ensureEntity(ctx context.Context, workspaceID, id, typeID, env, name string) (int, error) {
	if _, err := d.graph.GetEntity(ctx, workspaceID, id); err == nil {
		return 0, nil
	} else if !errors.Is(err, icg.ErrEntityNotFound) {
		return 0, fmt.Errorf("icg: leitura da entidade %s: %w", id, err)
	}
	meta, _ := json.Marshal(map[string]string{"source": SourceManifest})
	entity := icg.Entity{ID: id, TypeID: typeID, Env: env, Name: name, WorkspaceID: workspaceID, Metadata: meta}
	if _, err := d.graph.RegisterEntity(ctx, entity); err != nil {
		return 0, fmt.Errorf("icg: entidade %s: %w", id, err)
	}
	return 1, nil
}

// EntityID é a chave natural determinística de uma entidade do grafo.
func EntityID(env, typeID, name string) string {
	return fmt.Sprintf("%s:%s:%s", env, typeID, name)
}

// EdgeID é a chave natural determinística de uma aresta.
func EdgeID(fromID, relation, toID string) string {
	return fmt.Sprintf("%s|%s|%s", fromID, relation, toID)
}

// SecretRefName extrai o NOME de uma referência "nome[:versão]".
func SecretRefName(ref string) string {
	name := ref
	if i := strings.IndexByte(name, ':'); i >= 0 {
		name = name[:i]
	}
	return strings.TrimSpace(name)
}

func dedupeSorted(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
