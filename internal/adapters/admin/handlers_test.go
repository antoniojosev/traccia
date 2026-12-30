package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/antoniojosev/traccia/internal/adapters/admin"
	"github.com/antoniojosev/traccia/internal/adapters/ratelimit"
	"github.com/antoniojosev/traccia/internal/adapters/session"
	"github.com/antoniojosev/traccia/internal/usecase"
)

const (
	testUsername = "antonio"
	testPassword = "correct-horse-battery"
)

func newTestHandler(t *testing.T) (http.Handler, *fakeProjectRepo, *fakeAdminUserRepo, *session.Manager) {
	return newTestHandlerWithLoginLimit(t, 1000)
}

func newTestHandlerWithLoginLimit(t *testing.T, loginRateLimitPerMinute int) (http.Handler, *fakeProjectRepo, *fakeAdminUserRepo, *session.Manager) {
	t.Helper()
	projects := newFakeProjectRepo()
	adminUsers := newFakeAdminUserRepo()
	dashboardSessions := session.New("shared-secret", "traccia_session", "/dashboard")

	handler := admin.NewHandler(admin.Deps{
		Sessions:              session.New("shared-secret", "traccia_admin", "/"),
		RegisterAdminUser:     usecase.NewRegisterAdminUser(adminUsers, fakePasswordHasher{}),
		AuthenticateAdminUser: usecase.NewAuthenticateAdminUser(adminUsers, fakePasswordHasher{}),
		NeedsSetup:            usecase.NewNeedsAdminSetup(adminUsers),
		CreateProject:         usecase.NewCreateProject(projects, fakeKeyHasher{}),
		ListProjects:          usecase.NewListProjects(projects),
		GetProject:            usecase.NewGetProject(projects),
		DeleteProject:         usecase.NewDeleteProject(projects),
		UpdateProject:         usecase.NewUpdateProject(projects),
		RotateAPIKey:          usecase.NewRotateAPIKey(projects, fakeKeyHasher{}),
		AddAdminUser:          usecase.NewAddAdminUser(adminUsers, fakePasswordHasher{}),
		ListAdminUsers:        usecase.NewListAdminUsers(adminUsers),
		GetAdminUser:          usecase.NewGetAdminUser(adminUsers),
		DeleteAdminUser:       usecase.NewDeleteAdminUser(adminUsers),
		GetOverview:           usecase.NewGetOverview(fakeOverview{projects: projects}, time.UTC),
		DashboardSessions:     dashboardSessions,
		LoginLimiter:          ratelimit.New(loginRateLimitPerMinute),
	})

	return handler, projects, adminUsers, dashboardSessions
}

// seedAdminUser registers the account directly through the usecase, so
// tests that don't care about the setup flow itself can skip straight to
// a working login.
func seedAdminUser(t *testing.T, adminUsers *fakeAdminUserRepo) {
	t.Helper()
	register := usecase.NewRegisterAdminUser(adminUsers, fakePasswordHasher{})
	if _, err := register.Execute(context.Background(), testUsername, testPassword); err != nil {
		t.Fatalf("seeding admin user: %v", err)
	}
}

func adminLoginCookie(t *testing.T, handler http.Handler) *http.Cookie {
	t.Helper()
	form := url.Values{"username": {testUsername}, "password": {testPassword}}
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 after login, got %d: %s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected a session cookie")
	}
	return cookies[0]
}

