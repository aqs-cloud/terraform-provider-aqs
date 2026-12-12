package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*databaseInstanceResource)(nil)
	_ resource.ResourceWithConfigure   = (*databaseInstanceResource)(nil)
	_ resource.ResourceWithImportState = (*databaseInstanceResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*databaseInstanceResource)(nil)
)

type databaseInstanceResource struct {
	api *client.Client
}

type databaseInstanceModel struct {
	ID                  types.String  `tfsdk:"id"`
	ProjectID           types.String  `tfsdk:"project_id"`
	Name                types.String  `tfsdk:"name"`
	Engine              types.String  `tfsdk:"engine"`
	Version             types.String  `tfsdk:"version"`
	CPU                 types.Float64 `tfsdk:"cpu"`
	MemoryMiB           types.Int64   `tfsdk:"memory_mib"`
	StorageGiB          types.Int64   `tfsdk:"storage_gib"`
	PublicAccess        types.Bool    `tfsdk:"public_access"`
	DeletionProtection  types.Bool    `tfsdk:"deletion_protection"`
	DefaultDatabaseName types.String  `tfsdk:"default_database_name"`
	AdminUsername       types.String  `tfsdk:"admin_username"`
	AdminPassword       types.String  `tfsdk:"admin_password"`
	Host                types.String  `tfsdk:"host"`
	Port                types.Int64   `tfsdk:"port"`
	Status              types.String  `tfsdk:"status"`
}

func newDatabaseInstanceResource() resource.Resource { return &databaseInstanceResource{} }

func (r *databaseInstanceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database_instance"
}

func (r *databaseInstanceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A managed database server (PostgreSQL, MySQL or libSQL). " +
			"It must live in an `aqs_project` with `type = \"managed\"` and `managed_service = \"database\"`. " +
			"Creating or resizing it accepts the hourly price AQS Cloud quotes for the chosen size.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Instance ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "The `managed` project the instance belongs to. Changing it replaces the instance and **loses its data**.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Instance name. It can be changed in place.",
			},
			"engine": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "`postgresql`, `mysql` or `libsql`. Changing it replaces the instance and **loses its data**.",
				Validators:          []validator.String{stringvalidator.OneOf("postgresql", "mysql", "libsql")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"version": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Engine version ID, such as `8.4` for MySQL. When omitted, the provider uses the version AQS Cloud's catalog marks as the default. It cannot be changed after creation; the `aqs_managed_instance_upgrade` action moves an instance to the newest release of its version.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"cpu": schema.Float64Attribute{
				Required:            true,
				MarkdownDescription: "vCPUs. Changing it resizes the instance in place.",
			},
			"memory_mib": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Memory in MiB. Changing it resizes the instance in place.",
			},
			"storage_gib": schema.Int64Attribute{
				Required:            true,
				MarkdownDescription: "Disk in GiB. Changing it resizes the instance in place.",
			},
			"public_access": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Allow connections from the internet. Defaults to `false`.",
			},
			"deletion_protection": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Refuse to delete the instance. Set it to `false` and apply before destroying. Defaults to `false`.",
			},
			"default_database_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Name of the database created with the instance. Changing it replaces the instance and **loses its data**.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"admin_username": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Name of the admin user. Changing it replaces the instance and **loses its data**.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"admin_password": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Password of the admin user, read once when the instance is created or imported. Not set for `libsql`, which uses tokens.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"host": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Hostname to connect to.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"port": schema.Int64Attribute{
				Computed:            true,
				MarkdownDescription: "Port to connect to.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Instance status, such as `running`.",
			},
		},
	}
}

// ModifyPlan marks the address as unknown when public access changes: AQS
// Cloud gives a public instance another host and port.
func (r *databaseInstanceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state databaseInstanceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || plan.PublicAccess.Equal(state.PublicAccess) {
		return
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("host"), types.StringUnknown())...)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("port"), types.Int64Unknown())...)
}

