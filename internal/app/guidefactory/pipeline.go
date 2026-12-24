// Package guidefactory — pipeline.go
// Pipeline is the FOURTH stage of the Oracle guide-draft pipeline
// (EP-106 Wave 3, GF-T04): it composes GroundingCollector, DraftGenerator
// and ReviewQueue — already independently testable — into the single
// Collect -> Generate -> Enqueue flow the HTTP layer drives, so
// httpapi.GuideFactoryHandlers calls one orchestrator instead of chaining
// three collaborators itself.
package guidefactory

import "context"

// Pipeline runs the full grounding -> draft -> review-enqueue flow for one
// tool at a time.
type Pipeline struct {
	collector *GroundingCollector
	generator *DraftGenerator
	queue     *ReviewQueue
}

// NewPipeline wires a Pipeline from the three already-constructed stages.
func NewPipeline(collector *GroundingCollector, generator *DraftGenerator, queue *ReviewQueue) *Pipeline {
	return &Pipeline{collector: collector, generator: generator, queue: queue}
}

// RunOne runs Collect -> Generate -> Enqueue for toolName. It returns
// ErrNoGrounding (surfaced from Generate) when no Go/TS source was located
// for toolName — callers map that to a 4xx, distinct from any other error.
func (p *Pipeline) RunOne(ctx context.Context, toolName string) (ReviewItem, error) {
	bundle, err := p.collector.Collect(ctx, toolName)
	if err != nil {
		return ReviewItem{}, err
	}
	draft, err := p.generator.Generate(ctx, bundle)
	if err != nil {
		return ReviewItem{}, err
	}
	return p.queue.Enqueue(ctx, draft)
}

