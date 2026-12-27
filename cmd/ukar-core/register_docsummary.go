package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	appcfg "github.com/samuraisatoshi/ukar/internal/app/ukarconfig"
	appds "github.com/samuraisatoshi/ukar/internal/app/docsummary"
	wsapp "github.com/samuraisatoshi/ukar/internal/app/workspace"
	ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
	infselect "github.com/samuraisatoshi/ukar/internal/infra/inference"
	infraukarconfig "github.com/samuraisatoshi/ukar/internal/infra/ukarconfig"
	"github.com/samuraisatoshi/ukar/internal/infra/docsummary/gosections"
	dsguard "github.com/samuraisatoshi/ukar/internal/infra/docsummary/guard"
	dsmodel "github.com/samuraisatoshi/ukar/internal/infra/docsummary/model"
	dssource "github.com/samuraisatoshi/ukar/internal/infra/docsummary/source"
	dssupport "github.com/samuraisatoshi/ukar/internal/infra/docsummary/support"
	"github.com/samuraisatoshi/ukar/internal/infra/fsconfine"
	docsummaryhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/docsummary"
)

const (
	docSummaryConfigPath    = "config/ukar.yaml"
	docSummaryAllowCloudKey = "docsummary_allow_cloud"
)

// docSummaryOptions holds the ports that buildDocSummary needs. The tests replace each one.
type docSummaryOptions struct {
	Inference  inference.LocalInference
	Roots      dssource.RootsProvider
	AllowCloud func() (bool, error)
	// ModelName is empty for dsmodel.DefaultModel. The inference port must run the same model.
	ModelName string
	// CallTimeout is zero for dsmodel.CallTimeout. The live check gives a long one to measure the real time of a call.
	CallTimeout time.Duration
}

func (o docSummaryOptions) check() error {
	switch {
	case o.Inference == nil:
		return errors.New("docsummary wiring: the inference port is nil")
	case o.Roots == nil:
		return errors.New("docsummary wiring: the roots provider is nil")
	case o.AllowCloud == nil:
		return errors.New("docsummary wiring: the allow-cloud reader is nil")
	}
	return nil
}

// configCloudPolicy implements ds.EgressPolicy. It reads the cloud switch at each call, and only for a cloud model.
// A read error fails closed: it wraps ds.ErrEgressDenied and keeps the cause.
type configCloudPolicy struct {
	allowCloud func() (bool, error)
}

var _ ds.EgressPolicy = configCloudPolicy{}

func (p configCloudPolicy) Allow(model string) error {
	denied := dsmodel.NewCloudSuffixPolicy(false).Allow(model)
	if denied == nil {
		return nil // a local model needs no setting, so a broken config file does not stop it
	}
	allow, err := p.allowCloud()
	if err != nil {
		return fmt.Errorf("%w: cannot read %s for model %q: %w", ds.ErrEgressDenied, docSummaryAllowCloudKey, model, err)
	}
	if !allow {
		return denied
	}
	return dsmodel.NewCloudSuffixPolicy(true).Allow(model)
}

// buildDocSummary builds the whole graph of doc_summarize. Every constructor error comes back with context.
func buildDocSummary(opts docSummaryOptions) (*docsummaryhttp.Handlers, error) {
	if err := opts.check(); err != nil {
		return nil, err
	}
	policy := configCloudPolicy{allowCloud: opts.AllowCloud}
	reader, err := dssource.NewReader(opts.Roots, fsconfine.Resolve)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the source reader: %w", err)
	}
	guard, err := appds.NewEgressGuard(dsguard.NewSensitiveMatcher(), dsguard.NewSecretMasker(), policy)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the egress guard: %w", err)
	}
	modelOpts := []dsmodel.Option{}
	if opts.ModelName != "" {
		modelOpts = append(modelOpts, dsmodel.WithDefaultModel(opts.ModelName))
	}
	if opts.CallTimeout > 0 {
		modelOpts = append(modelOpts, dsmodel.WithTimeout(opts.CallTimeout))
	}
	inner, err := dsmodel.NewOllamaSummaryModel(opts.Inference, policy, modelOpts...)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the summary model: %w", err)
	}
	handlers, err := buildDocSummaryHandlers(guard.WrapModel(inner))
	if err != nil {
		return nil, err
	}
	svc, err := appds.NewService(guard.WrapReader(reader), handlers...)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the service: %w", err)
	}
	httpHandlers, err := docsummaryhttp.NewHandlers(svc)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the HTTP handlers: %w", err)
	}
	return httpHandlers, nil
}

