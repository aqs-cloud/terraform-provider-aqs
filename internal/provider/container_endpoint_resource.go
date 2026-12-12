package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*containerEndpointResource)(nil)
	_ resource.ResourceWithConfigure   = (*containerEndpointResource)(nil)
	_ resource.ResourceWithImportState = (*containerEndpointResource)(nil)
)

type containerEndpointResource struct {
	api *client.Client
}

type containerEndpointModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	ContainerID types.String `tfsdk:"container_id"`
	Port        types.Int64  `tfsdk:"port"`
	Protocol    types.String `tfsdk:"protocol"`
	Subdomain   types.String `tfsdk:"subdomain"`
	SSL         types.Bool   `tfsdk:"ssl"`
	ForceSSL    types.Bool   `tfsdk:"force_ssl"`
	Hostname    types.String `tfsdk:"hostname"`
	URL         types.String `tfsdk:"url"`
	PublicPort  types.Int64  `tfsdk:"public_port"`
}

func newContainerEndpointResource() resource.Resource { return &containerEndpointResource{} }

func (r *containerEndpointResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_endpoint"
}

func (r *containerEndpointResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A public address for a container port, on a hostname AQS Cloud provides. Without one, a container is only reachable inside its project. To use your own domain, see `aqs_container_domain`.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("Endpoint ID."),
			"project_id":   parentAttribute("Project of the container."),
			"container_id": parentAttribute("Container to publish."),
			"port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Container port that receives the traffic.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"protocol": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("http"),
				MarkdownDescription: "`http` (default), `tcp` or `udp`. Changing it replaces the endpoint.",
				Validators:          []validator.String{stringvalidator.OneOf("http", "tcp", "udp")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"subdomain": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "First label of the hostname. AQS Cloud picks one from the container name when this is not set. Changing it replaces the endpoint.",
				PlanModifiers:       []planmodifier.String{replaceIfSet()},
			},
			"ssl": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Serve HTTPS. Defaults to `true` for `http` endpoints.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"force_ssl": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Redirect HTTP to HTTPS. Defaults to the value of `ssl`.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"hostname":    computedString("Public hostname."),
			"url":         computedString("Public URL, such as `https://app.example.net` or `tcp://host:40002`."),
			"public_port": schema.Int64Attribute{Computed: true, MarkdownDescription: "Public port of a `tcp` or `udp` endpoint."},
		},
	}
}

func (r *containerEndpointResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// httpConfig is the TLS setting to send, or nil for an endpoint that is not HTTP.
func (m *containerEndpointModel) httpConfig() *client.HTTPRouteConfig {
	if m.Protocol.ValueString() != "http" {
		return nil
	}
	ssl := m.SSL.IsUnknown() || m.SSL.IsNull() || m.SSL.ValueBool()
	force := ssl
	if !m.ForceSSL.IsUnknown() && !m.ForceSSL.IsNull() {
		force = m.ForceSSL.ValueBool()
	}
	return &client.HTTPRouteConfig{SSL: ssl, ForceSSL: force}
}

// read fills the model from the API and reports whether the endpoint exists.
func (r *containerEndpointResource) read(ctx context.Context, m *containerEndpointModel) (bool, error) {
	network, err := r.api.GetContainerNetwork(ctx, m.ProjectID.ValueString(), m.ContainerID.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, endpoint := range network.PublicEndpoints {
		if endpoint.ID != m.ID.ValueString() {
			continue
		}
		m.Port = types.Int64Value(endpoint.Port)
		m.Protocol = types.StringValue(endpoint.Protocol)
		m.Hostname = stringOrNull(endpoint.Hostname)
		m.URL = stringOrNull(endpoint.TunnelURL)
		m.PublicPort = types.Int64PointerValue(endpoint.PublicPort)
		if endpoint.Protocol != "http" && endpoint.PublicPort != nil {
			m.URL = types.StringValue(fmt.Sprintf("%s://%s:%d", endpoint.Protocol, endpoint.Hostname, *endpoint.PublicPort))
		}
		m.SSL, m.ForceSSL = types.BoolValue(false), types.BoolValue(false)
		if endpoint.HTTPConfig != nil {
			m.SSL, m.ForceSSL = types.BoolValue(endpoint.HTTPConfig.SSL), types.BoolValue(endpoint.HTTPConfig.ForceSSL)
		}
		return true, nil
	}
	return false, nil
}

func (r *containerEndpointResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan containerEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.api.CreateContainerEndpoint(ctx, plan.ProjectID.ValueString(), plan.ContainerID.ValueString(), client.ContainerEndpointInput{
		Port:       plan.Port.ValueInt64(),
		Protocol:   plan.Protocol.ValueString(),
		Subdomain:  plan.Subdomain.ValueString(),
		HTTPConfig: plan.httpConfig(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Could not create container endpoint", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	found, err := r.read(ctx, &plan)
	if err == nil && !found {
		resp.Diagnostics.AddError("Container endpoint was created but could not be read", "AQS Cloud does not list endpoint "+id+".")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Container endpoint was created but could not be read", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *containerEndpointResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state containerEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.read(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Could not read container endpoint", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *containerEndpointResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan containerEndpointModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.UpdateContainerEndpoint(ctx, plan.ProjectID.ValueString(), plan.ContainerID.ValueString(), plan.ID.ValueString(), plan.Port.ValueInt64(), plan.httpConfig())
	if err != nil {
		resp.Diagnostics.AddError("Could not update container endpoint", err.Error())
		return
	}
	if found, err := r.read(ctx, &plan); err != nil || !found {
		resp.Diagnostics.AddError("Could not read container endpoint after the update", errorOrMissing(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *containerEndpointResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state containerEndpointModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.RemoveContainerEndpoint(ctx, state.ProjectID.ValueString(), state.ContainerID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not remove container endpoint", err.Error())
	}
}

func (r *containerEndpointResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "container_id", "id")
}
