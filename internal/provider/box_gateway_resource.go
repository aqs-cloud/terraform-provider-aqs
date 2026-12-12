package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                     = (*boxGatewayResource)(nil)
	_ resource.ResourceWithConfigure        = (*boxGatewayResource)(nil)
	_ resource.ResourceWithImportState      = (*boxGatewayResource)(nil)
	_ resource.ResourceWithConfigValidators = (*boxGatewayResource)(nil)
)

type boxGatewayResource struct {
	api *client.Client
}

type boxGatewayModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	Subdomain  types.String `tfsdk:"subdomain"`
	DomainName types.String `tfsdk:"domain_name"`
	BoxID      types.String `tfsdk:"box_id"`
	Port       types.Int64  `tfsdk:"port"`
	Scheme     types.String `tfsdk:"scheme"`
	ForceHTTPS types.Bool   `tfsdk:"force_https"`
	Hostname   types.String `tfsdk:"hostname"`
	URL        types.String `tfsdk:"url"`
	Status     types.String `tfsdk:"status"`
}

func newBoxGatewayResource() resource.Resource { return &boxGatewayResource{} }

func (r *boxGatewayResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box_gateway"
}

func (r *boxGatewayResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An HTTP gateway that gives a Box port a public HTTPS address, on a subdomain AQS Cloud provides or on your own domain. The provider manages one route to one Box port; routes, caching and limits set in the dashboard are left as they are.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Gateway ID."),
			"project_id": parentAttribute("The `box` project of the gateway."),
			"name":       schema.StringAttribute{Required: true, MarkdownDescription: "Gateway name."},
			"subdomain": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "First label of a hostname on AQS Cloud's domain. Set this or `domain_name`. Changing it replaces the gateway.",
				PlanModifiers:       []planmodifier.String{replaceIfSet()},
			},
			"domain_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Your own domain name for the gateway. Set this or `subdomain`. Changing it replaces the gateway.",
				PlanModifiers:       []planmodifier.String{replaceIfSet()},
			},
			"box_id": schema.StringAttribute{Required: true, MarkdownDescription: "Box that receives the requests."},
			"port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Port on the Box.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
			},
			"scheme": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("http"),
				MarkdownDescription: "How the gateway talks to the Box: `http` (default) or `https`.",
				Validators:          []validator.String{stringvalidator.OneOf("http", "https")},
			},
			"force_https": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Redirect HTTP to HTTPS. AQS Cloud sets a default.",
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"hostname": computedString("Public hostname."),
			"url":      computedString("Public URL."),
			"status":   computedString("Gateway status, such as `active`."),
		},
	}
}

func (r *boxGatewayResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.Conflicting(path.MatchRoot("subdomain"), path.MatchRoot("domain_name")),
	}
}

func (r *boxGatewayResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *boxGatewayModel) target() client.GatewayTarget {
	return client.GatewayTarget{BoxID: m.BoxID.ValueString(), Port: m.Port.ValueInt64(), Scheme: m.Scheme.ValueString()}
}

func (m *boxGatewayModel) apply(gateway client.Gateway) {
	m.ID = types.StringValue(gateway.ID)
	m.Name = types.StringValue(gateway.Name)
	m.Status = types.StringValue(gateway.Status)
	m.URL = stringOrNull(gateway.URL)
	m.Hostname = types.StringNull()
	if len(gateway.Hosts) > 0 {
		m.Hostname = stringOrNull(gateway.Hosts[0].Hostname)
		if m.URL.IsNull() {
			m.URL = stringOrNull(gateway.Hosts[0].URL)
		}
	}
	if len(gateway.Routes) > 0 {
		if target, ok := client.GatewayTargetOf(gateway.Routes[0]); ok {
			m.BoxID = types.StringValue(target.BoxID)
			m.Port = types.Int64Value(target.Port)
			m.Scheme = types.StringValue("http")
			if target.Scheme != "" {
				m.Scheme = types.StringValue(target.Scheme)
			}
		}
	}
	force, _ := gateway.Settings["forceHttps"].(bool)
	m.ForceHTTPS = types.BoolValue(force)
}

// degradedGrace is how long a gateway may stay "degraded" (no Box to send
// requests to) before the provider accepts that state.
const degradedGrace = 2 * time.Minute

