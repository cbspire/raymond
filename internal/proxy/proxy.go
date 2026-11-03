// Package proxy provides HTTP-only, dynamically routed loopback proxying.
package proxy

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"time"

	"github.com/cbspire/raymond/internal/config"
	"github.com/cbspire/raymond/internal/control"
	"github.com/cbspire/raymond/internal/router"
)

type targetKey struct{}

// untrustedHeader reports metadata only a trusted proxy may assert, plus Raymond's
// management headers, which must never reach an app even when it shadows the
// dashboard. CGI-style servers fold '-' and '_', so both spellings are equivalent.
func untrustedHeader(name string) bool {
	name = strings.ReplaceAll(strings.ToLower(name), "_", "-")
	switch name {
	case "forwarded", "x-real-ip", "x-raymond-csrf", strings.ToLower(control.SessionHeader):
		return true
	}
	return strings.HasPrefix(name, "x-forwarded-")
}

func New(routes *router.Router) http.Handler {
	client, _ := control.ProxyClient()
	return newWithControl(routes, client)
}

func newWithControl(routes *router.Router, client *control.Client) http.Handler {
	transport := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext, MaxIdleConns: 100, MaxIdleConnsPerHost: 10, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 30 * time.Second, DisableCompression: true}
	p := &httputil.ReverseProxy{Transport: transport, FlushInterval: -1, Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Scheme = "http"
		r.Out.URL.Host = r.In.Context().Value(targetKey{}).(string)
		r.Out.Host = r.In.Host
		// Applications interpret their own queries. ReverseProxy would otherwise drop
		// parameters that Go cannot parse, such as semicolon separators.
		r.Out.URL.RawQuery = r.In.URL.RawQuery
		for name := range r.Out.Header {
			if untrustedHeader(name) {
				delete(r.Out.Header, name)
			}
		}
		r.SetXForwarded()
		r.Out.Header.Set("X-Forwarded-Proto", "http")
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
		http.Error(w, "Raymond: backend unavailable", http.StatusBadGateway)
	}}
	return accessLog(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodConnect {
			http.Error(w, "Raymond: CONNECT is unsupported", http.StatusMethodNotAllowed)
			return
		}
		host := r.Host
		if strings.Contains(host, ":") {
			h, port, e := net.SplitHostPort(host)
			n, pe := strconv.Atoi(port)
			if e != nil || pe != nil || n < 1 || n > 65535 {
				http.Error(w, "Raymond: invalid Host", http.StatusBadRequest)
				return
			}
			host = h
		}
		target, ok := routes.Match(host)
		if !ok {
			if name, e := config.Normalize(host); e == nil && name == routes.DashboardHost() {
				serveManagement(w, r, client)
				return
			}
			http.Error(w, "Raymond: no route for hostname", http.StatusNotFound)
			return
		}
		p.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, target)))
	}), slog.Default())
}
