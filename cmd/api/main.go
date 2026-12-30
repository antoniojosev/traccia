package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/antoniojosev/traccia/internal/adapters/admin"
	"github.com/antoniojosev/traccia/internal/adapters/apikey"
	"github.com/antoniojosev/traccia/internal/adapters/botnet"
	"github.com/antoniojosev/traccia/internal/adapters/dashboard"
	"github.com/antoniojosev/traccia/internal/adapters/geoip"
	"github.com/antoniojosev/traccia/internal/adapters/httpapi"
	"github.com/antoniojosev/traccia/internal/adapters/mcp"
	"github.com/antoniojosev/traccia/internal/adapters/notify"
	"github.com/antoniojosev/traccia/internal/adapters/password"
	"github.com/antoniojosev/traccia/internal/adapters/plugins"
	"github.com/antoniojosev/traccia/internal/adapters/postgres"
	"github.com/antoniojosev/traccia/internal/adapters/ratelimit"
	"github.com/antoniojosev/traccia/internal/adapters/session"
	"github.com/antoniojosev/traccia/internal/adapters/useragent"
	"github.com/antoniojosev/traccia/internal/adapters/webui"
	"github.com/antoniojosev/traccia/internal/config"
	"github.com/antoniojosev/traccia/internal/ports"
	"github.com/antoniojosev/traccia/internal/usecase"
	"github.com/antoniojosev/traccia/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	cfg, err := config.Load()
	if err != nil {
		slog.Error("reading configuration", "error", err)
		os.Exit(1)
	}
	if cfg.DatabaseURL == "" {
		slog.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	if cfg.AdminToken == "" {
		slog.Warn("ADMIN_TOKEN is not set, POST /api/v1/projects is unreachable")
	}
	if cfg.SessionSecret == "" {
		if cfg.AdminToken != "" {
			cfg.SessionSecret = deriveSessionSecret(cfg.AdminToken)
			slog.Warn("SESSION_SECRET is not set, deriving one from ADMIN_TOKEN — set your own for production")
		} else {
			// Deriving from an empty token would give every such install the
			// same, publicly known, secret.
			cfg.SessionSecret = rand.Text()
			slog.Warn("SESSION_SECRET and ADMIN_TOKEN are not set, using a random secret — logins won't survive a restart")
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		slog.Error("connecting to postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	applied, err := postgres.Migrate(ctx, pool, migrations.Files)
	if err != nil {
		slog.Error("applying migrations", "error", err)
		os.Exit(1)
	}
	if len(applied) > 0 {
		slog.Info("migrations applied", "files", applied)
	}

	handler, err := newHandler(cfg, pool)
	if err != nil {
		slog.Error("starting", "error", err)
		os.Exit(1)
	}

	go runJobs(ctx, cfg, pool)

	slog.Info("traccia listening", "port", cfg.Port)
	if err := serve(ctx, newServer(":"+cfg.Port, handler)); err != nil {
		slog.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

// newHandler wires every adapter and usecase into one HTTP handler.
func newHandler(cfg config.Config, pool *pgxpool.Pool) (http.Handler, error) {
	// Default adapters — swap any of these for your own implementation of
	// the matching port without touching a usecase.
	rawEvents := postgres.NewEventRepository(pool)
	projects := postgres.NewProjectRepository(pool)
	visitors := postgres.NewVisitorRepository(pool)
	uaParser := useragent.NewHeuristicParser()
	geoResolver := loadGeoResolver(cfg.GeoIPDatabasePath)
	keyHasher := apikey.NewSHA256Hasher()
	pluginKV := postgres.NewPluginKVRepository(pool)
	adminUsers := postgres.NewAdminUserRepository(pool)
	passwordHasher := password.NewBcryptHasher()

	pluginManager, err := plugins.Load(cfg.PluginsDir, pluginKV)
	if err != nil {
		return nil, fmt.Errorf("loading plugins from %s: %w", cfg.PluginsDir, err)
	}

	// Every usecase depends on ports.EventRepository, not Postgres directly
	// — this decorator is the entire integration point for plugins' onEvent
	// hook, and no usecase needs to know it exists.
	events := plugins.NewEventRepositoryDecorator(rawEvents, pluginManager)

	bots, err := botnet.New(cfg.BotNetworks)
	if err != nil {
		return nil, fmt.Errorf("BOT_NETWORKS: %w", err)
	}

	gate := usecase.NewProjectGate(projects)
	auth := usecase.NewAuthenticateProject(projects, keyHasher)
	getStats := usecase.NewGetStats(events)
	getOverview := usecase.NewGetOverview(events, cfg.TimeZone)
	trackEvent := usecase.NewTrackEvent(events, uaParser, geoResolver, gate)
	trackEvent.Bots = bots
	trackEvent.VisitorSecret = []byte(cfg.SessionSecret)

	apiRouter := httpapi.NewRouter(httpapi.Deps{
		AdminToken:      cfg.AdminToken,
		Auth:            auth,
		CreateProject:   usecase.NewCreateProject(projects, keyHasher),
		TrackEvent:      trackEvent,
		TimeZone:        cfg.TimeZone.String(),
		IdentifyVisitor: usecase.NewIdentifyVisitor(visitors, gate),
		GetStats:        getStats,
		RateLimiter:     ratelimit.New(cfg.RateLimitPerMinute),
		Ping:            pool.Ping,
	})

	dashboardSessions := session.New(cfg.SessionSecret, "traccia_session", "/dashboard")
	// Scoped to the whole origin because the dashboard's project switcher
	// needs it too. The name changed along with the path: a browser holding
	// the old /admin-only cookie would otherwise send both.
	adminSessions := session.New(cfg.SessionSecret, "traccia_admin", "/")
	getAdminUser := usecase.NewGetAdminUser(adminUsers)
	var geoAttribution template.HTML
	if credited, ok := geoResolver.(interface{ Attribution() string }); ok {
		geoAttribution = template.HTML(credited.Attribution())
	}
	dashboardHandler := dashboard.NewHandler(dashboard.Deps{
		Auth:                 auth,
		GetStats:             getStats,
		GetSamples:           usecase.NewGetEventSamples(events),
		GetMetadataBreakdown: usecase.NewGetMetadataBreakdown(events),
		Sessions:             dashboardSessions,
		LoginLimiter:         ratelimit.New(cfg.LoginRateLimitPerMinute),
		Panels:               dashboardPanels(pluginManager),
		AdminSessions:        adminSessions,
		GetAdminUser:         getAdminUser,
		Location:             cfg.TimeZone,
		GeoAttribution:       geoAttribution,
		ListProjects:         usecase.NewListProjects(projects),
		GetProject:           usecase.NewGetProject(projects),
	})

	adminHandler := admin.NewHandler(admin.Deps{
		Sessions:              adminSessions,
		RegisterAdminUser:     usecase.NewRegisterAdminUser(adminUsers, passwordHasher),
		AuthenticateAdminUser: usecase.NewAuthenticateAdminUser(adminUsers, passwordHasher),
		NeedsSetup:            usecase.NewNeedsAdminSetup(adminUsers),
		CreateProject:         usecase.NewCreateProject(projects, keyHasher),
		ListProjects:          usecase.NewListProjects(projects),
		GetProject:            usecase.NewGetProject(projects),
		DeleteProject:         usecase.NewDeleteProject(projects),
		UpdateProject:         usecase.NewUpdateProject(projects),
		RotateAPIKey:          usecase.NewRotateAPIKey(projects, keyHasher),
		AddAdminUser:          usecase.NewAddAdminUser(adminUsers, passwordHasher),
		ListAdminUsers:        usecase.NewListAdminUsers(adminUsers),
		GetAdminUser:          getAdminUser,
		DeleteAdminUser:       usecase.NewDeleteAdminUser(adminUsers),
		GetOverview:           getOverview,
		DashboardSessions:     dashboardSessions,
		LoginLimiter:          ratelimit.New(cfg.LoginRateLimitPerMinute),
	})

	// Each embedded panel's own mux has entries for both its exact root
	// path and everything below it, so both need registering here — a
	// single trailing-slash prefix pattern wouldn't match the bare path.
	mux := http.NewServeMux()
	mux.Handle("/assets/", webui.Handler())
	mux.Handle("/dashboard", panel(dashboardHandler))
	mux.Handle("/dashboard/", panel(dashboardHandler))
	mux.Handle("/admin", panel(adminHandler))
	mux.Handle("/admin/", panel(adminHandler))
	mux.Handle("/mcp", mcp.NewHandler(mcp.Deps{
		Token:        cfg.MCPToken,
		Overview:     getOverview,
		Stats:        getStats,
		Samples:      usecase.NewGetEventSamples(events),
		ListProjects: usecase.NewListProjects(projects),
		Location:     cfg.TimeZone,
	}))
	mux.Handle("/", apiRouter)

	return mux, nil
}

// runJobs ticks until ctx is cancelled — see usecase.RunJobs for what runs.
func runJobs(ctx context.Context, cfg config.Config, pool *pgxpool.Pool) {
	events := postgres.NewEventRepository(pool)
	jobs := &usecase.RunJobs{
		Overview:      usecase.NewGetOverview(events, cfg.TimeZone),
		Events:        events,
		Log:           postgres.NewNotificationLog(pool),
		Notifier:      notify.New(cfg.NotifyWebhookURL, cfg.TelegramBotToken, cfg.TelegramChatID),
		Location:      cfg.TimeZone,
		RetentionDays: cfg.RetentionDays,
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		jobs.Execute(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// loadGeoResolver returns a MaxMind-backed resolver if GEOIP_DB_PATH is
// set and the file opens cleanly, otherwise the no-op default. A bad path
// is a warning, not a fatal error — GeoIP is a nice-to-have, not something
// worth refusing to boot over.
func loadGeoResolver(dbPath string) ports.GeoResolver {
	if dbPath == "" {
		return geoip.NewNoopResolver()
	}
	resolver, err := geoip.NewMaxMindResolver(dbPath)
	if err != nil {
		slog.Warn("could not open GeoIP database, country/city will stay unresolved", "path", dbPath, "error", err)
		return geoip.NewNoopResolver()
	}
	slog.Info("resolving GeoIP", "path", dbPath)
	return resolver
}

func deriveSessionSecret(adminToken string) string {
	sum := sha256.Sum256([]byte("traccia-session-fallback:" + adminToken))
	return hex.EncodeToString(sum[:])
}

func dashboardPanels(manager *plugins.Manager) []dashboard.PanelView {
	panels := manager.Panels()
	views := make([]dashboard.PanelView, 0, len(panels))
	for _, p := range panels {
		views = append(views, dashboard.PanelView{
			Title:     p.Title,
			Kind:      p.Chart,
			EventName: p.EventName,
			GroupBy:   p.GroupBy,
		})
	}
	return views
}
