package provider

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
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
	_ resource.Resource                = (*boxVolumeResource)(nil)
	_ resource.ResourceWithConfigure   = (*boxVolumeResource)(nil)
	_ resource.ResourceWithImportState = (*boxVolumeResource)(nil)
)

type boxVolumeResource struct {
	api *client.Client
}

type boxVolumeModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Name      types.String `tfsdk:"name"`
	SizeGiB   types.Int64  `tfsdk:"size_gib"`
	BoxID     types.String `tfsdk:"box_id"`
	Status    types.String `tfsdk:"status"`
	Device    types.String `tfsdk:"device"`
}

func newBoxVolumeResource() resource.Resource { return &boxVolumeResource{} }

func (r *boxVolumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box_volume"
}

func (r *boxVolumeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An extra disk in a `box` project. Set `box_id` to attach it to a Box.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Volume ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The `box` project the volume belongs to. Changing it replaces the volume.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Volume name. Changing it replaces the volume.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"size_gib": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Size in GiB. Growing a volume resizes it in place; shrinking it replaces the volume and **loses its data**.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = req.PlanValue.ValueInt64() < req.StateValue.ValueInt64()
						},
						"Shrinking a volume replaces it.", "Shrinking a volume replaces it.",
					),
				},
			},
			"box_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Box the volume is attached to. Changing it moves the volume; removing it detaches the volume.",
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Volume status.",
			},
			"device": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Device name the attached volume has inside the Box, when AQS Cloud reports one.",
			},
		},
	}
}

func (r *boxVolumeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *boxVolumeResource) find(ctx context.Context, projectID, volumeID string) (client.BoxVolume, bool, error) {
	volumes, err := r.api.ListBoxVolumes(ctx, projectID)
	if err != nil {
		return client.BoxVolume{}, false, err
	}
	for _, volume := range volumes {
		if volume.ID == volumeID {
			return volume, true, nil
		}
	}
	return client.BoxVolume{}, false, nil
}

// mutate runs a volume action and waits for it.
func (r *boxVolumeResource) mutate(ctx context.Context, projectID, volumeID, action string, extra map[string]any) error {
	operationID, err := r.api.MutateBoxVolume(ctx, projectID, volumeID, action, extra)
	if err != nil {
		return err
	}
	return waitBoxOperation(ctx, r.api, projectID, operationID)
}

func (m *boxVolumeModel) apply(volume client.BoxVolume) {
	m.ID = types.StringValue(volume.ID)
	m.Name = types.StringValue(volume.Name)
	m.SizeGiB = types.Int64Value(int64(math.Round(volume.SizeGiB)))
	m.BoxID = stringOrNull(volume.AttachedBoxID)
	m.Status = types.StringValue(volume.Status)
	m.Device = stringOrNull(volume.Target)
}

// finish reads the volume back into the model after a change.
func (r *boxVolumeResource) finish(ctx context.Context, m *boxVolumeModel) error {
	volume, found, err := r.find(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("AQS Cloud does not list volume %s", m.ID.ValueString())
	}
	m.apply(volume)
	return nil
}

func (r *boxVolumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boxVolumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := plan.ProjectID.ValueString()
	id, operationID, err := r.api.CreateBoxVolume(ctx, projectID, plan.Name.ValueString(), plan.SizeGiB.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Could not create Box volume", err.Error())
		return
	}
	boxID := plan.BoxID
	plan.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)

	if err := waitBoxOperation(ctx, r.api, projectID, operationID); err != nil {
		resp.Diagnostics.AddError("Box volume was created but did not become ready", err.Error())
		return
	}
	if !boxID.IsNull() {
		if err := r.mutate(ctx, projectID, id, "attach", map[string]any{"boxId": boxID.ValueString()}); err != nil {
			resp.Diagnostics.AddError("Box volume was created but could not be attached", err.Error())
			return
		}
	}
	if err := r.finish(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Box volume was created but could not be read", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxVolumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boxVolumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	volume, found, err := r.find(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && (!found || volume.Status == "deleting" || volume.Status == "deleted")) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read Box volume", err.Error())
		return
	}
	state.apply(volume)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *boxVolumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boxVolumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	moved := !plan.BoxID.Equal(state.BoxID)

	if moved && !state.BoxID.IsNull() {
		if err := r.mutate(ctx, projectID, id, "detach", nil); err != nil {
			resp.Diagnostics.AddError("Could not detach Box volume", err.Error())
			return
		}
	}
	if plan.SizeGiB.ValueInt64() > state.SizeGiB.ValueInt64() {
		if err := r.mutate(ctx, projectID, id, "resize", map[string]any{"sizeGib": plan.SizeGiB.ValueInt64()}); err != nil {
			resp.Diagnostics.AddError("Could not resize Box volume", err.Error())
			return
		}
	}
	if moved && !plan.BoxID.IsNull() {
		if err := r.mutate(ctx, projectID, id, "attach", map[string]any{"boxId": plan.BoxID.ValueString()}); err != nil {
			resp.Diagnostics.AddError("Could not attach Box volume", err.Error())
			return
		}
	}
	if err := r.finish(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Could not read Box volume after the update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxVolumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boxVolumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	volume, found, err := r.find(ctx, projectID, id)
	if client.IsNotFound(err) || (err == nil && !found) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read Box volume", err.Error())
		return
	}
	if volume.AttachedBoxID != "" {
		// The Box may already be gone, which detaches the volume by itself.
		if err := r.mutate(ctx, projectID, id, "detach", nil); err != nil {
			if _, still, findErr := findBox(ctx, r.api, projectID, volume.AttachedBoxID); findErr != nil || still {
				resp.Diagnostics.AddError("Could not detach Box volume", err.Error())
				return
			}
		}
	}
	if err := r.mutate(ctx, projectID, id, "delete", nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete Box volume", err.Error())
		return
	}
	err = waitUntil(ctx, shortWait, "Box volume "+id+" to be deleted", func() (bool, error) {
		_, found, err := r.find(ctx, projectID, id)
		return err == nil && !found, err
	})
	if err != nil {
		resp.Diagnostics.AddError("Box volume deletion did not finish", err.Error())
	}
}

func (r *boxVolumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 2)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/volume_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
