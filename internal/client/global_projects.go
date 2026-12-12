package client

import (
	"context"
	"errors"
	"net/http"
)

// GlobalProject is a global project as the API summarizes it: one project
// across every region, holding regional child projects created on demand.
type GlobalProject struct {
	ID               string                `json:"id"`
	Kind             string                `json:"kind"`
	Name             string                `json:"name"`
	Status           string                `json:"status"`
	Ownership        string                `json:"ownership"`
	OrganizationID   string                `json:"organizationId"`
	OrganizationName string                `json:"organizationName"`
	GroupID          string                `json:"groupId"`
	Budget           string                `json:"budget"`
	Regions          []GlobalProjectRegion `json:"regions"`
	CreatedAt        string                `json:"createdAt"`
	UpdatedAt        string                `json:"updatedAt"`
}

// GlobalProjectRegion is a region holding Cells, Boxes or Storage of a global project.
type GlobalProjectRegion struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
}

// CreateGlobalProjectInput is the body of POST /api/v1/global-projects/create.
type CreateGlobalProjectInput struct {
	Name           string `json:"name"`
	OrganizationID string `json:"organizationId,omitempty"`
	Budget         string `json:"budget,omitempty"`
}

// UpdateGlobalProjectInput is the body of PUT /api/v1/global-projects/:id/update;
// nil fields are left unchanged.
type UpdateGlobalProjectInput struct {
	Name   *string `json:"name,omitempty"`
	Budget *string `json:"budget,omitempty"`
}

// EnsureChildInput is the body of POST /api/v1/global-projects/:id/children/ensure.
type EnsureChildInput struct {
	Type           string `json:"type"`
	RegionID       string `json:"regionId,omitempty"`
	ManagedService string `json:"managedService,omitempty"`
}

// EnsuredChild is the regional child project that holds resources of a type
// in a region; ProjectID works with every regional product endpoint.
type EnsuredChild struct {
	ProjectID    string `json:"projectId"`
	Type         string `json:"type"`
	RegionID     string `json:"regionId"`
	NetworkLabel string `json:"networkLabel"`
	Created      bool   `json:"created"`
}

func globalProjectPath(id string, rest ...string) string {
	path := "/api/v1/global-projects/" + esc(id)
	for _, part := range rest {
		path += "/" + part
	}
	return path
}

func (c *Client) CreateGlobalProject(ctx context.Context, in CreateGlobalProjectInput) (GlobalProject, error) {
	var out GlobalProject
	err := c.do(ctx, http.MethodPost, "/api/v1/global-projects/create", nil, in, &out)
	return out, err
}

func (c *Client) GetGlobalProject(ctx context.Context, id string) (GlobalProject, error) {
	var out GlobalProject
	err := c.do(ctx, http.MethodGet, globalProjectPath(id), nil, nil, &out)
	return out, err
}

func (c *Client) UpdateGlobalProject(ctx context.Context, id string, in UpdateGlobalProjectInput) (GlobalProject, error) {
	var out GlobalProject
	err := c.do(ctx, http.MethodPut, globalProjectPath(id, "update"), nil, in, &out)
	return out, err
}

// DeleteGlobalProject deletes an empty global project and its children. The
// API refuses with 409 GLOBAL_PROJECT_NOT_EMPTY while resources remain.
func (c *Client) DeleteGlobalProject(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, globalProjectPath(id, "delete"), nil, nil, nil)
}

// EnsureGlobalProjectChild returns the child project of the type in the
// region, creating it on first use.
func (c *Client) EnsureGlobalProjectChild(ctx context.Context, id string, in EnsureChildInput) (EnsuredChild, error) {
	var out EnsuredChild
	err := c.do(ctx, http.MethodPost, globalProjectPath(id, "children", "ensure"), nil, in, &out)
	return out, err
}

// HasCode reports whether err is an API error with the code, such as
// GLOBAL_PROJECT_NOT_EMPTY.
func HasCode(err error, code string) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Code == code
}
