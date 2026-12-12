package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*loadBalancerResource)(nil)
	_ resource.ResourceWithConfigure   = (*loadBalancerResource)(nil)
	_ resource.ResourceWithImportState = (*loadBalancerResource)(nil)
)

type loadBalancerResource struct {
	api *client.Client
}

type loadBalancerModel struct {
	ID                     types.String `tfsdk:"id"`
	ProjectID              types.String `tfsdk:"project_id"`
	Name                   types.String `tfsdk:"name"`
	Description            types.String `tfsdk:"description"`
	Algorithm              types.String `tfsdk:"algorithm"`
	HealthcheckPath        types.String `tfsdk:"healthcheck_path"`
	HealthcheckIntervalSec types.Int64  `tfsdk:"healthcheck_interval_sec"`
	Active                 types.Bool   `tfsdk:"active"`
	CacheEnabled           types.Bool   `tfsdk:"cache_enabled"`
	CacheDefaultTTL        types.Int64  `tfsdk:"cache_default_ttl"`
	Targets                types.Set    `tfsdk:"targets"`
}

type loadBalancerTargetModel struct {
	ContainerID types.String `tfsdk:"container_id"`
	Port        types.Int64  `tfsdk:"port"`
	Weight      types.Int64  `tfsdk:"weight"`
}

var loadBalancerTargetType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"container_id": types.StringType, "port": types.Int64Type, "weight": types.Int64Type,
}}

func newLoadBalancerResource() resource.Resource { return &loadBalancerResource{} }

func (r *loadBalancerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer"
}

func (r *loadBalancerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A load balancer that spreads HTTP traffic over containers of a project. Give it a public hostname with `aqs_load_balancer_domain`.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Load balancer ID."),
			"project_id": parentAttribute("Project the load balancer belongs to."),
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Load balancer name.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 64)},
			},
			"description": schema.StringAttribute{Optional: true, MarkdownDescription: "Free text."},
			"algorithm": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("round_robin"),
				MarkdownDescription: "How requests are spread: `round_robin` (default), `least_conn`, `ip_hash`, `random`, or the weighted forms `weighted_round_robin`, `weighted_least_conn`, `weighted_ip_hash` and `weighted_random`.",
				Validators: []validator.String{stringvalidator.OneOf("round_robin", "least_conn", "ip_hash", "weighted_round_robin",
					"weighted_least_conn", "weighted_ip_hash", "random", "weighted_random")},
			},
			"healthcheck_path": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("/"),
				MarkdownDescription: "Path requested to check that a target is healthy. Defaults to `/`.",
			},
			"healthcheck_interval_sec": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(30),
				MarkdownDescription: "Seconds between health checks. Defaults to 30.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"active": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Whether the load balancer serves traffic. Defaults to `true`.",
			},
			"cache_enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Cache responses at the edge. Defaults to `false`.",
			},
			"cache_default_ttl": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(3600),
				MarkdownDescription: "Seconds a cached response is kept when it does not say itself. Defaults to 3600.",
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
			},
			"targets": schema.SetNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Container ports that receive the traffic. A hostname can only be added once there is at least one target.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"container_id": schema.StringAttribute{Required: true, MarkdownDescription: "Container ID."},
					"port": schema.Int64Attribute{
						Required:            true,
						MarkdownDescription: "Container port.",
						Validators:          []validator.Int64{int64validator.Between(1, 65535)},
					},
					"weight": schema.Int64Attribute{
						Optional: true, Computed: true, Default: int64default.StaticInt64(1),
						MarkdownDescription: "Share of traffic for the weighted algorithms. Defaults to 1.",
						Validators:          []validator.Int64{int64validator.AtLeast(1)},
					},
				}},
			},
		},
	}
}

func (r *loadBalancerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *loadBalancerModel) settings() client.LoadBalancerSettings {
	return client.LoadBalancerSettings{
		Name:                   m.Name.ValueString(),
		Description:            m.Description.ValueString(),
		Algorithm:              m.Algorithm.ValueString(),
		HealthcheckPath:        m.HealthcheckPath.ValueString(),
		HealthcheckIntervalSec: m.HealthcheckIntervalSec.ValueInt64(),
		Active:                 m.Active.ValueBool(),
		CacheEnabled:           m.CacheEnabled.ValueBool(),
		CacheDefaultTTL:        m.CacheDefaultTTL.ValueInt64(),
	}
}

func (m *loadBalancerModel) targets(ctx context.Context, diags *diag.Diagnostics) []client.LoadBalancerTarget {
	var models []loadBalancerTargetModel
	if !m.Targets.IsNull() && !m.Targets.IsUnknown() {
		diags.Append(m.Targets.ElementsAs(ctx, &models, false)...)
	}
	out := make([]client.LoadBalancerTarget, 0, len(models))
	for _, target := range models {
		out = append(out, client.LoadBalancerTarget{
			ContainerID: target.ContainerID.ValueString(), Port: target.Port.ValueInt64(), Weight: target.Weight.ValueInt64(),
		})
	}
	return out
}

