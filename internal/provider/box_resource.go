package provider

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*boxResource)(nil)
	_ resource.ResourceWithConfigure   = (*boxResource)(nil)
	_ resource.ResourceWithImportState = (*boxResource)(nil)
)

type boxResource struct {
	api *client.Client
}

type boxModel struct {
	ID               types.String `tfsdk:"id"`
	ProjectID        types.String `tfsdk:"project_id"`
	Name             types.String `tfsdk:"name"`
	ImageID          types.String `tfsdk:"image_id"`
	VCPUs            types.Int64  `tfsdk:"vcpus"`
	MemoryMiB        types.Int64  `tfsdk:"memory_mib"`
	RootDiskGiB      types.Int64  `tfsdk:"root_disk_gib"`
	Username         types.String `tfsdk:"username"`
	SSHKeys          types.Set    `tfsdk:"ssh_keys"`
	GeneratePassword types.Bool   `tfsdk:"generate_password"`
	CloudConfig      types.String `tfsdk:"cloud_config"`
	Running          types.Bool   `tfsdk:"running"`
	Password         types.String `tfsdk:"password"`
	Status           types.String `tfsdk:"status"`
	PrivateIPv4      types.String `tfsdk:"private_ipv4"`
}

func newBoxResource() resource.Resource { return &boxResource{} }

func (r *boxResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box"
}

func (r *boxResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Box: a virtual machine. It must live in an `aqs_project` with `type = \"box\"`. " +
			"AQS Cloud does not return the login settings (`username`, `ssh_keys`, `generate_password`, `cloud_config`), so changes made to them outside Terraform are not detected.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Box ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The `box` project the VM belongs to. Changing it replaces the Box.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Box name. Changing it replaces the Box.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"image_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Operating system image, from the `aqs_box_images` data source. Changing it replaces the Box.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"vcpus": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "vCPUs. Changing it resizes the Box, restarting it if the change cannot be applied live.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"memory_mib": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Memory in MiB. Changing it resizes the Box, restarting it if the change cannot be applied live.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"root_disk_gib": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Root disk in GiB. Growing it resizes the disk in place; shrinking it replaces the Box and **loses its data**.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = req.PlanValue.ValueInt64() < req.StateValue.ValueInt64()
						},
						"Shrinking the root disk replaces the Box.", "Shrinking the root disk replaces the Box.",
					),
				},
			},
			"username": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Login user to create. The image's default user is used when omitted. Changing it replaces the Box.",
				PlanModifiers:       []planmodifier.String{replaceIfSet()},
			},
			"ssh_keys": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Public SSH keys allowed to log in. Changing them replaces the Box.",
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.SetRequest, resp *setplanmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = !req.StateValue.IsNull()
						},
						replaceIfSetDescription, replaceIfSetDescription,
					),
				},
			},
			"generate_password": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Have AQS Cloud generate a login password, readable as `password`. Changing it replaces the Box.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = !req.StateValue.IsNull()
						},
						replaceIfSetDescription, replaceIfSetDescription,
					),
				},
			},
			"cloud_config": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "cloud-init YAML run on first boot, at most 64 KiB. Changing it replaces the Box.",
				PlanModifiers:       []planmodifier.String{replaceIfSet()},
			},
			"running": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the Box is powered on. Defaults to `true`; AQS Cloud creates a Box stopped, so the provider starts it. Set it to `false` to shut the Box down.",
			},
			"password": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Generated login password, when `generate_password` is true. AQS Cloud reveals it once, so an imported Box has none.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Box status, such as `running` or `stopped`.",
			},
			"private_ipv4": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Address of the Box on the project's private network.",
			},
		},
	}
}

