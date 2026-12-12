package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*domainResource)(nil)
	_ resource.ResourceWithConfigure   = (*domainResource)(nil)
	_ resource.ResourceWithImportState = (*domainResource)(nil)
)

type domainResource struct {
	api *client.Client
}

type domainModel struct {
	ID                types.String `tfsdk:"id"`
	DomainName        types.String `tfsdk:"domain_name"`
	Status            types.String `tfsdk:"status"`
	VerificationHost  types.String `tfsdk:"verification_host"`
	VerificationToken types.String `tfsdk:"verification_token"`
	CNAMETarget       types.String `tfsdk:"cname_target"`
}

func newDomainResource() resource.Resource { return &domainResource{} }

func (r *domainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (r *domainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A custom domain registered on your AQS Cloud account. " +
			"To prove you own it, create a DNS TXT record named `verification_host` with the value `verification_token`; AQS Cloud then marks the domain verified.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Domain ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"domain_name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Domain name, such as `app.example.com`. Changing it replaces the domain.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Verification status, such as `pending` or `verified`.",
			},
			"verification_host": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Name of the DNS TXT record that proves ownership.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"verification_token": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Value of the DNS TXT record that proves ownership.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"cname_target": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Host to point the domain's CNAME record at, when AQS Cloud reports one.",
			},
		},
	}
}

func (r *domainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// find returns the domain with the given id; the API has no single-domain read.
func (r *domainResource) find(ctx context.Context, id string) (client.Domain, bool, error) {
	domains, err := r.api.ListDomains(ctx)
	if err != nil {
		return client.Domain{}, false, err
	}
	for _, domain := range domains {
		if domain.ID == id {
			return domain, true, nil
		}
	}
	return client.Domain{}, false, nil
}

func (m *domainModel) apply(domain client.Domain) {
	m.ID = types.StringValue(domain.ID)
	m.DomainName = types.StringValue(domain.DomainName)
	m.Status = types.StringValue(domain.Status)
	m.VerificationHost = types.StringValue(domain.VerificationFQDN)
	m.VerificationToken = types.StringValue(domain.VerificationToken)
	m.CNAMETarget = stringOrNull(domain.CNAMETarget)
}

func (r *domainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.api.CreateDomain(ctx, plan.DomainName.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not create domain", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)

	domain, found, err := r.find(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Domain was created but could not be read", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Domain was created but could not be read", "AQS Cloud does not list domain "+id+".")
		return
	}
	plan.apply(domain)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	domain, found, err := r.find(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not read domain", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.apply(domain)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called: the only configurable attribute replaces the domain.
func (r *domainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan domainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *domainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state domainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.RemoveDomain(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not remove domain", err.Error())
	}
}

func (r *domainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
