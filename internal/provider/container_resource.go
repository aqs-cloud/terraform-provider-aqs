package provider

import (
	"context"
	"fmt"
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

var (
	_ resource.Resource                   = (*containerResource)(nil)
	_ resource.ResourceWithConfigure      = (*containerResource)(nil)
	_ resource.ResourceWithImportState    = (*containerResource)(nil)
	_ resource.ResourceWithValidateConfig = (*containerResource)(nil)
)

type containerResource struct {
	api *client.Client
}

type containerModel struct {
	ID               types.String  `tfsdk:"id"`
	ProjectID        types.String  `tfsdk:"project_id"`
	Name             types.String  `tfsdk:"name"`
	Image            types.String  `tfsdk:"image"`
	Kind             types.String  `tfsdk:"kind"`
	Tier             types.String  `tfsdk:"tier"`
	CPU              types.Float64 `tfsdk:"cpu"`
	MemoryMB         types.Int64   `tfsdk:"memory_mb"`
	StorageGB        types.Int64   `tfsdk:"storage_gb"`
	Command          types.List    `tfsdk:"command"`
	Entrypoint       types.List    `tfsdk:"entrypoint"`
	Env              types.Map     `tfsdk:"env"`
	SecretEnv        types.Map     `tfsdk:"secret_env"`
	Ports            types.Set     `tfsdk:"ports"`
	Volumes          types.Set     `tfsdk:"volumes"`
	Status           types.String  `tfsdk:"status"`
	InternalHostname types.String  `tfsdk:"internal_hostname"`
}

type portModel struct {
	Protocol      types.String `tfsdk:"protocol"`
	ContainerPort types.Int64  `tfsdk:"container_port"`
	PublicPort    types.Int64  `tfsdk:"public_port"`
}

type mountModel struct {
	VolumeID  types.String `tfsdk:"volume_id"`
	MountPath types.String `tfsdk:"mount_path"`
	ReadOnly  types.Bool   `tfsdk:"read_only"`
}

var (
	portObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"protocol":       types.StringType,
		"container_port": types.Int64Type,
		"public_port":    types.Int64Type,
	}}
	mountObjectType = types.ObjectType{AttrTypes: map[string]attr.Type{
		"volume_id":  types.StringType,
		"mount_path": types.StringType,
		"read_only":  types.BoolType,
	}}
)

func newContainerResource() resource.Resource { return &containerResource{} }

func (r *containerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container"
}

