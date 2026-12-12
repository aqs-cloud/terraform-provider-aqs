package provider

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                   = (*databaseUserResource)(nil)
	_ resource.ResourceWithConfigure      = (*databaseUserResource)(nil)
	_ resource.ResourceWithImportState    = (*databaseUserResource)(nil)
	_ resource.ResourceWithValidateConfig = (*databaseUserResource)(nil)
)

type databaseUserResource struct {
	api *client.Client
}

type databaseUserModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	InstanceID types.String `tfsdk:"instance_id"`
	Name       types.String `tfsdk:"name"`
	Preset     types.String `tfsdk:"preset"`
	Databases  types.Set    `tfsdk:"databases"`
	Password   types.String `tfsdk:"password"`
}

func newDatabaseUserResource() resource.Resource { return &databaseUserResource{} }

func (r *databaseUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database_user"
}

func (r *databaseUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A user of a PostgreSQL or MySQL `aqs_database_instance`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "`project_id/instance_id/name`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Project of the database instance.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"instance_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Database instance the user belongs to.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "User name. Changing it replaces the user.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"preset": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Access level: `admin`, `read_write` or `read_only`.",
				Validators:          []validator.String{stringvalidator.OneOf("admin", "read_write", "read_only")},
			},
			"databases": schema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Databases the user can reach. Omit it to give access to every database.",
			},
			"password": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Password AQS Cloud generated for the user. It is shown only once, so an imported user has none.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *databaseUserResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *databaseUserResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config databaseUserModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !config.Databases.IsNull() && !config.Databases.IsUnknown() && len(config.Databases.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("databases"), "Empty database list",
			"List at least one database, or remove the attribute to give access to every database.")
	}
}

// input builds the API body: no database list means access to all of them.
func (m *databaseUserModel) input(ctx context.Context, diags *diag.Diagnostics) client.DatabaseUserInput {
	in := client.DatabaseUserInput{Name: m.Name.ValueString(), Preset: m.Preset.ValueString()}
	if m.Databases.IsNull() {
		in.AllDatabases = true
		return in
	}
	diags.Append(m.Databases.ElementsAs(ctx, &in.Databases, false)...)
	sort.Strings(in.Databases)
	return in
}

func (m *databaseUserModel) apply(ctx context.Context, user client.DatabaseUser, diags *diag.Diagnostics) {
	m.ID = types.StringValue(m.ProjectID.ValueString() + "/" + m.InstanceID.ValueString() + "/" + user.Name)
	m.Name = types.StringValue(user.Name)
	m.Preset = types.StringValue(user.Preset)
	if user.AllDatabases {
		m.Databases = types.SetNull(types.StringType)
		return
	}
	databases := user.Databases
	if databases == nil {
		databases = []string{}
	}
	value, d := types.SetValueFrom(ctx, types.StringType, databases)
	diags.Append(d...)
	m.Databases = value
}

func (r *databaseUserResource) find(ctx context.Context, m *databaseUserModel) (client.DatabaseUser, bool, error) {
	users, err := r.api.ListDatabaseUsers(ctx, m.ProjectID.ValueString(), m.InstanceID.ValueString())
	if err != nil {
		return client.DatabaseUser{}, false, err
	}
	for _, user := range users {
		if user.Name == m.Name.ValueString() {
			return user, true, nil
		}
	}
	return client.DatabaseUser{}, false, nil
}

func (r *databaseUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	in := plan.input(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	password, err := r.api.CreateDatabaseUser(ctx, plan.ProjectID.ValueString(), plan.InstanceID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Could not create database user", err.Error())
		return
	}
	// Save the password first: the API never shows it again.
	plan.ID = types.StringValue(plan.ProjectID.ValueString() + "/" + plan.InstanceID.ValueString() + "/" + plan.Name.ValueString())
	plan.Password = stringOrNull(password)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	user, found, err := r.find(ctx, &plan)
	if err != nil {
		resp.Diagnostics.AddError("Database user was created but could not be read", err.Error())
		return
	}
	if !found {
		resp.Diagnostics.AddError("Database user was created but could not be read", "AQS Cloud does not list user "+plan.Name.ValueString()+".")
		return
	}
	plan.apply(ctx, user, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	user, found, err := r.find(ctx, &state)
	if client.IsNotFound(err) || (err == nil && !found) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read database user", err.Error())
		return
	}
	state.apply(ctx, user, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *databaseUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state databaseUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	in := plan.input(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.api.UpdateDatabaseUser(ctx, plan.ProjectID.ValueString(), plan.InstanceID.ValueString(), plan.Name.ValueString(), in); err != nil {
		resp.Diagnostics.AddError("Could not update database user", err.Error())
		return
	}
	user, found, err := r.find(ctx, &plan)
	if err == nil && !found {
		resp.Diagnostics.AddError("Could not read database user after the update", "AQS Cloud does not list user "+plan.Name.ValueString()+".")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read database user after the update", err.Error())
		return
	}
	plan.apply(ctx, user, &resp.Diagnostics)
	plan.Password = state.Password
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.DeleteDatabaseUser(ctx, state.ProjectID.ValueString(), state.InstanceID.ValueString(), state.Name.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete database user", err.Error())
	}
}

func (r *databaseUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 3)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/instance_id/user_name.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("instance_id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), parts[2])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