// settle waits until the gateway has applied its last change and returns it.
//
// AQS Cloud only sends requests to a Box whose network interface it has seen
// attached, and it only looks when asked. A gateway made right after its Box
// therefore starts "degraded" and stays so; settle refreshes the interface
// and applies the gateway again until it is active. A gateway that stays
// degraded, for instance because its Box is stopped, is returned as it is.
func (r *boxGatewayResource) settle(ctx context.Context, projectID, id, boxID string) (client.Gateway, error) {
	var gateway client.Gateway
	graceEnds := time.Now().Add(degradedGrace)
	err := waitUntil(ctx, shortWait, "gateway "+id+" to become active", func() (bool, error) {
		var err error
		if gateway, err = r.api.GetGateway(ctx, projectID, id); err != nil {
			return false, err
		}
		switch gateway.Status {
		case "active":
			return true, nil
		case "error":
			return false, fmt.Errorf("the gateway reported an error: %s", gateway.LastError)
		case "degraded":
			if time.Now().After(graceEnds) {
				return true, nil
			}
			_, _ = r.api.ListBoxNICs(ctx, projectID, boxID)
			if synced, err := r.api.SyncGateway(ctx, projectID, id); err == nil && synced.Status == "active" {
				gateway = synced
				return true, nil
			}
		}
		return false, nil
	})
	return gateway, err
}

// degradedWarning tells the user about a gateway that has no Box to serve it.
func degradedWarning(gateway client.Gateway, diags *diag.Diagnostics) {
	if gateway.Status == "degraded" {
		diags.AddWarning("The Box gateway is degraded", "AQS Cloud reports: "+gateway.LastError+
			". The gateway answers once its Box is running; run terraform apply again to refresh its status.")
	}
}

// change sends the model's name, target and HTTPS setting to an existing gateway.
func (r *boxGatewayResource) change(ctx context.Context, m *boxGatewayModel) error {
	projectID, id := m.ProjectID.ValueString(), m.ID.ValueString()
	_, _ = r.api.ListBoxNICs(ctx, projectID, m.BoxID.ValueString())
	gateway, err := r.api.GetGateway(ctx, projectID, id)
	if err != nil {
		return err
	}
	if len(gateway.Routes) == 0 {
		return fmt.Errorf("gateway %s has no route to update", id)
	}
	target := map[string]any{"boxId": m.BoxID.ValueString(), "port": m.Port.ValueInt64()}
	if m.Scheme.ValueString() != "http" {
		target["scheme"] = m.Scheme.ValueString()
	}
	gateway.Routes[0]["targets"] = []any{target}
	var settings map[string]any
	if !m.ForceHTTPS.IsNull() && !m.ForceHTTPS.IsUnknown() {
		settings = gateway.Settings
		if settings == nil {
			settings = map[string]any{}
		}
		settings["forceHttps"] = m.ForceHTTPS.ValueBool()
	}
	_, err = r.api.UpdateGateway(ctx, projectID, id, gateway.Revision, m.Name.ValueString(), gateway.Routes, settings)
	return err
}

func (r *boxGatewayResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boxGatewayModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := plan.ProjectID.ValueString()
	// See settle: let AQS Cloud see the Box's interface before it places the gateway.
	_, _ = r.api.ListBoxNICs(ctx, projectID, plan.BoxID.ValueString())
	created, err := r.api.CreateGateway(ctx, projectID, client.CreateGatewayInput{
		Name: plan.Name.ValueString(), Subdomain: plan.Subdomain.ValueString(), DomainName: plan.DomainName.ValueString(), Target: plan.target(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Could not create Box gateway", err.Error())
		return
	}
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)

	wantForce := plan.ForceHTTPS
	gateway, err := r.settle(ctx, projectID, created.ID, plan.BoxID.ValueString())
	if err == nil && !wantForce.IsNull() && !wantForce.IsUnknown() {
		if current, _ := gateway.Settings["forceHttps"].(bool); current != wantForce.ValueBool() {
			if err = r.change(ctx, &plan); err == nil {
				gateway, err = r.settle(ctx, projectID, created.ID, plan.BoxID.ValueString())
			}
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("The Box gateway was created but did not become active", err.Error())
		return
	}
	plan.apply(gateway)
	degradedWarning(gateway, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxGatewayResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boxGatewayModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	gateway, err := r.api.GetGateway(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && gateway.Status == "deleting") {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read Box gateway", err.Error())
		return
	}
	state.apply(gateway)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *boxGatewayResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boxGatewayModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.change(ctx, &plan)
	var gateway client.Gateway
	if err == nil {
		gateway, err = r.settle(ctx, plan.ProjectID.ValueString(), plan.ID.ValueString(), plan.BoxID.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not update Box gateway", err.Error())
		return
	}
	plan.apply(gateway)
	degradedWarning(gateway, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxGatewayResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boxGatewayModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	if err := r.api.DeleteGateway(ctx, projectID, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete Box gateway", err.Error())
		return
	}
	err := waitUntil(ctx, shortWait, "gateway "+id+" to be deleted", func() (bool, error) {
		_, err := r.api.GetGateway(ctx, projectID, id)
		if client.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		resp.Diagnostics.AddError("Box gateway deletion did not finish", err.Error())
	}
}

func (r *boxGatewayResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "id")
}
