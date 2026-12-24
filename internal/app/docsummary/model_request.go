package docsummary

import ds "github.com/samuraisatoshi/ukar/internal/domain/docsummary"

// newSampledRequest builds the model request of a handler: the fixed seed and the sampling that the model family asks for.
func newSampledRequest(model, system, prompt string, maxTokens int) (ds.ModelRequest, error) {
	req, err := ds.NewModelRequest(model, system, prompt, maxTokens, modelTemperature, modelSeed)
	if err != nil {
		return ds.ModelRequest{}, err
	}
	return req.WithSampling(modelTopP, modelTopK)
}
