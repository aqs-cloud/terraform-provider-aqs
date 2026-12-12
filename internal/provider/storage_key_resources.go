package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

// --- S3 access keys ---

var (
	_ resource.Resource              = (*storageAccessKeyResource)(nil)
	_ resource.ResourceWithConfigure = (*storageAccessKeyResource)(nil)
)

type storageAccessKeyResource struct {
	api *client.Client
}

type storageAccessKeyModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	Permission types.String `tfsdk:"permission"`
	Bucket     types.String `tfsdk:"bucket"`
	AccessKey  types.String `tfsdk:"access_key"`
	SecretKey  types.String `tfsdk:"secret_key"`
}

func newStorageAccessKeyResource() resource.Resource { return &storageAccessKeyResource{} }

func (r *storageAccessKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_storage_access_key"
}

func (r *storageAccessKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An S3 access key for the buckets of a `storage` project. Every change replaces the key. The secret is only shown at creation, so a key cannot be imported.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Same as `access_key`."),
			"project_id": parentAttribute("The `storage` project the key belongs to."),
			"name":       parentAttribute("Key name."),
			"permission": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("readwrite"),
				MarkdownDescription: "`readwrite` (default) or `read`. Changing it replaces the key.",
				Validators:          []validator.String{stringvalidator.OneOf("read", "readwrite")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"bucket": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Name of the only bucket the key can use. Without it the key works on every bucket of the project. Changing it replaces the key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"access_key": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Access key ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"secret_key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret access key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *storageAccessKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *storageAccessKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan storageAccessKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := r.api.CreateStorageAccessKey(ctx, plan.ProjectID.ValueString(), plan.Name.ValueString(), plan.Permission.ValueString(), plan.Bucket.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not create storage access key", err.Error())
		return
	}
	plan.ID = types.StringValue(key.AccessKey)
	plan.AccessKey = types.StringValue(key.AccessKey)
	plan.SecretKey = types.StringValue(key.SecretKey)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *storageAccessKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state storageAccessKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys, err := r.api.ListStorageAccessKeys(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read storage access key", err.Error())
		return
	}
	for _, key := range keys {
		if key.AccessKey != state.ID.ValueString() || key.RevokedAt != "" {
			continue
		}
		state.Name = types.StringValue(key.Name)
		state.Permission = types.StringValue(key.Permission)
		state.Bucket = stringOrNull(key.BucketScope)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	resp.State.RemoveResource(ctx)
}

func (r *storageAccessKeyResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Storage access keys cannot be changed", "Every change replaces the key. This is a bug in the provider.")
}

func (r *storageAccessKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state storageAccessKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.RevokeStorageAccessKey(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not revoke storage access key", err.Error())
	}
}

// --- storage API keys ---

var (
	_ resource.Resource              = (*storageAPIKeyResource)(nil)
	_ resource.ResourceWithConfigure = (*storageAPIKeyResource)(nil)
)

type storageAPIKeyResource struct {
	api *client.Client
}

type storageAPIKeyModel struct {
	ID            types.String `tfsdk:"id"`
	ProjectID     types.String `tfsdk:"project_id"`
	Name          types.String `tfsdk:"name"`
	Bucket        types.String `tfsdk:"bucket"`
	ExpiresInDays types.Int64  `tfsdk:"expires_in_days"`
	Key           types.String `tfsdk:"key"`
	ExpiresAt     types.String `tfsdk:"expires_at"`
}

func newStorageAPIKeyResource() resource.Resource { return &storageAPIKeyResource{} }

func (r *storageAPIKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_storage_api_key"
}

func (r *storageAPIKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A key for the storage HTTP API of a `storage` project (uploads, assets and media). For S3 clients use `aqs_storage_access_key`. Every change replaces the key, and a key cannot be imported.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Key ID."),
			"project_id": parentAttribute("The `storage` project the key belongs to."),
			"name":       parentAttribute("Key name."),
			"bucket": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Name of the only bucket the key can use. Changing it replaces the key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"expires_in_days": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Days until the key expires, counted from its creation. Without it the key does not expire. Changing it replaces the key.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace()},
			},
			"key": schema.StringAttribute{
				Computed:            true,
				Sensitive:           true,
				MarkdownDescription: "The key.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"expires_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the key expires, if it does.",
				PlanModifiers:       []planmodifier.String{useStateForUnknownString()},
			},
		},
	}
}

func (r *storageAPIKeyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *storageAPIKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan storageAPIKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, err := r.api.CreateStorageAPIKey(ctx, plan.ProjectID.ValueString(), plan.Name.ValueString(), plan.Bucket.ValueString(), plan.ExpiresInDays.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Could not create storage API key", err.Error())
		return
	}
	plan.ID = types.StringValue(key.ID)
	plan.Key = types.StringValue(key.Key)
	plan.ExpiresAt = stringOrNull(key.ExpiresAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *storageAPIKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state storageAPIKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys, err := r.api.ListStorageAPIKeys(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read storage API key", err.Error())
		return
	}
	for _, key := range keys {
		if key.ID != state.ID.ValueString() || key.RevokedAt != "" {
			continue
		}
		state.Name = types.StringValue(key.Name)
		state.Bucket = stringOrNull(key.BucketName)
		state.ExpiresAt = stringOrNull(key.ExpiresAt)
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	resp.State.RemoveResource(ctx)
}

func (r *storageAPIKeyResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Storage API keys cannot be changed", "Every change replaces the key. This is a bug in the provider.")
}

func (r *storageAPIKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state storageAPIKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.RevokeStorageAPIKey(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not revoke storage API key", err.Error())
	}
}
