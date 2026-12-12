package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                   = (*projectResource)(nil)
	_ resource.ResourceWithConfigure      = (*projectResource)(nil)
	_ resource.ResourceWithImportState    = (*projectResource)(nil)
	_ resource.ResourceWithValidateConfig = (*projectResource)(nil)
)

type projectResource struct {
	api *client.Client
}

type projectModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Type            types.String `tfsdk:"type"`
	RegionID        types.String `tfsdk:"region_id"`
	OrganizationID  types.String `tfsdk:"organization_id"`
	ManagedService  types.String `tfsdk:"managed_service"`
	Status          types.String `tfsdk:"status"`
	NetworkName     types.String `tfsdk:"network_name"`
	CreatedAt       types.String `tfsdk:"created_at"`
	GlobalProjectID types.String `tfsdk:"global_project_id"`
}

func newProjectResource() resource.Resource { return &projectResource{} }

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An AQS Cloud regional project. Containers and volumes live in a `cell` project, virtual machines in a `box` project and managed databases in a `managed` project.\n\n" +
			"Set `global_project_id` (recommended) to place the project in an `aqs_global_project`: the provider then uses the global project's " +
			"regional project of that type in that region, created on first use, and the project's name is the global project's. " +
			"Without `global_project_id` it creates a classic single-region project.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Project ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Project name. Required for a classic project, where changing it replaces the project. Leave it out with `global_project_id`: the project then carries the global project's name.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
			},
			"global_project_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "ID of the `aqs_global_project` to place the project in. The project is then the global project's regional project of this `type` " +
					"in `region_id` (for `managed`, AQS Cloud places the service and ignores the region); two `aqs_project` with the same global project, type and region " +
					"get the same project. Destroying such a project only removes it from the Terraform state: AQS Cloud deletes it with the emptied global project. " +
					"Changing it replaces the project.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"type": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("cell"),
				MarkdownDescription: "Project type: `cell` (containers, the default), `box`, `storage`, `mail`, `managed` or `analytics`. Changing it replaces the project.",
				Validators:          []validator.String{stringvalidator.OneOf("cell", "box", "storage", "mail", "managed", "analytics")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"region_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Region ID, such as `reg_kgl1`; the `aqs_regions` data source lists them. Changing it replaces the project. AQS Cloud reports the region of a `managed` project as `global`; the provider keeps the value you set.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
					func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						// An imported managed project has "global" here until the configured region is recorded.
						resp.RequiresReplace = req.StateValue.ValueString() != globalRegion
					},
					"Changing the region replaces the project.", "Changing the region replaces the project.",
				)},
			},
			"organization_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Organization that owns the project. Omit it for a personal project. Changing it replaces the project.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"managed_service": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "For a `managed` project, the service it holds: `database`, `realtime` or `stream`. Changing it replaces the project.",
				Validators:          []validator.String{stringvalidator.OneOf("database", "realtime", "stream")},
				PlanModifiers:       []planmodifier.String{replaceIfSet()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Project status, such as `healthy`.",
			},
			"network_name": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Name of the project's private network.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the project was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *projectResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config projectModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	global := !config.GlobalProjectID.IsNull()
	switch {
	case global && !config.Name.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Name set with global_project_id",
			"A project in a global project carries the global project's name: remove name, or rename the aqs_global_project.")
	case !global && config.Name.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Missing name",
			"name is required unless global_project_id is set.")
	}
	if global && config.Type.ValueString() == "analytics" {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Type not available in a global project",
			"A global project holds cell, box, storage, mail and managed projects; create an analytics project without global_project_id.")
	}
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var created client.Project
	if globalID := plan.GlobalProjectID.ValueString(); globalID != "" {
		in := client.EnsureChildInput{Type: plan.Type.ValueString(), ManagedService: plan.ManagedService.ValueString()}
		// Mail and managed services are placed by AQS Cloud.
		if in.Type != "managed" && in.Type != "mail" {
			in.RegionID = plan.RegionID.ValueString()
		}
		child, err := r.api.EnsureGlobalProjectChild(ctx, globalID, in)
		if err != nil {
			resp.Diagnostics.AddError("Could not create project in global project "+globalID, err.Error())
			return
		}
		created.ID = child.ProjectID
	} else {
		var err error
		created, err = r.api.CreateProject(ctx, client.CreateProjectInput{
			Name:           plan.Name.ValueString(),
			Type:           plan.Type.ValueString(),
			RegionID:       plan.RegionID.ValueString(),
			ManagedService: plan.ManagedService.ValueString(),
			OrganizationID: plan.OrganizationID.ValueString(),
		})
		if err != nil {
			resp.Diagnostics.AddError("Could not create project", err.Error())
			return
		}
	}
	// Record the id before waiting, so a failed wait does not orphan the project.
	plan.ID = types.StringValue(created.ID)
	var err error
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)

	var project client.Project
	err = waitUntil(ctx, shortWait, "project "+created.ID+" to be ready", func() (bool, error) {
		project, err = r.api.GetProject(ctx, created.ID)
		if err != nil {
			return false, err
		}
		// A box project's network is only checked on when asked.
		if project.Type == "box" && project.Status == "provisioning" {
			if _, err := r.api.SyncProjectProvisioning(ctx, created.ID); err != nil {
				return false, err
			}
			return false, nil
		}
		if project.Status == "provisioning_failed" {
			return false, fmt.Errorf("project %s failed to provision", created.ID)
		}
		return project.Status != "provisioning", nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Project was created but did not become ready", err.Error())
		return
	}
	plan.apply(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// globalRegion is the region AQS Cloud reports for managed projects.
const globalRegion = "global"

// apply copies what the API returned into the model. managed_service is not
// returned by the API, so it keeps the configured value.
func (m *projectModel) apply(project client.Project) {
	m.ID = types.StringValue(project.ID)
	m.Name = types.StringValue(project.Name)
	m.Type = types.StringValue(project.Type)
	// AQS Cloud reports "global" for a managed project whatever region it was
	// created with, so a configured region is kept.
	if region := project.RegionIdentifier(); region != globalRegion || m.RegionID.IsNull() || m.RegionID.IsUnknown() {
		m.RegionID = stringOrNull(region)
	}
	m.OrganizationID = stringOrNull(project.OrganizationID)
	m.Status = types.StringValue(project.Status)
	m.NetworkName = types.StringValue(project.NetworkName)
	m.CreatedAt = types.StringValue(project.CreatedAt)
	// Kept when the API does not say, so an older API never replaces the project.
	if project.GlobalProjectID != "" {
		m.GlobalProjectID = types.StringValue(project.GlobalProjectID)
	}
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, err := r.api.GetProject(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read project", err.Error())
		return
	}
	state.apply(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update only runs for managed_service being filled in after an import; every
// other change replaces the project.
func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.Status = state.Status
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A global project's regional project cannot be deleted on its own: it
	// goes with the emptied global project.
	if !state.GlobalProjectID.IsNull() && state.GlobalProjectID.ValueString() != "" {
		return
	}
	err := r.api.DeleteProject(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) && !client.HasCode(err, "GLOBAL_PROJECT_CHILD") {
		resp.Diagnostics.AddError("Could not delete project", err.Error())
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
