package provider_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-provider-coolify/internal/consts"
	"terraform-provider-coolify/internal/provider"
)

const (
	testAccessID     = "0123456789abcdef.access"
	testAccessSecret = "s3cr3t-access-value"
)

// configureProvider runs ConfigureProvider with the given string attributes; every other
// attribute of the provider schema is null.
func configureProvider(t *testing.T, config map[string]interface{}) []*tfprotov6.Diagnostic {
	t.Helper()

	server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	require.NoError(t, err)

	value, err := providerConfigDynamicValue(server, config)
	require.NoError(t, err)

	resp, err := server.ConfigureProvider(context.Background(), &tfprotov6.ConfigureProviderRequest{
		Config: &value,
	})
	require.NoError(t, err)

	return resp.Diagnostics
}

// plainHTTPEndpoint sets up an endpoint and token in the environment, and counts the requests
// that reach the endpoint.
func plainHTTPEndpoint(t *testing.T) *atomic.Int32 {
	t.Helper()

	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("4.0.0-beta.999"))
	}))
	t.Cleanup(server.Close)

	t.Setenv(consts.ENV_KEY_ENDPOINT, server.URL)
	t.Setenv(consts.ENV_KEY_TOKEN, "1|validToken")
	t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_ID, "")
	t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_SECRET, "")

	return &requests
}

func assertDiagnostic(t *testing.T, diags []*tfprotov6.Diagnostic, attribute, summary string) {
	t.Helper()

	require.Len(t, diags, 1)
	assert.Equal(t, summary, diags[0].Summary)
	assert.True(t, tftypes.NewAttributePath().WithAttributeName(attribute).Equal(diags[0].Attribute),
		"diagnostic is on %s, want %s", diags[0].Attribute, attribute)
	assert.NotContains(t, diags[0].Detail, testAccessID)
	assert.NotContains(t, diags[0].Detail, testAccessSecret)
}

func assertHTTPSRequired(t *testing.T, diags []*tfprotov6.Diagnostic) {
	t.Helper()

	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Detail, "only sent over https")
	assert.NotContains(t, diags[0].Detail, testAccessID)
	assert.NotContains(t, diags[0].Detail, testAccessSecret)
}

func TestProviderSchemaAccessAttributes(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	require.NoError(t, err)

	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	require.NoError(t, err)

	found := map[string]bool{}
	for _, attribute := range resp.Provider.Block.Attributes {
		if attribute.Name == "access_client_id" || attribute.Name == "access_client_secret" {
			found[attribute.Name] = true
			assert.True(t, attribute.Optional, attribute.Name)
			assert.True(t, attribute.Sensitive, attribute.Name)
		}
	}
	assert.Len(t, found, 2)
}

func TestProviderAccessClientIDWithoutSecret(t *testing.T) {
	requests := plainHTTPEndpoint(t)

	diags := configureProvider(t, map[string]interface{}{"access_client_id": testAccessID})

	assertDiagnostic(t, diags, "access_client_secret", "Incomplete Cloudflare Access service token")
	assert.Zero(t, requests.Load())
}

func TestProviderAccessClientSecretWithoutID(t *testing.T) {
	requests := plainHTTPEndpoint(t)
	t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_SECRET, testAccessSecret)

	diags := configureProvider(t, nil)

	assertDiagnostic(t, diags, "access_client_id", "Incomplete Cloudflare Access service token")
	assert.Zero(t, requests.Load())
}

func TestProviderAccessTokenFromEnvironment(t *testing.T) {
	requests := plainHTTPEndpoint(t)
	t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_ID, testAccessID)
	t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_SECRET, testAccessSecret)

	assertHTTPSRequired(t, configureProvider(t, nil))
	assert.Zero(t, requests.Load())
}

func TestProviderAccessTokenFromConfigAndEnvironment(t *testing.T) {
	requests := plainHTTPEndpoint(t)
	t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_SECRET, testAccessSecret)

	assertHTTPSRequired(t, configureProvider(t, map[string]interface{}{"access_client_id": testAccessID}))
	assert.Zero(t, requests.Load())
}

func TestProviderUnknownAccessValue(t *testing.T) {
	for _, attribute := range []string{"access_client_id", "access_client_secret"} {
		t.Run(attribute, func(t *testing.T) {
			requests := plainHTTPEndpoint(t)
			// The environment must not stand in for a value that is not known yet.
			t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_ID, testAccessID)
			t.Setenv(consts.ENV_KEY_ACCESS_CLIENT_SECRET, testAccessSecret)

			diags := configureProvider(t, map[string]interface{}{attribute: tftypes.UnknownValue})

			assertDiagnostic(t, diags, attribute, "Unknown Cloudflare Access value")
			assert.Zero(t, requests.Load())
		})
	}
}
