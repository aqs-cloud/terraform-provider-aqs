package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ datasource.DataSourceWithConfigure = (*regionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*projectDataSource)(nil)
)

// --- aqs_regions ---

type regionsDataSource struct {
	api *client.Client
}

type regionsModel struct {
	Regions []regionModel `tfsdk:"regions"`
}

type regionModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Location types.String `tfsdk:"location"`
	Products types.Set    `tfsdk:"products"`
}

func newRegionsDataSource() datasource.DataSource { return &regionsDataSource{} }

func (d *regionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_regions"
}

func (d *regionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The regions AQS Cloud can create projects in.",
		Attributes: map[string]schema.Attribute{
			"regions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Available regions.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":       schema.StringAttribute{Computed: true, MarkdownDescription: "Region ID, for `region_id` of `aqs_project`."},
						"name":     schema.StringAttribute{Computed: true, MarkdownDescription: "Region name."},
						"location": schema.StringAttribute{Computed: true, MarkdownDescription: "Where the region is."},
						"products": schema.SetAttribute{
							Computed:            true,
							ElementType:         types.StringType,
							MarkdownDescription: "Products the region offers, such as `cell` or `storage`.",
						},
					},
				},
			},
		},
	}
}

func (d *regionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *regionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	regions, err := d.api.ListRegions(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Could not list regions", err.Error())
		return
	}
	state := regionsModel{Regions: []regionModel{}}
	for _, region := range regions {
		products := []attr.Value{}
		for _, name := range sortedBoolKeys(region.Products) {
			products = append(products, types.StringValue(name))
		}
		set, diags := types.SetValue(types.StringType, products)
		resp.Diagnostics.Append(diags...)
		state.Regions = append(state.Regions, regionModel{
			ID:       types.StringValue(region.ID),
			Name:     types.StringValue(region.Name),
			Location: types.StringValue(region.Location),
			Products: set,
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// sortedBoolKeys returns the keys set to true, sorted.
func sortedBoolKeys(values map[string]bool) []string {
	enabled := map[string]string{}
	for key, on := range values {
		if on {
			enabled[key] = ""
		}
	}
	return sortedKeys(enabled)
}

// --- aqs_project ---

type projectDataSource struct {
	api *client.Client
}

type projectDataModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Type            types.String `tfsdk:"type"`
	RegionID        types.String `tfsdk:"region_id"`
	OrganizationID  types.String `tfsdk:"organization_id"`
	Status          types.String `tfsdk:"status"`
	NetworkName     types.String `tfsdk:"network_name"`
	CreatedAt       types.String `tfsdk:"created_at"`
	GlobalProjectID types.String `tfsdk:"global_project_id"`
}

func newProjectDataSource() datasource.DataSource { return &projectDataSource{} }

func (d *projectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (d *projectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An existing AQS Cloud project, looked up by ID.",
		Attributes: map[string]schema.Attribute{
			"id":                schema.StringAttribute{Required: true, MarkdownDescription: "Project ID."},
			"name":              schema.StringAttribute{Computed: true, MarkdownDescription: "Project name."},
			"type":              schema.StringAttribute{Computed: true, MarkdownDescription: "Project type, such as `cell` or `managed`."},
			"region_id":         schema.StringAttribute{Computed: true, MarkdownDescription: "Region the project is in."},
			"organization_id":   schema.StringAttribute{Computed: true, MarkdownDescription: "Organization that owns the project, if any."},
			"status":            schema.StringAttribute{Computed: true, MarkdownDescription: "Project status."},
			"network_name":      schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the project's private network."},
			"created_at":        schema.StringAttribute{Computed: true, MarkdownDescription: "When the project was created."},
			"global_project_id": schema.StringAttribute{Computed: true, MarkdownDescription: "The global project the project belongs to; null for a classic project."},
		},
	}
}

func (d *projectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *projectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config projectDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	project, err := d.api.GetProject(ctx, config.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Could not read project", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &projectDataModel{
		ID:              types.StringValue(project.ID),
		Name:            types.StringValue(project.Name),
		Type:            types.StringValue(project.Type),
		RegionID:        stringOrNull(project.RegionIdentifier()),
		OrganizationID:  stringOrNull(project.OrganizationID),
		Status:          types.StringValue(project.Status),
		NetworkName:     types.StringValue(project.NetworkName),
		CreatedAt:       types.StringValue(project.CreatedAt),
		GlobalProjectID: stringOrNull(project.GlobalProjectID),
	})...)
}
