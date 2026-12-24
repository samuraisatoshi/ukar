package main

import (
	"context"
	"log"
	"strings"
)

// logConsumerNotifier is the composition-root ConsumerNotifier for EP-117 W4.
// It records (to the core log) that a shared config changed and which consumer
// workspaces should be informed. Best-effort and non-blocking. Durable A2A
// delivery to the consumer workspaces is a follow-up (CD-1177); the write path
// already invokes this hook with the full consumer list.
type logConsumerNotifier struct{}

func (logConsumerNotifier) NotifyConsumers(_ context.Context, consumers []string, service, env, change string) {
	if len(consumers) == 0 {
		return
	}
	log.Printf("[EP-117] shared config %s/%s changed (%s) — notify consumers: %s",
		service, env, change, strings.Join(consumers, ", "))
}
