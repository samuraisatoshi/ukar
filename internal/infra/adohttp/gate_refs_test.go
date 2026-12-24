package adohttp

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/adopr"
)

type fakeStore struct{}

func (fakeStore) Get(string) (string, error) { return "pat", nil }
func (fakeStore) Set(string, string) error   { return nil }
func (fakeStore) Delete(string) error        { return nil }

// fakeADO answers each request with the body of the first route whose key is in the URL, and records the requests.
type fakeADO struct {
	routes map[string]string
	seen   []string
	bodies []string
}

func (f *fakeADO) RoundTrip(r *http.Request) (*http.Response, error) {
	f.seen = append(f.seen, r.Method+" "+r.URL.String())
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		f.bodies = append(f.bodies, string(b))
	}
	for k, body := range f.routes {
		if strings.Contains(r.URL.String(), k) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		}
	}
	return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func fakeClient(f *fakeADO) *Client {
	c := New("org", fakeStore{})
	c.http = &http.Client{Transport: f}
	return c
}

func TestBranchHeadTakesTheExactName(t *testing.T) {
	f := &fakeADO{routes: map[string]string{"/refs?": `{"value":[{"name":"refs/heads/dev-old","objectId":"bad"},{"name":"refs/heads/dev","objectId":"abc123"}]}`}}
	sha, err := fakeClient(f).BranchHead(context.Background(), "my-project", "repo", "dev")
	if err != nil || sha != "abc123" {
		t.Fatalf("head: %q %v", sha, err)
	}
	if !strings.Contains(f.seen[0], "filter=heads%2Fdev") {
		t.Errorf("the filter must name the branch: %s", f.seen[0])
	}
	f.routes["/refs?"] = `{"value":[{"name":"refs/heads/dev-old","objectId":"bad"}]}`
	if _, err := fakeClient(f).BranchHead(context.Background(), "my-project", "repo", "dev"); !errors.Is(err, adopr.ErrNotFound) {
		t.Errorf("a prefix match is not the branch: %v", err)
	}
}

func TestPRCommitsAndPinnedCompletion(t *testing.T) {
	pr := `{"pullRequestId":7,"targetRefName":"refs/heads/dev","lastMergeSourceCommit":{"commitId":"s1"},"lastMergeTargetCommit":{"commitId":"t1"}}`
	f := &fakeADO{routes: map[string]string{"/pullrequests/7": pr}}
	c := fakeClient(f)
	s, tg, br, err := c.PRCommits(context.Background(), "my-project", "repo", 7)
	if err != nil || s != "s1" || tg != "t1" || br != "dev" {
		t.Fatalf("commits: %s %s %s %v", s, tg, br, err)
	}
	f.seen, f.bodies = nil, nil
	if _, err := c.CompletePR(context.Background(), "my-project", "repo", 7, adopr.MergeOptions{SourceCommit: "s0"}); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if len(f.seen) != 1 || !strings.HasPrefix(f.seen[0], "PATCH") || !strings.Contains(f.bodies[0], `"commitId":"s0"`) {
		t.Errorf("a pinned completion sends the judged commit and does not read the PR again: %v %v", f.seen, f.bodies)
	}
	f.seen, f.bodies = nil, nil
	if _, err := c.CompletePR(context.Background(), "my-project", "repo", 7, adopr.MergeOptions{}); err != nil || len(f.seen) != 2 || len(f.bodies) != 1 || !strings.Contains(f.bodies[0], `"commitId":"s1"`) {
		t.Errorf("an unpinned completion reads the PR as before: %v %v %v", err, f.seen, f.bodies)
	}
	f.routes["/pullrequests/7"] = `{"pullRequestId":7,"targetRefName":"refs/heads/dev"}`
	if _, _, _, err := c.PRCommits(context.Background(), "my-project", "repo", 7); !errors.Is(err, adopr.ErrADORequest) {
		t.Errorf("a PR with no commits is an error: %v", err)
	}
}
