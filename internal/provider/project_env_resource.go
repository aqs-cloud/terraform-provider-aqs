package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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
	_ resource.Resource                = (*projectEnvResource)(nil)
	_ resource.ResourceWithConfigure   = (*projectEnvResource)(nil)
	_ resource.ResourceWithImportState = (*projectEnvResource)(nil)
)

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// envMapValidators are the API's rules for environment variable maps.
func envMapValidators() []validator.Map {
	return []validator.Map{
		mapvalidator.KeysAre(stringvalidator.RegexMatches(envKeyPattern, "must use letters, numbers and underscores, and not start with a number")),
		mapvalidator.ValueStringsAre(stringvalidator.LengthBetween(1, 32768)),
	}
}

type projectEnvResource struct {
	api *client.Client
}

type projectEnvModel struct {
	ID              types.String `tfsdk:"id"`
	ProjectID       types.String `tfsdk:"project_id"`
	Variables       types.Map    `tfsdk:"variables"`
	SecretVariables types.Map    `tfsdk:"secret_variables"`
}

func newProjectEnvResource() resource.Resource { return &projectEnvResource{} }

func (r *projectEnvResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_env"
}

func (r *projectEnvResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The environment variables shared by every container of a project. " +
			"This resource owns the whole set: variables set elsewhere are removed on apply, and destroying it clears them all. " +
			"Use one `aqs_project_env` per project. A project holds at most 50 variables. Changing them redeploys the project's containers.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Same as `project_id`.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Project the variables belong to.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"variables": schema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Plain variables, by name.",
				Validators:          envMapValidators(),
			},
			"secret_variables": schema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret variables, by name. AQS Cloud hides their values in the dashboard.",
				Validators:          envMapValidators(),
			},
		},
	}
}

func (r *projectEnvResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *projectEnvResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config projectEnvModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateEnvMaps(ctx, config.Variables, config.SecretVariables, "variables", "secret_variables", 50, &resp.Diagnostics)
}

// validateEnvMaps rejects a name used as both a plain and a secret variable,
// and more variables than the API accepts (limit 0 means no limit).
func validateEnvMaps(_ context.Context, plain, secret types.Map, plainName, secretName string, limit int, diags *diag.Diagnostics) {
	if plain.IsUnknown() || secret.IsUnknown() {
		return
	}
	// Only the names are read: a value may not be known before the apply
	// (another resource's id, a variable).
	plainVars, secretVars := plain.Elements(), secret.Elements()
	for _, key := range sortedKeys(secretVars) {
		if _, dup := plainVars[key]; dup {
			diags.AddAttributeError(path.Root(secretName), "Duplicate environment variable",
				"\""+key+"\" is set in both "+plainName+" and "+secretName+". Keep it in one of them.")
		}
	}
	if limit > 0 && len(plainVars)+len(secretVars) > limit {
		diags.AddAttributeError(path.Root(plainName), "Too many environment variables",
			"A project can define at most 50 environment variables.")
	}
}

func (r *projectEnvResource) set(ctx context.Context, model *projectEnvModel, diags *diag.Diagnostics) {
	lock := projectRollout(model.ProjectID.ValueString())
	lock.Lock()
	defer lock.Unlock()
	plain := stringMap(ctx, model.Variables, diags)
	secret := stringMap(ctx, model.SecretVariables, diags)
	if diags.HasError() {
		return
	}
	vars := make([]client.EnvVar, 0, len(plain)+len(secret))
	for _, key := range sortedKeys(plain) {
		vars = append(vars, client.EnvVar{Key: key, Value: plain[key]})
	}
	for _, key := range sortedKeys(secret) {
		vars = append(vars, client.EnvVar{Key: key, Value: secret[key], IsSecret: true})
	}
	if err := r.api.SetProjectEnv(ctx, model.ProjectID.ValueString(), vars); err != nil {
		diags.AddError("Could not set project environment variables", err.Error())
		return
	}
	model.ID = model.ProjectID
}

func (r *projectEnvResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectEnvModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.set(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectEnvResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectEnvModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	vars, err := r.api.GetProjectEnv(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read project environment variables", err.Error())
		return
	}
	plain, secret := map[string]string{}, map[string]string{}
	for _, v := range vars {
		if v.IsSecret {
			secret[v.Key] = v.Value
		} else {
			plain[v.Key] = v.Value
		}
	}
	state.ProjectID = state.ID
	state.Variables = mapValue(ctx, plain, state.Variables, &resp.Diagnostics)
	state.SecretVariables = mapValue(ctx, secret, state.SecretVariables, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectEnvResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan projectEnvModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.set(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectEnvResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectEnvModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lock := projectRollout(state.ID.ValueString())
	lock.Lock()
	defer lock.Unlock()
	if err := r.api.SetProjectEnv(ctx, state.ID.ValueString(), nil); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not clear project environment variables", err.Error())
	}
}

func (r *projectEnvResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
