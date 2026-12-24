package deploy

// ReconcileResult contains the outcome of a single Reconciler.Reconcile call.
// It is returned by the domain port and interpreted by the application layer;
// the domain never constructs it directly.
type ReconcileResult struct {
	// Applied is true when the reconciler successfully applied the manifest to
	// the live infrastructure.
	Applied bool
	// Changed lists the resource identifiers that were created or updated.
	Changed []string
	// Detail is a human-readable summary of the reconcile outcome.
	Detail string
}
