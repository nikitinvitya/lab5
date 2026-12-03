package deploy

import (
	"strings"
	"testing"
)

const (
	oldRevision = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	newRevision = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	origin      = "https://example.onrender.com"
	hook        = "https://api.render.com/deploy/srv-example?key=test"
)

func TestBuildHookURLPinsExactCommit(t *testing.T) {
	url, err := BuildHookURL(hook+"&ref=stale", newRevision)
	if err != nil {
		t.Fatalf("BuildHookURL: %v", err)
	}
	if !strings.Contains(url, "ref="+newRevision) {
		t.Fatalf("hook must deploy %s, got %s", newRevision, url)
	}
	if !strings.Contains(url, "key=test") {
		t.Fatalf("hook must keep its query, got %s", url)
	}
	if strings.Contains(url, "stale") {
		t.Fatalf("old ref must be replaced, got %s", url)
	}

	if _, err := BuildHookURL("https://evil.example/deploy/x", newRevision); err == nil {
		t.Fatal("foreign host must be rejected")
	}
}

func TestPromoteRollsBackWhenVerificationFails(t *testing.T) {
	var triggered []string
	var waited []string
	failed := &Deployer{
		Origin:   origin,
		Hook:     hook,
		Previous: func(string) string { return oldRevision },
		Trigger: func(_ string, revision string) error {
			triggered = append(triggered, revision)
			return nil
		},
		Wait: func(_ string, revision string) error {
			waited = append(waited, revision)
			if revision == newRevision {
				return &httpcheckFailure{}
			}
			return nil
		},
		Logf: func(string, ...any) {},
	}

	err := failed.Promote(newRevision)
	if err == nil {
		t.Fatal("failed candidate must keep the workflow red")
	}
	wantTriggered := []string{newRevision, oldRevision}
	wantWaited := []string{newRevision, oldRevision}
	if len(triggered) != 2 || triggered[0] != wantTriggered[0] || triggered[1] != wantTriggered[1] {
		t.Fatalf("triggered = %v, want %v", triggered, wantTriggered)
	}
	if len(waited) != 2 || waited[0] != wantWaited[0] || waited[1] != wantWaited[1] {
		t.Fatalf("waited = %v, want %v", waited, wantWaited)
	}
}

type httpcheckFailure struct{}

func (*httpcheckFailure) Error() string { return "candidate failed" }

func TestPromoteWithoutPreviousSkipsRollback(t *testing.T) {
	var triggered []string
	d := &Deployer{
		Origin:   origin,
		Hook:     hook,
		Previous: func(string) string { return "" },
		Trigger: func(_ string, revision string) error {
			triggered = append(triggered, revision)
			return nil
		},
		Wait: func(string, string) error { return &httpcheckFailure{} },
		Logf: func(string, ...any) {},
	}

	if err := d.Promote(newRevision); err == nil {
		t.Fatal("verification failure must propagate")
	}
	if len(triggered) != 1 || triggered[0] != newRevision {
		t.Fatalf("triggered = %v, want only %s", triggered, newRevision)
	}
}

func TestValidSHA(t *testing.T) {
	if !ValidSHA(newRevision) || ValidSHA("short") || ValidSHA(strings.ToUpper(newRevision)) {
		t.Fatal("ValidSHA must match full lowercase 40-char SHA only")
	}
}
