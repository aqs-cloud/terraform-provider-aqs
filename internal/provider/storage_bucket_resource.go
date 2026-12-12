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
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                = (*storageBucketResource)(nil)
	_ resource.ResourceWithConfigure   = (*storageBucketResource)(nil)
	_ resource.ResourceWithImportState = (*storageBucketResource)(nil)
)

type storageBucketResource struct {
	api *client.Client
}

type storageBucketModel struct {
	ID                    types.String `tfsdk:"id"`
	ProjectID             types.String `tfsdk:"project_id"`
	Name                  types.String `tfsdk:"name"`
	Versioning            types.String `tfsdk:"versioning"`
	ImageRetentionSeconds types.Int64  `tfsdk:"image_retention_seconds"`
	CreatedAt             types.String `tfsdk:"created_at"`
}

func newStorageBucketResource() resource.Resource { return &storageBucketResource{} }

func (r *storageBucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_storage_bucket"
}

func (r *storageBucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An object storage bucket. Buckets live in a project of type `storage`.",
		Attributes: map[string]schema.Attribute{
			"id":         idAttribute("Bucket ID."),
			"project_id": parentAttribute("The `storage` project the bucket belongs to."),
			"name":       parentAttribute("Bucket name."),
			"versioning": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("disabled"),
				MarkdownDescription: "Object versioning: `disabled` (default), `enabled` or `suspended`.",
				Validators:          []validator.String{stringvalidator.OneOf("disabled", "enabled", "suspended")},
			},
			"image_retention_seconds": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "How long generated image variants are kept, in seconds. AQS Cloud sets a default.",
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the bucket was created.",
				PlanModifiers:       []planmodifier.String{useStateForUnknownString()},
			},
		},
	}
}

func (r *storageBucketResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *storageBucketModel) apply(bucket client.Bucket) {
	m.ID = types.StringValue(bucket.ID)
	m.Name = types.StringValue(bucket.Name)
	m.Versioning = types.StringValue(bucket.Versioning)
	m.ImageRetentionSeconds = types.Int64Value(bucket.ImageRetentionSeconds)
	m.CreatedAt = types.StringValue(bucket.CreatedAt)
}

// retention is the retention to send, or nil to leave it to the API.
func (m *storageBucketModel) retention() *int64 {
	if m.ImageRetentionSeconds.IsNull() || m.ImageRetentionSeconds.IsUnknown() {
		return nil
	}
	return m.ImageRetentionSeconds.ValueInt64Pointer()
}

func (r *storageBucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan storageBucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, name := plan.ProjectID.ValueString(), plan.Name.ValueString()
	bucket, err := r.api.CreateBucket(ctx, projectID, name)
	if err != nil {
		resp.Diagnostics.AddError("Could not create bucket", err.Error())
		return
	}
	if plan.Versioning.ValueString() != bucket.Versioning || plan.retention() != nil {
		updated, err := r.api.UpdateBucket(ctx, projectID, name, plan.Versioning.ValueString(), plan.retention())
		if err != nil {
			plan.apply(bucket)
			resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
			resp.Diagnostics.AddError("The bucket was created but its settings could not be applied", err.Error())
			return
		}
		bucket = updated
	}
	plan.apply(bucket)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *storageBucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state storageBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	buckets, err := r.api.ListBuckets(ctx, state.ProjectID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read bucket", err.Error())
		return
	}
	for _, bucket := range buckets {
		if bucket.Name == state.Name.ValueString() {
			state.apply(bucket)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *storageBucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan storageBucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	bucket, err := r.api.UpdateBucket(ctx, plan.ProjectID.ValueString(), plan.Name.ValueString(), plan.Versioning.ValueString(), plan.retention())
	if err != nil {
		resp.Diagnostics.AddError("Could not update bucket", err.Error())
		return
	}
	plan.apply(bucket)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *storageBucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state storageBucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.api.DeleteBucket(ctx, state.ProjectID.ValueString(), state.Name.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not delete bucket", err.Error()+"\n\nA bucket must be empty before it can be deleted.")
	}
}

func (r *storageBucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "project_id", "name")
}
