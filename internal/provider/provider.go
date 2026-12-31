package provider

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"terraform-provider-coolify/internal/api"
	"terraform-provider-coolify/internal/consts"
	"terraform-provider-coolify/internal/service"
	"terraform-provider-coolify/internal/service/private_key"
	service_ds "terraform-provider-coolify/internal/service/service"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ provider.Provider                       = &CoolifyProvider{}
	_ provider.ProviderWithFunctions          = &CoolifyProvider{}
	_ provider.ProviderWithEphemeralResources = &CoolifyProvider{}
)

// CoolifyProvider defines the provider implementation.
type CoolifyProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

type CoolifyProviderModel struct {
	Endpoint           types.String      `tfsdk:"endpoint"`
	Token              types.String      `tfsdk:"token"`
	AccessClientID     types.String      `tfsdk:"access_client_id"`
	AccessClientSecret types.String      `tfsdk:"access_client_secret"`
	Retry              *RetryConfigModel `tfsdk:"retry"`
}

type RetryConfigModel struct {
	Attempts types.Int64 `tfsdk:"attempts"`
	MinWait  types.Int64 `tfsdk:"min_wait"`
	MaxWait  types.Int64 `tfsdk:"max_wait"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CoolifyProvider{
			version: version,
		}
	}
}

func (p *CoolifyProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "coolify"
	resp.Version = p.version
}

func (p *CoolifyProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	hasEnvToken := os.Getenv(consts.ENV_KEY_TOKEN) != ""
	resp.Schema = schema.Schema{
		MarkdownDescription: "" +
			"The \"coolify\" provider facilitates interaction with resources supported by [Coolify](https://coolify.io/) v" + consts.MIN_COOLIFY_VERSION + " and later.\n\n" +
			"Before using this provider, you must configure it with your credentials, typically by setting the environment variable `" + consts.ENV_KEY_TOKEN + "`.\n\n" +
			"For instructions on obtaining an API token, refer to Coolify's [API documentation](https://coolify.io/docs/api-reference/authorization#generate).",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Coolify endpoint. If not set, checks env for `" + consts.ENV_KEY_ENDPOINT + "`. Default: `" + consts.DEFAULT_COOLIFY_ENDPOINT + "`.",
			},
			"token": schema.StringAttribute{
				Required:  !hasEnvToken,
				Optional:  hasEnvToken,
				Sensitive: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(api.TokenRegex, api.ErrInvalidToken.Error()),
				},
				Description: "Coolify token. If not set, checks env for `" + consts.ENV_KEY_TOKEN + "`.",
			},
			"access_client_id": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				Description: "Client ID of a Cloudflare Access service token, for a Coolify instance behind Cloudflare Access. " +
					"Set it together with `access_client_secret`; the endpoint must then be https. " +
					"If not set, checks env for `" + consts.ENV_KEY_ACCESS_CLIENT_ID + "`.",
			},
			"access_client_secret": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				Description: "Client secret of the Cloudflare Access service token. " +
					"If not set, checks env for `" + consts.ENV_KEY_ACCESS_CLIENT_SECRET + "`.",
			},
			"retry": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Configuration for the HTTP retry behavior",
				Attributes: map[string]schema.Attribute{
					"attempts": schema.Int64Attribute{
						Optional:    true,
						Description: fmt.Sprintf("Maximum number of retries for HTTP requests. Default: %d", consts.DEFAULT_RETRY_ATTEMPTS),
					},
					"min_wait": schema.Int64Attribute{
						Optional:    true,
						Description: fmt.Sprintf("Minimum time to wait between retries in seconds. Default: %d", consts.DEFAULT_RETRY_MIN_WAIT),
					},
					"max_wait": schema.Int64Attribute{
						Optional:    true,
						Description: fmt.Sprintf("Maximum time to wait between retries in seconds. Default: %d", consts.DEFAULT_RETRY_MAX_WAIT),
					},
				},
			},
		},
	}
}

func GetRetryConfig(config *RetryConfigModel) api.RetryConfig {
	retryConfig := api.RetryConfig{
		MaxAttempts: consts.DEFAULT_RETRY_ATTEMPTS,
		MinWait:     consts.DEFAULT_RETRY_MIN_WAIT,
		MaxWait:     consts.DEFAULT_RETRY_MAX_WAIT,
	}

	if config != nil {
		if !config.Attempts.IsNull() {
			retryConfig.MaxAttempts = config.Attempts.ValueInt64()
		}
		if !config.MinWait.IsNull() {
			retryConfig.MinWait = config.MinWait.ValueInt64()
		}
		if !config.MaxWait.IsNull() {
			retryConfig.MaxWait = config.MaxWait.ValueInt64()
		}
	}

	return retryConfig
}

// accessToken reads the Cloudflare Access service token from the configuration, or else from the
// environment. Both values are empty when there is none.
func accessToken(data CoolifyProviderModel, diags *diag.Diagnostics) (clientID, clientSecret string) {
	unknown := false
	read := func(attribute string, value types.String, envKey string) string {
		switch {
		case value.IsUnknown():
			unknown = true
			// The environment must not stand in: it may hold another token.
			diags.AddAttributeError(path.Root(attribute), "Unknown Cloudflare Access value",
				"The value of "+attribute+" is not known yet, so the provider cannot connect. Apply the resource it comes from "+
					"first, set the value directly, or remove it and set the environment variable "+envKey+".")
			return ""
		case value.IsNull():
			return os.Getenv(envKey)
		default:
			return value.ValueString()
		}
	}

	clientID = read("access_client_id", data.AccessClientID, consts.ENV_KEY_ACCESS_CLIENT_ID)
	clientSecret = read("access_client_secret", data.AccessClientSecret, consts.ENV_KEY_ACCESS_CLIENT_SECRET)

	if unknown || (clientID == "") == (clientSecret == "") {
		return clientID, clientSecret
	}

	missing, envKey := "access_client_id", consts.ENV_KEY_ACCESS_CLIENT_ID
	if clientSecret == "" {
		missing, envKey = "access_client_secret", consts.ENV_KEY_ACCESS_CLIENT_SECRET
	}
	diags.AddAttributeError(path.Root(missing), "Incomplete Cloudflare Access service token",
		"access_client_id and access_client_secret work only together, and "+missing+" is not set. "+
			"Set it, or the environment variable "+envKey+", or remove both.")

	return clientID, clientSecret
}

func (p *CoolifyProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data CoolifyProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var apiEndpoint string
	if !data.Endpoint.IsNull() {
		apiEndpoint = data.Endpoint.ValueString()
	} else if apiEndpointFromEnv, found := os.LookupEnv("COOLIFY_ENDPOINT"); found {
		apiEndpoint = apiEndpointFromEnv
	} else {
		apiEndpoint = consts.DEFAULT_COOLIFY_ENDPOINT
	}

	if apiEndpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Failed to configure client", "No API Endpoint provided")
	}

	var apiToken string
	if !data.Token.IsNull() {
		apiToken = data.Token.ValueString()
	} else {
		if apiTokenFromEnv, found := os.LookupEnv(consts.ENV_KEY_TOKEN); found {
			apiToken = apiTokenFromEnv
		}
	}

	if apiToken == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Failed to configure client", "No token provided")
	}

	accessClientID, accessClientSecret := accessToken(data, &resp.Diagnostics)

	if resp.Diagnostics.HasError() {
		return
	}

	client, err := api.NewAPIClient(p.version, apiEndpoint, apiToken, GetRetryConfig(data.Retry),
		api.WithAccessToken(accessClientID, accessClientSecret))
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to create API client",
			err.Error(),
		)
		return
	}

	versionResp, err := client.VersionWithResponse(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to connect to Coolify API",
			err.Error(),
		)
		return
	}

	if versionResp.StatusCode() != http.StatusOK {
		resp.Diagnostics.AddError(
			"Unexpected HTTP status code API client",
			fmt.Sprintf("Received %s creating API client. Details: %s", versionResp.Status(), versionResp.Body),
		)
		return
	}

	currentVersion := string(versionResp.Body)

	if !isVersionCompatible(currentVersion, consts.MIN_COOLIFY_VERSION) {
		resp.Diagnostics.AddError(
			"Unsupported API version",
			fmt.Sprintf("The Coolify API version %s is not supported. The minimum supported version is %s", currentVersion, consts.MIN_COOLIFY_VERSION),
		)
		return
	}

	tflog.Info(ctx, "Successfully connected to Coolify API", map[string]interface{}{"version": currentVersion})

	resp.ResourceData = client
	resp.DataSourceData = client
}

func (p *CoolifyProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		private_key.NewPrivateKeyResource,
		service.NewServerResource,
		service.NewProjectResource,
		service.NewApplicationResource,
		service.NewApplicationEnvsResource,
		service.NewServiceEnvsResource,
		service.NewPostgresqlDatabaseResource,
		service.NewMySQLDatabaseResource,
		service_ds.NewServiceResource,
	}
}

func (p *CoolifyProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		private_key.NewPrivateKeyDataSource,
		private_key.NewPrivateKeysDataSource,
		service.NewTeamDataSource,
		service.NewTeamsDataSource,
		service.NewServerDataSource,
		service.NewServersDataSource,
		service.NewServerResourcesDataSource,
		service.NewServerDomainsDataSource,
		service.NewProjectDataSource,
		service.NewProjectsDataSource,
		service.NewApplicationDataSource,
		service.NewApplicationsDataSource,
		service.NewServiceDataSource,
	}
}

func (p *CoolifyProvider) Functions(ctx context.Context) []func() function.Function {
	return []func() function.Function{}
}

func (p *CoolifyProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}