func (r *databaseInstanceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *databaseInstanceModel) size() client.ManagedSize {
	return client.ManagedSize{
		CPU:        m.CPU.ValueFloat64(),
		MemoryMiB:  float64(m.MemoryMiB.ValueInt64()),
		StorageGiB: float64(m.StorageGiB.ValueInt64()),
	}
}

func (r *databaseInstanceResource) waitOperation(ctx context.Context, projectID, instanceID, operationID string) error {
	return waitManagedOperation(ctx, r.api, projectID, instanceID, operationID)
}

func (m *databaseInstanceModel) apply(instance client.ManagedInstance) {
	m.ID = types.StringValue(instance.ID)
	m.Name = types.StringValue(instance.Name)
	m.Engine = types.StringValue(instance.Engine)
	m.Version = types.StringValue(instance.Version)
	m.CPU = types.Float64Value(instance.Size.CPU)
	m.MemoryMiB = types.Int64Value(int64(math.Round(instance.Size.MemoryMiB)))
	m.StorageGiB = types.Int64Value(int64(math.Round(instance.Size.StorageGiB)))
	m.PublicAccess = types.BoolValue(instance.PublicAccess)
	m.DeletionProtection = types.BoolValue(instance.DeletionProtection)
	m.DefaultDatabaseName = stringOrNull(instance.DefaultDatabase)
	m.AdminUsername = stringOrNull(instance.AdminUsername)
	m.Status = types.StringValue(instance.Status)
	m.Host, m.Port = types.StringNull(), types.Int64Null()
	if instance.Endpoint != nil {
		m.Host = stringOrNull(instance.Endpoint.Host)
		if instance.Endpoint.Port != 0 {
			m.Port = types.Int64Value(int64(instance.Endpoint.Port))
		}
	}
}

// revealPassword fills admin_password for engines that have one.
func (r *databaseInstanceResource) revealPassword(ctx context.Context, m *databaseInstanceModel) error {
	if m.Engine.ValueString() == "libsql" {
		m.AdminPassword = types.StringNull()
		return nil
	}
	password, err := r.api.RevealManagedPassword(ctx, m.ProjectID.ValueString(), m.ID.ValueString())
	if err != nil {
		return err
	}
	m.AdminPassword = stringOrNull(password)
	return nil
}

func newIdempotencyKey() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "tf-" + hex.EncodeToString(raw), nil
}

