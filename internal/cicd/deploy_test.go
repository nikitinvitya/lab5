package cicd

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	oldRevision = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newRevision = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	origin      = "https://lab5-api.onrender.com"
	hook        = "https://api.render.com/deploy/srv-lab5-api?key=test"
)

// recordingDoer запоминает запросы и отдаёт заданный статус.
type recordingDoer struct {
	requests []*http.Request
	status   int
	err      error
}

func (r *recordingDoer) Do(req *http.Request) (*http.Response, error) {
	r.requests = append(r.requests, req)
	if r.err != nil {
		return nil, r.err
	}
	status := r.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader("")),
		Header:     make(http.Header),
		Request:    req,
	}, nil
}

func newTestDeployer() *Deployer {
	d := NewDeployer()
	d.Log = func(string, ...any) {}
	d.Sleep = func(time.Duration) {}
	return d
}

func TestValidSHA(t *testing.T) {
	if !ValidSHA(newRevision) {
		t.Error("a full lowercase SHA must be accepted")
	}
	for _, value := range []string{"", newRevision[:39], strings.ToUpper(newRevision), strings.Repeat("z", 40), revisionWithPrefix()} {
		if ValidSHA(value) {
			t.Errorf("ValidSHA(%q) = true, want false", value)
		}
	}
}

func revisionWithPrefix() string {
	return "0x" + newRevision[2:]
}

func TestParseHookAcceptsRenderDeployHooks(t *testing.T) {
	endpoint, err := ParseHook(hook)
	if err != nil {
		t.Fatalf("ParseHook: %v", err)
	}
	if endpoint.Path != "/deploy/srv-lab5-api" {
		t.Errorf("path = %q, want /deploy/srv-lab5-api", endpoint.Path)
	}
}

func TestParseHookRejectsForeignURLs(t *testing.T) {
	for _, value := range []string{
		"",
		"http://api.render.com/deploy/srv-lab5-api",
		"https://example.com/deploy/srv-lab5-api",
		"https://api.render.com/deploy/srv-UPPER",
		"https://api.render.com/hooks/srv-lab5-api",
		"https://api.render.com/deploy/srv-lab5-api/extra",
	} {
		if _, err := ParseHook(value); err == nil {
			t.Errorf("ParseHook(%q) = nil error, want a rejection", value)
		}
	}
}

func TestTriggerDeploySendsExactRevision(t *testing.T) {
	doer := &recordingDoer{}
	d := newTestDeployer()
	d.HTTP = doer

	if err := d.TriggerDeploy(hook+"&ref=invalid", newRevision); err != nil {
		t.Fatalf("TriggerDeploy: %v", err)
	}
	if len(doer.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(doer.requests))
	}

	req := doer.requests[0]
	if req.Method != http.MethodPost {
		t.Errorf("method = %s, want POST", req.Method)
	}
	query := req.URL.Query()
	if got := query.Get("ref"); got != newRevision {
		t.Errorf("ref = %q, want %q", got, newRevision)
	}
	if got := query.Get("key"); got != "test" {
		t.Errorf("key = %q, want test", got)
	}
	if len(query) != 2 {
		t.Errorf("query params = %d, want exactly key and ref", len(query))
	}
}

func TestTriggerDeployFailsOnTransportAndStatusErrors(t *testing.T) {
	broken := &recordingDoer{err: io.ErrUnexpectedEOF}
	d := newTestDeployer()
	d.HTTP = broken
	if err := d.TriggerDeploy(hook, newRevision); err == nil {
		t.Error("transport error must fail the deploy")
	}

	rejected := &recordingDoer{status: http.StatusForbidden}
	d = newTestDeployer()
	d.HTTP = rejected
	if err := d.TriggerDeploy(hook, newRevision); err == nil {
		t.Error("non-2xx response must fail the deploy")
	}
}

func TestTriggerDeployRejectsForeignHookWithoutRequest(t *testing.T) {
	doer := &recordingDoer{}
	d := newTestDeployer()
	d.HTTP = doer

	if err := d.TriggerDeploy("https://evil.example.com/deploy/srv-x", newRevision); err == nil {
		t.Fatal("a non-Render hook must be rejected")
	}
	if len(doer.requests) != 0 {
		t.Errorf("requests = %d, want 0", len(doer.requests))
	}
}