func (m *loadBalancerModel) apply(ctx context.Context, lb client.LoadBalancer, diags *diag.Diagnostics) {
	m.ID = types.StringValue(lb.ID)
	m.Name = types.StringValue(lb.Name)
	m.Description = stringOrNull(lb.Description)
	m.Algorithm = types.StringValue(lb.Algorithm)
	m.HealthcheckPath = types.StringValue(lb.HealthcheckPath)
	m.HealthcheckIntervalSec = types.Int64Value(lb.HealthcheckIntervalSec)
	m.Active = types.BoolValue(lb.Active)
	m.CacheEnabled = types.BoolValue(lb.CacheEnabled)
	m.CacheDefaultTTL = types.Int64Value(lb.CacheDefaultTTL)
	if len(lb.Targets) == 0 && m.Targets.IsNull() {
		return
	}
	models := make([]loadBalancerTargetModel, 0, len(lb.Targets))
	for _, target := range lb.Targets {
		models = append(models, loadBalancerTargetModel{
			ContainerID: types.StringValue(target.ContainerID), Port: types.Int64Value(target.Port), Weight: types.Int64Value(target.Weight),
		})
	}
	targets, d := types.SetValueFrom(ctx, loadBalancerTargetType, models)
	diags.Append(d...)
	m.Targets = targets
}

// syncTargets makes the load balancer's targets match want. New targets are
// added before old ones are removed, so a change never leaves it empty.
func (r *loadBalancerResource) syncTargets(ctx context.Context, projectID, id string, want []client.LoadBalancerTarget) error {
	lb, found, err := r.api.GetLoadBalancer(ctx, projectID, id)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("AQS Cloud does not list load balancer %s", id)
	}
	key := func(target client.LoadBalancerTarget) string {
		return fmt.Sprintf("%s:%d", target.ContainerID, target.Port)
	}
	have := map[string]client.LoadBalancerTarget{}
	for _, target := range lb.Targets {
		have[key(target)] = target
	}
	for _, target := range want {
		current, exists := have[key(target)]
		delete(have, key(target))
		switch {
		case !exists:
			err = r.api.CreateLoadBalancerTarget(ctx, projectID, id, target)
		case current.Weight != target.Weight:
			err = r.api.UpdateLoadBalancerTarget(ctx, projectID, id, current.ID, target.Weight)
		}
		if err != nil {
			return err
		}
	}
	for _, target := range have {
		if err := r.api.DeleteLoadBalancerTarget(ctx, projectID, id, target.ID); err != nil && !client.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// finish reads the load balancer back into the model.
func (r *loadBalancerResource) finish(ctx context.Context, m *loadBalancerModel, diags *diag.Diagnostics) {
	lb, found, err := r.api.GetLoadBalancer(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
	if err != nil || !found {
		diags.AddError("Could not read the load balancer", errorOrMissing(err))
		return
	}
	m.apply(ctx, lb, diags)
}

func (r *loadBalancerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan loadBalancerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	want := plan.targets(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	lb, err := r.api.CreateLoadBalancer(ctx, plan.ProjectID.ValueString(), plan.settings())
	if err != nil {
		resp.Diagnostics.AddError("Could not create load balancer", err.Error())
		return
	}
	plan.ID = types.StringValue(lb.ID)
	if err := r.syncTargets(ctx, plan.ProjectID.ValueString(), lb.ID, want); err != nil {
		// Keep the load balancer in state so the next apply can finish or remove it.
		plan.Targets = types.SetNull(loadBalancerTargetType)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		resp.Diagnostics.AddError("The load balancer was created but its targets could not be set", err.Error())
		return
	}
	r.finish(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state loadBalancerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lb, found, err := r.api.GetLoadBalancer(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not read load balancer", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	state.apply(ctx, lb, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *loadBalancerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan loadBalancerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	want := plan.targets(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := plan.ProjectID.ValueString(), plan.ID.ValueString()
	if err := r.api.UpdateLoadBalancer(ctx, projectID, id, plan.settings()); err != nil {
		resp.Diagnostics.AddError("Could not update load balancer", err.Error())
		return
	}
	if err := r.syncTargets(ctx, projectID, id, want); err != nil {
		resp.Diagnostics.AddError("Could not update the load balancer's targets", err.Error())
		return
	}
	r.finish(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state loadBalancerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.DeleteLoadBalancer(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete load balancer", err.Error())
	}
}

func (r *loadBalancerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "id")
}
