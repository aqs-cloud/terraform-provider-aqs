package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*realtimeAppResource)(nil)
	_ resource.ResourceWithConfigure   = (*realtimeAppResource)(nil)
	_ resource.ResourceWithImportState = (*realtimeAppResource)(nil)
)

type realtimeAppResource struct {
	api *client.Client
}

type realtimeAppModel struct {
	ID                        types.String `tfsdk:"id"`
	ProjectID                 types.String `tfsdk:"project_id"`
	ServerID                  types.String `tfsdk:"server_id"`
	Name                      types.String `tfsdk:"name"`
	Enabled                   types.Bool   `tfsdk:"enabled"`
	AllowedOrigins            types.List   `tfsdk:"allowed_origins"`
	ClientEvents              types.Bool   `tfsdk:"client_events"`
	RequireUserAuthentication types.Bool   `tfsdk:"require_user_authentication"`
	MaxConnections            types.Int64  `tfsdk:"max_connections"`
	Key                       types.String `tfsdk:"key"`
	Secret                    types.String `tfsdk:"secret"`
}

func newRealtimeAppResource() resource.Resource { return &realtimeAppResource{} }

func (r *realtimeAppResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_realtime_app"
}

func (r *realtimeAppResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An app on an `aqs_realtime_server`. Clients connect with the app's `key`; servers publish with `key` and `secret`. Settings not listed here keep the values AQS Cloud or the dashboard gave them.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("App ID."),
			"project_id": parentAttribute("The `managed` project of the server."),
			"server_id":  parentAttribute("Realtime server the app runs on."),
			"name":       schema.StringAttribute{Required: true, MarkdownDescription: "App name."},
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Whether the app accepts connections. Defaults to `true`.",
			},
			"allowed_origins": schema.ListAttribute{
				Optional:            true,
				ElementType:         types.StringType,
				MarkdownDescription: "Browser origins allowed to connect, such as `https://app.example.com`. Any origin may connect when the list is empty.",
			},
			"client_events": schema.BoolAttribute{
				Optional: true, Computed: true, PlanModifiers: keep,
				MarkdownDescription: "Let clients send events to each other on private and presence channels.",
			},
			"require_user_authentication": schema.BoolAttribute{
				Optional: true, Computed: true, PlanModifiers: keep,
				MarkdownDescription: "Require every connection to sign in as a user.",
			},
			"max_connections": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Most simultaneous connections the app accepts.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"key": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "App key, safe to ship to clients.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"secret": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret of the app key, for servers that publish events.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *realtimeAppResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// settings are the settings the configuration decides; unknown ones are left out.
func (m *realtimeAppModel) settings(ctx context.Context, diags *diag.Diagnostics) client.RealtimeAppSettings {
	settings := client.RealtimeAppSettings{AllowedOrigins: stringList(ctx, m.AllowedOrigins, diags)}
	if settings.AllowedOrigins == nil {
		settings.AllowedOrigins = []string{}
	}
	if !m.ClientEvents.IsNull() && !m.ClientEvents.IsUnknown() {
		settings.ClientEvents = m.ClientEvents.ValueBoolPointer()
	}
	if !m.RequireUserAuthentication.IsNull() && !m.RequireUserAuthentication.IsUnknown() {
		settings.RequireUserAuthentication = m.RequireUserAuthentication.ValueBoolPointer()
	}
	if !m.MaxConnections.IsNull() && !m.MaxConnections.IsUnknown() {
		settings.MaxConnections = m.MaxConnections.ValueInt64Pointer()
	}
	return settings
}

func (m *realtimeAppModel) apply(ctx context.Context, app client.RealtimeApp, diags *diag.Diagnostics) {
	m.ID = types.StringValue(app.AppID)
	m.Name = types.StringValue(app.Name)
	m.Enabled = types.BoolValue(app.Enabled)
	m.AllowedOrigins = listValue(ctx, app.Settings.AllowedOrigins, m.AllowedOrigins, diags)
	m.ClientEvents = types.BoolPointerValue(app.Settings.ClientEvents)
	m.RequireUserAuthentication = types.BoolPointerValue(app.Settings.RequireUserAuthentication)
	m.MaxConnections = types.Int64PointerValue(app.Settings.MaxConnections)
	if key, ok := app.ActiveKey(); ok {
		m.Key = types.StringValue(key.Key)
	}
}

// revealSecret fills key and secret from the app's active key.
func (r *realtimeAppResource) revealSecret(ctx context.Context, m *realtimeAppModel, app client.RealtimeApp) error {
	key, ok := app.ActiveKey()
	if !ok {
		m.Key, m.Secret = types.StringNull(), types.StringNull()
		return nil
	}
	secret, err := r.api.RevealRealtimeKey(ctx, m.ProjectID.ValueString(), m.ServerID.ValueString(), app.AppID, key.ID)
	if err != nil {
		return err
	}
	m.Key, m.Secret = types.StringValue(key.Key), stringOrNull(secret)
	return nil
}

func (r *realtimeAppResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan realtimeAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	settings := plan.settings(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, serverID := plan.ProjectID.ValueString(), plan.ServerID.ValueString()
	app, secret, err := r.api.CreateRealtimeApp(ctx, projectID, serverID, plan.Name.ValueString(), settings)
	if err != nil {
		resp.Diagnostics.AddError("Could not create realtime app", err.Error())
		return
	}
	wantEnabled := plan.Enabled.ValueBool()
	plan.apply(ctx, app, &resp.Diagnostics)
	plan.Secret = stringOrNull(secret)
	if !wantEnabled {
		if err := r.api.UpdateRealtimeApp(ctx, projectID, serverID, app.AppID, app.Name, false); err != nil {
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("The realtime app was created but could not be disabled", err.Error())
			return
		}
		plan.Enabled = types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *realtimeAppResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state realtimeAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, err := r.api.GetRealtimeApp(ctx, state.ProjectID.ValueString(), state.ServerID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read realtime app", err.Error())
		return
	}
	previousKey := state.Key
	state.apply(ctx, app, &resp.Diagnostics)
	// An imported app, or one whose key was rotated, has no matching secret in state.
	if state.Secret.IsNull() || !state.Key.Equal(previousKey) {
		if err := r.revealSecret(ctx, &state, app); err != nil {
			resp.Diagnostics.AddWarning("Could not read the realtime app's secret", err.Error())
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *realtimeAppResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state realtimeAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	settings := plan.settings(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, serverID, id := state.ProjectID.ValueString(), state.ServerID.ValueString(), state.ID.ValueString()
	if !plan.Name.Equal(state.Name) || !plan.Enabled.Equal(state.Enabled) {
		if err := r.api.UpdateRealtimeApp(ctx, projectID, serverID, id, plan.Name.ValueString(), plan.Enabled.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Could not update realtime app", err.Error())
			return
		}
	}
	app, err := r.api.GetRealtimeApp(ctx, projectID, serverID, id)
	if err == nil {
		if err = r.api.UpdateRealtimeAppSettings(ctx, projectID, serverID, id, settings, app.SettingsRevision); err == nil {
			app, err = r.api.GetRealtimeApp(ctx, projectID, serverID, id)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not update the realtime app's settings", err.Error())
		return
	}
	plan.apply(ctx, app, &resp.Diagnostics)
	plan.Secret = state.Secret
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *realtimeAppResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state realtimeAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.DeleteRealtimeApp(ctx, state.ProjectID.ValueString(), state.ServerID.ValueString(), state.ID.ValueString(), state.Name.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete realtime app", err.Error())
	}
}

func (r *realtimeAppResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "server_id", "id")
}
