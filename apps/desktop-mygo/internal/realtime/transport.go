package realtime

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
)

// This file is `struct Http` of lib.rs (lines 353-473, 380-408 for the route call): one blocking HTTPS client per
// goroutine that talks to the service.

const (
	// connectTimeout and totalTimeout are the reqwest client builder values (RT-001).
	connectTimeout = 4 * time.Second
	totalTimeout   = 8 * time.Second
	// maxBody is the response cap: take(65537), more than 65536 bytes is an error (RT-002).
	maxBody = 65536
)

// Paths of the service.
const (
	pathEnrollBegin    = "/v1/enrollment/begin"
	pathEnrollComplete = "/v1/enrollment/complete"
	pathRoute          = "/v1/presence/route"
	pathAccounts       = "/v1/presence/accounts"
	pathSync           = "/v1/realtime/sync"
	pathMaster         = "/v1/realtime/master"
)

// httpClient posts JSON to base+path. It mirrors the reqwest client: https only, no proxy, redirects not followed (a
// 3xx is just a non-success status), HTTP/1.1, no compression, no User-Agent, connect timeout 4 s, request timeout
// 8 s (2.2 s for the realtime paths).
type httpClient struct {
	rt       http.RoundTripper
	base     string
	total    time.Duration
	realtime time.Duration
	// diag is told the outcome of every request (nil: nobody listens).
	diag *diagnostics
}

// newProductionTransport is the transport of the shipped client (RT-001): no proxy, 4 s connect (TCP and TLS),
// HTTP/1.1 only, no gzip negotiation, system roots, TLS 1.2 minimum.
func newProductionTransport() http.RoundTripper {
	return &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: connectTimeout}).DialContext,
		TLSHandshakeTimeout: connectTimeout,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		DisableCompression:  true,
		ForceAttemptHTTP2:   false,
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		MaxIdleConnsPerHost: 1,
		IdleConnTimeout:     30 * time.Second,
	}
}

// errNilTransport is the construction error for a missing round tripper.
var errNilTransport = errors.New("realtime: nil http.RoundTripper (an http.Client without a transport would use http.DefaultTransport, which reads the proxy from the environment and could send the bearer to a proxy or the real network)")

// newHTTPClient panics on a nil round tripper (a programming error; startChecked reports it as an error first).
func newHTTPClient(rt http.RoundTripper, base string) *httpClient {
	if rt == nil {
		panic(errNilTransport.Error())
	}
	return &httpClient{rt: rt, base: base, total: totalTimeout, realtime: realtimeTimeout}
}

type header struct{ name, value string }

type reply struct {
	status int
	body   []byte
	// retryAfter is the Retry-After header of the answer ("" when absent).
	retryAfter string
}

// exchange sends one POST and reads the body when readIf(status) says so. Any transport error is ErrFailure.
func (h *httpClient) exchange(path string, headers []header, bearer domain.Option[domain.Secret], body []byte, timeout time.Duration, readIf func(int) bool) (reply, error) {
	return h.exchangeCtx(context.Background(), path, headers, bearer, body, timeout, readIf)
}

