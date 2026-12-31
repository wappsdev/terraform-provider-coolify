package api_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-provider-coolify/internal/api"
)

const (
	mockAccessID     = "0123456789abcdef.access"
	mockAccessSecret = "s3cr3t-access-value"
	loginPage        = "<!DOCTYPE html>\n<html><head><title>Sign in - Cloudflare Access</title></head></html>"
)

var noRetry = api.RetryConfig{}

// recorder is an HTTP handler that keeps the headers of every request it gets.
type recorder struct {
	mu      sync.Mutex
	headers []http.Header
	handle  func(n int, w http.ResponseWriter, r *http.Request)
}

func (rec *recorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec.mu.Lock()
	rec.headers = append(rec.headers, r.Header.Clone())
	n := len(rec.headers)
	rec.mu.Unlock()

	if rec.handle != nil {
		rec.handle(n, w, r)
		return
	}
	versionHandler(w)
}

func (rec *recorder) requests() []http.Header {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	return append([]http.Header(nil), rec.headers...)
}

// versionHandler answers like Coolify does: a bare string sent as text/html.
func versionHandler(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=UTF-8")
	_, _ = w.Write([]byte("4.0.0-beta.999"))
}

func newTLSServer(t *testing.T, rec *recorder) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(rec)
	t.Cleanup(server.Close)
	return server
}

func newAccessClient(t *testing.T, server *httptest.Server, retry api.RetryConfig) *api.ClientWithResponses {
	t.Helper()
	client, err := api.NewAPIClient("test", server.URL, MOCK_TOKEN, retry,
		api.WithAccessToken(mockAccessID, mockAccessSecret),
		api.WithBaseTransport(server.Client().Transport),
	)
	require.NoError(t, err)
	return client
}

func assertNoSecrets(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{MOCK_TOKEN, mockAccessID, mockAccessSecret} {
		assert.NotContains(t, text, secret)
	}
}

func TestAccessTokenIsSentToTheEndpoint(t *testing.T) {
	rec := &recorder{}
	client := newAccessClient(t, newTLSServer(t, rec), noRetry)

	resp, err := client.VersionWithResponse(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "4.0.0-beta.999", string(resp.Body))

	require.Len(t, rec.requests(), 1)
	got := rec.requests()[0]
	assert.Equal(t, mockAccessID, got.Get("CF-Access-Client-Id"))
	assert.Equal(t, mockAccessSecret, got.Get("CF-Access-Client-Secret"))
	assert.Equal(t, "Bearer "+MOCK_TOKEN, got.Get("Authorization"))
}

func TestNoAccessHeadersWithoutAccessToken(t *testing.T) {
	rec := &recorder{}
	server := newTLSServer(t, rec)
	client, err := api.NewAPIClient("test", server.URL, MOCK_TOKEN, noRetry,
		api.WithBaseTransport(server.Client().Transport))
	require.NoError(t, err)

	_, err = client.VersionWithResponse(context.Background())
	require.NoError(t, err)

	require.Len(t, rec.requests(), 1)
	assert.Empty(t, rec.requests()[0].Values("CF-Access-Client-Id"))
	assert.Empty(t, rec.requests()[0].Values("CF-Access-Client-Secret"))
}

func TestRetriesCarryAccessHeaders(t *testing.T) {
	rec := &recorder{handle: func(n int, w http.ResponseWriter, _ *http.Request) {
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		versionHandler(w)
	}}
	client := newAccessClient(t, newTLSServer(t, rec), api.RetryConfig{MaxAttempts: 1})

	resp, err := client.VersionWithResponse(context.Background())
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode())

	require.Len(t, rec.requests(), 2)
	for _, got := range rec.requests() {
		assert.Equal(t, mockAccessID, got.Get("CF-Access-Client-Id"))
		assert.Equal(t, mockAccessSecret, got.Get("CF-Access-Client-Secret"))
	}
}

func TestAccessHeadersStayOnTheEndpointOrigin(t *testing.T) {
	endpoint := &recorder{}
	other := &recorder{}
	otherServer := newTLSServer(t, other)
	client := newAccessClient(t, newTLSServer(t, endpoint), noRetry)

	// Same scheme and host, another port: another origin.
	_, err := client.VersionWithResponse(context.Background(), func(_ context.Context, req *http.Request) error {
		req.URL.Host = strings.TrimPrefix(otherServer.URL, "https://")
		req.Host = ""
		return nil
	})
	require.NoError(t, err)

	require.Len(t, other.requests(), 1)
	assert.Empty(t, other.requests()[0].Values("CF-Access-Client-Id"))
	assert.Empty(t, other.requests()[0].Values("CF-Access-Client-Secret"))
}

