package app

import (
	"context"
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	gowdkauth "github.com/cssbruno/gowdk/addons/auth"
	"github.com/cssbruno/gowdk/runtime/form"
	"github.com/cssbruno/gowdk/runtime/guard"
	"github.com/cssbruno/gowdk/runtime/response"
)

const (
	sessionSecretEnv = "GOWDK_AUTH_SESSION_SECRET"
	sessionCookie    = "flowboard_session"
)

var passwordHasher gowdkauth.PasswordHasher = gowdkauth.PBKDF2Hasher{}

// Login authenticates the demo user and issues a signed session cookie carrying
// the user's role + permissions, which the native role:/permission: guards read.
func Login(_ context.Context, values form.Values) (response.Response, error) {
	email := strings.TrimSpace(values.First("email"))
	password := values.First("password")

	encoded, err := demoPasswordHash()
	if err != nil {
		return response.Response{}, err
	}
	if !constantEqual(email, env("FLOWBOARD_EMAIL", "demo@example.com")) ||
		!passwordHasher.VerifyPassword(password, encoded) {
		return response.RedirectTo("/?login=failed"), nil
	}

	sessions, err := Sessions()
	if err != nil {
		return response.Response{}, err
	}
	cookie, err := sessions.Cookie(gowdkauth.Principal{
		ID:          email,
		Roles:       []string{"user"},
		Permissions: []string{"board.read", "board.write"},
	})
	if err != nil {
		return response.Response{}, err
	}
	return response.WithCookie(response.RedirectTo("/board"), cookie), nil
}

// Logout clears the session cookie.
func Logout(context.Context, form.Values) (response.Response, error) {
	sessions, err := Sessions()
	if err != nil {
		return response.Response{}, err
	}
	return response.WithCookie(response.RedirectTo("/"), sessions.ClearCookie()), nil
}

// RequireSession backs the auth.required guard on protected routes.
func RequireSession(ctx guard.Context) error {
	sessions, err := Sessions()
	if err != nil {
		return err
	}
	principal, err := sessions.Principal(ctx.Request)
	if err != nil {
		return err
	}
	if principal == nil {
		return guard.RedirectTo("/?login=required")
	}
	return nil
}

// AuthProvider resolves the request principal for native role:/permission:
// guards. Built lazily so a missing/short session secret surfaces as the clean
// env-contract startup error rather than an init-time panic.
func AuthProvider() gowdkauth.Provider {
	return gowdkauth.ProviderFunc(func(request *http.Request) (*gowdkauth.Principal, error) {
		sessions, err := Sessions()
		if err != nil {
			return nil, err
		}
		return sessions.Principal(request)
	})
}

var sessionState struct {
	sync.Mutex
	manager *gowdkauth.Sessions
	err     error
}

// Sessions lazily constructs the signed-cookie session manager once.
func Sessions() (*gowdkauth.Sessions, error) {
	sessionState.Lock()
	defer sessionState.Unlock()
	if sessionState.manager != nil || sessionState.err != nil {
		return sessionState.manager, sessionState.err
	}
	sessionState.manager, sessionState.err = gowdkauth.New(gowdkauth.Options{
		SecretEnv:  sessionSecretEnv,
		CookieName: sessionCookie,
		TTL:        12 * time.Hour,
		Insecure:   true, // local HTTP dev; production is HTTPS
	})
	return sessionState.manager, sessionState.err
}

var passwordState struct {
	sync.Mutex
	hash string
	err  error
}

func demoPasswordHash() (string, error) {
	passwordState.Lock()
	defer passwordState.Unlock()
	if passwordState.hash != "" || passwordState.err != nil {
		return passwordState.hash, passwordState.err
	}
	passwordState.hash, passwordState.err = passwordHasher.HashPassword(env("FLOWBOARD_PASSWORD", "demo-password"))
	return passwordState.hash, passwordState.err
}

func constantEqual(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
