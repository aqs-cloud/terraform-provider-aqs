package provider

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

// Actions are one-off operations that are not a setting of a resource.
// Terraform 1.14 and later runs them from an action_trigger or with
// "terraform apply -invoke".

// --- aqs_box_reboot ---

var (
	_ action.Action              = (*boxRebootAction)(nil)
	_ action.ActionWithConfigure = (*boxRebootAction)(nil)
)

type boxRebootAction struct {
	api *client.Client
}

type boxRebootModel struct {
	ProjectID types.String `tfsdk:"project_id"`
	BoxID     types.String `tfsdk:"box_id"`
}

func newBoxRebootAction() action.Action { return &boxRebootAction{} }

func (a *boxRebootAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box_reboot"
}

func (a *boxRebootAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reboots a running Box and waits until it is running again.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{Required: true, MarkdownDescription: "The `box` project of the Box."},
			"box_id":     schema.StringAttribute{Required: true, MarkdownDescription: "Box to reboot."},
		},
	}
}

func (a *boxRebootAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (a *boxRebootAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config boxRebootModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, boxID := config.ProjectID.ValueString(), config.BoxID.ValueString()
	operationID, err := a.api.ControlBox(ctx, projectID, boxID, "reboot")
	if err != nil {
		resp.Diagnostics.AddError("Could not reboot the Box", err.Error())
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: "Reboot requested, waiting for the Box to come back"})
	if err := waitBoxOperation(ctx, a.api, projectID, operationID); err != nil {
		resp.Diagnostics.AddError("The Box did not finish rebooting", err.Error())
		return
	}
	err = waitUntil(ctx, shortWait, "Box "+boxID+" to be running", func() (bool, error) {
		_, _ = a.api.SyncBox(ctx, projectID, boxID)
		box, found, err := findBox(ctx, a.api, projectID, boxID)
		return err == nil && found && box.Status == "running", err
	})
	if err != nil {
		resp.Diagnostics.AddError("The Box did not come back after the reboot", err.Error())
	}
}

// --- aqs_managed_instance_upgrade ---

var (
	_ action.Action              = (*managedUpgradeAction)(nil)
	_ action.ActionWithConfigure = (*managedUpgradeAction)(nil)
)

type managedUpgradeAction struct {
	api *client.Client
}

type managedUpgradeModel struct {
	ProjectID  types.String `tfsdk:"project_id"`
	InstanceID types.String `tfsdk:"instance_id"`
}

func newManagedUpgradeAction() action.Action { return &managedUpgradeAction{} }

func (a *managedUpgradeAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_managed_instance_upgrade"
}

func (a *managedUpgradeAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Moves a database instance or realtime server to the newest release of the version it already runs (for example the latest PostgreSQL 17 build). It does nothing when the instance is up to date. AQS Cloud has no API to move an instance to another major version.",
		Attributes: map[string]schema.Attribute{
			"project_id":  schema.StringAttribute{Required: true, MarkdownDescription: "The `managed` project of the instance."},
			"instance_id": schema.StringAttribute{Required: true, MarkdownDescription: "ID of an `aqs_database_instance` or `aqs_realtime_server`."},
		},
	}
}

func (a *managedUpgradeAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (a *managedUpgradeAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config managedUpgradeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, instanceID := config.ProjectID.ValueString(), config.InstanceID.ValueString()
	operationID, err := a.api.UpgradeManagedInstance(ctx, projectID, instanceID)
	var apiErr *client.APIError
	if errors.As(err, &apiErr) && apiErr.Code == "MANAGED_UP_TO_DATE" {
		resp.SendProgress(action.InvokeProgressEvent{Message: "The instance is already up to date"})
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not upgrade the instance", err.Error())
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: "Upgrade started"})
	if err := waitManagedOperation(ctx, a.api, projectID, instanceID, operationID); err != nil {
		resp.Diagnostics.AddError("The upgrade did not finish", err.Error())
	}
}
