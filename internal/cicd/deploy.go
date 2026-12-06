package cicd

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	shaPattern     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	hookPathRegexp = regexp.MustCompile(`^/deploy/srv-[a-z0-9-]+$`)

	defaultTimeout = 8 * time.Minute
	pollInterval   = 8 * time.Second
)

// ValidSHA принимает только полный 40-символьный SHA в нижнем регистре.
func ValidSHA(value string) bool {
	return shaPattern.MatchString(value)
}

// ParseHook проверяет, что ссылка — настоящий Deploy Hook Render.
func ParseHook(hook string) (*url.URL, error) {
	endpoint, err := url.Parse(hook)
	if err != nil ||
		endpoint.Scheme != "https" ||
		endpoint.Hostname() != "api.render.com" ||
		!hookPathRegexp.MatchString(endpoint.Path) {
		return nil, failed("Invalid Render deploy hook URL")
	}
	return endpoint, nil
}

// httpsOrigin нормализует адрес до HTTPS-оригина без пути, порта и параметров.
func httpsOrigin(value string) (string, error) {
	endpoint, err := url.Parse(value)
	if err != nil ||
		endpoint.Scheme != "https" ||
		endpoint.Hostname() == "" ||
		endpoint.Host != endpoint.Hostname() ||
		(endpoint.Path != "" && endpoint.Path != "/") ||
		endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.User != nil {
		return "", failed("Set STAGING_URL and PRODUCTION_URL to HTTPS origins without a path or port")
	}
	return "https://" + endpoint.Hostname(), nil
}

// Deployer выкатывает ревизии на Render и проверяет результат по HTTPS.
// Поля Client, Trigger, Wait и Previous — точки подмены для тестов.
type Deployer struct {
	Client  *Client
	HTTP    HTTPDoer
	Timeout time.Duration
	Sleep   func(time.Duration)
	Log     func(format string, args ...any)

	Trigger  func(hook, revision string) error
	Wait     func(origin, revision string) error
	Previous func(origin string) string
}

// NewDeployer создаёт Deployer с настройками по умолчанию.
func NewDeployer() *Deployer {
	httpClient := &http.Client{Timeout: 20 * time.Second}
	return &Deployer{
		HTTP:    httpClient,
		Timeout: defaultTimeout,
		Sleep:   time.Sleep,
		Log: func(format string, args ...any) {
			fmt.Printf(format+"\n", args...)
		},
	}
}

func (d *Deployer) client() *Client {
	if d.Client != nil {
		return d.Client
	}
	httpClient := d.HTTP
	if httpClient == nil {
		httpClient = NewClient().HTTP
	}
	return &Client{HTTP: httpClient, Agent: "lab5-go-ci/1.0"}
}

func (d *Deployer) doer() HTTPDoer {
	if d.HTTP != nil {
		return d.HTTP
	}
	return d.client().HTTP
}

func (d *Deployer) log(format string, args ...any) {
	if d.Log != nil {
		d.Log(format, args...)
	}
}

func (d *Deployer) sleep() {
	if d.Sleep != nil {
		d.Sleep(pollInterval)
	}
}

func (d *Deployer) timeout() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}
	return defaultTimeout
}

func (d *Deployer) trigger(hook, revision string) error {
	if d.Trigger != nil {
		return d.Trigger(hook, revision)
	}
	return d.TriggerDeploy(hook, revision)
}

func (d *Deployer) wait(origin, revision string) error {
	if d.Wait != nil {
		return d.Wait(origin, revision)
	}
	return d.WaitForRevision(origin, revision)
}

func (d *Deployer) previous(origin string) string {
	if d.Previous != nil {
		return d.Previous(origin)
	}
	return d.PreviousRevision(origin)
}

// TriggerDeploy отправляет POST на Deploy Hook с ref=<SHA>:
// Render выкатывает именно этот коммит.
func (d *Deployer) TriggerDeploy(hook, revision string) error {
	endpoint, err := ParseHook(hook)
	if err != nil {
		return err
	}

	query := endpoint.Query()
	query.Del("ref")
	query.Set("ref", revision)
	endpoint.RawQuery = query.Encode()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), nil)
	if err != nil {
		return failed("Invalid Render deploy hook URL")
	}

	resp, err := d.doer().Do(req)
	if err != nil {
		return failed("Render deploy hook failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return failed("Render deploy hook failed")
	}
	return nil
}

// PreviousRevision возвращает SHA, который работает сейчас; недоступность — не ошибка.
func (d *Deployer) PreviousRevision(origin string) string {
	revision, err := d.client().HealthRevision(origin)
	if err != nil || !ValidSHA(revision) {
		return ""
	}
	return revision
}

// WaitForRevision ждёт, пока /health не начнёт отдавать нужный SHA.
func (d *Deployer) WaitForRevision(origin, revision string) error {
	deadline := time.Now().Add(d.timeout())
	for {
		if err := d.client().CheckRelease(origin, revision); err == nil {
			d.log("HTTP smoke checks passed for %s", revision)
			return nil
		}
		if time.Now().Add(pollInterval).After(deadline) {
			return failed("Render smoke checks timed out for %s", revision)
		}
		d.sleep()
	}
}

// Promote выкатит новую ревизию; при неудачной проверке возвращает прошлую.
func (d *Deployer) Promote(origin, hook, revision string) error {
	previous := d.previous(origin)
	previousLabel := previous
	if previousLabel == "" {
		previousLabel = "unavailable"
	}
	d.log("Deploying %s; previous live revision: %s", revision, previousLabel)

	if err := d.trigger(hook, revision); err != nil {
		return err
	}

	checkErr := d.wait(origin, revision)
	if checkErr == nil {
		return nil
	}

	if previous == "" || previous == revision {
		d.log("No distinct verified revision available for automatic rollback")
		return checkErr
	}

	d.log("Requesting rollback to %s", previous)
	if err := d.trigger(hook, previous); err != nil {
		return err
	}
	if err := d.wait(origin, previous); err != nil {
		return err
	}
	return checkErr
}

// DeployStaging выкатит ревизию в тестовое окружение и проверит её.
func (d *Deployer) DeployStaging(origin, hook, productionOrigin, productionHook, revision string) error {
	staging, err := httpsOrigin(origin)
	if err != nil {
		return err
	}
	production, err := httpsOrigin(productionOrigin)
	if err != nil {
		return err
	}

	stagingHook, err := ParseHook(hook)
	if err != nil {
		return err
	}
	productionHookURL, err := ParseHook(productionHook)
	if err != nil {
		return err
	}

	if staging == production || stagingHook.Path == productionHookURL.Path {
		return failed("Staging and production must use different Render services")
	}

	d.log("Deploying %s to staging at %s", revision, staging)
	if err := d.trigger(hook, revision); err != nil {
		return err
	}
	return d.wait(staging, revision)
}

// ManualRollback выкатит указанный SHA в продакшн и проверит результат.
func (d *Deployer) ManualRollback(origin, hook, revision string) error {
	d.log("Requesting manual rollback to %s", revision)
	if err := d.trigger(hook, revision); err != nil {
		return err
	}
	return d.wait(origin, revision)
}

// NormalizeOrigin убирает завершающий слэш у адреса окружения.
func NormalizeOrigin(value string) string {
	return strings.TrimRight(strings.TrimSpace(value), "/")
}
