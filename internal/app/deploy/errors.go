package depapp

import "errors"

// Package-level sentinel errors for the deploy application layer.
// Callers compare with errors.Is — never inspect message strings.
var (
	// ErrManifestInvalid is returned by Save and mutations when the manifest
	// fails structural validation (Manifest.Validate returns problems). The
	// error message aggregates the individual problem descriptions.
	ErrManifestInvalid = errors.New("depapp: manifest is invalid")

	// ErrGateBlocked is returned by PipelineService.Promote when one or more
	// gates for the pipeline are in a blocking state (pending or failed). The
	// caller must resolve all blocking gates before retrying Promote.
	ErrGateBlocked = errors.New("depapp: pipeline has unresolved blocking gates")

	// ErrDeployFileNotFound is returned by GraphBuilder.Build when neither
	// deploy.ukar.yaml nor the legacy deploy.ukar.yaml is present in the workspace.
	ErrDeployFileNotFound = errors.New("depapp: deploy.ukar.yaml not found in workspace")

	// ErrYAMLParse is returned by GraphBuilder.Build when a workspace YAML file
	// cannot be decoded.
	ErrYAMLParse = errors.New("depapp: failed to parse workspace YAML")

	// ErrGraphValidation is returned by GraphBuilder.Build when the constructed
	// entity graph fails structural validation (missing attributes or
	// unresolved references). The message aggregates the individual problems.
	ErrGraphValidation = errors.New("depapp: entity graph failed validation")
)