func TestAdmin_RedirectsToSetupWhenNoAccountExists(t *testing.T) {
	handler, _, _, _ := newTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/admin", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/setup" {
		t.Fatalf("expected redirect to /admin/setup, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdmin_LoginPageRedirectsToSetupWhenNoAccountExists(t *testing.T) {
	handler, _, _, _ := newTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/admin/login", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/setup" {
		t.Fatalf("expected redirect to /admin/setup, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdmin_SetupPageRedirectsToLoginOnceAnAccountExists(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)

	req := httptest.NewRequest(http.MethodGet, "/admin/setup", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("expected redirect to /admin/login, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdmin_SetupCreatesAccountAndLogsIn(t *testing.T) {
	handler, _, _, _ := newTestHandler(t)

	form := url.Values{"username": {"antonio"}, "password": {"correct-horse-battery"}, "password_confirm": {"correct-horse-battery"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/setup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin" {
		t.Fatalf("expected redirect to /admin, got %d %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}
	if len(rec.Result().Cookies()) == 0 {
		t.Error("expected setup to log the new account in immediately")
	}
}

func TestAdmin_SetupRejectsMismatchedPasswords(t *testing.T) {
	handler, _, _, _ := newTestHandler(t)

	form := url.Values{"username": {"antonio"}, "password": {"correct-horse-battery"}, "password_confirm": {"something-else"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/setup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "no coinciden") {
		t.Errorf("expected mismatch error message, got: %s", rec.Body.String())
	}
}

func TestAdmin_SetupRejectsShortPassword(t *testing.T) {
	handler, _, _, _ := newTestHandler(t)

	form := url.Values{"username": {"antonio"}, "password": {"short"}, "password_confirm": {"short"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/setup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestAdmin_SetupSubmitRedirectsToLoginIfAccountAlreadyExists(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)

	form := url.Values{"username": {"someone-else"}, "password": {"another-password"}, "password_confirm": {"another-password"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/setup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("expected redirect to /admin/login, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAdmin_LoginRejectsWrongPassword(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)

	form := url.Values{"username": {testUsername}, "password": {"wrong-password"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "incorrectos") {
		t.Errorf("expected error message, got: %s", rec.Body.String())
	}
}

func TestAdmin_ListsProjectsAfterLogin(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	if _, _, err := create.Execute(context.Background(), "My Site", "example.com"); err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodGet, "/admin/projects", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "My Site") {
		t.Errorf("expected project name in listing, got: %s", rec.Body.String())
	}
}

func TestAdmin_ListShowsEmptyStateWithNoProjects(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	req := httptest.NewRequest(http.MethodGet, "/admin/projects", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Todavía no hay proyectos") {
		t.Errorf("expected empty state message, got: %s", rec.Body.String())
	}
}

func TestAdmin_CreatesProjectAndRevealsKeyOnce(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	form := url.Values{"name": {"New Site"}, "domain": {"new.example.com"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "plain-key") {
		t.Errorf("expected the plaintext API key to be shown, got: %s", rec.Body.String())
	}
	if list, _ := projects.List(context.Background()); len(list) != 1 {
		t.Errorf("expected 1 project persisted, got %d", len(list))
	}
}

func TestAdmin_RejectsProjectCreationWithoutName(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	form := url.Values{"domain": {"example.com"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestAdmin_ViewProjectMintsDashboardSessionAndRedirects(t *testing.T) {
	handler, projects, adminUsers, dashboardSessions := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "My Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/"+created.ID+"/view", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/dashboard" {
		t.Fatalf("expected redirect to /dashboard, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	var dashboardCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "traccia_session" {
			dashboardCookie = c
		}
	}
	if dashboardCookie == nil {
		t.Fatal("expected a dashboard session cookie to be set")
	}

	verifyReq := httptest.NewRequest(http.MethodGet, "/dashboard", nil)
	verifyReq.AddCookie(dashboardCookie)
	subject, err := dashboardSessions.SubjectFromRequest(verifyReq)
	if err != nil {
		t.Fatalf("dashboard session should verify: %v", err)
	}
	if subject != created.ID {
		t.Errorf("expected dashboard session for project %q, got %q", created.ID, subject)
	}
}

func TestAdmin_ViewProjectRejectsUnknownID(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	req := httptest.NewRequest(http.MethodPost, "/admin/projects/does-not-exist/view", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestAdmin_DeletedAdminSessionIsRejectedImmediately(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	add := usecase.NewAddAdminUser(adminUsers, fakePasswordHasher{})
	teammate, err := add.Execute(context.Background(), "teammate", "another-long-password")
	if err != nil {
		t.Fatalf("seeding teammate: %v", err)
	}

	form := url.Values{"username": {"teammate"}, "password": {"another-long-password"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	cookies := rec.Result().Cookies()
	if rec.Code != http.StatusSeeOther || len(cookies) == 0 {
		t.Fatalf("expected teammate login to succeed, got %d", rec.Code)
	}
	teammateCookie := cookies[0]

	// The account still exists, so the session should still work.
	stillValidReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	stillValidReq.AddCookie(teammateCookie)
	stillValidRec := httptest.NewRecorder()
	handler.ServeHTTP(stillValidRec, stillValidReq)
	if stillValidRec.Code != http.StatusOK {
		t.Fatalf("expected 200 while the account still exists, got %d", stillValidRec.Code)
	}

	deleteUC := usecase.NewDeleteAdminUser(adminUsers)
	if err := deleteUC.Execute(context.Background(), teammate.ID); err != nil {
		t.Fatalf("deleting teammate: %v", err)
	}

	revokedReq := httptest.NewRequest(http.MethodGet, "/admin", nil)
	revokedReq.AddCookie(teammateCookie)
	revokedRec := httptest.NewRecorder()
	handler.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusSeeOther || revokedRec.Header().Get("Location") != "/admin/login" {
		t.Fatalf("expected a deleted admin's session to be rejected with a redirect to login, got %d %q", revokedRec.Code, revokedRec.Header().Get("Location"))
	}
}

func TestAdmin_LogoutClearsSessionCookie(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	req := httptest.NewRequest(http.MethodPost, "/admin/logout", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].MaxAge >= 0 {
		t.Errorf("expected logout to clear the session cookie, got %+v", cookies)
	}
}

func TestAdmin_LoginIsRateLimitedPerIP(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandlerWithLoginLimit(t, 1) // burst of 1
	seedAdminUser(t, adminUsers)

	form := url.Values{"username": {testUsername}, "password": {"wrong-password"}}
	newReq := func() *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/admin/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "203.0.113.5:1234"
		return req
	}

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, newReq())
	if first.Code != http.StatusUnauthorized {
		t.Fatalf("expected first attempt to reach the handler (401 for wrong password), got %d", first.Code)
	}

	second := httptest.NewRecorder()
	handler.ServeHTTP(second, newReq())
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("expected second attempt to be rate limited with 429, got %d", second.Code)
	}
}

func TestAdmin_SetupIsRateLimitedPerIP(t *testing.T) {
	handler, _, _, _ := newTestHandlerWithLoginLimit(t, 1) // burst of 1

	form := url.Values{"username": {"a"}, "password": {"short"}, "password_confirm": {"short"}}
	newReq := func() *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/admin/setup", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.RemoteAddr = "203.0.113.6:1234"
		return req
	}

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, newReq())
	if first.Code != http.StatusBadRequest {
		t.Fatalf("expected first attempt to reach the handler (400 for invalid input), got %d", first.Code)
	}

	second := httptest.NewRecorder()
	handler.ServeHTTP(second, newReq())
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("expected second attempt to be rate limited with 429, got %d", second.Code)
	}
}

func TestAdmin_DeleteConfirmPageShowsProjectName(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "Doomed Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodGet, "/admin/projects/"+created.ID+"/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Doomed Site") {
		t.Errorf("expected project name on confirmation page, got: %s", rec.Body.String())
	}
}

func TestAdmin_DeleteConfirmRejectsUnknownID(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	req := httptest.NewRequest(http.MethodGet, "/admin/projects/does-not-exist/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestAdmin_DeleteSubmitRemovesProjectAndRedirects(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "Doomed Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/"+created.ID+"/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/projects" {
		t.Fatalf("expected redirect to /admin, got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	list, err := projects.List(context.Background())
	if err != nil {
		t.Fatalf("listing projects: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("expected the project to be gone after delete, got %+v", list)
	}
}

func TestAdmin_DeleteSubmitRejectsUnknownID(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	req := httptest.NewRequest(http.MethodPost, "/admin/projects/does-not-exist/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestAdmin_UsersListShowsExistingAccounts(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), testUsername) {
		t.Errorf("expected existing username in list, got: %s", rec.Body.String())
	}
}

func TestAdmin_AddUserCreatesSecondAccount(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	form := url.Values{"username": {"teammate"}, "password": {"another-long-password"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/users/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/users" {
		t.Fatalf("expected redirect to /admin/users, got %d %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}

	list, err := adminUsers.List(context.Background())
	if err != nil {
		t.Fatalf("listing admin users: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 admin users, got %d", len(list))
	}
}

func TestAdmin_EditProjectPagePrefillsExistingValues(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "My Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodGet, "/admin/projects/"+created.ID+"/edit", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "My Site") || !strings.Contains(rec.Body.String(), "example.com") {
		t.Errorf("expected prefilled name and domain, got: %s", rec.Body.String())
	}
}

func TestAdmin_EditProjectSubmitUpdatesNameAndDomain(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "My Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	form := url.Values{"name": {"Renamed Site"}, "domain": {"renamed.example.com"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/"+created.ID+"/edit", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/projects" {
		t.Fatalf("expected redirect to /admin, got %d %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}

	updated, err := projects.FindByID(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("fetching project: %v", err)
	}
	if updated.Name != "Renamed Site" || updated.Domain != "renamed.example.com" {
		t.Errorf("expected updated fields, got %+v", updated)
	}
}

func TestAdmin_EditProjectSubmitRejectsEmptyName(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "My Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	form := url.Values{"name": {""}, "domain": {"example.com"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/"+created.ID+"/edit", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestAdmin_RotateKeyConfirmPageShowsProjectName(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, _, err := create.Execute(context.Background(), "My Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodGet, "/admin/projects/"+created.ID+"/rotate-key", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "My Site") {
		t.Errorf("expected project name on confirmation page, got: %s", rec.Body.String())
	}
}

func TestAdmin_RotateKeySubmitReplacesKeyAndShowsItOnce(t *testing.T) {
	handler, projects, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	create := usecase.NewCreateProject(projects, fakeKeyHasher{})
	created, oldKey, err := create.Execute(context.Background(), "My Site", "example.com")
	if err != nil {
		t.Fatalf("seeding project: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodPost, "/admin/projects/"+created.ID+"/rotate-key", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "plain-key") {
		t.Errorf("expected the new plaintext API key to be shown, got: %s", rec.Body.String())
	}

	authenticate := usecase.NewAuthenticateProject(projects, fakeKeyHasher{})
	if _, err := authenticate.Execute(context.Background(), oldKey); err == nil {
		t.Error("expected the old API key to no longer authenticate")
	}
}

func TestAdmin_DeleteUserConfirmPageShowsUsername(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	add := usecase.NewAddAdminUser(adminUsers, fakePasswordHasher{})
	teammate, err := add.Execute(context.Background(), "teammate", "another-long-password")
	if err != nil {
		t.Fatalf("seeding teammate: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodGet, "/admin/users/"+teammate.ID+"/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "teammate") {
		t.Errorf("expected username on confirmation page, got: %s", rec.Body.String())
	}
}

func TestAdmin_DeleteUserSubmitRemovesAccount(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	add := usecase.NewAddAdminUser(adminUsers, fakePasswordHasher{})
	teammate, err := add.Execute(context.Background(), "teammate", "another-long-password")
	if err != nil {
		t.Fatalf("seeding teammate: %v", err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodPost, "/admin/users/"+teammate.ID+"/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/users" {
		t.Fatalf("expected redirect to /admin/users, got %d %q: %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
	}

	list, err := adminUsers.List(context.Background())
	if err != nil {
		t.Fatalf("listing admin users: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 admin user remaining, got %d", len(list))
	}
}

func TestAdmin_DeleteUserSubmitRefusesToDeleteLastAdmin(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	only, err := adminUsers.List(context.Background())
	if err != nil || len(only) != 1 {
		t.Fatalf("expected exactly one seeded admin, got %v (err %v)", only, err)
	}

	cookie := adminLoginCookie(t, handler)
	req := httptest.NewRequest(http.MethodPost, "/admin/users/"+only[0].ID+"/delete", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	list, err := adminUsers.List(context.Background())
	if err != nil {
		t.Fatalf("listing admin users: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("expected the last admin to remain, got %d users", len(list))
	}
}

func TestAdmin_AddUserRejectsDuplicateUsername(t *testing.T) {
	handler, _, adminUsers, _ := newTestHandler(t)
	seedAdminUser(t, adminUsers)
	cookie := adminLoginCookie(t, handler)

	form := url.Values{"username": {testUsername}, "password": {"another-long-password"}}
	req := httptest.NewRequest(http.MethodPost, "/admin/users/new", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ya existe") {
		t.Errorf("expected duplicate-username error message, got: %s", rec.Body.String())
	}
}
