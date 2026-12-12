package provider

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*loadBalancerDomainResource)(nil)
	_ resource.ResourceWithConfigure   = (*loadBalancerDomainResource)(nil)
	_ resource.ResourceWithImportState = (*loadBalancerDomainResource)(nil)
)

type loadBalancerDomainResource struct {
	api *client.Client
}

type loadBalancerDomainModel struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	LoadBalancerID types.String `tfsdk:"load_balancer_id"`
	DomainName     types.String `tfsdk:"domain_name"`
	SSL            types.Bool   `tfsdk:"ssl"`
	ForceSSL       types.Bool   `tfsdk:"force_ssl"`
	URL            types.String `tfsdk:"url"`
	Status         types.String `tfsdk:"status"`
}

func newLoadBalancerDomainResource() resource.Resource { return &loadBalancerDomainResource{} }

func (r *loadBalancerDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer_domain"
}

func (r *loadBalancerDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A public hostname for a load balancer. The load balancer needs at least one target first. AQS Cloud keeps the last hostname of a load balancer until the load balancer itself is deleted.",
		Attributes: map[string]schema.Attribute{
			"id":               idAttribute("Hostname ID."),
			"project_id":       parentAttribute("Project of the load balancer."),
			"load_balancer_id": parentAttribute("Load balancer that answers on the hostname."),
			"domain_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Hostname. When this is not set, AQS Cloud generates a free one on its own domain from the load balancer's name. Changing it replaces the hostname.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"ssl": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Serve HTTPS. Defaults to `true`.",
			},
			"force_ssl": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Redirect HTTP to HTTPS. Defaults to `true`.",
			},
			"url":    computedString("Public URL."),
			"status": computedString("Hostname status, such as `active`."),
		},
	}
}

func (r *loadBalancerDomainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *loadBalancerDomainModel) apply(domain client.LoadBalancerDomain) {
	m.ID = types.StringValue(domain.ID)
	m.DomainName = types.StringValue(domain.DomainName)
	m.SSL, m.ForceSSL = types.BoolValue(domain.SSL), types.BoolValue(domain.ForceSSL)
	m.Status = types.StringValue(domain.Status)
	scheme := "http://"
	if domain.SSL {
		scheme = "https://"
	}
	m.URL = types.StringValue(scheme + domain.DomainName)
}

func (r *loadBalancerDomainResource) read(ctx context.Context, m *loadBalancerDomainModel) (bool, error) {
	lb, found, err := r.api.GetLoadBalancer(ctx, m.ProjectID.ValueString(), m.LoadBalancerID.ValueString())
	if err != nil || !found {
		return false, err
	}
	for _, domain := range lb.Domains {
		if domain.ID == m.ID.ValueString() {
			m.apply(domain)
			return true, nil
		}
	}
	return false, nil
}

func (r *loadBalancerDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan loadBalancerDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, lbID := plan.ProjectID.ValueString(), plan.LoadBalancerID.ValueString()
	name := plan.DomainName.ValueString()
	if name == "" {
		lb, found, err := r.api.GetLoadBalancer(ctx, projectID, lbID)
		if err != nil || !found {
			resp.Diagnostics.AddError("Could not read the load balancer", errorOrMissing(err))
			return
		}
		if name, err = r.api.GenerateLoadBalancerDomain(ctx, projectID, lb.Name); err != nil {
			resp.Diagnostics.AddError("Could not generate a hostname", err.Error())
			return
		}
	}
	domain, err := r.api.CreateLoadBalancerDomain(ctx, projectID, lbID, name, client.HTTPRouteConfig{SSL: plan.SSL.ValueBool(), ForceSSL: plan.ForceSSL.ValueBool()})
	if err != nil {
		resp.Diagnostics.AddError("Could not add the hostname to the load balancer", err.Error())
		return
	}
	plan.apply(domain)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state loadBalancerDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.read(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the load balancer's hostname", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *loadBalancerDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan loadBalancerDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.UpdateLoadBalancerDomain(ctx, plan.ProjectID.ValueString(), plan.LoadBalancerID.ValueString(), plan.ID.ValueString(),
		client.HTTPRouteConfig{SSL: plan.SSL.ValueBool(), ForceSSL: plan.ForceSSL.ValueBool()})
	if err != nil {
		resp.Diagnostics.AddError("Could not update the load balancer's hostname", err.Error())
		return
	}
	if found, err := r.read(ctx, &plan); err != nil || !found {
		resp.Diagnostics.AddError("Could not read the load balancer's hostname after the update", errorOrMissing(err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state loadBalancerDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.DeleteLoadBalancerDomain(ctx, state.ProjectID.ValueString(), state.LoadBalancerID.ValueString(), state.ID.ValueString())
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "LAST_PLATFORM_DOMAIN" {
		// AQS Cloud keeps the last hostname of a load balancer and removes
		// it with the load balancer.
		resp.Diagnostics.AddWarning("The hostname stays until the load balancer is deleted",
			"AQS Cloud does not remove the last hostname of a load balancer on its own. "+state.DomainName.ValueString()+
				" is no longer managed by Terraform and is removed together with the load balancer.")
		return
	}
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not remove the load balancer's hostname", err.Error())
	}
}

func (r *loadBalancerDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "load_balancer_id", "id")
}
