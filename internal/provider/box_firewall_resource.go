package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*boxFirewallResource)(nil)
	_ resource.ResourceWithConfigure   = (*boxFirewallResource)(nil)
	_ resource.ResourceWithImportState = (*boxFirewallResource)(nil)
)

type boxFirewallResource struct {
	api *client.Client
}

type boxFirewallModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	BoxID        types.String `tfsdk:"box_id"`
	Enabled      types.Bool   `tfsdk:"enabled"`
	InboundMode  types.String `tfsdk:"inbound_mode"`
	OutboundMode types.String `tfsdk:"outbound_mode"`
	Rules        types.List   `tfsdk:"rules"`
}

type firewallRuleModel struct {
	Direction   types.String `tfsdk:"direction"`
	Protocol    types.String `tfsdk:"protocol"`
	RemoteCIDRs types.Set    `tfsdk:"remote_cidrs"`
	PortStart   types.Int64  `tfsdk:"port_start"`
	PortEnd     types.Int64  `tfsdk:"port_end"`
	ICMPType    types.Int64  `tfsdk:"icmp_type"`
	ICMPCode    types.Int64  `tfsdk:"icmp_code"`
	Description types.String `tfsdk:"description"`
	Enabled     types.Bool   `tfsdk:"enabled"`
}

var firewallRuleType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"direction": types.StringType, "protocol": types.StringType,
	"remote_cidrs": types.SetType{ElemType: types.StringType},
	"port_start":   types.Int64Type, "port_end": types.Int64Type,
	"icmp_type": types.Int64Type, "icmp_code": types.Int64Type,
	"description": types.StringType, "enabled": types.BoolType,
}}

func newBoxFirewallResource() resource.Resource { return &boxFirewallResource{} }

func (r *boxFirewallResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box_firewall"
}

func (r *boxFirewallResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	port := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, MarkdownDescription: description, Validators: []validator.Int64{int64validator.Between(1, 65535)}}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The firewall of a Box. The resource owns the whole policy: rules not listed here are removed. With `inbound_mode = \"allowlist\"`, remember a rule for SSH (TCP 22) if you connect to the Box.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Same as `box_id`."),
			"project_id": parentAttribute("The `box` project of the Box."),
			"box_id":     parentAttribute("Box the firewall protects."),
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Whether the firewall is enforced. Defaults to `true`.",
			},
			"inbound_mode": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("allowlist"),
				MarkdownDescription: "`allowlist` (default) lets in only what the inbound rules allow; `allow_all` lets in everything.",
				Validators:          []validator.String{stringvalidator.OneOf("allowlist", "allow_all")},
			},
			"outbound_mode": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("allow_all"),
				MarkdownDescription: "`allow_all` (default) lets everything out; `allowlist` lets out only what the outbound rules allow.",
				Validators:          []validator.String{stringvalidator.OneOf("allowlist", "allow_all")},
			},
			"rules": schema.ListNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Rules that allow traffic.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"direction": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "`inbound` or `outbound`.",
						Validators:          []validator.String{stringvalidator.OneOf("inbound", "outbound")},
					},
					"protocol": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "`tcp`, `udp`, `icmp` or `any`.",
						Validators:          []validator.String{stringvalidator.OneOf("tcp", "udp", "icmp", "any")},
					},
					"remote_cidrs": schema.SetAttribute{
						Required:            true,
						ElementType:         types.StringType,
						MarkdownDescription: "Addresses the rule applies to, such as `0.0.0.0/0`.",
					},
					"port_start":  port("First port, for `tcp` and `udp`."),
					"port_end":    port("Last port, for `tcp` and `udp`. Set it to `port_start` for a single port."),
					"icmp_type":   schema.Int64Attribute{Optional: true, MarkdownDescription: "ICMP type, for `icmp`."},
					"icmp_code":   schema.Int64Attribute{Optional: true, MarkdownDescription: "ICMP code, for `icmp`."},
					"description": schema.StringAttribute{Optional: true, MarkdownDescription: "Free text."},
					"enabled": schema.BoolAttribute{
						Optional: true, Computed: true, Default: booldefault.StaticBool(true),
						MarkdownDescription: "Whether the rule is active. Defaults to `true`.",
					},
				}},
			},
		},
	}
}

