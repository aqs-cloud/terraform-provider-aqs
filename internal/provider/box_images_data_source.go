package provider

import (
	"context"
	"math"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var _ datasource.DataSourceWithConfigure = (*boxImagesDataSource)(nil)

type boxImagesDataSource struct {
	api *client.Client
}

type boxImagesModel struct {
	ProjectID types.String    `tfsdk:"project_id"`
	Images    []boxImageModel `tfsdk:"images"`
}

type boxImageModel struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	DefaultUser    types.String `tfsdk:"default_user"`
	MinimumDiskGiB types.Int64  `tfsdk:"minimum_disk_gib"`
	GuestOS        types.String `tfsdk:"guest_os"`
}

func newBoxImagesDataSource() datasource.DataSource { return &boxImagesDataSource{} }

func (d *boxImagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_box_images"
}

func (d *boxImagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The operating system images a `box` project can create Boxes from.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{Required: true, MarkdownDescription: "The `box` project; images depend on its region."},
			"images": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Available images.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":               schema.StringAttribute{Computed: true, MarkdownDescription: "Image ID, for `image_id` of `aqs_box`."},
						"name":             schema.StringAttribute{Computed: true, MarkdownDescription: "Image name."},
						"description":      schema.StringAttribute{Computed: true, MarkdownDescription: "Image description."},
						"default_user":     schema.StringAttribute{Computed: true, MarkdownDescription: "Login user the image creates by default."},
						"minimum_disk_gib": schema.Int64Attribute{Computed: true, MarkdownDescription: "Smallest root disk the image fits on, in GiB."},
						"guest_os":         schema.StringAttribute{Computed: true, MarkdownDescription: "Operating system family."},
					},
				},
			},
		},
	}
}

func (d *boxImagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *boxImagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config boxImagesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	images, err := d.api.ListBoxImages(ctx, config.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not list Box images", err.Error())
		return
	}
	config.Images = []boxImageModel{}
	for _, image := range images {
		config.Images = append(config.Images, boxImageModel{
			ID:             types.StringValue(image.ID),
			Name:           types.StringValue(image.Name),
			Description:    stringOrNull(image.Description),
			DefaultUser:    stringOrNull(image.DefaultUser),
			MinimumDiskGiB: types.Int64Value(int64(math.Ceil(image.MinimumDiskGiB))),
			GuestOS:        stringOrNull(image.GuestOS),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
