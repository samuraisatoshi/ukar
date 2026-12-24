package ibomapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/ibom"
)

// BillOfMaterialsService reconciles code dependencies vs manifest declarations.
type BillOfMaterialsService struct {
	scanner  ibom.CodebaseScannerPort
	manifest ibom.ManifestDeclarationReaderPort
}

// NewBillOfMaterialsService constructs the service. Both ports are required.
func NewBillOfMaterialsService(scanner ibom.CodebaseScannerPort, manifest ibom.ManifestDeclarationReaderPort) *BillOfMaterialsService {
	if scanner == nil {
		panic("ibomapp: NewBillOfMaterialsService: scanner is nil")
	}
	if manifest == nil {
		panic("ibomapp: NewBillOfMaterialsService: manifest is nil")
	}
	return &BillOfMaterialsService{scanner: scanner, manifest: manifest}
}

// Generate produces a full BillOfMaterials for the given workspace.
func (s *BillOfMaterialsService) Generate(ctx context.Context, workspaceDir, project, provider string) (ibom.BillOfMaterials, error) {
	codeDeps, err := s.scanner.Scan(ctx, workspaceDir)
	if err != nil {
		return ibom.BillOfMaterials{}, fmt.Errorf("ibomapp: scan code: %w", err)
	}
	manifestDecls, err := s.manifest.Read(ctx, workspaceDir)
	if err != nil {
		return ibom.BillOfMaterials{}, fmt.Errorf("ibomapp: read manifest: %w", err)
	}

	recon := reconcile(codeDeps, manifestDecls)

	var errors, warnings []string
	for _, dep := range recon.MissingInManifest {
		errors = append(errors, fmt.Sprintf("%s %q used in %s:%d but NOT declared in manifest", dep.Type, dep.Name, dep.SourceFile, dep.Line))
	}
	infraTypes := map[ibom.DependencyType]bool{
		ibom.DependencyParameter: true, ibom.DependencyBucket: true,
		ibom.DependencyQueue: true, ibom.DependencyPubSub: true,
	}
	for _, decl := range recon.MissingInCode {
		if !infraTypes[decl.Type] {
			warnings = append(warnings, fmt.Sprintf("%s %q declared in manifest but never referenced in code", decl.Type, decl.Name))
		}
	}

	status := ibom.StatusPass
	if len(recon.MissingInManifest) > 0 {
		status = ibom.StatusFail
	} else if len(warnings) > 0 {
		status = ibom.StatusWarn
	}

	return ibom.BillOfMaterials{
		Project:              project,
		Provider:             provider,
		CodeDependencies:     codeDeps,
		ManifestDeclarations: manifestDecls,
		Reconciliation:       recon,
		Status:               status,
		Errors:               errors,
		Warnings:             warnings,
	}, nil
}

// reconcile performs pure reconciliation of code deps vs manifest declarations.
func reconcile(codeDeps []ibom.CodeDependency, manifestDecls []ibom.ManifestDeclaration) ibom.ReconciliationResult {
	codeSet := make(map[string]ibom.CodeDependency)
	for _, dep := range codeDeps {
		key := string(dep.Type) + "::" + dep.Name
		if _, exists := codeSet[key]; !exists {
			codeSet[key] = dep
		}
	}
	manifestSet := make(map[string]ibom.ManifestDeclaration)
	manifestNames := make(map[string]bool)
	for _, decl := range manifestDecls {
		key := string(decl.Type) + "::" + decl.Name
		if _, exists := manifestSet[key]; !exists {
			manifestSet[key] = decl
		}
		manifestNames[decl.Name] = true
	}

	var matched []ibom.ReconciliationEntry
	var missingInManifest []ibom.CodeDependency

	for key, dep := range codeSet {
		if ibom.IsBuiltin(dep.Name) {
			continue
		}
		if _, ok := manifestSet[key]; ok {
			matched = append(matched, ibom.ReconciliationEntry{Type: dep.Type, Name: dep.Name})
			continue
		}
		if manifestNames[dep.Name] {
			matched = append(matched, ibom.ReconciliationEntry{Type: dep.Type, Name: dep.Name})
			continue
		}
		// alias detection
		if alias := findAlias(dep.Name, manifestNames); alias != "" {
			matched = append(matched, ibom.ReconciliationEntry{Type: dep.Type, Name: dep.Name + " (alias: " + alias + ")"})
			continue
		}
		missingInManifest = append(missingInManifest, dep)
	}

	codeNames := make(map[string]bool)
	for _, dep := range codeDeps {
		codeNames[dep.Name] = true
	}

	var missingInCode []ibom.ManifestDeclaration
	for key, decl := range manifestSet {
		if _, ok := codeSet[key]; !ok {
			if findAlias(decl.Name, codeNames) == "" {
				missingInCode = append(missingInCode, decl)
			}
		}
	}

	return ibom.ReconciliationResult{
		Matched:           matched,
		MissingInManifest: missingInManifest,
		MissingInCode:     missingInCode,
	}
}