func (r *boxResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// findBox returns the box with the given id from the project's list, which
// leaves out deleted boxes.
func findBox(ctx context.Context, api *client.Client, projectID, boxID string) (client.Box, bool, error) {
	boxes, err := api.ListBoxes(ctx, projectID)
	if err != nil {
		return client.Box{}, false, err
	}
	for _, box := range boxes {
		if box.ID == boxID {
			return box, true, nil
		}
	}
	return client.Box{}, false, nil
}

// refresh asks AQS Cloud to re-read the box from the hypervisor, then reads it.
func (r *boxResource) refresh(ctx context.Context, projectID, boxID string) (client.Box, bool, error) {
	// The sync fails while the box has no VM yet; the list still has it.
	_, _ = r.api.SyncBox(ctx, projectID, boxID)
	return findBox(ctx, r.api, projectID, boxID)
}

func (m *boxModel) apply(box client.Box) {
	m.ID = types.StringValue(box.ID)
	m.Name = types.StringValue(box.Name)
	m.ImageID = types.StringValue(box.ImageID)
	m.VCPUs = types.Int64Value(int64(math.Round(box.VCPUs)))
	m.MemoryMiB = types.Int64Value(int64(math.Round(box.MemoryMiB)))
	m.RootDiskGiB = types.Int64Value(int64(math.Round(box.RootDiskGiB)))
	m.Status = types.StringValue(box.Status)
	m.PrivateIPv4 = stringOrNull(box.PrivateIPv4)
	// In-between statuses, such as a reboot, keep the last known power state.
	switch box.Status {
	case "running":
		m.Running = types.BoolValue(true)
	case "stopped":
		m.Running = types.BoolValue(false)
	default:
		if m.Running.IsNull() || m.Running.IsUnknown() {
			m.Running = types.BoolValue(true)
		}
	}
}

// setPower starts or shuts down the box and waits until its status follows.
func (r *boxResource) setPower(ctx context.Context, projectID, boxID string, running bool) error {
	action, want := "shutdown", "stopped"
	if running {
		action, want = "start", "running"
	}
	operationID, err := r.api.ControlBox(ctx, projectID, boxID, action)
	if err != nil {
		return err
	}
	if err := waitBoxOperation(ctx, r.api, projectID, operationID); err != nil {
		return err
	}
	return waitUntil(ctx, shortWait, "Box "+boxID+" to be "+want, func() (bool, error) {
		box, found, err := r.refresh(ctx, projectID, boxID)
		if err != nil {
			return false, err
		}
		if !found {
			return false, fmt.Errorf("AQS Cloud does not list Box %s", boxID)
		}
		if box.Status == "error" {
			return false, fmt.Errorf("Box %s is in the error state", boxID)
		}
		return box.Status == want, nil
	})
}

func (r *boxResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan boxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	input := client.CreateBoxInput{
		Name:             plan.Name.ValueString(),
		ImageID:          plan.ImageID.ValueString(),
		VCPUs:            plan.VCPUs.ValueInt64(),
		MemoryMiB:        plan.MemoryMiB.ValueInt64(),
		RootDiskGiB:      plan.RootDiskGiB.ValueInt64(),
		Username:         plan.Username.ValueString(),
		GeneratePassword: plan.GeneratePassword.ValueBool(),
		CloudConfigYAML:  plan.CloudConfig.ValueString(),
	}
	if !plan.SSHKeys.IsNull() {
		resp.Diagnostics.Append(plan.SSHKeys.ElementsAs(ctx, &input.SSHKeys, false)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	created, err := r.api.CreateBox(ctx, projectID, input)
	if err != nil {
		resp.Diagnostics.AddError("Could not create Box", err.Error())
		return
	}
	plan.ID = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)

	// Read the password first: AQS Cloud reveals it only once.
	plan.Password = types.StringNull()
	if created.PasswordRevealAvailable {
		password, err := r.api.RevealBoxPassword(ctx, projectID, created.ID)
		if err != nil {
			resp.Diagnostics.AddWarning("Could not read the Box password", err.Error())
		} else {
			plan.Password = stringOrNull(password)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("password"), plan.Password)...)
		}
	}

	if err := waitBoxOperation(ctx, r.api, projectID, created.OperationID); err != nil {
		resp.Diagnostics.AddError("Box was created but did not finish starting", err.Error())
		return
	}
	if plan.Running.ValueBool() {
		if err := r.setPower(ctx, projectID, created.ID, true); err != nil {
			resp.Diagnostics.AddError("Box was created but could not be started", err.Error())
			return
		}
	}
	box, found, err := r.refresh(ctx, projectID, created.ID)
	if err == nil && !found {
		err = fmt.Errorf("AQS Cloud does not list Box %s", created.ID)
	}
	if err != nil {
		resp.Diagnostics.AddError("Box was created but could not be read", err.Error())
		return
	}
	plan.apply(box)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state boxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	box, found, err := r.refresh(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && (!found || box.Status == "deleting" || box.Status == "deleted")) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read Box", err.Error())
		return
	}
	state.apply(box)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *boxResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state boxModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	resize := func(in client.BoxResize, diags *diag.Diagnostics) bool {
		in.Mode = "try_live_then_restart"
		operationID, err := r.api.ResizeBox(ctx, projectID, id, in)
		if err == nil {
			err = waitBoxOperation(ctx, r.api, projectID, operationID)
		}
		if err != nil {
			diags.AddError("Could not resize Box", err.Error())
			return false
		}
		return true
	}
	// The API takes compute and disk changes in separate requests.
	if !plan.VCPUs.Equal(state.VCPUs) || !plan.MemoryMiB.Equal(state.MemoryMiB) {
		if !resize(client.BoxResize{VCPUs: plan.VCPUs.ValueInt64(), MemoryMiB: plan.MemoryMiB.ValueInt64()}, &resp.Diagnostics) {
			return
		}
	}
	if plan.RootDiskGiB.ValueInt64() > state.RootDiskGiB.ValueInt64() {
		if !resize(client.BoxResize{RootDiskGiB: plan.RootDiskGiB.ValueInt64()}, &resp.Diagnostics) {
			return
		}
	}

	if !plan.Running.Equal(state.Running) {
		if err := r.setPower(ctx, projectID, id, plan.Running.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Could not change the Box's power state", err.Error())
			return
		}
	}

	box, found, err := r.refresh(ctx, projectID, id)
	if err == nil && !found {
		err = fmt.Errorf("AQS Cloud does not list Box %s", id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read Box after the update", err.Error())
		return
	}
	plan.apply(box)
	plan.Password = state.Password
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *boxResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state boxModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	operationID, err := r.api.DeleteBox(ctx, projectID, id)
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not delete Box", err.Error())
		return
	}
	if err := waitBoxOperation(ctx, r.api, projectID, operationID); err != nil {
		resp.Diagnostics.AddError("Box deletion did not finish", err.Error())
		return
	}
	// The project can only be deleted once the Box is gone from it.
	err = waitUntil(ctx, shortWait, "Box "+id+" to be deleted", func() (bool, error) {
		box, found, err := findBox(ctx, r.api, projectID, id)
		return err == nil && (!found || box.Status == "deleted"), err
	})
	if err != nil {
		resp.Diagnostics.AddError("Box deletion did not finish", err.Error())
	}
}

func (r *boxResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 2)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/box_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