func TestPromoteWaitsForRequestedRevision(t *testing.T) {
	var triggered, waited []string
	d := newTestDeployer()
	d.Previous = func(string) string { return oldRevision }
	d.Trigger = func(hook, revision string) error {
		triggered = append(triggered, revision)
		return nil
	}
	d.Wait = func(origin, revision string) error {
		waited = append(waited, revision)
		return nil
	}

	if err := d.Promote(origin, hook, newRevision); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if len(triggered) != 1 || triggered[0] != newRevision {
		t.Errorf("triggered = %v, want [%s]", triggered, newRevision)
	}
	if len(waited) != 1 || waited[0] != newRevision {
		t.Errorf("waited = %v, want [%s]", waited, newRevision)
	}
}

func TestFailedSmokeCheckRollsBackAndKeepsWorkflowFailed(t *testing.T) {
	var triggered, waited []string
	d := newTestDeployer()
	d.Previous = func(string) string { return oldRevision }
	d.Trigger = func(hook, revision string) error {
		triggered = append(triggered, revision)
		return nil
	}
	d.Wait = func(origin, revision string) error {
		waited = append(waited, revision)
		if revision == newRevision {
			return failed("Candidate failed")
		}
		return nil
	}

	err := d.Promote(origin, hook, newRevision)
	if err == nil {
		t.Fatal("Promote must fail when the new revision does not pass smoke checks")
	}
	if !strings.Contains(err.Error(), "Candidate failed") {
		t.Errorf("err = %v, want the original candidate failure", err)
	}
	if strings.Join(triggered, ",") != newRevision+","+oldRevision {
		t.Errorf("triggered = %v, want [%s %s]", triggered, newRevision, oldRevision)
	}
	if strings.Join(waited, ",") != newRevision+","+oldRevision {
		t.Errorf("waited = %v, want [%s %s]", waited, newRevision, oldRevision)
	}
}

func TestFailedFirstDeployWithoutPreviousRevisionStaysFailed(t *testing.T) {
	var triggered int
	d := newTestDeployer()
	d.Previous = func(string) string { return "" }
	d.Trigger = func(string, string) error {
		triggered++
		return nil
	}
	d.Wait = func(string, string) error {
		return failed("Candidate failed")
	}

	err := d.Promote(origin, hook, newRevision)
	if err == nil {
		t.Fatal("Promote must fail without a rollback candidate")
	}
	if triggered != 1 {
		t.Errorf("trigger calls = %d, want 1 (no rollback attempt)", triggered)
	}
}

func TestPromotePropagatesDeployHookError(t *testing.T) {
	var waited int
	d := newTestDeployer()
	d.Previous = func(string) string { return oldRevision }
	d.Trigger = func(string, string) error { return failed("Render deploy hook failed") }
	d.Wait = func(string, string) error {
		waited++
		return nil
	}

	if err := d.Promote(origin, hook, newRevision); err == nil {
		t.Fatal("a failed deploy hook must fail Promote")
	}
	if waited != 0 {
		t.Errorf("wait calls = %d, want 0", waited)
	}
}

func TestDeployStagingDeploysAndWaitsForExactRevision(t *testing.T) {
	var triggered []string
	var waitedFor string
	d := newTestDeployer()
	d.Trigger = func(hook, revision string) error {
		triggered = append(triggered, hook+"|"+revision)
		return nil
	}
	d.Wait = func(origin, revision string) error {
		waitedFor = origin + "|" + revision
		return nil
	}

	stagingOrigin := "https://lab5-staging.onrender.com"
	stagingHook := "https://api.render.com/deploy/srv-lab5-staging?key=test"

	if err := d.DeployStaging(stagingOrigin+"/", stagingHook, origin, hook, newRevision); err != nil {
		t.Fatalf("DeployStaging: %v", err)
	}
	if len(triggered) != 1 || triggered[0] != stagingHook+"|"+newRevision {
		t.Errorf("triggered = %v, want staging hook with %s", triggered, newRevision)
	}
	if waitedFor != stagingOrigin+"|"+newRevision {
		t.Errorf("waited for %q, want %q", waitedFor, stagingOrigin+"|"+newRevision)
	}
}