func (r *containerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A container that runs a ready-made image in a `cell` project. " +
			"To build and deploy from source code, use the `aqs` CLI instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Container ID.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Project the container runs in. Changing it replaces the container.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Container name. Changing it replaces the container.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"image": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Image to run, such as `nginx:1.29`. Changing it rolls the new image out on the same container: " +
					"it is started next to the running one and takes the traffic once it is ready, so the container keeps its id, " +
					"endpoints, domains and volumes. When the new image does not come up, the apply fails and the previous image keeps running.",
			},
			"kind": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("service"),
				MarkdownDescription: "`service` (keeps running, the default) or `job` (runs to completion). Changing it replaces the container.",
				Validators:          []validator.String{stringvalidator.OneOf("service", "job")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"tier": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("shared"),
				MarkdownDescription: "`shared` (the default), `dedicated_sleepable`, `dedicated_24x7`, `auto_scaling` or `docker-os`.",
				Validators:          []validator.String{stringvalidator.OneOf("shared", "dedicated_sleepable", "dedicated_24x7", "auto_scaling", "docker-os")},
			},
			"cpu": schema.Float64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             float64default.StaticFloat64(1),
				MarkdownDescription: "vCPUs, from 0.1 to 32. Defaults to 1.",
				Validators:          []validator.Float64{float64validator.Between(0.1, 32)},
			},
			"memory_mb": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(1024),
				MarkdownDescription: "Memory in MB, from 128 to 131072. Defaults to 1024.",
				Validators:          []validator.Int64{int64validator.Between(128, 131072)},
			},
			"storage_gb": schema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(4),
				MarkdownDescription: "Disk in GB, from 1 to 2048. Defaults to 4.",
				Validators:          []validator.Int64{int64validator.Between(1, 2048)},
			},
			"command": schema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Command that replaces the image's default command.",
			},
			"entrypoint": schema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Entrypoint that replaces the image's default entrypoint.",
			},
			"env": schema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Plain environment variables, by name.",
				Validators:          envMapValidators(),
			},
			"secret_env": schema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Secret environment variables, by name. AQS Cloud never returns their values, so a secret changed outside Terraform is not detected.",
				Validators:          envMapValidators(),
			},
			"ports": schema.SetNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Ports the container exposes, at most 20. Changing them replaces the container.",
				Validators:          []validator.Set{setvalidator.SizeAtMost(20)},
				PlanModifiers:       []planmodifier.Set{setplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"protocol": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "`http`, `tcp` or `udp`.",
							Validators:          []validator.String{stringvalidator.OneOf("http", "tcp", "udp")},
						},
						"container_port": schema.Int64Attribute{
							Required:            true,
							MarkdownDescription: "Port the container listens on.",
							Validators:          []validator.Int64{int64validator.Between(1, 65535)},
						},
						"public_port": schema.Int64Attribute{
							Optional:            true,
							MarkdownDescription: "Public port to publish a `tcp` or `udp` port on.",
							Validators:          []validator.Int64{int64validator.Between(1, 65535)},
						},
					},
				},
			},
			"volumes": schema.SetNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Volumes mounted in the container. Changing them replaces the container.",
				PlanModifiers:       []planmodifier.Set{setplanmodifier.RequiresReplace()},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"volume_id": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "ID of an `aqs_volume` in the same project.",
						},
						"mount_path": schema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Path inside the container, such as `/data`.",
						},
						"read_only": schema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
							MarkdownDescription: "Mount the volume read-only. Defaults to `false`.",
						},
					},
				},
			},
			"status": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Container status, such as `running`, `sleeping` or `stopped`.",
			},
			"internal_hostname": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Hostname other containers of the project reach this one at.",
			},
		},
	}
}

func (r *containerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.api = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *containerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config containerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateEnvMaps(ctx, config.Env, config.SecretEnv, "env", "secret_env", 0, &resp.Diagnostics)
}

// envVars builds the API's variable list from the two maps.
func envVars(ctx context.Context, plain, secret types.Map, diags *diag.Diagnostics) []client.ContainerEnvVar {
	plainVars := stringMap(ctx, plain, diags)
	secretVars := stringMap(ctx, secret, diags)
	vars := make([]client.ContainerEnvVar, 0, len(plainVars)+len(secretVars))
	for _, key := range sortedKeys(plainVars) {
		vars = append(vars, client.ContainerEnvVar{Key: key, Value: plainVars[key]})
	}
	for _, key := range sortedKeys(secretVars) {
		vars = append(vars, client.ContainerEnvVar{Key: key, Value: secretVars[key], IsSecret: true})
	}
	return vars
}

func portModels(ctx context.Context, list types.Set, diags *diag.Diagnostics) []portModel {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var out []portModel
	diags.Append(list.ElementsAs(ctx, &out, false)...)
	return out
}

func mountModels(ctx context.Context, list types.Set, diags *diag.Diagnostics) []mountModel {
	if list.IsNull() || list.IsUnknown() {
		return nil
	}
	var out []mountModel
	diags.Append(list.ElementsAs(ctx, &out, false)...)
	return out
}

// waitSettled waits until the container is no longer being rolled out, and
// fails when the rollout left it in the error state.
func (r *containerResource) waitSettled(ctx context.Context, projectID, containerID string) (client.Container, error) {
	container, err := r.waitIdle(ctx, projectID, containerID)
	if err == nil && container.Status == "error" {
		err = fmt.Errorf("container %s is in the error state; check its logs with `aqs logs`", containerID)
	}
	return container, err
}

