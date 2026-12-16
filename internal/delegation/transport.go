package delegation

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/server"
	"github.com/raulaguila/opcode/internal/llm/tools/shell"
)

// The configured authorization server owns login, PKCE and client registration.
// One installation represents one operator (the same subject on all clients).
type OAuth struct {
	Resource      string `json:"resource"`
	Issuer        string `json:"issuer"`
	Introspection string `json:"introspection"`
	ClientID      string `json:"clientId"`
	Subject       string `json:"subject"`
}

func (o OAuth) validate() error {
	for _, raw := range []string{o.Resource, o.Issuer, o.Introspection} {
		u, e := url.Parse(raw)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("OAuth URLs must use HTTPS without credentials, query or fragment")
		}
	}
	u, _ := url.Parse(o.Resource)
	if u.Path != "/mcp" || u.RawPath != "" || o.ClientID == "" || o.Subject == "" {
		return fmt.Errorf("set OAuth resource ending /mcp, clientId and subject")
	}
	return nil
}
func (o OAuth) authorized(ctx context.Context, client *http.Client, secret, token string, name *string) bool {
	form := url.Values{"token": {token}, "token_type_hint": {"access_token"}}
	req, err := http.NewRequestWithContext(ctx, "POST", o.Introspection, strings.NewReader(form.Encode()))
	if err != nil {
		return false
	}
	req.SetBasicAuth(o.ClientID, secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	var claims struct {
		ClientID        string `json:"client_id"`
		Active          bool
		Iss, Sub, Scope string
		Aud             json.RawMessage
		Exp, Nbf        int64
	}
	if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &claims) != nil {
		return false
	}
	now := time.Now().Unix()
	if !claims.Active || claims.Iss != o.Issuer || claims.Sub != o.Subject || claims.Exp <= now || claims.Nbf > now || !slices.Contains(strings.Fields(claims.Scope), "opcode") {
		return false
	}
	*name = claims.ClientID
	var one string
	var many []string
	return json.Unmarshal(claims.Aud, &one) == nil && one == o.Resource || json.Unmarshal(claims.Aud, &many) == nil && slices.Contains(many, o.Resource)
}

func (c Config) auth(client *http.Client, next http.Handler) (http.Handler, error) {
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return nil, err
	}
	secret := os.Getenv("OPCODE_MCP_TOKEN")
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return nil, fmt.Errorf("set both tlsCert and tlsKey")
	}
	if c.OAuth == nil {
		if !net.ParseIP(host).IsLoopback() || len(secret) < 32 || strings.ContainsAny(secret, " \n\r\t") {
			return nil, fmt.Errorf("local HTTP requires numeric loopback and OPCODE_MCP_TOKEN (32+ characters); remote access requires OAuth and TLS")
		}
	} else {
		secret = os.Getenv("OPCODE_MCP_CLIENT_SECRET")
		if secret == "" || c.TLSCert == "" {
			return nil, fmt.Errorf("OAuth requires TLS and OPCODE_MCP_CLIENT_SECRET")
		}
		if err := c.OAuth.validate(); err != nil {
			return nil, err
		}
	}
	return c.protected(client, secret, next), nil
}

func (c Config) protected(client *http.Client, secret string, next http.Handler) http.Handler {
	challenge := "Bearer"
	var publicHost string
	if o := c.OAuth; o != nil {
		u, _ := url.Parse(o.Resource)
		publicHost = u.Host
		challenge += ` resource_metadata="https://` + publicHost + `/.well-known/oauth-protected-resource/mcp", scope="opcode"`
	}
	slots := make(chan struct{}, 16)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Origin") != "" || r.URL.RawQuery != "" || publicHost != "" && !strings.EqualFold(r.Host, publicHost) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := c.OAuth; o != nil && r.Method == "GET" && (r.URL.Path == "/.well-known/oauth-protected-resource/mcp" || r.URL.Path == "/.well-known/oauth-protected-resource") {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"resource": o.Resource, "authorization_servers": []string{o.Issuer}, "scopes_supported": []string{"opcode"}, "bearer_methods_supported": []string{"header"}})
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", http.StatusTooManyRequests)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		ok = ok && len(token) > 0 && len(token) <= 8192
		if ok && c.OAuth != nil {
			var name string
			ok = c.OAuth.authorized(r.Context(), client, secret, token, &name)
			r = r.WithContext(context.WithValue(r.Context(), clientKey{}, name))
		} else if ok {
			ok = subtle.ConstantTimeCompare([]byte(secret), []byte(token)) == 1
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", challenge)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Header.Del("Authorization")
		next.ServeHTTP(w, r)
	})
}

func (d *Service) httpHandler() (http.Handler, error) {
	m := d.MCP()
	// OAuth mode checks the exact configured public Host in protected().
	stream := server.NewStreamableHTTPServer(m, server.WithStateLess(true), server.WithMaxRequestBodyBytes(65536), server.WithDisableLocalhostProtection(d.cfg.OAuth != nil))
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return d.cfg.auth(client, stream)
}

func (d *Service) Listen(ctx context.Context, stdio bool) error {
	if !shell.SandboxActive() || shell.AlreadySandboxed() || shell.SandboxProblem() != nil {
		return fmt.Errorf("MCP delegation requires working Linux Bubblewrap isolation with user namespaces")
	}
	if stdio {
		return server.NewStdioServer(d.MCP()).Listen(ctx, os.Stdin, os.Stdout)
	}
	handler, err := d.httpHandler()
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: d.cfg.Listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 16384, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}, BaseContext: func(net.Listener) context.Context { return ctx }}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	log.Printf("Opcode MCP listening on %s/mcp", srv.Addr)
	if d.cfg.TLSCert != "" {
		err = srv.ListenAndServeTLS(d.cfg.TLSCert, d.cfg.TLSKey)
	} else {
		err = srv.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
