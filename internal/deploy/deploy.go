// Package deploy promotes a tested Git revision to production through the
// Render deploy hook and rolls back to the previous revision when the new
// release fails its smoke checks.
package deploy

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/httpcheck"
)

// SHAPattern matches a full Git commit id.
var SHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ValidSHA reports whether value is a full lowercase Git SHA.
func ValidSHA(value string) bool {
	return SHAPattern.MatchString(value)
}

// BuildHookURL validates the Render deploy hook and pins it to revision.
// An existing ref parameter is replaced so the hook deploys exactly one commit.
func BuildHookURL(hook, revision string) (string, error) {
	endpoint, err := url.Parse(hook)
	if err != nil {
		return "", fmt.Errorf("invalid Render deploy hook URL")
	}
	if endpoint.Scheme != "https" || endpoint.Host != "api.render.com" || !strings.HasPrefix(endpoint.Path, "/deploy/") {
		return "", fmt.Errorf("invalid Render deploy hook URL")
	}

	query := endpoint.Query()
	query.Set("ref", revision)
	endpoint.RawQuery = query.Encode()
	return endpoint.String(), nil
}

// HTTPTrigger POSTs the deploy hook for the given revision.
func HTTPTrigger(hook, revision string) error {
	endpoint, err := BuildHookURL(hook, revision)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("Render deploy hook failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("Render deploy hook failed: HTTP %d", resp.StatusCode)
	}
	return nil
}

// WaitRevision polls the release checks until revision is live or timeout hits.
func WaitRevision(origin, revision string, timeout time.Duration, logf func(string, ...any)) error {
	deadline := time.Now().Add(timeout)
	for {
		err := httpcheck.CheckRelease(origin, revision)
		if err == nil {
			logf("HTTP smoke checks passed for %s", revision)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("smoke checks timed out for %s: %w", revision, err)
		}
		time.Sleep(8 * time.Second)
	}
}

// Deployer performs one production promotion. The function fields exist so
// unit tests can substitute the network boundary.
type Deployer struct {
	Origin   string
	Hook     string
	Trigger  func(hook, revision string) error
	Wait     func(origin, revision string) error
	Previous func(origin string) string
	Logf     func(format string, args ...any)
}

// PreviousRevision reads the currently live revision, when it is a valid SHA.
func PreviousRevision(origin string) string {
	revision, err := httpcheck.HealthRevision(origin)
	if err != nil || !ValidSHA(revision) {
		return ""
	}
	return revision
}

// Promote deploys revision and verifies it. When verification fails the
// previously live revision is redeployed, and the original error is returned
// so the workflow stays red and the failure remains visible in history.
func (d *Deployer) Promote(revision string) error {
	previous := d.Previous(d.Origin)
	d.Logf("deploying %s; previous live revision: %s", revision, orNone(previous))

	if err := d.Trigger(d.Hook, revision); err != nil {
		return err
	}
	if err := d.Wait(d.Origin, revision); err != nil {
		if previous != "" && previous != revision {
			d.Logf("candidate failed, requesting rollback to %s", previous)
			if rollbackErr := d.Trigger(d.Hook, previous); rollbackErr != nil {
				d.Logf("rollback trigger failed: %v", rollbackErr)
			} else if waitErr := d.Wait(d.Origin, previous); waitErr != nil {
				d.Logf("rollback verification failed: %v", waitErr)
			}
		} else {
			d.Logf("no distinct verified revision available for automatic rollback")
		}
		return err
	}
	return nil
}

// Rollback redeploys a previously known-good revision on demand.
func (d *Deployer) Rollback(revision string) error {
	d.Logf("requesting manual rollback to %s", revision)
	if err := d.Trigger(d.Hook, revision); err != nil {
		return err
	}
	return d.Wait(d.Origin, revision)
}

func orNone(value string) string {
	if value == "" {
		return "unavailable"
	}
	return value
}
