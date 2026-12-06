package main

import (
	"strings"
	"testing"
)

func env(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

const (
	stagingOrigin    = "https://lab5-staging.onrender.com"
	stagingHook      = "https://api.render.com/deploy/srv-lab5-staging?key=test"
	productionOrigin = "https://lab5-api.onrender.com"
	productionHook   = "https://api.render.com/deploy/srv-lab5-api?key=test"
	fullSHA          = "b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0"
)

func completeEnvironment() map[string]string {
	return map[string]string{
		"STAGING_URL":                stagingOrigin,
		"RENDER_STAGING_DEPLOY_HOOK": stagingHook,
		"PRODUCTION_URL":             productionOrigin,
		"RENDER_DEPLOY_HOOK":         productionHook,
		"GITHUB_SHA":                 fullSHA,
	}
}

func TestStagingRequiresTheWholeEnvironment(t *testing.T) {
	for _, key := range []string{"STAGING_URL", "RENDER_STAGING_DEPLOY_HOOK", "PRODUCTION_URL", "RENDER_DEPLOY_HOOK", "GITHUB_SHA"} {
		values := completeEnvironment()
		delete(values, key)

		err := run(true, env(values))
		if err == nil {
			t.Errorf("%s missing: expected an error", key)
			continue
		}
		if !strings.Contains(err.Error(), "Set STAGING_URL") {
			t.Errorf("err = %v, want the staging configuration message", err)
		}
	}
}

func TestStagingRefusesRollback(t *testing.T) {
	values := completeEnvironment()
	values["ROLLBACK_SHA"] = fullSHA

	if err := run(true, env(values)); err == nil {
		t.Fatal("staging must ignore the rollback revision")
	}
}

func TestStagingRejectsShortRevision(t *testing.T) {
	values := completeEnvironment()
	values["GITHUB_SHA"] = "short-sha"

	if err := run(true, env(values)); err == nil {
		t.Fatal("a short revision must be rejected")
	}
}

func TestProductionRequiresHTTPSOriginHookAndFullSHA(t *testing.T) {
	for _, mutate := range []func(map[string]string){
		func(v map[string]string) { v["PRODUCTION_URL"] = "http://lab5-api.onrender.com" },
		func(v map[string]string) { v["PRODUCTION_URL"] = "" },
		func(v map[string]string) { delete(v, "RENDER_DEPLOY_HOOK") },
		func(v map[string]string) { v["GITHUB_SHA"] = strings.ToUpper(fullSHA) },
		func(v map[string]string) { delete(v, "GITHUB_SHA") },
	} {
		values := completeEnvironment()
		mutate(values)

		err := run(false, env(values))
		if err == nil {
			t.Errorf("values %v: expected a configuration error", values)
			continue
		}
		if !strings.Contains(err.Error(), "Set PRODUCTION_URL") {
			t.Errorf("err = %v, want the production configuration message", err)
		}
	}
}

func TestRollbackRevisionIsValidated(t *testing.T) {
	values := completeEnvironment()
	values["ROLLBACK_SHA"] = "deadbeef"

	err := run(false, env(values))
	if err == nil {
		t.Fatal("a short rollback SHA must be rejected")
	}
	if !strings.Contains(err.Error(), "Set PRODUCTION_URL") {
		t.Errorf("err = %v, want the production configuration message", err)
	}
}