// waitIdle waits until no deployment of the container is running, whatever
// state the last one left it in.
func (r *containerResource) waitIdle(ctx context.Context, projectID, containerID string) (client.Container, error) {
	var container client.Container
	err := waitUntil(ctx, longWait, "container "+containerID+" to finish deploying", func() (bool, error) {
		var err error
		container, err = r.api.GetContainer(ctx, projectID, containerID)
		if err != nil {
			return false, err
		}
		switch container.Status {
		case "pending", "building", "deploying":
			return false, nil
		}
		return true, nil
	})
	return container, err
}

// apply copies what the API returned into the model. The model's previous
// value supplies the secret values the API never returns.
func (m *containerModel) apply(ctx context.Context, container client.Container, diags *diag.Diagnostics) {
	prior := *m

	m.ID = types.StringValue(container.ID)
	m.Name = types.StringValue(container.Name)
	m.Image = types.StringValue(container.Source.DockerImage)
	m.Kind = types.StringValue(container.Kind)
	m.Tier = types.StringValue(container.Tier)
	m.CPU = types.Float64Value(container.Resources.CPU)
	m.MemoryMB = types.Int64Value(int64(math.Round(container.Resources.RAM)))
	m.StorageGB = types.Int64Value(int64(math.Round(container.Resources.Storage)))
	m.Status = types.StringValue(container.Status)
	m.InternalHostname = stringOrNull(container.PrimaryNetworkAlias)
	m.Command = listValue(ctx, container.Process.Command, prior.Command, diags)
	m.Entrypoint = listValue(ctx, container.Process.Entrypoint, prior.Entrypoint, diags)

	priorSecrets := stringMap(ctx, prior.SecretEnv, diags)
	plain, secret := map[string]string{}, map[string]string{}
	for _, v := range container.EnvironmentVariables {
		if v.IsSecret {
			// An unknown secret reads as empty, so the next plan sets it again.
			secret[v.Key] = priorSecrets[v.Key]
		} else {
			plain[v.Key] = v.Value
		}
	}
	m.Env = mapValue(ctx, plain, prior.Env, diags)
	m.SecretEnv = mapValue(ctx, secret, prior.SecretEnv, diags)

	// A public port the configuration did not ask for is not tracked, so a
	// port AQS Cloud assigns on its own does not show up as a change.
	portKey := func(protocol string, port int64) string { return fmt.Sprintf("%s:%d", protocol, port) }
	priorPorts := map[string]portModel{}
	for _, p := range portModels(ctx, prior.Ports, diags) {
		priorPorts[portKey(p.Protocol.ValueString(), p.ContainerPort.ValueInt64())] = p
	}
	ports := []portModel{}
	for _, port := range container.Networking.Ports {
		// A public endpoint (aqs_container_endpoint) is listed among the
		// ports too; it is not one of the container's own ports.
		if port.ProxySiteID != "" || port.TunnelURL != "" {
			continue
		}
		public := types.Int64Null()
		configured, known := priorPorts[portKey(port.Protocol, port.Container)]
		if port.PublicPort != 0 && (!known || !configured.PublicPort.IsNull()) {
			public = types.Int64Value(port.PublicPort)
		}
		ports = append(ports, portModel{Protocol: types.StringValue(port.Protocol), ContainerPort: types.Int64Value(port.Container), PublicPort: public})
	}
	if len(ports) == 0 && prior.Ports.IsNull() {
		m.Ports = types.SetNull(portObjectType)
	} else {
		value, d := types.SetValueFrom(ctx, portObjectType, ports)
		diags.Append(d...)
		m.Ports = value
	}

	mounts := []mountModel{}
	for _, mount := range container.VolumeMounts {
		mounts = append(mounts, mountModel{VolumeID: types.StringValue(mount.VolumeID), MountPath: types.StringValue(mount.MountPoint), ReadOnly: types.BoolValue(mount.ReadOnly)})
	}
	if len(mounts) == 0 && prior.Volumes.IsNull() {
		m.Volumes = types.SetNull(mountObjectType)
	} else {
		value, d := types.SetValueFrom(ctx, mountObjectType, mounts)
		diags.Append(d...)
		m.Volumes = value
	}
}