// exchangeCtx is exchange bounded by parent too (the handoff requests end when the client stops).
func (h *httpClient) exchangeCtx(parent context.Context, path string, headers []header, bearer domain.Option[domain.Secret], body []byte, timeout time.Duration, readIf func(int) bool) (reply, error) {
	url := h.base + path
	if !strings.HasPrefix(url, "https://") { // https_only(true)
		return reply{}, ErrFailure
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return reply{}, ErrFailure
	}
	req.Header["User-Agent"] = []string{""} // an empty value suppresses Go's default
	for _, hd := range headers {
		req.Header.Set(hd.name, hd.value)
	}
	if path == pathSync || path == pathMaster {
		req.Header.Set("X-Dringg-Realtime-Direct-Recovery", "1")
		req.Header.Set("X-Dringg-Realtime-Provider-Status", "1")
	}
	if path == pathSync {
		req.Header.Set("X-Dringg-Realtime-Handoff", "1") // a gateway with handoff answers handoff_revision
	}
	if b, ok := bearer.Get(); ok {
		req.Header.Set("Authorization", "Bearer "+b.Reveal())
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: h.rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		h.diag.note(path, transportCause(err))
		return reply{}, ErrFailure
	}
	defer resp.Body.Close()
	h.diag.note(path, statusCause(path, resp.StatusCode))
	out := reply{status: resp.StatusCode, retryAfter: resp.Header.Get("Retry-After")}
	if readIf == nil || !readIf(resp.StatusCode) {
		return out, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(data) > maxBody {
		if err != nil {
			h.diag.note(path, transportCause(err))
		} else {
			h.diag.note(path, "answer too large")
		}
		return reply{}, ErrFailure
	}
	out.body = data
	return out, nil
}

func isSuccess(status int) bool { return status >= 200 && status < 300 }

// validJSON is "serde_json::from_slice::<Value> succeeds": valid UTF-8 and one JSON value, nothing after it.
func validJSON(b []byte) bool { return utf8.Valid(b) && json.Valid(b) }

// post is Http::post: the bearer of a session, or none.
func (h *httpClient) post(path string, bearer domain.Option[domain.Secret], body []byte) ([]byte, error) {
	return h.postBearer(path, bearer, nil, body)
}

// postBearer is Http::post_bearer. It returns the response body, checked to be one JSON value. Status mapping (RT-003):
// transport error -> failure; non-2xx -> 401/403 authorization message, master 409 / other master message, any other
// path failure; unparsable body -> failure.
func (h *httpClient) postBearer(path string, bearer domain.Option[domain.Secret], gateway []string, body []byte) ([]byte, error) {
	headers := []header{{"Accept", "application/json"}}
	timeout := h.total
	if path == pathSync || path == pathMaster {
		headers = append(headers, header{"X-Dringg-Realtime-Lease", "3"})
		timeout = h.realtime
		if path == pathSync {
			headers = append(headers, header{"X-Dringg-Realtime-Gateway-Ready", strings.Join(gateway, ",")})
		}
	}
	r, err := h.exchange(path, headers, bearer, body, timeout, isSuccess)
	if err != nil {
		return nil, err
	}
	if !isSuccess(r.status) {
		switch {
		case r.status == 401 || r.status == 403:
			return nil, Error(MsgAuthorization)
		case path == pathMaster && r.status == 409:
			return nil, Error(MsgMasterNotReady)
		case path == pathMaster:
			return nil, Error(MsgMasterFailed)
		}
		return nil, ErrFailure
	}
	if !validJSON(r.body) {
		return nil, ErrFailure
	}
	return r.body, nil
}

// remoteRoute is the answer of /v1/presence/route.
type remoteRoute struct {
	kind    routeKind
	account providerAccount
}

type routeKind int

const (
	routeMissing routeKind = iota
	routePaused
	routeAvailable
)

// route is Http::route: POST /v1/presence/route {"account_id": id}; 404 is Missing, 409 is Paused, any other non-2xx
// is a failure, 2xx is parsed (typed mode) as the provider account. It does not go through postBearer: it sends
// reqwest's default "Accept: */*" and no realtime headers.
func (h *httpClient) route(bearer domain.Secret, id string) (remoteRoute, error) {
	body := newWriter().str("account_id", id).bytes()
	r, err := h.exchange(pathRoute, []header{{"Accept", "*/*"}}, domain.Some(bearer), body, h.total, func(s int) bool { return isSuccess(s) })
	if err != nil {
		return remoteRoute{}, err
	}
	switch {
	case r.status == 404:
		return remoteRoute{kind: routeMissing}, nil
	case r.status == 409:
		return remoteRoute{kind: routePaused}, nil
	case !isSuccess(r.status):
		return remoteRoute{}, ErrFailure
	}
	acct, err := decodeProviderAccount(r.body)
	if err != nil {
		return remoteRoute{}, ErrFailure
	}
	return remoteRoute{kind: routeAvailable, account: acct}, nil
}
