package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*containerDomainResource)(nil)
	_ resource.ResourceWithConfigure   = (*containerDomainResource)(nil)
	_ resource.ResourceWithImportState = (*containerDomainResource)(nil)
)

type containerDomainResource struct {
	api *client.Client
}

type containerDomainModel struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	ContainerID types.String `tfsdk:"container_id"`
	DomainID    types.String `tfsdk:"domain_id"`
	Port        types.Int64  `tfsdk:"port"`
	SSL         types.Bool   `tfsdk:"ssl"`
	ForceSSL    types.Bool   `tfsdk:"force_ssl"`
	DomainName  types.String `tfsdk:"domain_name"`
	Status      types.String `tfsdk:"status"`
}

func newContainerDomainResource() resource.Resource { return &containerDomainResource{} }

func (r *containerDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_domain"
}

func (r *containerDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Routes one of your own domains (`aqs_domain`) to a container port. The domain must be verified, and its DNS must point at AQS Cloud for traffic and certificates to work.",
		Attributes: map[string]schema.Attribute{
			"id":           idAttribute("Same as `domain_id`."),
			"project_id":   parentAttribute("Project of the container."),
			"container_id": parentAttribute("Container that serves the domain."),
			"domain_id":    parentAttribute("Domain to attach, from `aqs_domain`."),
			"port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Container port that receives the traffic.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"ssl": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Serve HTTPS. Defaults to `true`.",
			},
			"force_ssl": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Redirect HTTP to HTTPS. Defaults to `true`.",
			},
			"domain_name": computedString("Domain name."),
			"status":      computedString("Domain status, such as `verified`."),
		},
	}
}

func (r *containerDomainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *containerDomainModel) input() client.ContainerDomainInput {
	return client.ContainerDomainInput{
		DomainID: m.DomainID.ValueString(),
		Port:     strconv.FormatInt(m.Port.ValueInt64(), 10),
		SSL:      m.SSL.ValueBool(),
		ForceSSL: m.ForceSSL.ValueBool(),
	}
}

func (r *containerDomainResource) read(ctx context.Context, m *containerDomainModel) (bool, error) {
	network, err := r.api.GetContainerNetwork(ctx, m.ProjectID.ValueString(), m.ContainerID.ValueString())
	if client.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, domain := range network.CustomDomains {
		if domain.ID != m.DomainID.ValueString() {
			continue
		}
		m.ID = types.StringValue(domain.ID)
		if port, err := strconv.ParseInt(domain.Port, 10, 64); err == nil {
			m.Port = types.Int64Value(port)
		}
		m.SSL, m.ForceSSL = types.BoolValue(domain.SSL), types.BoolValue(domain.ForceSSL)
		m.DomainName = types.StringValue(domain.DomainName)
		m.Status = types.StringValue(domain.Status)
		return true, nil
	}
	return false, nil
}

func (r *containerDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan containerDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.AttachContainerDomain(ctx, plan.ProjectID.ValueString(), plan.ContainerID.ValueString(), plan.input()); err != nil {
		resp.Diagnostics.AddError("Could not attach the domain to the container", err.Error())
		return
	}
	plan.ID = plan.DomainID
	if found, err := r.read(ctx, &plan); err != nil || !found {
		resp.Diagnostics.AddError("The domain was attached but could not be read", errorOrMissing(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *containerDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state containerDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.read(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the container's domain", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *containerDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan containerDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.UpdateContainerDomain(ctx, plan.ProjectID.ValueString(), plan.ContainerID.ValueString(), plan.DomainID.ValueString(), plan.input())
	if err != nil {
		resp.Diagnostics.AddError("Could not update the container's domain", err.Error())
		return
	}
	if found, err := r.read(ctx, &plan); err != nil || !found {
		resp.Diagnostics.AddError("Could not read the container's domain after the update", errorOrMissing(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *containerDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state containerDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.RemoveContainerDomain(ctx, state.ProjectID.ValueString(), state.ContainerID.ValueString(), state.DomainID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not detach the domain from the container", err.Error())
	}
}

func (r *containerDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "container_id", "domain_id")
}
