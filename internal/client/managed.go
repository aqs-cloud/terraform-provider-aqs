package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// ManagedSize is the size of a managed instance.
type ManagedSize struct {
	CPU        float64 `json:"cpu"`
	MemoryMiB  float64 `json:"memoryMib"`
	StorageGiB float64 `json:"storageGib"`
}

// ManagedInstance is a managed instance as GET .../managed/instances/:id returns it.
type ManagedInstance struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	Service            string      `json:"service"`
	Engine             string      `json:"engine"`
	Version            string      `json:"version"`
	EngineVersion      string      `json:"engineVersion"`
	Status             string      `json:"status"`
	StatusReason       string      `json:"statusReason"`
	Size               ManagedSize `json:"size"`
	PublicAccess       bool        `json:"publicAccess"`
	DeletionProtection bool        `json:"deletionProtection"`
	Endpoint           *struct {
		Host string  `json:"host"`
		Port float64 `json:"port"`
	} `json:"endpoint"`
	AdminUsername   string `json:"adminUsername"`
	DefaultDatabase string `json:"defaultDatabase"`
	CreatedAt       string `json:"createdAt"`
}

func managedPath(projectID, instanceID string, rest ...string) string {
	path := projectPath(projectID, "managed", "instances", esc(instanceID))
	for _, part := range rest {
		path += "/" + part
	}
	return path
}

