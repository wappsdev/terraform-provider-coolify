package service

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"terraform-provider-coolify/internal/api"
	"terraform-provider-coolify/internal/expand"
	"terraform-provider-coolify/internal/flatten"
	sutil "terraform-provider-coolify/internal/service/util"
)

type ServiceModel struct {
	Uuid                   types.String `tfsdk:"uuid"`
	Name                   types.String `tfsdk:"name"`
	Description            types.String `tfsdk:"description"`
	DestinationUuid        types.String `tfsdk:"destination_uuid"`
	EnvironmentName        types.String `tfsdk:"environment_name"`
	EnvironmentUuid        types.String `tfsdk:"environment_uuid"`
	ProjectUuid            types.String `tfsdk:"project_uuid"`
	ServerUuid             types.String `tfsdk:"server_uuid"`
	InstantDeploy          types.Bool   `tfsdk:"instant_deploy"`
	ConnectToDockerNetwork types.Bool   `tfsdk:"connect_to_docker_network"`
	Compose                types.String `tfsdk:"compose"`
}

func (m ServiceModel) Schema(ctx context.Context) schema.Schema {
	return schema.Schema{
		Description: "Create, read, update, and delete a Coolify service resource.",
		Attributes: map[string]schema.Attribute{
			"uuid": schema.StringAttribute{
				Computed:      true,
				Description:   "UUID of the service.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Name of the service.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Description of the service.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"destination_uuid": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "UUID of the destination if the server has multiple destinations.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"environment_name": schema.StringAttribute{
				Required:    true,
				Description: "Name of the environment.",
			},
			"environment_uuid": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "UUID of the environment. Will replace environment_name in future.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"instant_deploy": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Instant deploy the service.",
				Default:     booldefault.StaticBool(false),
			},
			"connect_to_docker_network": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Connect the service to the predefined Coolify Docker network.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"project_uuid": schema.StringAttribute{
				Required:    true,
				Description: "UUID of the project.",
			},
			"server_uuid": schema.StringAttribute{
				Required:    true,
				Description: "UUID of the server.",
			},
			"compose": schema.StringAttribute{
				Required:            true,
				Description:         "The Docker Compose raw content.",
				MarkdownDescription: "The Docker Compose raw content.",
			},
		},
	}
}

func (m ServiceModel) FromAPI(service *api.Service, state ServiceModel) ServiceModel {
	return ServiceModel{
		Uuid:                   flatten.String(service.Uuid),
		Name:                   flatten.String(service.Name),
		Description:            descriptionFromAPI(service.Description, state.Description),
		ServerUuid:             state.ServerUuid, // Values not returned by API, so use the plan value
		ProjectUuid:            state.ProjectUuid,
		EnvironmentName:        state.EnvironmentName,
		EnvironmentUuid:        knownOrNull(state.EnvironmentUuid),
		DestinationUuid:        knownOrNull(state.DestinationUuid),
		InstantDeploy:          state.InstantDeploy,
		ConnectToDockerNetwork: flatten.Bool(service.ConnectToDockerNetwork),
		Compose:                state.Compose,
	}
}

// descriptionFromAPI reads the description back. Coolify stores an empty
// description as null, so GET returns none. Where the plan or state already
// holds "", keep it: returning null fails the apply with "Provider produced
// inconsistent result after apply".
func descriptionFromAPI(apiValue *string, prior types.String) types.String {
	if apiValue == nil && !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
		return prior
	}
	return flatten.String(apiValue)
}

// knownOrNull resolves an Unknown plan value to null. Used for Optional+Computed
// attributes the Coolify API never returns (environment_uuid, destination_uuid):
// left unset in config they are Unknown at create, and Terraform rejects Unknown
// values in the post-apply state ("Provider returned invalid result object").
func knownOrNull(v types.String) types.String {
	if v.IsUnknown() {
		return types.StringNull()
	}
	return v
}

func (m ServiceModel) ToAPICreate() api.CreateServiceJSONRequestBody {
	return api.CreateServiceJSONRequestBody{
		Name:             m.Name.ValueStringPointer(),
		Description:      m.Description.ValueStringPointer(),
		DestinationUuid:  expand.StringOrNil(m.DestinationUuid),
		EnvironmentName:  m.EnvironmentName.ValueString(),
		EnvironmentUuid:  m.EnvironmentUuid.ValueString(),
		ProjectUuid:      m.ProjectUuid.ValueString(),
		ServerUuid:       m.ServerUuid.ValueString(),
		InstantDeploy:    m.InstantDeploy.ValueBoolPointer(),
		DockerComposeRaw: sutil.Base64EncodeAttr(m.Compose),
	}
}
func (m ServiceModel) ToAPIUpdate() api.UpdateServiceByUuidJSONRequestBody {
	// NOTE: environment_name, environment_uuid, project_uuid, server_uuid and
	// destination_uuid are create-only on Coolify v4 — the service update
	// endpoint rejects them with 422 "This field is not allowed" (same behavior
	// as coolify_application, see provider v1.0.1). They remain in the Tofu
	// schema for identity but are omitted from the update payload (left as nil
	// pointers).
	return api.UpdateServiceByUuidJSONRequestBody{
		Name:                   m.Name.ValueStringPointer(),
		Description:            m.Description.ValueStringPointer(),
		ConnectToDockerNetwork: m.ConnectToDockerNetwork.ValueBoolPointer(),
		InstantDeploy:          m.InstantDeploy.ValueBoolPointer(),
		DockerComposeRaw:       *sutil.Base64EncodeAttr(m.Compose),
	}
}
