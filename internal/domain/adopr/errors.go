package adopr

import "errors"

var (
	// ErrInvalidPRID is returned when a PR ID is zero or negative.
	ErrInvalidPRID = errors.New("adopr: PR ID must be a positive integer")

	// ErrEmptyRepositoryID is returned when the repository identifier is blank.
	ErrEmptyRepositoryID = errors.New("adopr: repository ID must not be empty")

	// ErrEmptyProjectID is returned when the project identifier is blank.
	ErrEmptyProjectID = errors.New("adopr: project ID must not be empty")

	// ErrEmptyTitle is returned when the PR title is blank.
	ErrEmptyTitle = errors.New("adopr: PR title must not be empty")

	// ErrEmptyBranch is returned when source or target branch is blank.
	ErrEmptyBranch = errors.New("adopr: source and target branches must not be empty")

	// ErrInvalidStatus is returned for an unrecognised PR lifecycle status.
	ErrInvalidStatus = errors.New("adopr: unrecognised PR status")

	// ErrNotFound is returned by adapters when a pull request does not exist.
	ErrNotFound = errors.New("adopr: pull request not found")

	// ErrUnauthorized is returned when the ADO PAT is missing or rejected.
	// Never expose the PAT value in the error message.
	ErrUnauthorized = errors.New("adopr: ADO authentication failed — check PAT configuration")

	// ErrADORequest is returned when the ADO REST API responds with an error.
	ErrADORequest = errors.New("adopr: Azure DevOps API request failed")
)