func TestAccessTokenNeedsHTTPS(t *testing.T) {
	_, err := api.NewAPIClient("test", "http://coolify.example.com/api/v1", MOCK_TOKEN, noRetry,
		api.WithAccessToken(mockAccessID, mockAccessSecret))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "https")
	assert.Contains(t, err.Error(), "Cloudflare Access")
	assertNoSecrets(t, err.Error())
}

func TestAccessTokenNeedsBothValues(t *testing.T) {
	for name, pair := range map[string][2]string{
		"client ID only":     {mockAccessID, ""},
		"client secret only": {"", mockAccessSecret},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := api.NewAPIClient("test", "https://coolify.example.com/api/v1", MOCK_TOKEN, noRetry,
				api.WithAccessToken(pair[0], pair[1]))

			require.Error(t, err)
			assert.Contains(t, err.Error(), "both")
			assertNoSecrets(t, err.Error())
		})
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	for _, status := range []int{
		http.StatusMovedPermanently,
		http.StatusFound,
		http.StatusSeeOther,
		http.StatusTemporaryRedirect,
		http.StatusPermanentRedirect,
	} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			target := &recorder{}
			targetServer := newTLSServer(t, target)
			endpoint := &recorder{handle: func(_ int, w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", targetServer.URL+"/cdn-cgi/access/login/host?meta=login-state")
				w.WriteHeader(status)
			}}
			client := newAccessClient(t, newTLSServer(t, endpoint), noRetry)

			_, err := client.VersionWithResponse(context.Background())

			require.Error(t, err)
			assert.Contains(t, err.Error(), "redirect")
			assert.Contains(t, err.Error(), "Cloudflare Access")
			assert.Contains(t, err.Error(), targetServer.URL+"/cdn-cgi/access/login/host")
			assert.NotContains(t, err.Error(), "login-state")
			assertNoSecrets(t, err.Error())
			assert.Empty(t, target.requests())
		})
	}
}

func TestRedirectWithoutAccessTokenNamesAccess(t *testing.T) {
	rec := &recorder{handle: func(_ int, w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "https://team.example.com/cdn-cgi/access/login/host")
		w.WriteHeader(http.StatusFound)
	}}
	server := httptest.NewServer(rec)
	defer server.Close()
	client, err := api.NewAPIClient("test", server.URL, MOCK_TOKEN, noRetry)
	require.NoError(t, err)

	_, err = client.VersionWithResponse(context.Background())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cloudflare Access")
	assert.Contains(t, err.Error(), "access_client_id")
}

func TestHTMLPageInsteadOfAPIAnswer(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			rec := &recorder{handle: func(_ int, w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=UTF-8")
				w.WriteHeader(status)
				_, _ = w.Write([]byte("\n  " + loginPage))
			}}
			client := newAccessClient(t, newTLSServer(t, rec), noRetry)

			_, err := client.VersionWithResponse(context.Background())

			require.Error(t, err)
			assert.Contains(t, err.Error(), "HTML page")
			assert.Contains(t, err.Error(), "Cloudflare Access")
			assert.NotContains(t, err.Error(), "<html>")
			assertNoSecrets(t, err.Error())
		})
	}
}

func TestErrorBodiesDoNotCarryCredentials(t *testing.T) {
	rec := &recorder{handle: func(_ int, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		// A server or proxy that echoes the request headers in its error answer.
		_, _ = io.WriteString(w, `{"message":"rejected","authorization":"`+r.Header.Get("Authorization")+
			`","id":"`+r.Header.Get("CF-Access-Client-Id")+
			`","secret":"`+r.Header.Get("CF-Access-Client-Secret")+`"}`)
	}}
	client := newAccessClient(t, newTLSServer(t, rec), noRetry)

	resp, err := client.VersionWithResponse(context.Background())

	require.NoError(t, err)
	assert.Equal(t, http.StatusUnprocessableEntity, resp.StatusCode())
	assert.Contains(t, string(resp.Body), "rejected")
	assertNoSecrets(t, string(resp.Body))
}

func TestMalformedAccessSecretIsNotInTheError(t *testing.T) {
	rec := &recorder{}
	server := newTLSServer(t, rec)
	client, err := api.NewAPIClient("test", server.URL, MOCK_TOKEN, noRetry,
		api.WithAccessToken(mockAccessID, mockAccessSecret+"\n"),
		api.WithBaseTransport(server.Client().Transport))
	require.NoError(t, err)

	_, err = client.VersionWithResponse(context.Background())

	require.Error(t, err)
	assertNoSecrets(t, err.Error())
}
