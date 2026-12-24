package main

import (
	rbacapp "github.com/samuraisatoshi/ukar/internal/app/rbac"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi"
)

// rbacDeps assigns the interface only for a non-nil service: a nil pointer
// stored in it is a non-nil interface and defeats the handlers' disabled check.
func rbacDeps(svc *rbacapp.RbacService) httpapi.RbacDeps {
	var d httpapi.RbacDeps
	if svc != nil {
		d.Svc = svc
	}
	return d
}