func findAlias(name string, candidates map[string]bool) string {
	for cand := range candidates {
		if name == cand {
			return cand
		}
		if strings.HasSuffix(name, "_"+cand) || strings.HasSuffix(cand, "_"+name) {
			if len(name) < len(cand) {
				return name
			}
			return cand
		}
		if strings.HasPrefix(name, cand+"_") || strings.HasPrefix(cand, name+"_") {
			if len(name) < len(cand) {
				return name
			}
			return cand
		}
	}
	return ""
}

// ── InfraVerifyService ────────────────────────────────────────────────────────

// InfraVerifyService checks live existence of declared cloud resources.
type InfraVerifyService struct {
	manifest  ibom.ManifestDeclarationReaderPort
	verifiers []ibom.InfraVerifier
}

// NewInfraVerifyService constructs the service. manifest port is required.
func NewInfraVerifyService(manifest ibom.ManifestDeclarationReaderPort, verifiers []ibom.InfraVerifier) *InfraVerifyService {
	if manifest == nil {
		panic("ibomapp: NewInfraVerifyService: manifest is nil")
	}
	return &InfraVerifyService{manifest: manifest, verifiers: verifiers}
}

// Verify checks cloud resources declared in the manifest for the given provider.
func (s *InfraVerifyService) Verify(ctx context.Context, workspaceDir, provider, project string) (ibom.InfraVerifyResult, error) {
	if provider == "" {
		provider = "gcp"
	}
	var verifier ibom.InfraVerifier
	for _, v := range s.verifiers {
		if v.Provider() == provider {
			verifier = v
			break
		}
	}
	if verifier == nil {
		return ibom.InfraVerifyResult{}, fmt.Errorf("ibomapp: no verifier for provider %q", provider)
	}

	decls, err := s.manifest.Read(ctx, workspaceDir)
	if err != nil {
		return ibom.InfraVerifyResult{}, fmt.Errorf("ibomapp: read manifest: %w", err)
	}

	infraTypes := map[ibom.DependencyType]bool{
		ibom.DependencySecret: true, ibom.DependencyParameter: true,
		ibom.DependencyBucket: true, ibom.DependencyQueue: true, ibom.DependencyPubSub: true,
	}
	var toVerify []ibom.InfraVerifyDeclaration
	for _, d := range decls {
		if infraTypes[d.Type] {
			toVerify = append(toVerify, ibom.InfraVerifyDeclaration{
				Type: string(d.Type), Name: d.Name, ProviderRef: d.ProviderSource,
			})
		}
	}

	return verifier.Verify(project, toVerify)
}

// ── ServiceDepsService ────────────────────────────────────────────────────────

// ServiceDependency is a detected cross-service dependency.
type ServiceDependency struct {
	EnvVar          string
	SourceFile      string
	Line            int
	InferredService string
	Resolved        bool
}

// ServiceDepsResult is the outcome of cross-service dependency analysis.
type ServiceDepsResult struct {
	Dependencies    []ServiceDependency
	ResolvedCount   int
	UnresolvedCount int
	DeclaredServices []string
}

// ServiceDepsService analyzes cross-service dependencies from service_url code deps.
type ServiceDepsService struct {
	scanner  ibom.CodebaseScannerPort
	manifest ibom.ManifestDeclarationReaderPort
}

// NewServiceDepsService constructs the service.
func NewServiceDepsService(scanner ibom.CodebaseScannerPort, manifest ibom.ManifestDeclarationReaderPort) *ServiceDepsService {
	if scanner == nil {
		panic("ibomapp: NewServiceDepsService: scanner is nil")
	}
	if manifest == nil {
		panic("ibomapp: NewServiceDepsService: manifest is nil")
	}
	return &ServiceDepsService{scanner: scanner, manifest: manifest}
}

