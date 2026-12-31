package api

import "net/http"

// WithBaseTransport replaces the transport that puts requests on the wire, so that tests can
// trust the certificate of an httptest TLS server.
func WithBaseTransport(transport http.RoundTripper) Option {
	return func(o *clientOptions) { o.transport = transport }
}
