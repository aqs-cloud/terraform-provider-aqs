package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*realtimeServerResource)(nil)
	_ resource.ResourceWithConfigure   = (*realtimeServerResource)(nil)
	_ resource.ResourceWithImportState = (*realtimeServerResource)(nil)
)

type realtimeServerResource struct {
	api *client.Client
}

type realtimeServerModel struct {
	ID                 types.String  `tfsdk:"id"`
	ProjectID          types.String  `tfsdk:"project_id"`
	Name               types.String  `tfsdk:"name"`
	CPU                types.Float64 `tfsdk:"cpu"`
	MemoryMiB          types.Int64   `tfsdk:"memory_mib"`
	StorageGiB         types.Int64   `tfsdk:"storage_gib"`
	DeletionProtection types.Bool    `tfsdk:"deletion_protection"`
	InitialAppID       types.String  `tfsdk:"initial_app_id"`
	Status             types.String  `tfsdk:"status"`
	Host               types.String  `tfsdk:"host"`
	WSURL              types.String  `tfsdk:"ws_url"`
	HTTPURL            types.String  `tfsdk:"http_url"`
}

func newRealtimeServerResource() resource.Resource { return &realtimeServerResource{} }

func (r *realtimeServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_realtime_server"
}

func (r *realtimeServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A managed realtime (WebSocket) server, compatible with Pusher Channels. " +
			"It must live in an `aqs_project` with `type = \"managed\"` and `managed_service = \"realtime\"`. " +
			"Creating or resizing it accepts the hourly price AQS Cloud quotes for the chosen size. " +
			"AQS Cloud creates a first app named `production` with the server; add more with `aqs_realtime_app`.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Server ID."),
			"project_id": parentAttribute("The `managed` project the server belongs to."),
			"name":       schema.StringAttribute{Required: true, MarkdownDescription: "Server name. It can be changed in place."},
			"cpu":        schema.Float64Attribute{Required: true, MarkdownDescription: "vCPUs. Changing it resizes the server in place."},
			"memory_mib": schema.Int64Attribute{Required: true, MarkdownDescription: "Memory in MiB, at least 512. Changing it resizes the server in place."},
			"storage_gib": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(1),
				MarkdownDescription: "Disk in GiB, used for durable message history. Defaults to 1.",
			},
			"deletion_protection": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "While `true`, AQS Cloud refuses to delete the server. Defaults to `false`.",
			},
			"initial_app_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "ID of the app AQS Cloud created with the server. To manage that app, import it into an `aqs_realtime_app`. Empty for an imported server.",
				PlanModifiers:       []planmodifier.String{useStateForUnknownString()},
			},
			"status":   computedString("Server status, such as `running`."),
			"host":     computedString("Hostname clients connect to."),
			"ws_url":   computedString("WebSocket URL."),
			"http_url": computedString("URL of the server's HTTP API, used to publish events."),
		},
	}
}

func (r *realtimeServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *realtimeServerModel) size() client.ManagedSize {
	return client.ManagedSize{CPU: m.CPU.ValueFloat64(), MemoryMiB: float64(m.MemoryMiB.ValueInt64()), StorageGiB: float64(m.StorageGiB.ValueInt64())}
}

// refresh reads the server and how to connect to it into the model.
func (r *realtimeServerResource) refresh(ctx context.Context, m *realtimeServerModel, diags *diag.Diagnostics) (client.ManagedInstance, error) {
	projectID, id := m.ProjectID.ValueString(), m.ID.ValueString()
	instance, err := r.api.GetManagedInstance(ctx, projectID, id)
	if err != nil {
		return instance, err
	}
	m.Name = types.StringValue(instance.Name)
	m.CPU = types.Float64Value(instance.Size.CPU)
	m.MemoryMiB = types.Int64Value(int64(instance.Size.MemoryMiB))
	m.StorageGiB = types.Int64Value(int64(instance.Size.StorageGiB))
	m.DeletionProtection = types.BoolValue(instance.DeletionProtection)
	m.Status = types.StringValue(instance.Status)
	if instance.Status == "deleted" || instance.Status == "deleting" {
		return instance, nil
	}
	connection, err := r.api.GetRealtimeConnection(ctx, projectID, id)
	if err != nil {
		diags.AddWarning("Could not read how to connect to the realtime server", err.Error())
		connection = client.RealtimeConnection{}
	}
	m.Host, m.WSURL, m.HTTPURL = stringOrNull(connection.Host), stringOrNull(connection.WSURL), stringOrNull(connection.HTTPURL)
	return instance, nil
}

func (r *realtimeServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan realtimeServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := plan.ProjectID.ValueString()
	quote, err := r.api.EstimateManagedPrice(ctx, plan.size())
	if err != nil {
		resp.Diagnostics.AddError("Could not get a price for the realtime server", err.Error())
		return
	}
	key, err := newIdempotencyKey()
	if err != nil {
		resp.Diagnostics.AddError("Could not create an idempotency key", err.Error())
		return
	}
	id, operationID, appID, err := r.api.CreateRealtimeServer(ctx, projectID, client.CreateManagedInstanceInput{
		Name: plan.Name.ValueString(), Size: plan.size(), QuotedHourlyTotal: quote, IdempotencyKey: key,
	}, "")
	if err != nil {
		resp.Diagnostics.AddError("Could not create realtime server", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	plan.InitialAppID = stringOrNull(appID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), plan.Name)...)

	if err := waitManagedOperation(ctx, r.api, projectID, id, operationID); err != nil {
		resp.Diagnostics.AddError("The realtime server was created but did not become ready", err.Error())
		return
	}
	if plan.DeletionProtection.ValueBool() {
		if err := r.api.SetManagedDeletionProtection(ctx, projectID, id, true); err != nil {
			resp.Diagnostics.AddError("Could not turn on deletion protection", err.Error())
			return
		}
	}
	if _, err := r.refresh(ctx, &plan, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("The realtime server was created but could not be read", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *realtimeServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state realtimeServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	instance, err := r.refresh(ctx, &state, &resp.Diagnostics)
	if client.IsNotFound(err) || (err == nil && (instance.Status == "deleted" || instance.Status == "deleting")) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read realtime server", err.Error())
		return
	}
	if instance.Service != "realtime" {
		resp.Diagnostics.AddError("Not a realtime server", "Instance "+instance.ID+" is a "+instance.Service+" instance.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *realtimeServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state realtimeServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	if !plan.Name.Equal(state.Name) {
		if err := r.api.RenameManagedInstance(ctx, projectID, id, plan.Name.ValueString()); err != nil {
			resp.Diagnostics.AddError("Could not rename realtime server", err.Error())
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
			err = waitManagedOperation(ctx, r.api, projectID, id, operationID)
		}
		if err != nil {
			resp.Diagnostics.AddError("Could not resize realtime server", err.Error())
			return
		}
	}
	if !plan.DeletionProtection.Equal(state.DeletionProtection) {
		if err := r.api.SetManagedDeletionProtection(ctx, projectID, id, plan.DeletionProtection.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Could not change deletion protection", err.Error())
			return
		}
	}
	if _, err := r.refresh(ctx, &plan, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Could not read realtime server after the update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *realtimeServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state realtimeServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := deleteManagedInstance(ctx, r.api, state.ProjectID.ValueString(), state.ID.ValueString(), state.Name.ValueString()); err != nil {
		resp.Diagnostics.AddError("Could not delete realtime server", err.Error())
	}
}

func (r *realtimeServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "id")
}