// Analyze returns cross-service dependency analysis for the workspace.
func (s *ServiceDepsService) Analyze(ctx context.Context, workspaceDir string) (ServiceDepsResult, error) {
	codeDeps, err := s.scanner.Scan(ctx, workspaceDir)
	if err != nil {
		return ServiceDepsResult{}, fmt.Errorf("ibomapp: scan code: %w", err)
	}
	manifestDecls, err := s.manifest.Read(ctx, workspaceDir)
	if err != nil {
		return ServiceDepsResult{}, fmt.Errorf("ibomapp: read manifest: %w", err)
	}

	serviceSet := make(map[string]bool)
	declaredEnvVars := make(map[string]bool)
	var declaredServices []string
	for _, d := range manifestDecls {
		if d.Type == ibom.DependencyServiceURL {
			name := strings.ToLower(d.Name)
			serviceSet[name] = true
			declaredServices = append(declaredServices, d.Name)
		}
		declaredEnvVars[strings.ToUpper(d.Name)] = true
	}

	var deps []ServiceDependency
	for _, dep := range codeDeps {
		if dep.Type != ibom.DependencyServiceURL {
			continue
		}
		inferred := inferServiceName(dep.Name)
		resolved := serviceSet[inferred] || declaredEnvVars[strings.ToUpper(dep.Name)]
		label := inferred
		if resolved && declaredEnvVars[strings.ToUpper(dep.Name)] {
			label = "(env: " + dep.Name + ")"
		}
		deps = append(deps, ServiceDependency{
			EnvVar: dep.Name, SourceFile: dep.SourceFile, Line: dep.Line,
			InferredService: label, Resolved: resolved,
		})
	}

	resolved, unresolved := 0, 0
	for _, d := range deps {
		if d.Resolved {
			resolved++
		} else {
			unresolved++
		}
	}
	return ServiceDepsResult{
		Dependencies:     deps,
		ResolvedCount:    resolved,
		UnresolvedCount:  unresolved,
		DeclaredServices: declaredServices,
	}, nil
}

func inferServiceName(envVar string) string {
	name := envVar
	for _, suffix := range []string{"_URL", "_HOST", "_ENDPOINT", "_SERVICE", "_BASE"} {
		if strings.HasSuffix(name, suffix) {
			name = name[:len(name)-len(suffix)]
			break
		}
	}
	return strings.ToLower(strings.ReplaceAll(name, "_", "-"))
}

// ── PortValidateService ───────────────────────────────────────────────────────

// PortValidation is the outcome of comparing Dockerfile EXPOSE vs manifest port.
type PortValidation struct {
	DockerfilePort *int
	ManifestPort   *int
	Match          bool
	Detail         string
}

// PortValidateService checks Dockerfile EXPOSE vs manifest port configuration.
type PortValidateService struct {
	manifest ibom.ManifestDeclarationReaderPort
}

// NewPortValidateService constructs the service.
func NewPortValidateService(manifest ibom.ManifestDeclarationReaderPort) *PortValidateService {
	if manifest == nil {
		panic("ibomapp: NewPortValidateService: manifest is nil")
	}
	return &PortValidateService{manifest: manifest}
}

// Validate reads port configuration from context and returns match result.
// dockerfilePort and manifestPort are caller-supplied (read from filesystem by
// the infra adapter before calling this service).
func (s *PortValidateService) Validate(_ context.Context, dockerfilePort, manifestPort *int) PortValidation {
	if dockerfilePort == nil && manifestPort == nil {
		return PortValidation{Match: true, Detail: "No port configured"}
	}
	if dockerfilePort == nil {
		return PortValidation{ManifestPort: manifestPort, Match: false,
			Detail: fmt.Sprintf("Manifest declares port %d but no Dockerfile EXPOSE found", *manifestPort)}
	}
	if manifestPort == nil {
		return PortValidation{DockerfilePort: dockerfilePort, Match: false,
			Detail: fmt.Sprintf("Dockerfile EXPOSE %d but no port in manifest", *dockerfilePort)}
	}
	if *dockerfilePort == *manifestPort {
		return PortValidation{DockerfilePort: dockerfilePort, ManifestPort: manifestPort,
			Match: true, Detail: fmt.Sprintf("Port %d matches", *dockerfilePort)}
	}
	return PortValidation{DockerfilePort: dockerfilePort, ManifestPort: manifestPort, Match: false,
		Detail: fmt.Sprintf("MISMATCH: Dockerfile EXPOSE %d vs manifest port %d", *dockerfilePort, *manifestPort)}
}

// ── Noop adapters (used as defaults when no real scanner/manifest is wired) ───

// NoopScanner is a no-op CodebaseScannerPort that returns an empty slice.
// Replace with a real adapter when code scanning is available.
type NoopScanner struct{}

func (n *NoopScanner) Scan(_ context.Context, _ string) ([]ibom.CodeDependency, error) {
	return nil, nil
}

// NoopManifestReader is a no-op ManifestDeclarationReaderPort.
// Replace with a real adapter when manifest reading is available.
type NoopManifestReader struct{}

func (n *NoopManifestReader) Read(_ context.Context, _ string) ([]ibom.ManifestDeclaration, error) {
	return nil, nil
}