func (r *containerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan containerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lock := projectRollout(plan.ProjectID.ValueString())
	lock.RLock()
	defer lock.RUnlock()

	input := client.CreateContainerInput{
		Name:   plan.Name.ValueString(),
		Kind:   plan.Kind.ValueString(),
		Tier:   plan.Tier.ValueString(),
		Source: client.ContainerSource{Type: "docker", DockerImage: plan.Image.ValueString()},
		Resources: client.ContainerResources{
			CPU:     plan.CPU.ValueFloat64(),
			RAM:     float64(plan.MemoryMB.ValueInt64()),
			Storage: float64(plan.StorageGB.ValueInt64()),
		},
		EnvironmentVariables: envVars(ctx, plan.Env, plan.SecretEnv, &resp.Diagnostics),
	}
	command := stringList(ctx, plan.Command, &resp.Diagnostics)
	entrypoint := stringList(ctx, plan.Entrypoint, &resp.Diagnostics)
	if len(command) > 0 || len(entrypoint) > 0 {
		input.Process = &client.ContainerProcess{Command: command, Entrypoint: entrypoint}
	}
	for _, p := range portModels(ctx, plan.Ports, &resp.Diagnostics) {
		input.Ports = append(input.Ports, client.ContainerPort{
			Protocol:   p.Protocol.ValueString(),
			Container:  p.ContainerPort.ValueInt64(),
			PublicPort: p.PublicPort.ValueInt64(),
		})
	}
	for _, m := range mountModels(ctx, plan.Volumes, &resp.Diagnostics) {
		input.VolumeMounts = append(input.VolumeMounts, client.ContainerVolumeMount{
			VolumeID:   m.VolumeID.ValueString(),
			MountPoint: m.MountPath.ValueString(),
			ReadOnly:   m.ReadOnly.ValueBool(),
		})
	}
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := plan.ProjectID.ValueString()
	id, err := r.api.CreateContainer(ctx, projectID, input)
	if err != nil {
		resp.Diagnostics.AddError("Could not create container", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(id))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), plan.ProjectID)...)

	container, err := r.waitSettled(ctx, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("Container was created but did not finish deploying", err.Error())
		return
	}
	plan.apply(ctx, container, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *containerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state containerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	container, err := r.api.GetContainer(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) || (err == nil && container.Status == "deleting") {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read container", err.Error())
		return
	}
	state.apply(ctx, container, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *containerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state containerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var patch client.ContainerConfigPatch
	changed := false
	if !plan.CPU.Equal(state.CPU) || !plan.MemoryMB.Equal(state.MemoryMB) || !plan.StorageGB.Equal(state.StorageGB) || !plan.Tier.Equal(state.Tier) {
		patch.Resources = &client.ContainerResourcesUpdate{
			CPU:     plan.CPU.ValueFloat64(),
			RAM:     float64(plan.MemoryMB.ValueInt64()),
			Storage: float64(plan.StorageGB.ValueInt64()),
			Tier:    plan.Tier.ValueString(),
		}
		changed = true
	}
	if !plan.Env.Equal(state.Env) || !plan.SecretEnv.Equal(state.SecretEnv) {
		vars := envVars(ctx, plan.Env, plan.SecretEnv, &resp.Diagnostics)
		patch.EnvironmentVariables = &vars
		changed = true
	}
	if !plan.Command.Equal(state.Command) || !plan.Entrypoint.Equal(state.Entrypoint) {
		process := client.ContainerProcessPatch{
			Command:    stringList(ctx, plan.Command, &resp.Diagnostics),
			Entrypoint: stringList(ctx, plan.Entrypoint, &resp.Diagnostics),
		}
		if process.Command == nil {
			process.Command = []string{}
		}
		if process.Entrypoint == nil {
			process.Entrypoint = []string{}
		}
		patch.Process = &process
		changed = true
	}
	if resp.Diagnostics.HasError() {
		return
	}

	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	lock := projectRollout(projectID)
	lock.RLock()
	defer lock.RUnlock()
	// A setting saved while the container is deploying is stored without
	// being applied, so a deployment started outside this run goes first.
	// A container in the error state is still updated: the change may be
	// what repairs it.
	if _, err := r.waitIdle(ctx, projectID, id); err != nil {
		resp.Diagnostics.AddError("Container is not ready to be updated", err.Error())
		return
	}
	if changed {
		if err := r.api.PatchContainerConfig(ctx, projectID, id, patch); err != nil {
			resp.Diagnostics.AddError("Could not update container", err.Error())
			return
		}
	}
	container, err := r.waitSettled(ctx, projectID, id)
	if err != nil {
		resp.Diagnostics.AddError("Container was updated but did not finish deploying", err.Error())
		return
	}
	// The image goes last, so the new image starts with the new settings.
	if !plan.Image.Equal(state.Image) {
		if err := r.rollOutImage(ctx, projectID, id, plan.Image.ValueString()); err != nil {
			resp.Diagnostics.AddError("Could not roll out the new image", err.Error())
		}
		if container, err = r.waitSettled(ctx, projectID, id); err != nil {
			resp.Diagnostics.AddError("Container did not finish deploying the new image", err.Error())
			return
		}
	}
	// After a failed rollout this records the image that still runs, next to
	// the settings that did change.
	plan.apply(ctx, container, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// rollOutImage replaces the image of a running container in place and
// returns nil once the new image is the one serving.
func (r *containerResource) rollOutImage(ctx context.Context, projectID, id, image string) error {
	err := r.api.UpdateContainerImage(ctx, projectID, id, image)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return err
	case client.IsNotFound(err):
		if _, getErr := r.api.GetContainer(ctx, projectID, id); getErr != nil {
			return err
		}
		return fmt.Errorf("this AQS Cloud API cannot change a container's image in place yet. "+
			"Replace the container instead with `terraform apply -replace=ADDRESS`. (%s)", err)
	case !client.OutcomeUnknown(err):
		return err
	}
	// The connection dropped during the rollout, which the API carries on
	// with: the container tells how it ended.
	container, waitErr := r.waitSettled(ctx, projectID, id)
	if waitErr != nil {
		return fmt.Errorf("%s; then: %s", err, waitErr)
	}
	if container.Source.DockerImage != image {
		return fmt.Errorf("the rollout of %s did not complete and the container still runs %s (%s)",
			image, container.Source.DockerImage, err)
	}
	return nil
}

func (r *containerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state containerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID, id := state.ProjectID.ValueString(), state.ID.ValueString()
	lock := projectRollout(projectID)
	lock.RLock()
	defer lock.RUnlock()
	if err := r.api.RemoveContainer(ctx, projectID, id); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Could not remove container", err.Error())
		return
	}
	// The project and its volumes cannot be deleted while the container still exists.
	err := waitUntil(ctx, shortWait, "container "+id+" to be removed", func() (bool, error) {
		_, err := r.api.GetContainer(ctx, projectID, id)
		if client.IsNotFound(err) {
			return true, nil
		}
		return false, err
	})
	if err != nil {
		resp.Diagnostics.AddError("Container removal did not finish", err.Error())
	}
}

func (r *containerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts, ok := splitImportID(req.ID, 2)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form project_id/container_id.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
