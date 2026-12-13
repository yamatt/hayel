package server

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type authenticator struct {
	oauth           *oauth2.Config
	verifier        *oidc.IDTokenVerifier
	store           *sessionStore
	logger          *slog.Logger
	sessionTTL      time.Duration
	repoAccessClaim string
}

func newAuthenticator(oauthConfig *oauth2.Config, verifier *oidc.IDTokenVerifier, logger *slog.Logger, sessionTTL time.Duration, repoAccessClaim string) *authenticator {
	return &authenticator{oauth: oauthConfig, verifier: verifier, store: newSessionStore(sessionTTL), logger: logger, sessionTTL: sessionTTL, repoAccessClaim: repoAccessClaim}
}

// accessPolicyFromClaims builds the access policy a token's claims grant.
// Hayel stays unrestricted, as it is today, unless repoAccessClaim is set.
func (a *authenticator) accessPolicyFromClaims(claims map[string]any) accessPolicy {
	if a.repoAccessClaim == "" {
		return accessPolicy{}
	}
	return accessPolicy{restricted: true, patterns: repoPatternsFromClaim(claims[a.repoAccessClaim])}
}

func (a *authenticator) Register(mux *http.ServeMux, proxy http.Handler) {
	mux.HandleFunc("/auth/login", a.login)
	mux.HandleFunc("/auth/callback", a.callback)
	mux.HandleFunc("/auth/logout", a.logout)
	mux.Handle("/", a.requireSession(proxy))
}

func (a *authenticator) login(w http.ResponseWriter, r *http.Request) {
	state, err := randomToken()
	if err != nil {
		a.fail(w, "could not create login state", http.StatusInternalServerError, err)
		return
	}

	// 1. Generate PKCE code verifier
	verifier := oauth2.GenerateVerifier()

	// 2. Set cookies for both OAuth state AND PKCE verifier
	http.SetCookie(w, &http.Cookie{Name: "hayel_oauth_state", Value: state, Path: "/auth", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: 600})
	http.SetCookie(w, &http.Cookie{Name: "hayel_pkce_verifier", Value: verifier, Path: "/auth", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: 600})

	// 3. Generate Auth URL using S256 challenge option
	authURL := a.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (a *authenticator) callback(w http.ResponseWriter, r *http.Request) {
	stateCookie, err := r.Cookie("hayel_oauth_state")
	if err != nil || stateCookie.Value == "" || stateCookie.Value != r.URL.Query().Get("state") {
		a.fail(w, "invalid OAuth state", http.StatusBadRequest, err)
		return
	}

	// Read PKCE verifier from cookie
	verifierCookie, err := r.Cookie("hayel_pkce_verifier")
	if err != nil || verifierCookie.Value == "" {
		a.fail(w, "missing PKCE verifier cookie", http.StatusBadRequest, err)
		return
	}

	// Clear temporary state and verifier cookies
	http.SetCookie(w, &http.Cookie{Name: "hayel_oauth_state", Path: "/auth", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: "hayel_pkce_verifier", Path: "/auth", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: -1})

	// Exchange authorization code using the VerifierOption
	token, err := a.oauth.Exchange(r.Context(), r.URL.Query().Get("code"), oauth2.VerifierOption(verifierCookie.Value))
	if err != nil {
		a.fail(w, "could not exchange authorization code", http.StatusUnauthorized, err)
		return
	}

	idTokenValue, ok := token.Extra("id_token").(string)
	if !ok || idTokenValue == "" {
		a.fail(w, "OIDC provider did not return an ID token", http.StatusUnauthorized, nil)
		return
	}

	idToken, err := a.verifier.Verify(r.Context(), idTokenValue)
	if err != nil {
		a.fail(w, "could not verify ID token", http.StatusUnauthorized, err)
		return
	}

	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		a.logger.Error("could not read ID token claims", "error", err)
	}
	policy := a.accessPolicyFromClaims(claims)

	session, err := randomToken()
	if err != nil {
		a.fail(w, "could not create session", http.StatusInternalServerError, err)
		return
	}

	a.store.put(session, idToken.Subject, policy.patterns)
	http.SetCookie(w, &http.Cookie{Name: "hayel_session", Value: session, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: int(a.sessionTTL.Seconds())})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (a *authenticator) logout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie("hayel_session"); err == nil {
		a.store.delete(cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: "hayel_session", Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	http.Redirect(w, r, "/", http.StatusFound)
}

func (a *authenticator) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		acceptHeader := r.Header.Get("Accept")

		// 1. Check for Git CLI HTTP Basic or Bearer Auth
		if authHeader != "" {
			tokenString := ""
			if username, password, ok := r.BasicAuth(); ok && username == "oauth2" {
				tokenString = password
			} else if strings.HasPrefix(authHeader, "Bearer ") {
				tokenString = strings.TrimPrefix(authHeader, "Bearer ")
			}

			if tokenString != "" {
				// Verify token against OIDC Provider
				if idToken, err := a.verifier.Verify(r.Context(), tokenString); err == nil {
					a.logger.Info("cli auth succeeded", "subject", idToken.Subject)
					var claims map[string]any
					if err := idToken.Claims(&claims); err != nil {
						a.logger.Error("could not read ID token claims", "error", err)
					}
					policy := a.accessPolicyFromClaims(claims)
					next.ServeHTTP(w, r.WithContext(withAccessPolicy(r.Context(), policy)))
					return
				} else {
					a.logger.Error("jwt verification failed", "error", err, "remote", r.RemoteAddr)
				}
			}
		}

		// 2. Check Browser Session Cookie
		if cookie, err := r.Cookie("hayel_session"); err == nil {
			if entry, ok := a.store.get(cookie.Value); ok {
				policy := accessPolicy{restricted: a.repoAccessClaim != "", patterns: entry.patterns}
				next.ServeHTTP(w, r.WithContext(withAccessPolicy(r.Context(), policy)))
				return
			}
		}

		// 3. Fallback: Redirect browser, or send 401 WITH WWW-Authenticate header for CLI
		if strings.HasPrefix(acceptHeader, "text/html") {
			http.Redirect(w, r, "/auth/login", http.StatusFound)
			return
		}

		// CRITICAL: Set this header BEFORE writing the 401 error so libcurl knows to send credentials
		w.Header().Set("WWW-Authenticate", `Basic realm="Hayel"`)
		http.Error(w, "authentication required", http.StatusUnauthorized)
	})
}

func (a *authenticator) fail(w http.ResponseWriter, message string, status int, err error) {
	if err != nil {
		a.logger.Error(message, "error", err)
	} else {
		a.logger.Error(message)
	}
	http.Error(w, message, status)
}

func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
