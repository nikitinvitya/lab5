// Command deploy promotes the current Git revision to the Render production
// environment (or rolls back to ROLLBACK_SHA) and verifies it over HTTPS.
package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/nikitsinviktar/web_service/lab5/internal/deploy"
)

const waitTimeout = 480 * time.Second

func main() {
	if err := run(); err != nil {
		log.Fatalf("deploy failed: %v", err)
	}
}

func run() error {
	origin := strings.TrimRight(os.Getenv("PRODUCTION_URL"), "/")
	hook := os.Getenv("RENDER_DEPLOY_HOOK")
	rollback := os.Getenv("ROLLBACK_SHA")

	revision := rollback
	if revision == "" {
		revision = os.Getenv("GITHUB_SHA")
	}

	if origin == "" || hook == "" {
		return fmt.Errorf("set PRODUCTION_URL and RENDER_DEPLOY_HOOK")
	}
	if !strings.HasPrefix(origin, "https://") {
		return fmt.Errorf("PRODUCTION_URL must be an https:// address")
	}
	if !deploy.ValidSHA(revision) {
		return fmt.Errorf("supply a full Git SHA via GITHUB_SHA or ROLLBACK_SHA")
	}

	d := &deploy.Deployer{
		Origin:   origin,
		Hook:     hook,
		Trigger:  deploy.HTTPTrigger,
		Wait:     wait,
		Previous: deploy.PreviousRevision,
		Logf:     log.Printf,
	}

	if rollback != "" {
		return d.Rollback(revision)
	}
	return d.Promote(revision)
}

func wait(origin, revision string) error {
	return deploy.WaitRevision(origin, revision, waitTimeout, log.Printf)
}