func (r *databaseInstanceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseInstanceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := plan.ProjectID.ValueString()

	quote, err := r.api.EstimateManagedPrice(ctx, plan.size())
	if err != nil {
		resp.Diagnostics.AddError("Could not get a price for the database instance", err.Error())
		return
	}
	key, err := newIdempotencyKey()
	if err != nil {
		resp.Diagnostics.AddError("Could not create an idempotency key", err.Error())
		return
	}
	version := plan.Version.ValueString()
	if version == "" {
		if version, err = r.api.DefaultManagedVersion(ctx, plan.Engine.ValueString()); err != nil {
			resp.Diagnostics.AddError("Could not find the default version of the engine", err.Error())
			return
		}
	}
	id, operationID, err := r.api.CreateManagedInstance(ctx, projectID, client.CreateManagedInstanceInput{
		Name:                plan.Name.ValueString(),
		Service:             "database",
		Engine:              plan.Engine.ValueString(),
		Version:             version,
		Size:                plan.size(),
		PublicAccess:        plan.PublicAccess.ValueBool(),
		DefaultDatabaseName: plan.DefaultDatabaseName.ValueString(),
		AdminUsername:       plan.AdminUsername.ValueString(),
		QuotedHourlyTotal:   quote,
		IdempotencyKey:      key,
	})
	if err != nil {
		resp.Diagnostics.AddError("Could not create database instance", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), plan.Name)...)

	if err := r.waitOperation(ctx, projectID, id, operationID); err != nil {
		resp.Diagnostics.AddError("Database instance was created but did not become ready", err.Error())
		return
	}
	if plan.DeletionProtection.ValueBool() {
		if err := r.api.SetManagedDeletionProtection(ctx, projectID, id, true); err != nil {
			resp.Diagnostics.AddError("Could not turn on deletion protection", err.Error())
			return
		}
	}
	instance, err := r.api.GetManagedInstance(ctx, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("Database instance was created but could not be read", err.Error())
		return
	}
	plan.apply(instance)
	if err := r.revealPassword(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Database instance was created but its password could not be read", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseInstanceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseInstanceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	instance, err := r.api.GetManagedInstance(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && (instance.Status == "deleted" || instance.Status == "deleting")) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read database instance", err.Error())
		return
	}
	state.apply(instance)
	// An imported instance has no password in state yet.
	if state.AdminPassword.IsNull() && instance.Status == "running" {
		if err := r.revealPassword(ctx, &state); err != nil {
			resp.Diagnostics.AddWarning("Could not read the database admin password", err.Error())
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *databaseInstanceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state databaseInstanceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()

	if !plan.Version.Equal(state.Version) {
		resp.Diagnostics.AddAttributeError(path.Root("version"), "Version upgrades are not supported",
			"AQS Cloud has no API to move a database instance to another version. Create a new instance with the new version and move the data, or set version back to "+state.Version.ValueString()+".")
		return
	}
	if !plan.Name.Equal(state.Name) {
		if err := r.api.RenameManagedInstance(ctx, projectID, id, plan.Name.ValueString()); err != nil {
			resp.Diagnostics.AddError("Could not rename database instance", err.Error())
			return
		}
	}
	if !plan.CPU.Equal(state.CPU) || !plan.MemoryMiB.Equal(state.MemoryMiB) || !plan.StorageGiB.Equal(state.StorageGiB) {
		quote, err := r.api.EstimateManagedPrice(ctx, plan.size())
		if err != nil {
			resp.Diagnostics.AddError("Could not get a price for the new size", err.Error())
			return
		}
		operationID, err := r.api.ResizeManagedInstance(ctx, projectID, id, plan.size(), quote)
		if err == nil {
			err = r.waitOperation(ctx, projectID, id, operationID)
		}
		if err != nil {
			resp.Diagnostics.AddError("Could not resize database instance", err.Error())
			return
		}
	}
	if !plan.PublicAccess.Equal(state.PublicAccess) {
		operationID, err := r.api.SetManagedPublicAccess(ctx, projectID, id, plan.PublicAccess.ValueBool())
		if err == nil {
			err = r.waitOperation(ctx, projectID, id, operationID)
		}
		if err != nil {
			resp.Diagnostics.AddError("Could not change public access", err.Error())
			return
		}
	}
	if !plan.DeletionProtection.Equal(state.DeletionProtection) {
		if err := r.api.SetManagedDeletionProtection(ctx, projectID, id, plan.DeletionProtection.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Could not change deletion protection", err.Error())
			return
		}
	}

	instance, err := r.api.GetManagedInstance(ctx, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("Could not read database instance after the update", err.Error())
		return
	}
	plan.apply(instance)
	plan.AdminPassword = state.AdminPassword
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *databaseInstanceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseInstanceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	operationID, err := r.api.DeleteManagedInstance(ctx, projectID, id, state.Name.ValueString())
	if client.IsNotFound(err) {
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not delete database instance", err.Error())
		return
	}
	if err := r.waitOperation(ctx, projectID, id, operationID); err != nil {
		resp.Diagnostics.AddError("Database instance deletion did not finish", err.Error())
		return
	}
	// The project can only be deleted once the instance is gone.
	err = waitUntil(ctx, longWait, "database instance "+id+" to be deleted", func() (bool, error) {
		instance, err := r.api.GetManagedInstance(ctx, projectID, id)
		if client.IsNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		return instance.Status == "deleted", nil
	})
	if err != nil {
		resp.Diagnostics.AddError("Database instance deletion did not finish", err.Error())
	}
}

func (r *databaseInstanceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 2)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/instance_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
