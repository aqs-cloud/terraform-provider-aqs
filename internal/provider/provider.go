// Package provider implements the AQS Cloud Terraform provider.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ provider.Provider            = (*aqsProvider)(nil)
	_ provider.ProviderWithActions = (*aqsProvider)(nil)
)

type aqsProvider struct {
	version string
}

type providerModel struct {
	Token  types.String `tfsdk:"token"`
	APIURL types.String `tfsdk:"api_url"`
}

// New returns the provider factory.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &aqsProvider{version: version}
	}
}

func (p *aqsProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "aqs"
	resp.Version = p.version
}

func (p *aqsProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [AQS Cloud](https://aqscloud.online) infrastructure as code: projects, containers, virtual machines (Boxes), " +
			"load balancers, domains, object storage, managed databases and realtime servers.",
		Attributes: map[string]schema.Attribute{
			"token": schema.StringAttribute{
				MarkdownDescription: "AQS Cloud API token. Defaults to the `AQS_TOKEN` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"api_url": schema.StringAttribute{
				MarkdownDescription: "AQS Cloud API URL. Defaults to the `AQS_API_URL` environment variable, then `" + client.DefaultBaseURL + "`.",
				Optional:            true,
			},
		},
	}
}

func (p *aqsProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var config providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if config.Token.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Unknown AQS Cloud token",
			"The token depends on a value that is not known yet. Set it to a known value or use the AQS_TOKEN environment variable.")
	}
	if config.APIURL.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("api_url"), "Unknown AQS Cloud API URL",
			"The API URL depends on a value that is not known yet. Set it to a known value or use the AQS_API_URL environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	token := os.Getenv("AQS_TOKEN")
	if !config.Token.IsNull() {
		token = config.Token.ValueString()
	}
	apiURL := os.Getenv("AQS_API_URL")
	if !config.APIURL.IsNull() {
		apiURL = config.APIURL.ValueString()
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "Missing AQS Cloud token",
			"Set the provider's token attribute or the AQS_TOKEN environment variable. Create a token in the AQS Cloud dashboard.")
		return
	}

	api := client.New(apiURL, token, "terraform-provider-aqs/"+p.version)
	resp.ResourceData = api
	resp.DataSourceData = api
	resp.ActionData = api
}

func (p *aqsProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newProjectResource,
		newGlobalProjectResource,
		newProjectEnvResource,
		newVolumeResource,
		newContainerResource,
		newDomainResource,
		newDatabaseInstanceResource,
		newDatabaseUserResource,
		newBoxResource,
		newBoxVolumeResource,
		newBoxPortMappingResource,
		newContainerEndpointResource,
		newContainerDomainResource,
		newLoadBalancerResource,
		newLoadBalancerDomainResource,
		newStorageBucketResource,
		newStorageAccessKeyResource,
		newStorageAPIKeyResource,
		newBoxFirewallResource,
		newBoxGatewayResource,
		newRealtimeServerResource,
		newRealtimeAppResource,
	}
}

func (p *aqsProvider) Actions(_ context.Context) []func() action.Action {
	return []func() action.Action{
		newBoxRebootAction,
		newManagedUpgradeAction,
	}
}

func (p *aqsProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		newRegionsDataSource,
		newProjectDataSource,
		newGlobalProjectDataSource,
		newBoxImagesDataSource,
	}
}