func TestDeployStagingRejectsProductionOriginOrHook(t *testing.T) {
	stagingHook := "https://api.render.com/deploy/srv-lab5-staging?key=test"
	productionHook := "https://api.render.com/deploy/srv-lab5-api?key=other"

	cases := []struct {
		name   string
		origin string
		hook   string
	}{
		{"production origin", origin + "/", stagingHook},
		{"production hook", "https://lab5-staging.onrender.com", productionHook},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var triggered int
			d := newTestDeployer()
			d.Trigger = func(string, string) error {
				triggered++
				return nil
			}
			d.Wait = func(string, string) error { return nil }

			err := d.DeployStaging(tc.origin, tc.hook, origin, hook, newRevision)
			if err == nil {
				t.Fatal("staging must not target production resources")
			}
			if !strings.Contains(err.Error(), "different Render services") {
				t.Errorf("err = %v, want a service mismatch", err)
			}
			if triggered != 0 {
				t.Errorf("trigger calls = %d, want 0", triggered)
			}
		})
	}
}

func TestHTTPSOriginValidation(t *testing.T) {
	got, err := httpsOrigin("https://lab5-staging.onrender.com/")
	if err != nil {
		t.Fatalf("httpsOrigin: %v", err)
	}
	if got != "https://lab5-staging.onrender.com" {
		t.Errorf("origin = %q, want the bare HTTPS origin", got)
	}

	for _, value := range []string{
		"http://lab5-staging.onrender.com",
		"https://lab5-staging.onrender.com/path",
		"https://lab5-staging.onrender.com?x=1",
		"https://user@lab5-staging.onrender.com",
		"https://lab5-staging.onrender.com:8443",
		"lab5-staging.onrender.com",
		"",
	} {
		if _, err := httpsOrigin(value); err == nil {
			t.Errorf("httpsOrigin(%q) = nil error, want a rejection", value)
		}
	}
}

func TestWaitForRevisionPassesSmokeChecks(t *testing.T) {
	app := &fakeApp{revision: newRevision, guarded: true, metrics: healthyMetrics}
	server := app.serve(t)

	d := newTestDeployer()
	if err := d.WaitForRevision(server.URL, newRevision); err != nil {
		t.Fatalf("WaitForRevision: %v", err)
	}
}

func TestWaitForRevisionTimesOutOnBadRevision(t *testing.T) {
	app := &fakeApp{revision: oldRevision, guarded: true, metrics: healthyMetrics}
	server := app.serve(t)

	d := newTestDeployer()
	d.Timeout = 10 * time.Millisecond

	err := d.WaitForRevision(server.URL, newRevision)
	if err == nil {
		t.Fatal("WaitForRevision must fail when the revision never appears")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("err = %v, want a timeout", err)
	}
}

func TestPreviousRevisionReturnsDeployedSHA(t *testing.T) {
	app := &fakeApp{revision: newRevision, guarded: true, metrics: healthyMetrics}
	server := app.serve(t)

	if got := newTestDeployer().PreviousRevision(server.URL); got != newRevision {
		t.Errorf("previous revision = %q, want %q", got, newRevision)
	}

	app.revision = "local"
	if got := newTestDeployer().PreviousRevision(server.URL); got != "" {
		t.Errorf("non-SHA revision = %q, want an empty string", got)
	}
}

func TestManualRollbackRequestsGivenRevision(t *testing.T) {
	var triggered, waited []string
	d := newTestDeployer()
	d.Trigger = func(_ string, revision string) error {
		triggered = append(triggered, revision)
		return nil
	}
	d.Wait = func(_ string, revision string) error {
		waited = append(waited, revision)
		return nil
	}

	if err := d.ManualRollback(origin, hook, oldRevision); err != nil {
		t.Fatalf("ManualRollback: %v", err)
	}
	if len(triggered) != 1 || triggered[0] != oldRevision {
		t.Errorf("triggered = %v, want [%s]", triggered, oldRevision)
	}
	if len(waited) != 1 || waited[0] != oldRevision {
		t.Errorf("waited = %v, want [%s]", waited, oldRevision)
	}
}

func TestNormalizeOrigin(t *testing.T) {
	if got := NormalizeOrigin(" https://example.com/ "); got != "https://example.com" {
		t.Errorf("NormalizeOrigin = %q", got)
	}
}