func (r *boxFirewallResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *boxFirewallModel) policy(ctx context.Context, diags *diag.Diagnostics) client.FirewallPolicy {
	var models []firewallRuleModel
	if !m.Rules.IsNull() && !m.Rules.IsUnknown() {
		diags.Append(m.Rules.ElementsAs(ctx, &models, false)...)
	}
	rules := make([]client.FirewallRule, 0, len(models))
	for _, rule := range models {
		var cidrs []string
		diags.Append(rule.RemoteCIDRs.ElementsAs(ctx, &cidrs, false)...)
		rules = append(rules, client.FirewallRule{
			Direction: rule.Direction.ValueString(), Protocol: rule.Protocol.ValueString(), RemoteCIDRs: cidrs,
			PortStart: rule.PortStart.ValueInt64Pointer(), PortEnd: rule.PortEnd.ValueInt64Pointer(),
			ICMPType: rule.ICMPType.ValueInt64Pointer(), ICMPCode: rule.ICMPCode.ValueInt64Pointer(),
			Description: rule.Description.ValueString(), Enabled: rule.Enabled.ValueBool(),
		})
	}
	return client.FirewallPolicy{
		Enabled: m.Enabled.ValueBool(), InboundMode: m.InboundMode.ValueString(), OutboundMode: m.OutboundMode.ValueString(), Rules: rules,
	}
}

func (m *boxFirewallModel) apply(ctx context.Context, policy client.FirewallPolicy, diags *diag.Diagnostics) {
	m.ID = m.BoxID
	m.Enabled = types.BoolValue(policy.Enabled)
	m.InboundMode = types.StringValue(policy.InboundMode)
	m.OutboundMode = types.StringValue(policy.OutboundMode)
	if len(policy.Rules) == 0 && m.Rules.IsNull() {
		return
	}
	models := make([]firewallRuleModel, 0, len(policy.Rules))
	for _, rule := range policy.Rules {
		cidrs, d := types.SetValueFrom(ctx, types.StringType, rule.RemoteCIDRs)
		diags.Append(d...)
		models = append(models, firewallRuleModel{
			Direction: types.StringValue(rule.Direction), Protocol: types.StringValue(rule.Protocol), RemoteCIDRs: cidrs,
			PortStart: types.Int64PointerValue(rule.PortStart), PortEnd: types.Int64PointerValue(rule.PortEnd),
			ICMPType: types.Int64PointerValue(rule.ICMPType), ICMPCode: types.Int64PointerValue(rule.ICMPCode),
			Description: stringOrNull(rule.Description), Enabled: types.BoolValue(rule.Enabled),
		})
	}
	rules, d := types.ListValueFrom(ctx, firewallRuleType, models)
	diags.Append(d...)
	m.Rules = rules
}

// put replaces the policy, waits for it to be applied and reads it back.
func (r *boxFirewallResource) put(ctx context.Context, m *boxFirewallModel, diags *diag.Diagnostics) {
	projectID, boxID, nicID := m.ProjectID.ValueString(), m.BoxID.ValueString(), ""
	policy := m.policy(ctx, diags)
	if diags.HasError() {
		return
	}
	var stored client.FirewallPolicy
	var operationID string
	err := retryBoxConflict(ctx, func() error {
		current, err := r.api.GetBoxFirewall(ctx, projectID, boxID, nicID)
		if err != nil {
			return err
		}
		policy.Generation = 0
		if current != nil {
			policy.Generation = current.Generation
		}
		stored, operationID, err = r.api.PutBoxFirewall(ctx, projectID, boxID, nicID, policy)
		return err
	})
	if err == nil {
		err = waitBoxOperation(ctx, r.api, projectID, operationID)
	}
	if err != nil {
		diags.AddError("Could not apply the Box firewall", err.Error())
		return
	}
	m.apply(ctx, stored, diags)
}

func (r *boxFirewallResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boxFirewallModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxFirewallResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boxFirewallModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	policy, err := r.api.GetBoxFirewall(ctx, state.ProjectID.ValueString(), state.BoxID.ValueString(), "")
	if client.IsNotFound(err) || (err == nil && (policy == nil || policy.Status == "deleting")) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the Box firewall", err.Error())
		return
	}
	state.apply(ctx, *policy, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *boxFirewallResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boxFirewallModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxFirewallResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boxFirewallModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, boxID, nicID := state.ProjectID.ValueString(), state.BoxID.ValueString(), ""
	policy, err := r.api.GetBoxFirewall(ctx, projectID, boxID, nicID)
	if client.IsNotFound(err) || (err == nil && policy == nil) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the Box firewall", err.Error())
		return
	}
	var operationID string
	err = retryBoxConflict(ctx, func() (err error) {
		operationID, err = r.api.DeleteBoxFirewall(ctx, projectID, boxID, nicID, policy.Generation)
		return err
	})
	if client.IsNotFound(err) {
		return
	}
	if err == nil {
		err = waitBoxOperation(ctx, r.api, projectID, operationID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not remove the Box firewall", err.Error())
	}
}

func (r *boxFirewallResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "box_id")
}
