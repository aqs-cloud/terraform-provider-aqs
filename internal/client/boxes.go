package client

import (
	"context"
	"net/http"
	"net/url"
)

// SyncProjectProvisioning advances a box project that is still provisioning
// and returns its status. AQS Cloud only checks on the project's network when
// this is called.
func (c *Client) SyncProjectProvisioning(ctx context.Context, projectID string) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "provisioning", "sync"), nil, map[string]any{}, &out)
	return out.Status, err
}

// Box is a virtual machine as GET .../boxes lists it.
type Box struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Status      string  `json:"status"`
	ImageID     string  `json:"imageId"`
	VCPUs       float64 `json:"vcpus"`
	MemoryMiB   float64 `json:"memoryMib"`
	RootDiskGiB float64 `json:"rootDiskGib"`
	PrivateIPv4 string  `json:"privateIpv4"`
}

// CreateBoxInput is the body of POST .../boxes/create.
type CreateBoxInput struct {
	Name             string   `json:"name"`
	ImageID          string   `json:"imageId"`
	VCPUs            int64    `json:"vcpus"`
	MemoryMiB        int64    `json:"memoryMib"`
	RootDiskGiB      int64    `json:"rootDiskGib"`
	Username         string   `json:"username,omitempty"`
	SSHKeys          []string `json:"sshKeys,omitempty"`
	GeneratePassword bool     `json:"generatePassword,omitempty"`
	CloudConfigYAML  string   `json:"cloudConfigYaml,omitempty"`
}

// CreatedBox is the answer to a box creation.
type CreatedBox struct {
	ID                      string `json:"id"`
	OperationID             string `json:"operationId"`
	PasswordRevealAvailable bool   `json:"passwordRevealAvailable"`
}

func (c *Client) CreateBox(ctx context.Context, projectID string, in CreateBoxInput) (CreatedBox, error) {
	var out CreatedBox
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "boxes", "create"), nil, in, &out)
	return out, err
}

func (c *Client) ListBoxes(ctx context.Context, projectID string) ([]Box, error) {
	var out []Box
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "boxes"), nil, nil, &out)
	return out, err
}

// SyncBox refreshes the box's status from the hypervisor and returns it.
func (c *Client) SyncBox(ctx context.Context, projectID, boxID string) (Box, error) {
	var out Box
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "boxes", esc(boxID), "runtime"), nil, nil, &out)
	return out, err
}

// BoxResize changes compute (VCPUs and MemoryMiB) or the root disk. The API
// refuses both in one request.
type BoxResize struct {
	VCPUs       int64  `json:"vcpus,omitempty"`
	MemoryMiB   int64  `json:"memoryMib,omitempty"`
	RootDiskGiB int64  `json:"rootDiskGib,omitempty"`
	Mode        string `json:"mode"`
}

type operationRef struct {
	OperationID string `json:"operationId"`
}

// ResizeBox starts a resize and returns the operation id.
func (c *Client) ResizeBox(ctx context.Context, projectID, boxID string, in BoxResize) (string, error) {
	var out operationRef
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "boxes", esc(boxID), "resize"), nil, in, &out)
	return out.OperationID, err
}

// ControlBox runs "start", "shutdown", "reboot" or "force-stop" on a box and
// returns the operation id.
func (c *Client) ControlBox(ctx context.Context, projectID, boxID, action string) (string, error) {
	var out operationRef
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "boxes", esc(boxID), "control"), nil, map[string]string{"action": action}, &out)
	return out.OperationID, err
}

// DeleteBox starts deleting a box and returns the operation id.
func (c *Client) DeleteBox(ctx context.Context, projectID, boxID string) (string, error) {
	var out operationRef
	err := c.do(ctx, http.MethodDelete, projectPath(projectID, "boxes", esc(boxID), "delete"), nil, nil, &out)
	return out.OperationID, err
}

// RevealBoxPassword returns the generated password. It works once per box.
func (c *Client) RevealBoxPassword(ctx context.Context, projectID, boxID string) (string, error) {
	var out struct {
		Password string `json:"password"`
	}
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "boxes", esc(boxID), "password", "reveal"), nil, map[string]any{}, &out)
	return out.Password, err
}

// BoxNIC is a network interface of a box.
type BoxNIC struct {
	ID        string `json:"id"`
	IPv4      string `json:"ipv4"`
	MAC       string `json:"mac"`
	Status    string `json:"status"`
	DeletedAt string `json:"deletedAt"`
}

