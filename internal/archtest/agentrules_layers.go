package archtest

// AgentRulesRules are the layer rules of the agentrules context (CD-AGENT-RULES-SINGLE-SOURCE).
//
//	AR1 the domain imports only the standard library.
//	AR2 the application imports only the standard library and the agentrules domain.
//	AR3 an adapter imports only the standard library and the agentrules domain.
func AgentRulesRules(module string) []Rule {
	domain := module + "/internal/domain/agentrules"
	return []Rule{
		{Name: "AR1", Dir: "internal/domain/agentrules"},
		{Name: "AR2", Dir: "internal/app/agentrules", AllowedInternal: []string{domain}},
		{Name: "AR3", Dir: "internal/infra/agentrules", AllowedInternal: []string{domain}},
	}
}
