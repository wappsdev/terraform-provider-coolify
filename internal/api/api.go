package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"time"

	"github.com/hashicorp/go-retryablehttp"
)

const UserAgentPrefix = "terraform-provider-coolify"

var (
	TokenRegex      = regexp.MustCompile(`^\d+\|\w+$`)
	ErrInvalidToken = errors.New("invalid token format")
)

type RetryConfig struct {
	MaxAttempts int64
	MinWait     int64
	MaxWait     int64
}

func NewAPIClient(version, server, apiToken string, retry RetryConfig, opts ...Option) (*ClientWithResponses, error) {
	if err := ValidateTokenFormat(apiToken); err != nil {
		return nil, err
	}

	var options clientOptions
	for _, opt := range opts {
		opt(&options)
	}

	retryClient := retryablehttp.NewClient()
	retryClient.RetryMax = int(retry.MaxAttempts)
	retryClient.RetryWaitMin = time.Duration(retry.MinWait) * time.Second
	retryClient.RetryWaitMax = time.Duration(retry.MaxWait) * time.Second
	retryClient.Backoff = retryablehttp.DefaultBackoff
	// Nothing may log requests: their headers carry credentials.
	retryClient.Logger = nil
	// Both clients follow redirects on their own: this one and the one StandardClient returns.
	retryClient.HTTPClient.CheckRedirect = noRedirect
	if options.transport != nil {
		retryClient.HTTPClient.Transport = options.transport
	}

	secrets := []string{apiToken}
	if options.accessClientID != "" || options.accessClientSecret != "" {
		transport, err := newAccessTransport(retryClient.HTTPClient.Transport, server,
			options.accessClientID, options.accessClientSecret)
		if err != nil {
			return nil, err
		}
		retryClient.HTTPClient.Transport = transport
		secrets = append(secrets, options.accessClientID, options.accessClientSecret)
	}

	httpClient := retryClient.StandardClient()
	httpClient.Timeout = 30 * time.Second
	httpClient.CheckRedirect = noRedirect

	return NewClientWithResponses(server,
		WithHTTPClient(&apiDoer{client: httpClient, secrets: secrets}),
		WithRequestEditorFn(func(ctx context.Context, req *http.Request) error {
			req.Header.Set("Authorization", "Bearer "+apiToken)
			req.Header.Set("User-Agent", fmt.Sprintf("%s/%s", UserAgentPrefix, version))
			req.Header.Set("Accept", "application/json")
			return nil
		}),
	)
}

func ValidateTokenFormat(token string) error {
	if !TokenRegex.MatchString(token) {
		return ErrInvalidToken
	}
	return nil
}
