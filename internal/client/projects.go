package client

import (
	"context"
	"net/http"
)

// Project is a project as the API returns it. Create returns RegionID; Get
// returns Region.
type Project struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Type           string         `json:"type"`
	NetworkName    string         `json:"networkName"`
	Status         string         `json:"status"`
	OrganizationID string         `json:"organizationId"`
	RegionID       string         `json:"regionId"`
	Region         *ProjectRegion `json:"region"`
	CreatedAt      string         `json:"createdAt"`
	// GlobalProjectID is the parent global project of a child; empty for a
	// classic project.
	GlobalProjectID string `json:"globalProjectId"`
}

// ProjectRegion is the region object of a project.
type ProjectRegion struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
}

// RegionIdentifier returns the project's region id, whichever field carries it.
func (p Project) RegionIdentifier() string {
	if p.Region != nil && p.Region.ID != "" {
		return p.Region.ID
	}
	return p.RegionID
}

// CreateProjectInput is the body of POST /api/v1/projects/create.
type CreateProjectInput struct {
	Name           string `json:"name"`
	Type           string `json:"type"`
	RegionID       string `json:"regionId,omitempty"`
	ManagedService string `json:"managedService,omitempty"`
	OrganizationID string `json:"organizationId,omitempty"`
}

func (c *Client) CreateProject(ctx context.Context, in CreateProjectInput) (Project, error) {
	var out Project
	err := c.do(ctx, http.MethodPost, "/api/v1/projects/create", nil, in, &out)
	return out, err
}

func (c *Client) GetProject(ctx context.Context, projectID string) (Project, error) {
	var out Project
	err := c.do(ctx, http.MethodGet, projectPath(projectID), nil, nil, &out)
	return out, err
}

func (c *Client) DeleteProject(ctx context.Context, projectID string) error {
	return c.do(ctx, http.MethodDelete, projectPath(projectID, "delete"), nil, nil, nil)
}

// Region is a deployment region.
type Region struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Location string          `json:"location"`
	Products map[string]bool `json:"products"`
}

func (c *Client) ListRegions(ctx context.Context) ([]Region, error) {
	var out []Region
	err := c.do(ctx, http.MethodGet, "/api/v1/regions", nil, nil, &out)
	return out, err
}

// EnvVar is a project environment variable.
type EnvVar struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret bool   `json:"isSecret"`
}

func (c *Client) GetProjectEnv(ctx context.Context, projectID string) ([]EnvVar, error) {
	var out []EnvVar
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "env"), nil, nil, &out)
	return out, err
}

// SetProjectEnv replaces every environment variable of the project.
func (c *Client) SetProjectEnv(ctx context.Context, projectID string, vars []EnvVar) error {
	if vars == nil {
		vars = []EnvVar{}
	}
	body := map[string]any{"envVars": vars}
	return c.do(ctx, http.MethodPost, projectPath(projectID, "env", "update"), nil, body, nil)
}

// Domain is a custom domain registered on the account.
type Domain struct {
	ID                string `json:"id"`
	DomainName        string `json:"domainName"`
	Status            string `json:"status"`
	VerificationFQDN  string `json:"verificationFqdn"`
	VerificationToken string `json:"verificationToken"`
	CNAMETarget       string `json:"cnameTarget"`
	CreatedAt         string `json:"createdAt"`
}

func (c *Client) ListDomains(ctx context.Context) ([]Domain, error) {
	var out []Domain
	err := c.do(ctx, http.MethodGet, "/api/v1/domains", nil, nil, &out)
	return out, err
}

// CreateDomain registers a domain and returns its id.
func (c *Client) CreateDomain(ctx context.Context, domainName string) (string, error) {
	var out struct {
		DomainID string `json:"domainId"`
	}
	err := c.do(ctx, http.MethodPost, "/api/v1/domains/create", nil, map[string]string{"domainName": domainName}, &out)
	return out.DomainID, err
}

func (c *Client) RemoveDomain(ctx context.Context, domainID string) error {
	return c.do(ctx, http.MethodPost, "/api/v1/domains/"+esc(domainID)+"/remove", nil, map[string]any{}, nil)
}
