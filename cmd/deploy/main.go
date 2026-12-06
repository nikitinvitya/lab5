// Команда выката используется GitHub Actions: выкат проверенной ревизии
// на Render и проверка публичного развёртывания.
//
// go run ./cmd/deploy            # выкат в production
// go run ./cmd/deploy --staging  # выкат в тестовое окружение
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/nikitsinviktar/web_service/lab5/internal/cicd"
)

func main() {
	staging := flag.Bool("staging", false, "deploy the revision to staging instead of production")
	flag.Parse()

	if err := run(*staging, os.LookupEnv); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(staging bool, getenv func(string) (string, bool)) error {
	value := func(key string) string {
		raw, _ := getenv(key)
		return raw
	}

	deployer := cicd.NewDeployer()
	origin := cicd.NormalizeOrigin(value("PRODUCTION_URL"))
	hook := value("RENDER_DEPLOY_HOOK")
	rollback := value("ROLLBACK_SHA")

	revision := rollback
	if revision == "" {
		revision = value("GITHUB_SHA")
	}

	if staging {
		stagingOrigin := cicd.NormalizeOrigin(value("STAGING_URL"))
		stagingHook := value("RENDER_STAGING_DEPLOY_HOOK")
		if stagingOrigin == "" || stagingHook == "" || origin == "" || hook == "" ||
			!cicd.ValidSHA(revision) || rollback != "" {
			return errors.New("Set STAGING_URL, RENDER_STAGING_DEPLOY_HOOK, PRODUCTION_URL and RENDER_DEPLOY_HOOK")
		}
		return deployer.DeployStaging(stagingOrigin, stagingHook, origin, hook, revision)
	}

	if !strings.HasPrefix(origin, "https://") || hook == "" || !cicd.ValidSHA(revision) {
		return errors.New("Set PRODUCTION_URL and RENDER_DEPLOY_HOOK, and supply a full Git SHA")
	}
	if rollback != "" {
		return deployer.ManualRollback(origin, hook, revision)
	}
	return deployer.Promote(origin, hook, revision)
}