func (c *Client) ListBoxNICs(ctx context.Context, projectID, boxID string) ([]BoxNIC, error) {
	var out []BoxNIC
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "boxes", esc(boxID), "nics"), nil, nil, &out)
	return out, err
}

// BoxImage is an operating system image a box can be created from.
type BoxImage struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	DefaultUser    string  `json:"defaultUser"`
	MinimumDiskGiB float64 `json:"minimumDiskGib"`
	GuestOS        string  `json:"guestOs"`
}

func (c *Client) ListBoxImages(ctx context.Context, projectID string) ([]BoxImage, error) {
	var out []BoxImage
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "boxes", "images"), nil, nil, &out)
	return out, err
}

// BoxOperation is an asynchronous change in a box project. Status ends as
// "succeeded", "failed", "partial" or "canceled".
type BoxOperation struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode"`
}

// ListBoxOperations returns the unfinished operations and the 50 latest finished ones.
func (c *Client) ListBoxOperations(ctx context.Context, projectID string) ([]BoxOperation, error) {
	var out []BoxOperation
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "box-operations"), url.Values{"recent": {"true"}}, nil, &out)
	return out, err
}

// BoxVolume is an extra disk for boxes.
type BoxVolume struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	SizeGiB       float64 `json:"sizeGib"`
	Status        string  `json:"status"`
	AttachedBoxID string  `json:"attachedBoxId"`
	Target        string  `json:"target"`
}

// CreateBoxVolume starts creating a volume and returns its id and operation id.
func (c *Client) CreateBoxVolume(ctx context.Context, projectID, name string, sizeGiB int64) (string, string, error) {
	var out struct {
		ID          string `json:"id"`
		OperationID string `json:"operationId"`
	}
	body := map[string]any{"name": name, "sizeGib": sizeGiB}
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "box-volumes", "create"), nil, body, &out)
	return out.ID, out.OperationID, err
}

func (c *Client) ListBoxVolumes(ctx context.Context, projectID string) ([]BoxVolume, error) {
	var out []BoxVolume
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "box-volumes"), nil, nil, &out)
	return out, err
}

// MutateBoxVolume runs "delete", "resize", "attach" or "detach" on a volume
// and returns the operation id. extra carries sizeGib or boxId.
func (c *Client) MutateBoxVolume(ctx context.Context, projectID, volumeID, action string, extra map[string]any) (string, error) {
	body := map[string]any{"action": action}
	for key, value := range extra {
		body[key] = value
	}
	var out operationRef
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "box-volumes", esc(volumeID), "mutate"), nil, body, &out)
	return out.OperationID, err
}

// BoxPortMapping publishes a box's port (or port range) on a public address.
type BoxPortMapping struct {
	ID           string  `json:"id"`
	BoxID        string  `json:"boxId"`
	NICID        string  `json:"nicId"`
	Protocol     string  `json:"protocol"`
	BindIP       string  `json:"bindIp"`
	HostPort     float64 `json:"hostPort"`
	GuestPort    float64 `json:"guestPort"`
	HostPortEnd  float64 `json:"hostPortEnd"`
	GuestPortEnd float64 `json:"guestPortEnd"`
	Status       string  `json:"status"`
}

// CreateBoxPortMappingInput is the body of POST .../box-port-mappings/create.
type CreateBoxPortMappingInput struct {
	BoxID        string `json:"boxId"`
	NICID        string `json:"nicId"`
	Protocol     string `json:"protocol"`
	GuestPort    int64  `json:"guestPort"`
	GuestPortEnd int64  `json:"guestPortEnd,omitempty"`
}

// CreateBoxPortMapping starts creating a mapping and returns its id and operation id.
func (c *Client) CreateBoxPortMapping(ctx context.Context, projectID string, in CreateBoxPortMappingInput) (string, string, error) {
	var out struct {
		ID          string `json:"id"`
		OperationID string `json:"operationId"`
	}
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "box-port-mappings", "create"), nil, in, &out)
	return out.ID, out.OperationID, err
}

func (c *Client) ListBoxPortMappings(ctx context.Context, projectID string) ([]BoxPortMapping, error) {
	var out []BoxPortMapping
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "box-port-mappings"), nil, nil, &out)
	return out, err
}

// DeleteBoxPortMapping starts deleting a mapping and returns the operation id.
func (c *Client) DeleteBoxPortMapping(ctx context.Context, projectID, mappingID string) (string, error) {
	var out operationRef
	err := c.do(ctx, http.MethodDelete, projectPath(projectID, "box-port-mappings", esc(mappingID), "delete"), nil, nil, &out)
	return out.OperationID, err
}
