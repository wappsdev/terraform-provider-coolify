package api

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"net/http"
)

// noRedirect makes an http.Client hand a redirect back instead of following it. The API does
// not redirect, and Go would carry custom headers to whatever host a redirect names.
func noRedirect(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}

// apiDoer sends the generated client's requests. It turns answers that cannot come from the
// Coolify API into errors, and keeps the credentials out of error bodies, which the resources
// print in their diagnostics.
type apiDoer struct {
	client  *http.Client
	secrets []string
}

func (d *apiDoer) Do(req *http.Request) (*http.Response, error) {
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		_ = resp.Body.Close()
		return nil, redirectError(req, resp)
	}

	success := resp.StatusCode < 300
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	isHTML := mediaType == "text/html"
	if success && !isHTML {
		return resp, nil
	}

	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("%s %s: failed to read the response: %w", req.Method, req.URL.Redacted(), err)
	}

	// Coolify sends bare values such as its version as text/html too; a page starts with a tag.
	if isHTML && bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		return nil, htmlPageError(req, resp)
	}

	if !success {
		for _, secret := range d.secrets {
			body = bytes.ReplaceAll(body, []byte(secret), []byte("***"))
		}
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))

	return resp, nil
}

func redirectError(req *http.Request, resp *http.Response) error {
	target := "an unnamed location"
	if location, err := resp.Location(); err == nil {
		// A login redirect carries its state in the query.
		location.User, location.RawQuery, location.Fragment = nil, "", ""
		target = location.String()
	}

	return fmt.Errorf("%s %s: received a redirect (%s) to %s, and the provider does not follow redirects. "+
		"Set endpoint to the final URL of the API. If this is the login page of an access proxy such as "+
		"Cloudflare Access, set access_client_id and access_client_secret to a service token that it admits",
		req.Method, req.URL.Redacted(), resp.Status, target)
}

func htmlPageError(req *http.Request, resp *http.Response) error {
	return fmt.Errorf("%s %s: received %s with an HTML page instead of an answer from the Coolify API. "+
		"An access proxy such as Cloudflare Access shows such a page when it does not admit a request: check "+
		"access_client_id, access_client_secret and the proxy's policy for that service token. Without such a "+
		"proxy, check that endpoint is the URL of the API (it ends in /api/v1)",
		req.Method, req.URL.Redacted(), resp.Status)
}
