package provider

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                  = (*globalProjectResource)(nil)
	_ resource.ResourceWithConfigure     = (*globalProjectResource)(nil)
	_ resource.ResourceWithImportState   = (*globalProjectResource)(nil)
	_ datasource.DataSourceWithConfigure = (*globalProjectDataSource)(nil)
)

// notEmptyWait is how long destroying a global project waits for the
// deletions of its resources to be counted before giving up.
var notEmptyWait = 3 * time.Minute

type globalProjectResource struct {
	api *client.Client
}

type globalProjectModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Budget         types.String `tfsdk:"budget"`
	Status         types.String `tfsdk:"status"`
	RegionIDs      types.List   `tfsdk:"region_ids"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

func newGlobalProjectResource() resource.Resource { return &globalProjectResource{} }

func (r *globalProjectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_global_project"
}

func (r *globalProjectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An AQS Cloud global project: one project across every region, with one bill. " +
			"Creating it provisions nothing; put resources in it with an `aqs_project` that sets `global_project_id`, " +
			"which gives the regional project of a type in a region. AQS Cloud refuses to delete a global project " +
			"while it holds resources, so Terraform deletes them first.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Global project ID, `gpj_...`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Project name, 3 to 64 characters. It can be changed in place; the regional projects follow it.",
			},
			"organization_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Organization that owns the project. Omit it for a personal project. Changing it replaces the project.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"budget": schema.StringAttribute{
				Optional: true,
				Computed: true,
				MarkdownDescription: "Monthly Cap in US dollars, such as `25` or `25.50`; `-1` for none (the default). " +
					"Setting a cap needs `billing:manage` on the project. Removing the attribute keeps the current cap: set `-1` to remove it.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`active`, or `deleting` while it is being deleted.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"region_ids": schema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Regions holding Cells, Boxes or Storage of the project. Managed services are placed by AQS Cloud and not listed.",
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the project was created.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *globalProjectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// sameBudget reports whether two budgets are the same amount, so "25" and
// "25.00" do not differ; every amount <= 0 means no cap.
func sameBudget(a, b string) bool {
	x, errA := strconv.ParseFloat(strings.TrimSpace(a), 64)
	y, errB := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if errA != nil || errB != nil {
		return a == b
	}
	if x <= 0 && y <= 0 {
		return true
	}
	return math.Abs(x-y) < 0.005
}

func (m *globalProjectModel) apply(project client.GlobalProject) {
	m.ID = types.StringValue(project.ID)
	m.Name = types.StringValue(project.Name)
	m.OrganizationID = stringOrNull(project.OrganizationID)
	if m.Budget.IsNull() || m.Budget.IsUnknown() || !sameBudget(m.Budget.ValueString(), project.Budget) {
		m.Budget = types.StringValue(project.Budget)
	}
	m.Status = types.StringValue(project.Status)
	regions := make([]types.String, 0, len(project.Regions))
	for _, region := range project.Regions {
		regions = append(regions, types.StringValue(region.ID))
	}
	m.RegionIDs, _ = types.ListValueFrom(context.Background(), types.StringType, regions)
	m.CreatedAt = types.StringValue(project.CreatedAt)
}

func (r *globalProjectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan globalProjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in := client.CreateGlobalProjectInput{
		Name:           plan.Name.ValueString(),
		OrganizationID: plan.OrganizationID.ValueString(),
	}
	if !plan.Budget.IsUnknown() {
		in.Budget = plan.Budget.ValueString()
	}
	created, err := r.api.CreateGlobalProject(ctx, in)
	if err != nil {
		resp.Diagnostics.AddError("Could not create global project", err.Error())
		return
	}
	plan.apply(created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *globalProjectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state globalProjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, err := r.api.GetGlobalProject(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read global project", err.Error())
		return
	}
	state.apply(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *globalProjectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state globalProjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var in client.UpdateGlobalProjectInput
	if !plan.Name.Equal(state.Name) {
		in.Name = plan.Name.ValueStringPointer()
	}
	if !plan.Budget.IsUnknown() && !plan.Budget.IsNull() && !sameBudget(plan.Budget.ValueString(), state.Budget.ValueString()) {
		in.Budget = plan.Budget.ValueStringPointer()
	}
	project, err := r.api.UpdateGlobalProject(ctx, state.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Could not update global project", err.Error())
		return
	}
	plan.apply(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *globalProjectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state globalProjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	// The deletions of the project's resources just before may take a moment
	// to be counted; anything else still in it keeps the refusal.
	var lastErr error
	err := waitUntil(ctx, notEmptyWait, "global project "+id+" to be empty", func() (bool, error) {
		err := r.api.DeleteGlobalProject(ctx, id)
		if client.HasCode(err, "GLOBAL_PROJECT_NOT_EMPTY") {
			lastErr = err
			return false, nil
		}
		if client.IsNotFound(err) {
			return true, nil
		}
		return err == nil, err
	})
	if err != nil {
		detail := err.Error()
		if lastErr != nil {
			detail += ": " + lastErr.Error() + ". Delete what is left in the project, including resources Terraform does not manage, and run destroy again."
		}
		resp.Diagnostics.AddError("Could not delete global project", detail)
	}
}

func (r *globalProjectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- data source aqs_global_project ---

type globalProjectDataSource struct {
	api *client.Client
}

func newGlobalProjectDataSource() datasource.DataSource { return &globalProjectDataSource{} }

func (d *globalProjectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_global_project"
}

func (d *globalProjectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "An existing AQS Cloud global project, looked up by ID.",
		Attributes: map[string]dschema.Attribute{
			"id":              dschema.StringAttribute{Required: true, MarkdownDescription: "Global project ID, `gpj_...`."},
			"name":            dschema.StringAttribute{Computed: true, MarkdownDescription: "Project name."},
			"organization_id": dschema.StringAttribute{Computed: true, MarkdownDescription: "Organization that owns the project, if any."},
			"budget":          dschema.StringAttribute{Computed: true, MarkdownDescription: "Monthly Cap in US dollars, `-1.00` for none."},
			"status":          dschema.StringAttribute{Computed: true, MarkdownDescription: "`active` or `deleting`."},
			"region_ids": dschema.ListAttribute{
				Computed:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Regions holding Cells, Boxes or Storage of the project.",
			},
			"created_at": dschema.StringAttribute{Computed: true, MarkdownDescription: "When the project was created."},
		},
	}
}

func (d *globalProjectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *globalProjectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config globalProjectModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, err := d.api.GetGlobalProject(ctx, config.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not read global project", err.Error())
		return
	}
	var state globalProjectModel
	state.apply(project)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
