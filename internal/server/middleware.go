package server

import (
	"context"
	"net/http"
	"time"

	"github.com/coreos/go-oidc"
)

var (
	authDomain = "https://egdk.cloudflareaccess.com"
	certsUrl   = "https://egdk.cloudflareaccess.com/cdn-cgi/access/certs"
	audience   = "5f08d8662487c020cb66fc58f85e1189e848112088c1de0ab60236f264098db0"
)

var verifier = oidc.NewVerifier(authDomain, oidc.NewRemoteKeySet(context.Background(), certsUrl), &oidc.Config{ClientID: audience})

type claims struct {
	Email string `json:"email"`
	CN    string `json:"common_name"`
	Type  string `json:"type"`
}

func verifyJWT(cfHeader string) (string, bool) {
	if cfHeader == "" {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t, err := verifier.Verify(ctx, cfHeader)
	if err != nil {
		return "", false
	}
	var c claims
	if err := t.Claims(&c); err != nil {
		return "", false
	}
	if c.Email != "" {
		return c.Email, true
	}
	return c.CN, c.CN != ""
}

func getUserFromRequest(r *http.Request) string {
	user := "unknown"

	if r.Header.Get("X-Tobab-User") != "" {
		user = r.Header.Get("X-Tobab-User")
	}

	if r.Header.Get("Tailscale-User-Login") != "" {
		user = r.Header.Get("Tailscale-User-Login")
	}

	id, ok := verifyJWT(r.Header.Get("Cf-Access-Jwt-Assertion"))
	if ok {
		user = id
	}
	return user
}

var IPHeaders = []string{
	"X-Real-IP",
	"X-Forwarded-For",
	"X-Appengine-Remote-Addr",
	"CF-Connecting-IP",
	"Fastly-Client-IP",
	"True-Client-IP",
	"x-original-forwarded-for",
}

func getIPFromRequest(r *http.Request) []string {
	ips := []string{}

	ips = append(ips, r.RemoteAddr)

	for _, header := range IPHeaders {
		ip := r.Header.Get(header)
		if ip != "" {
			ips = append(ips, ip)
		}
	}
	return ips
}