// buildDocSummaryHandlers builds the three handlers. The two model types share one cache.
func buildDocSummaryHandlers(model ds.SummaryModel) ([]appds.Handler, error) {
	sections, err := appds.NewSectionsHandler(ds.MarkdownExtractor{}, gosections.Extractor{})
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the sections handler: %w", err)
	}
	overview, err := appds.NewOverviewHandler(model, dssupport.NewSteStyleChecker())
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the overview handler: %w", err)
	}
	fit, err := appds.NewFitHandler(model)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: build the fit handler: %w", err)
	}
	cache := dssupport.NewDefaultLRUCache()
	cachedOverview, err := appds.NewCachingHandler(overview, cache, overview.Identity)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: cache the overview handler: %w", err)
	}
	cachedFit, err := appds.NewCachingHandler(fit, cache, fit.Identity)
	if err != nil {
		return nil, fmt.Errorf("docsummary wiring: cache the fit handler: %w", err)
	}
	return []appds.Handler{sections, cachedOverview, cachedFit}, nil
}

// docSummaryAllowCloud loads the config file again at each call, so a change at run time counts.
// A missing file gives the default (false). A read or parse error is returned and never hidden.
func docSummaryAllowCloud(configPath string) (bool, error) {
	svc, err := appcfg.NewConfigService(infraukarconfig.NewYAMLConfigRepo(configPath))
	if err != nil {
		return false, fmt.Errorf("docsummary wiring: load config %s: %w", configPath, err)
	}
	raw, err := svc.Get(docSummaryAllowCloudKey)
	if err != nil {
		return false, fmt.Errorf("docsummary wiring: read config key %s: %w", docSummaryAllowCloudKey, err)
	}
	allow, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("docsummary wiring: config key %s has the value %q: %w", docSummaryAllowCloudKey, raw, err)
	}
	return allow, nil
}

// docSummaryOptionsFromDeps builds the real ports. The inference port runs dsmodel.DefaultModel:
// the Ollama adapter ignores the model of a request, so both names come from one constant.
func docSummaryOptionsFromDeps(deps coreDeps) (docSummaryOptions, error) {
	if deps.ollamaClient == nil {
		return docSummaryOptions{}, errors.New("docsummary wiring: the Ollama client is nil")
	}
	if deps.wsRepo == nil {
		return docSummaryOptions{}, errors.New("docsummary wiring: the workspace repository is nil")
	}
	roots, err := docsummaryhttp.NewWorkspaceRoots(wsapp.NewGroupRootsResolver(deps.wsRepo))
	if err != nil {
		return docSummaryOptions{}, fmt.Errorf("docsummary wiring: build the workspace roots: %w", err)
	}
	modelName, merr := infselect.ResolveRoleModel(inference.RoleSummary)
	if merr != nil {
		return docSummaryOptions{}, fmt.Errorf("docsummary wiring: %w", merr)
	}
	return docSummaryOptions{
		Inference:  infselect.SelectRole(inference.RoleSummary),
		Roots:      roots,
		AllowCloud: func() (bool, error) { return docSummaryAllowCloud(docSummaryConfigPath) },
		ModelName:  modelName,
	}, nil
}

// registerDocSummary wires POST /tools/doc.summarize (CD-DOC-SUMMARIZE-TOOL-D1).
// A build error is logged and the route is not registered, so the route answers 404.
func registerDocSummary(deps coreDeps, mux *http.ServeMux) {
	handlers, err := newDocSummaryFromDeps(deps)
	if err != nil {
		deps.logger.Error("doc.summarize is not registered", "err", err)
		return
	}
	handlers.Register(mux)
}

func newDocSummaryFromDeps(deps coreDeps) (*docsummaryhttp.Handlers, error) {
	opts, err := docSummaryOptionsFromDeps(deps)
	if err != nil {
		return nil, err
	}
	return buildDocSummary(opts)
}