// EstimateManagedPrice returns the hourly total the API quotes for a size.
// Create and resize must send it back as the price the caller agreed to.
func (c *Client) EstimateManagedPrice(ctx context.Context, size ManagedSize) (float64, error) {
	query := url.Values{}
	query.Set("cpu", strconv.FormatFloat(size.CPU, 'f', -1, 64))
	query.Set("memoryMib", strconv.FormatFloat(size.MemoryMiB, 'f', -1, 64))
	query.Set("storageGib", strconv.FormatFloat(size.StorageGiB, 'f', -1, 64))
	var out struct {
		Hourly struct {
			Total float64 `json:"total"`
		} `json:"hourly"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/pricing/managed/estimate", query, nil, &out)
	return out.Hourly.Total, err
}

// CreateManagedInstanceInput is the body of POST .../managed/instances/create.
type CreateManagedInstanceInput struct {
	Name         string      `json:"name"`
	Service      string      `json:"service"`
	Engine       string      `json:"engine,omitempty"`
	Version      string      `json:"version,omitempty"`
	Size         ManagedSize `json:"size"`
	PublicAccess bool        `json:"publicAccess"`
	InitialApp   *struct {
		Name string `json:"name"`
	} `json:"initialApp,omitempty"`
	DefaultDatabaseName string  `json:"defaultDatabaseName,omitempty"`
	AdminUsername       string  `json:"adminUsername,omitempty"`
	QuotedHourlyTotal   float64 `json:"quotedHourlyTotal"`
	IdempotencyKey      string  `json:"idempotencyKey"`
}

// CreateManagedInstance starts creating an instance and returns its id and
// the id of the operation to wait for.
func (c *Client) CreateManagedInstance(ctx context.Context, projectID string, in CreateManagedInstanceInput) (instanceID, operationID string, err error) {
	out, err := c.createManagedInstance(ctx, projectID, in)
	return out.Instance.ID, out.OperationID, err
}

type createdManagedInstance struct {
	Instance struct {
		ID string `json:"id"`
	} `json:"instance"`
	OperationID string `json:"operationId"`
	InitialApp  *struct {
		AppID string `json:"appId"`
	} `json:"initialApp"`
}

func (c *Client) createManagedInstance(ctx context.Context, projectID string, in CreateManagedInstanceInput) (createdManagedInstance, error) {
	var out createdManagedInstance
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "managed", "instances", "create"), nil, in, &out)
	return out, err
}

// UpgradeManagedInstance moves an instance to the newest image of its
// version and returns the operation id. The API answers 409
// MANAGED_UP_TO_DATE when there is nothing to do.
func (c *Client) UpgradeManagedInstance(ctx context.Context, projectID, instanceID string) (string, error) {
	var out struct {
		OperationID string `json:"operationId"`
	}
	err := c.do(ctx, http.MethodPost, managedPath(projectID, instanceID, "upgrade"), nil, map[string]any{}, &out)
	return out.OperationID, err
}

func (c *Client) GetManagedInstance(ctx context.Context, projectID, instanceID string) (ManagedInstance, error) {
	var out ManagedInstance
	err := c.do(ctx, http.MethodGet, managedPath(projectID, instanceID), nil, nil, &out)
	return out, err
}

func (c *Client) RenameManagedInstance(ctx context.Context, projectID, instanceID, name string) error {
	return c.do(ctx, http.MethodPut, managedPath(projectID, instanceID, "update"), nil, map[string]string{"name": name}, nil)
}

// ResizeManagedInstance starts a resize and returns the operation id.
func (c *Client) ResizeManagedInstance(ctx context.Context, projectID, instanceID string, size ManagedSize, quotedHourlyTotal float64) (string, error) {
	body := map[string]any{
		"cpu":               size.CPU,
		"memoryMib":         size.MemoryMiB,
		"storageGib":        size.StorageGiB,
		"quotedHourlyTotal": quotedHourlyTotal,
	}
	var out struct {
		OperationID string `json:"operationId"`
	}
	err := c.do(ctx, http.MethodPost, managedPath(projectID, instanceID, "resize"), nil, body, &out)
	return out.OperationID, err
}

func (c *Client) SetManagedDeletionProtection(ctx context.Context, projectID, instanceID string, enabled bool) error {
	return c.do(ctx, http.MethodPut, managedPath(projectID, instanceID, "deletion-protection", "update"), nil, map[string]bool{"enabled": enabled}, nil)
}

// SetManagedPublicAccess starts a network update and returns the operation id.
func (c *Client) SetManagedPublicAccess(ctx context.Context, projectID, instanceID string, enabled bool) (string, error) {
	var out struct {
		OperationID string `json:"operationId"`
	}
	err := c.do(ctx, http.MethodPut, managedPath(projectID, instanceID, "network", "public-access", "update"), nil, map[string]bool{"enabled": enabled}, &out)
	return out.OperationID, err
}

// DeleteManagedInstance starts deleting an instance and returns the operation id.
func (c *Client) DeleteManagedInstance(ctx context.Context, projectID, instanceID, confirmName string) (string, error) {
	var out struct {
		OperationID string `json:"operationId"`
	}
	query := url.Values{"confirmName": {confirmName}}
	err := c.do(ctx, http.MethodDelete, managedPath(projectID, instanceID, "delete"), query, nil, &out)
	return out.OperationID, err
}

// ManagedOperation is an asynchronous change to an instance. Status is
// "queued", "running", "succeeded", "failed" or "canceled".
type ManagedOperation struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Error  *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) GetManagedOperation(ctx context.Context, projectID, instanceID, operationID string) (ManagedOperation, error) {
	var out ManagedOperation
	err := c.do(ctx, http.MethodGet, managedPath(projectID, instanceID, "operations", esc(operationID)), nil, nil, &out)
	return out, err
}

// RevealManagedPassword returns the admin user's password.
func (c *Client) RevealManagedPassword(ctx context.Context, projectID, instanceID string) (string, error) {
	var out struct {
		Value string `json:"value"`
	}
	err := c.do(ctx, http.MethodPost, managedPath(projectID, instanceID, "credentials", "reveal"), nil, map[string]any{}, &out)
	return out.Value, err
}

// DatabaseUser is a user of a managed database.
type DatabaseUser struct {
	Name         string   `json:"name"`
	Preset       string   `json:"preset"`
	Databases    []string `json:"databases"`
	AllDatabases bool     `json:"allDatabases"`
	IsPrimary    bool     `json:"isPrimary"`
}

// DatabaseUserInput sets a user's access.
type DatabaseUserInput struct {
	Name         string   `json:"name,omitempty"`
	Preset       string   `json:"preset"`
	Databases    []string `json:"databases,omitempty"`
	AllDatabases bool     `json:"allDatabases"`
}

func (c *Client) ListDatabaseUsers(ctx context.Context, projectID, instanceID string) ([]DatabaseUser, error) {
	var out struct {
		Items []DatabaseUser `json:"items"`
	}
	err := c.do(ctx, http.MethodGet, managedPath(projectID, instanceID, "users"), nil, nil, &out)
	return out.Items, err
}

// CreateDatabaseUser creates a user and returns its password, which the API
// shows only once.
func (c *Client) CreateDatabaseUser(ctx context.Context, projectID, instanceID string, in DatabaseUserInput) (string, error) {
	var out struct {
		Password string `json:"password"`
	}
	err := c.do(ctx, http.MethodPost, managedPath(projectID, instanceID, "users", "create"), nil, in, &out)
	return out.Password, err
}

func (c *Client) UpdateDatabaseUser(ctx context.Context, projectID, instanceID, userName string, in DatabaseUserInput) error {
	in.Name = ""
	return c.do(ctx, http.MethodPut, managedPath(projectID, instanceID, "users", esc(userName), "update"), nil, in, nil)
}

func (c *Client) DeleteDatabaseUser(ctx context.Context, projectID, instanceID, userName string) error {
	return c.do(ctx, http.MethodDelete, managedPath(projectID, instanceID, "users", esc(userName), "delete"), nil, nil, nil)
}

// DefaultManagedVersion returns the version AQS Cloud's catalog marks as the
// default for a database engine. The API does not pick one itself.
func (c *Client) DefaultManagedVersion(ctx context.Context, engine string) (string, error) {
	var out struct {
		Engines []struct {
			ID       string `json:"id"`
			Versions []struct {
				ID        string `json:"id"`
				IsDefault bool   `json:"isDefault"`
				Status    string `json:"status"`
			} `json:"versions"`
		} `json:"engines"`
	}
	if err := c.do(ctx, http.MethodGet, "/api/v1/managed/catalog", nil, nil, &out); err != nil {
		return "", err
	}
	for _, candidate := range out.Engines {
		if candidate.ID != engine {
			continue
		}
		for _, version := range candidate.Versions {
			if version.IsDefault {
				return version.ID, nil
			}
		}
		if len(candidate.Versions) > 0 {
			return candidate.Versions[0].ID, nil
		}
	}
	return "", &APIError{StatusCode: http.StatusNotFound, Code: "MANAGED_ENGINE_UNSUPPORTED", Message: "the catalog lists no version for engine " + engine}
}
