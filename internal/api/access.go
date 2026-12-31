package api

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Cloudflare Access admits a machine caller by these two headers (a service token).
const (
	headerAccessClientID     = "CF-Access-Client-Id"
	headerAccessClientSecret = "CF-Access-Client-Secret"
)

// Option changes how NewAPIClient builds the client.
type Option func(*clientOptions)

type clientOptions struct {
	accessClientID     string
	accessClientSecret string
	// transport puts the requests on the wire; nil keeps the retry client's own.
	transport http.RoundTripper
}

// WithAccessToken sends a Cloudflare Access service token with every request to the endpoint,
// which must then be https. Both values empty means no token.
func WithAccessToken(clientID, clientSecret string) Option {
	return func(o *clientOptions) {
		o.accessClientID = clientID
		o.accessClientSecret = clientSecret
	}
}

// accessTransport adds the service token to requests for the endpoint's origin and to no
// others. It sits below the retry client, so every attempt passes through it.
type accessTransport struct {
	base         http.RoundTripper
	origin       string
	clientID     string
	clientSecret string
}

func newAccessTransport(base http.RoundTripper, server, clientID, clientSecret string) (*accessTransport, error) {
	if clientID == "" || clientSecret == "" {
		return nil, errors.New("a Cloudflare Access service token needs both the client ID and the client secret")
	}

	endpoint, err := url.Parse(server)
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint: %w", err)
	}
	if endpoint.Scheme != "https" {
		return nil, fmt.Errorf("a Cloudflare Access service token is only sent over https, and the endpoint is %s", endpoint.Redacted())
	}

	return &accessTransport{
		base:         base,
		origin:       originOf(endpoint),
		clientID:     clientID,
		clientSecret: clientSecret,
	}, nil
}

func (t *accessTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if originOf(req.URL) == t.origin {
		// A RoundTripper must not change the request it was given.
		req = req.Clone(req.Context())
		req.Header.Set(headerAccessClientID, t.clientID)
		req.Header.Set(headerAccessClientSecret, t.clientSecret)
	}
	return t.base.RoundTrip(req)
}

// originOf is the scheme, host and port of u. The port defaults to the one of https, the only
// scheme an endpoint with a service token can have.
func originOf(u *url.URL) string {
	return u.Scheme + "://" + strings.ToLower(u.Hostname()) + ":" + cmp.Or(u.Port(), "443")
}
