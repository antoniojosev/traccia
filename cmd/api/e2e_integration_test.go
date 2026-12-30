//go:build integration

package main

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/antoniojosev/traccia/internal/adapters/postgres"
	"github.com/antoniojosev/traccia/internal/config"
	"github.com/antoniojosev/traccia/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

const e2eDatabase = "traccia_e2e"

// newInstance runs the whole application against its own empty database, so
// it can't collide with the repository tests running in parallel.
func newInstance(t *testing.T, adjust func(*config.Config)) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	base := os.Getenv("TRACCIA_TEST_DATABASE_URL")
	if base == "" {
		base = "postgres://traccia:traccia@localhost:5433/traccia_test?sslmode=disable"
	}

	admin, err := postgres.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	for _, q := range []string{`DROP DATABASE IF EXISTS ` + e2eDatabase + ` WITH (FORCE)`, `CREATE DATABASE ` + e2eDatabase} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v (run `make test-integration`)", q, err)
		}
	}

	u, _ := url.Parse(base)
	u.Path = "/" + e2eDatabase
	pool, err := postgres.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := postgres.Migrate(ctx, pool, migrations.Files); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.AdminToken, cfg.SessionSecret, cfg.PluginsDir = "admin-token", "secret", t.TempDir()
	cfg.RateLimitPerMinute, cfg.LoginRateLimitPerMinute = 1000, 1000
	if adjust != nil {
		adjust(&cfg)
	}
	handler, err := newHandler(cfg, pool)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(newServer("", handler).Handler)
	t.Cleanup(server.Close)
	return server, pool
}

// browser keeps cookies the way a real one does, paths included.
type browser struct {
	t    *testing.T
	base string
	http *http.Client
}

func newBrowser(t *testing.T, base string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, base: base, http: &http.Client{Jar: jar}}
}

func (b *browser) do(req *http.Request) (int, string) {
	b.t.Helper()
	res, err := b.http.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

func (b *browser) get(path string) (int, string) {
	b.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, b.base+path, nil)
	return b.do(req)
}

func (b *browser) post(path string, form url.Values, headers ...string) (int, string) {
	b.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, b.base+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	return b.do(req)
}

func (b *browser) setup() {
	b.t.Helper()
	code, body := b.post("/admin/setup", url.Values{"username": {"antonio"}, "password": {"clave-larga"}, "password_confirm": {"clave-larga"}})
	if code != http.StatusOK {
		b.t.Fatalf("setup: %d %s", code, body)
	}
}

func seedProject(t *testing.T, pool *pgxpool.Pool, id, name, domain string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO projects (id, name, domain, api_key_hash) VALUES ($1, $2, $3, $2)`, id, name, domain); err != nil {
		t.Fatal(err)
	}
}

const (
	siteA   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	siteB   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	visitor = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
)

func TestE2E_AdminSwitchesProjectsFromTheDashboard(t *testing.T) {
	server, pool := newInstance(t, nil)
	seedProject(t, pool, siteA, "sitio-a", "a.com")
	seedProject(t, pool, siteB, "sitio-b", "b.com")

	b := newBrowser(t, server.URL)
	b.setup()
	if code, body := b.post("/admin/projects/"+siteA+"/view", nil); code != http.StatusOK || !strings.Contains(body, `class="switcher"`) {
		t.Fatalf("the switcher should be on the dashboard an admin opens (%d)", code)
	}
	code, body := b.post("/dashboard/switch", url.Values{"project_id": {siteB}})
	if code != http.StatusOK || !strings.Contains(body, `value="`+siteB+`" selected`) {
		t.Fatalf("switching to the second project failed (%d)", code)
	}

	if code, _ := b.post("/dashboard/switch", url.Values{"project_id": {siteA}}, "Sec-Fetch-Site", "same-site"); code != http.StatusForbidden {
		t.Errorf("a sibling subdomain must not be able to post to the panel, got %d", code)
	}
}

func TestE2E_DrilldownFollowsRangeAndAwkwardNames(t *testing.T) {
	server, pool := newInstance(t, nil)
	seedProject(t, pool, siteA, "sitio-a", "a.com")
	name := "menú/abrir & cerrar?"
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO events (project_id, visitor_id, event_type, event_name, device_type, metadata, created_at)
		VALUES ($1, $2, 'custom', $3, 'desktop', '{"clave":"valor-viejo"}', $4)`, siteA, visitor, name, time.Now().AddDate(0, 0, -40)); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t, server.URL)
	b.setup()
	b.post("/admin/projects/"+siteA+"/view", nil)

	path := "/dashboard/events?type=custom&name=" + url.QueryEscape(name)
	if _, body := b.get("/dashboard?range=90"); !strings.Contains(body, "name="+strings.ReplaceAll(url.QueryEscape(name), "+", "&#43;")) {
		t.Errorf("the dashboard doesn't link to the event: %s", body)
	}
	if _, body := b.get(path + "&range=90"); !strings.Contains(body, "valor-viejo") {
		t.Error("a 40-day-old event should appear with a 90-day range")
	}
	if _, body := b.get(path + "&range=7"); strings.Contains(body, "valor-viejo") {
		t.Error("a 40-day-old event should not appear with a 7-day range")
	}
}

func TestMigrate_AdoptsInstallationsOlderThanTheRunner(t *testing.T) {
	_, pool := newInstance(t, nil)
	ctx := context.Background()
	// Recreate the state of a database migrated by hand up to 0003.
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0001_init.sql", "0002_plugin_kv.sql", "0003_admin_users.sql"} {
		sql, _ := migrations.Files.ReadFile(f)
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	seedProject(t, pool, siteA, "sitio-a", "a.com")
	if _, err := pool.Exec(ctx, `INSERT INTO events (project_id, visitor_id, event_type, referrer, ip_anonymized, device_type) VALUES
		($1, $2, 'pageview', 'https://www.Bing.com/search?q=x', '66.249.74.0', 'mobile'),
		($1, $2, 'pageview', 'https://www.a.com/otra', '190.0.0.0', 'desktop')`, siteA, visitor); err != nil {
		t.Fatal(err)
	}

	applied, err := postgres.Migrate(ctx, pool, migrations.Files)
	if err != nil || len(applied) == 0 || applied[0] != "0004_reliable_stats.sql" {
		t.Fatalf("applied %v, error %v", applied, err)
	}
	var hosts, devices string
	if err := pool.QueryRow(ctx, `SELECT string_agg(referrer_host, '|' ORDER BY id), string_agg(device_type, '|' ORDER BY id) FROM events`).Scan(&hosts, &devices); err != nil {
		t.Fatal(err)
	}
	if hosts != "bing.com|" || devices != "bot|desktop" {
		t.Errorf("backfill: hosts %q, devices %q", hosts, devices)
	}
	if again, err := postgres.Migrate(ctx, pool, migrations.Files); err != nil || len(again) != 0 {
		t.Errorf("second run applied %v, error %v", again, err)
	}
}
