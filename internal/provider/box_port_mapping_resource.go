package provider

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*boxPortMappingResource)(nil)
	_ resource.ResourceWithConfigure   = (*boxPortMappingResource)(nil)
	_ resource.ResourceWithImportState = (*boxPortMappingResource)(nil)
)

type boxPortMappingResource struct {
	api *client.Client
}

type boxPortMappingModel struct {
	ID           types.String `tfsdk:"id"`
	ProjectID    types.String `tfsdk:"project_id"`
	BoxID        types.String `tfsdk:"box_id"`
	NICID        types.String `tfsdk:"nic_id"`
	Protocol     types.String `tfsdk:"protocol"`
	GuestPort    types.Int64  `tfsdk:"guest_port"`
	GuestPortEnd types.Int64  `tfsdk:"guest_port_end"`
	PublicIP     types.String `tfsdk:"public_ip"`
	PublicPort   types.Int64  `tfsdk:"public_port"`
	PublicEnd    types.Int64  `tfsdk:"public_port_end"`
	Status       types.String `tfsdk:"status"`
}

func newBoxPortMappingResource() resource.Resource { return &boxPortMappingResource{} }

func (r *boxPortMappingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box_port_mapping"
}

func (r *boxPortMappingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replaceString := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Publishes a port, or a range of ports, of a Box on a public address. " +
			"AQS Cloud chooses the public address and port; read them from `public_ip` and `public_port`. Any change replaces the mapping.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Mapping ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The `box` project.",
				PlanModifiers:       replaceString,
			},
			"box_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Box whose port is published.",
				PlanModifiers:       replaceString,
			},
			"nic_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Network interface of the Box. Defaults to its first interface.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"protocol": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`tcp` or `udp`.",
				Validators:          []validator.String{stringvalidator.OneOf("tcp", "udp")},
				PlanModifiers:       replaceString,
			},
			"guest_port": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Port inside the Box, or the first port of a range.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"guest_port_end": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Last port of the range, inclusive. Omit it to publish a single port.",
				Validators:          []validator.Int64{int64validator.Between(1, 65535)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"public_ip": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Public address the port is reachable at.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"public_port": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Public port, or the first public port of a range.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"public_port_end": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Last public port of a range.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Mapping status.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *boxPortMappingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *boxPortMappingResource) find(ctx context.Context, projectID, mappingID string) (client.BoxPortMapping, bool, error) {
	mappings, err := r.api.ListBoxPortMappings(ctx, projectID)
	if err != nil {
		return client.BoxPortMapping{}, false, err
	}
	for _, mapping := range mappings {
		if mapping.ID == mappingID {
			return mapping, true, nil
		}
	}
	return client.BoxPortMapping{}, false, nil
}

func portOrNull(port float64) types.Int64 {
	if port == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(int64(math.Round(port)))
}

func (m *boxPortMappingModel) apply(mapping client.BoxPortMapping) {
	m.ID = types.StringValue(mapping.ID)
	m.BoxID = types.StringValue(mapping.BoxID)
	m.NICID = types.StringValue(mapping.NICID)
	m.Protocol = types.StringValue(mapping.Protocol)
	m.GuestPort = types.Int64Value(int64(math.Round(mapping.GuestPort)))
	// A single port may come back as a range of one.
	m.GuestPortEnd, m.PublicEnd = types.Int64Null(), types.Int64Null()
	if mapping.GuestPortEnd != 0 && mapping.GuestPortEnd != mapping.GuestPort {
		m.GuestPortEnd = portOrNull(mapping.GuestPortEnd)
		m.PublicEnd = portOrNull(mapping.HostPortEnd)
	}
	m.PublicIP = stringOrNull(mapping.BindIP)
	m.PublicPort = portOrNull(mapping.HostPort)
	m.Status = types.StringValue(mapping.Status)
}

func (r *boxPortMappingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boxPortMappingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, boxID := plan.ProjectID.ValueString(), plan.BoxID.ValueString()

	nicID := plan.NICID.ValueString()
	if nicID == "" {
		nics, err := r.api.ListBoxNICs(ctx, projectID, boxID)
		if err != nil {
			resp.Diagnostics.AddError("Could not list the Box's network interfaces", err.Error())
			return
		}
		if len(nics) == 0 {
			resp.Diagnostics.AddError("Box has no network interface", "Box "+boxID+" has no network interface to publish a port on.")
			return
		}
		nicID = nics[0].ID
	}

	id, operationID, err := r.api.CreateBoxPortMapping(ctx, projectID, client.CreateBoxPortMappingInput{
		BoxID:        boxID,
		NICID:        nicID,
		Protocol:     plan.Protocol.ValueString(),
		GuestPort:    plan.GuestPort.ValueInt64(),
		GuestPortEnd: plan.GuestPortEnd.ValueInt64(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Could not create Box port mapping", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)

	if err := waitBoxOperation(ctx, r.api, projectID, operationID); err != nil {
		resp.Diagnostics.AddError("Box port mapping was created but did not become ready", err.Error())
		return
	}
	mapping, found, err := r.find(ctx, projectID, id)
	if err == nil && !found {
		err = fmt.Errorf("AQS Cloud does not list port mapping %s", id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Box port mapping was created but could not be read", err.Error())
		return
	}
	plan.apply(mapping)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxPortMappingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boxPortMappingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	mapping, found, err := r.find(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && (!found || mapping.Status == "deleting" || mapping.Status == "deleted")) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read Box port mapping", err.Error())
		return
	}
	state.apply(mapping)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never called: every configurable attribute replaces the mapping.
func (r *boxPortMappingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan boxPortMappingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxPortMappingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boxPortMappingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	operationID, err := r.api.DeleteBoxPortMapping(ctx, projectID, id)
	if client.IsNotFound(err) {
		return
	}
	if err == nil {
		err = waitBoxOperation(ctx, r.api, projectID, operationID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not delete Box port mapping", err.Error())
		return
	}
	err = waitUntil(ctx, shortWait, "Box port mapping "+id+" to be deleted", func() (bool, error) {
		_, found, err := r.find(ctx, projectID, id)
		return err == nil && !found, err
	})
	if err != nil {
		resp.Diagnostics.AddError("Box port mapping deletion did not finish", err.Error())
	}
}

func (r *boxPortMappingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 2)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/mapping_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
