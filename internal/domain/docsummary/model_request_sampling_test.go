package docsummary

import "testing"

func samplingBase(t *testing.T) ModelRequest {
	t.Helper()
	req, err := NewModelRequest("gemma4:12b-mlx", "system", "prompt", 1000, 1.0, 7)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// A new request leaves the sampling to the backend: both values are zero.
func TestModelRequestHasNoSamplingByDefault(t *testing.T) {
	req := samplingBase(t)
	if req.TopP() != 0 || req.TopK() != 0 {
		t.Fatalf("top_p = %v and top_k = %d, want 0 and 0 for a request with no sampling", req.TopP(), req.TopK())
	}
}

func TestModelRequestWithSamplingReturnsACopy(t *testing.T) {
	base := samplingBase(t)
	got, err := base.WithSampling(0.95, 64)
	if err != nil {
		t.Fatal(err)
	}
	if got.TopP() != 0.95 || got.TopK() != 64 {
		t.Fatalf("top_p = %v and top_k = %d, want 0.95 and 64", got.TopP(), got.TopK())
	}
	if base.TopP() != 0 || base.TopK() != 0 {
		t.Fatalf("the original changed: top_p = %v, top_k = %d", base.TopP(), base.TopK())
	}
	if got.Model() != base.Model() || got.System() != base.System() || got.Prompt() != base.Prompt() ||
		got.MaxTokens() != base.MaxTokens() || got.Temperature() != base.Temperature() || got.Seed() != base.Seed() {
		t.Fatal("WithSampling must keep every other part of the request")
	}
}

func TestModelRequestWithSamplingChecksTheValues(t *testing.T) {
	cases := []struct {
		name string
		topP float64
		topK int
		want string
	}{
		{"top_p is zero", 0, 64, "top_p"},
		{"top_p is above 1", 1.01, 64, "top_p"},
		{"top_p is negative", -0.5, 64, "top_p"},
		{"top_k is zero", 0.95, 0, "top_k"},
		{"top_k is negative", 0.95, -3, "top_k"},
		{"top_k is above the limit", 0.95, MaxModelTopK + 1, "top_k"},
	}
	for _, c := range cases {
		_, err := samplingBase(t).WithSampling(c.topP, c.topK)
		wantInvalid(t, err, c.want)
	}
	if _, err := samplingBase(t).WithSampling(1, MaxModelTopK); err != nil {
		t.Fatalf("the upper limits are valid: %v", err)
	}
}
