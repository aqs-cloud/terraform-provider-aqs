package client

import (
	"context"
	"net/http"
)

// ContainerResources: CPU in vCPU, RAM in MB, storage in GB.
type ContainerResources struct {
	CPU     float64 `json:"cpu"`
	RAM     float64 `json:"ram"`
	Storage float64 `json:"storage"`
}

// ContainerPort publishes a container port. Protocol is "http", "tcp" or "udp".
type ContainerPort struct {
	Protocol   string `json:"protocol"`
	Container  int64  `json:"container"`
	PublicPort int64  `json:"publicPort,omitempty"`
	// TunnelURL and ProxySiteID are only set, by the API, on the entry of a
	// public endpoint.
	TunnelURL   string `json:"tunnelUrl,omitempty"`
	ProxySiteID string `json:"proxySiteId,omitempty"`
}

// ContainerEnvVar is one container environment variable. The API leaves
// Value out when reading a secret.
type ContainerEnvVar struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret bool   `json:"isSecret"`
}

// ContainerVolumeMount attaches a volume to a container.
type ContainerVolumeMount struct {
	VolumeID   string `json:"volumeId"`
	MountPoint string `json:"mountPoint"`
	ReadOnly   bool   `json:"readOnly"`
}

// ContainerProcess overrides the image's command and entrypoint.
type ContainerProcess struct {
	Command    []string `json:"command,omitempty"`
	Entrypoint []string `json:"entrypoint,omitempty"`
}

// Container is a container as GET .../containers/:containerId returns it.
type Container struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Tier      string `json:"tier"`
	Status    string `json:"status"`
	Source    struct {
		Type        string `json:"type"`
		DockerImage string `json:"dockerImage"`
	} `json:"source"`
	Resources  ContainerResources `json:"resources"`
	Process    ContainerProcess   `json:"process"`
	Networking struct {
		Ports []ContainerPort `json:"ports"`
	} `json:"networking"`
	PrimaryNetworkAlias  string                 `json:"primaryNetworkAlias"`
	EnvironmentVariables []ContainerEnvVar      `json:"environmentVariables"`
	VolumeMounts         []ContainerVolumeMount `json:"volumeMounts"`
	CreatedAt            string                 `json:"createdAt"`
}

// ContainerSource is a container image.
type ContainerSource struct {
	Type        string `json:"type"`
	DockerImage string `json:"dockerImage"`
}

// CreateContainerInput is the body of POST .../containers/create.
type CreateContainerInput struct {
	Name                 string                 `json:"name"`
	Kind                 string                 `json:"kind,omitempty"`
	Tier                 string                 `json:"tier,omitempty"`
	Source               ContainerSource        `json:"source"`
	Resources            ContainerResources     `json:"resources"`
	Process              *ContainerProcess      `json:"process,omitempty"`
	Ports                []ContainerPort        `json:"ports,omitempty"`
	EnvironmentVariables []ContainerEnvVar      `json:"environmentVariables,omitempty"`
	VolumeMounts         []ContainerVolumeMount `json:"volumeMounts,omitempty"`
}

// CreateContainer creates a container and returns its id.
func (c *Client) CreateContainer(ctx context.Context, projectID string, in CreateContainerInput) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "containers", "create"), nil, in, &out)
	return out.ID, err
}

func (c *Client) GetContainer(ctx context.Context, projectID, containerID string) (Container, error) {
	var out Container
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "containers", esc(containerID)), nil, nil, &out)
	return out, err
}

// ContainerResourcesUpdate is the resources block of a config patch; the API
// needs all four fields together.
type ContainerResourcesUpdate struct {
	CPU     float64 `json:"cpu"`
	RAM     float64 `json:"ram"`
	Storage float64 `json:"storage"`
	Tier    string  `json:"tier"`
}

// ContainerConfigPatch is the body of PATCH .../containers/:containerId/config.
// A nil field is left unchanged; EnvironmentVariables replaces the whole set.
type ContainerConfigPatch struct {
	EnvironmentVariables *[]ContainerEnvVar        `json:"environmentVariables,omitempty"`
	Process              *ContainerProcessPatch    `json:"process,omitempty"`
	Resources            *ContainerResourcesUpdate `json:"resources,omitempty"`
}

// ContainerProcessPatch sets both lists; an empty list clears the override.
type ContainerProcessPatch struct {
	Command    []string `json:"command"`
	Entrypoint []string `json:"entrypoint"`
}

func (c *Client) PatchContainerConfig(ctx context.Context, projectID, containerID string, patch ContainerConfigPatch) error {
	return c.do(ctx, http.MethodPatch, projectPath(projectID, "containers", esc(containerID), "config"), nil, patch, nil)
}

// UpdateContainerImage replaces a container's image in place: same
// container, endpoints, domains and volumes. The API keeps the request open
// for the whole rollout and answers once the new image serves; when the new
// image does not come up it answers with an error and the previous image
// keeps running. The route answers the Terraform provider only.
func (c *Client) UpdateContainerImage(ctx context.Context, projectID, containerID, image string) error {
	body := map[string]string{"image": image}
	path := projectPath(projectID, "terraform", "containers", esc(containerID), "image")
	return c.send(ctx, c.rollout, http.MethodPut, path, nil, body, nil)
}

func (c *Client) RemoveContainer(ctx context.Context, projectID, containerID string) error {
	return c.do(ctx, http.MethodDelete, projectPath(projectID, "containers", esc(containerID), "remove"), nil, nil, nil)
}

// Volume is a volume as GET .../volumes/:volumeId returns it. SizeGB is a
// decimal string such as "10.00".
type Volume struct {
	ID              string `json:"id"`
	ProjectID       string `json:"projectId"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	SizeGB          string `json:"sizeGb"`
	PerformanceMode string `json:"performanceMode"`
	Status          string `json:"status"`
	CreatedAt       string `json:"createdAt"`
}

// CreateVolumeInput is the body of POST .../volumes/create.
type CreateVolumeInput struct {
	Name            string `json:"name"`
	Description     string `json:"description,omitempty"`
	SizeGB          int64  `json:"sizeGb"`
	PerformanceMode string `json:"performanceMode,omitempty"`
}

// CreateVolume creates a volume and returns its id.
func (c *Client) CreateVolume(ctx context.Context, projectID string, in CreateVolumeInput) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "volumes", "create"), nil, in, &out)
	return out.ID, err
}

func (c *Client) GetVolume(ctx context.Context, projectID, volumeID string) (Volume, error) {
	var out Volume
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "volumes", esc(volumeID)), nil, nil, &out)
	return out, err
}

func (c *Client) ResizeVolume(ctx context.Context, projectID, volumeID string, targetSizeGB int64) error {
	body := map[string]int64{"targetSizeGb": targetSizeGB}
	return c.do(ctx, http.MethodPost, projectPath(projectID, "volumes", esc(volumeID), "resize"), nil, body, nil)
}

func (c *Client) RemoveVolume(ctx context.Context, projectID, volumeID string) error {
	return c.do(ctx, http.MethodDelete, projectPath(projectID, "volumes", esc(volumeID), "remove"), nil, nil, nil)
}
