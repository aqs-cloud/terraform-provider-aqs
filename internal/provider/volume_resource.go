package provider

import (
	"context"
	"fmt"
	"math"
	"strconv"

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
	_ resource.Resource                = (*volumeResource)(nil)
	_ resource.ResourceWithConfigure   = (*volumeResource)(nil)
	_ resource.ResourceWithImportState = (*volumeResource)(nil)
)

type volumeResource struct {
	api *client.Client
}

type volumeModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	SizeGB          types.Int64  `tfsdk:"size_gb"`
	PerformanceMode types.String `tfsdk:"performance_mode"`
	Status          types.String `tfsdk:"status"`
}

func newVolumeResource() resource.Resource { return &volumeResource{} }

func (r *volumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume"
}

func (r *volumeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A persistent volume in a project. Mount it in a container with the `volumes` attribute of `aqs_container`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Volume ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Project the volume belongs to. Changing it replaces the volume.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Volume name. Changing it replaces the volume.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Description, up to 500 characters. Changing it replaces the volume.",
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 500)},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"size_gb": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Size in GB. Growing a volume resizes it in place; shrinking it replaces the volume and **loses its data**.",
				Validators:          []validator.Int64{int64validator.Between(1, 819200)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = req.PlanValue.ValueInt64() < req.StateValue.ValueInt64()
						},
						"Shrinking a volume replaces it.", "Shrinking a volume replaces it.",
					),
				},
			},
			"performance_mode": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "`standard`, `balanced` (the default) or `high_performance`. Changing it replaces the volume.",
				Validators:          []validator.String{stringvalidator.OneOf("standard", "balanced", "high_performance")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Volume status: `available` or `attached` when ready.",
			},
		},
	}
}

func (r *volumeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// waitReady waits until the volume is neither being created nor resized.
func (r *volumeResource) waitReady(ctx context.Context, projectID, volumeID string) (client.Volume, error) {
	var volume client.Volume
	err := waitUntil(ctx, shortWait, "volume "+volumeID+" to be ready", func() (bool, error) {
		var err error
		volume, err = r.api.GetVolume(ctx, projectID, volumeID)
		if err != nil {
			return false, err
		}
		switch volume.Status {
		case "error":
			return false, fmt.Errorf("volume %s is in the error state", volumeID)
		case "creating", "resizing":
			return false, nil
		}
		return true, nil
	})
	return volume, err
}

func (m *volumeModel) apply(volume client.Volume) error {
	size, err := strconv.ParseFloat(volume.SizeGB, 64)
	if err != nil {
		return fmt.Errorf("AQS Cloud returned an unreadable volume size %q", volume.SizeGB)
	}
	m.ID = types.StringValue(volume.ID)
	m.Name = types.StringValue(volume.Name)
	m.Description = stringOrNull(volume.Description)
	m.SizeGB = types.Int64Value(int64(math.Round(size)))
	m.PerformanceMode = types.StringValue(volume.PerformanceMode)
	m.Status = types.StringValue(volume.Status)
	return nil
}

func (r *volumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := plan.ProjectID.ValueString()
	id, err := r.api.CreateVolume(ctx, projectID, client.CreateVolumeInput{
		Name:            plan.Name.ValueString(),
		Description:     plan.Description.ValueString(),
		SizeGB:          plan.SizeGB.ValueInt64(),
		PerformanceMode: plan.PerformanceMode.ValueString(),
	})
	if err != nil {
		resp.Diagnostics.AddError("Could not create volume", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)

	volume, err := r.waitReady(ctx, projectID, id)
	if err == nil {
		err = plan.apply(volume)
	}
	if err != nil {
		resp.Diagnostics.AddError("Volume was created but did not become ready", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *volumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	volume, err := r.api.GetVolume(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && volume.Status == "deleting") {
		resp.State.RemoveResource(ctx)
		return
	}
	if err == nil {
		err = state.apply(volume)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read volume", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update grows the volume; every other change replaces it.
func (r *volumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	if plan.SizeGB.ValueInt64() > state.SizeGB.ValueInt64() {
		if err := r.api.ResizeVolume(ctx, projectID, id, plan.SizeGB.ValueInt64()); err != nil {
			resp.Diagnostics.AddError("Could not resize volume", err.Error())
			return
		}
	}
	volume, err := r.waitReady(ctx, projectID, id)
	if err == nil {
		err = plan.apply(volume)
	}
	if err != nil {
		resp.Diagnostics.AddError("Volume did not become ready after the resize", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *volumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	if err := r.api.RemoveVolume(ctx, projectID, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not remove volume", err.Error())
		return
	}
	// The project cannot be deleted while a volume is still being removed.
	err := waitUntil(ctx, shortWait, "volume "+id+" to be removed", func() (bool, error) {
		_, err := r.api.GetVolume(ctx, projectID, id)
		if client.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		resp.Diagnostics.AddError("Volume removal did not finish", err.Error())
	}
}

func (r *volumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 2)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/volume_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
