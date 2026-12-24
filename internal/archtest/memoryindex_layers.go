package archtest

// MemoryIndexRules are the layer rules of the memoryindex context (CD-AGENT-RULES-SINGLE-SOURCE, CD-MEMORY-MCP-TOOL-D1).
//
//	MI1 the domain imports only the standard library.
//	MI2 the application imports only the standard library and the memoryindex domain.
//	MI3 an adapter imports only the standard library and the memoryindex domain.
//	MI4 the HTTP adapter imports only the standard library, the memoryindex domain, the memoryindex application and httputil.
func MemoryIndexRules(module string) []Rule {
	domain := module + "/internal/domain/memoryindex"
	return []Rule{
		{Name: "MI1", Dir: "internal/domain/memoryindex"},
		{Name: "MI2", Dir: "internal/app/memoryindex", AllowedInternal: []string{domain}},
		{Name: "MI3", Dir: "internal/infra/memoryindex", AllowedInternal: []string{domain}},
		{Name: "MI4", Dir: "internal/infra/httpapi/memory", AllowedInternal: []string{
			domain, module + "/internal/app/memoryindex", module + "/internal/infra/httputil",
		}},
	}
}
