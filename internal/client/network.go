package client

import (
	"context"
	"net/http"
)

// ContainerEndpoint is a public address of a container port.
type ContainerEndpoint struct {
	ID         string `json:"id"`
	Hostname   string `json:"hostname"`
	Port       int64  `json:"port"`
	Protocol   string `json:"protocol"`
	PublicPort *int64 `json:"publicPort"`
	TunnelURL  string `json:"tunnelUrl"`
	HTTPConfig *struct {
		SSL      bool `json:"ssl"`
		ForceSSL bool `json:"forceSsl"`
	} `json:"httpConfig"`
}

// ContainerCustomDomain is one of the account's domains attached to a container.
type ContainerCustomDomain struct {
	ID         string `json:"id"`
	DomainName string `json:"domainName"`
	Port       string `json:"port"`
	SSL        bool   `json:"ssl"`
	ForceSSL   bool   `json:"forceSsl"`
	Status     string `json:"status"`
}

// ContainerNetwork is what GET .../containers/:containerId/network returns.
type ContainerNetwork struct {
	ExpectedCnameTarget string                  `json:"expectedCnameTarget"`
	PublicEndpoints     []ContainerEndpoint     `json:"publicEndpoints"`
	CustomDomains       []ContainerCustomDomain `json:"customDomains"`
}

func containerNetworkPath(projectID, containerID string, rest ...string) string {
	path := projectPath(projectID, "containers", esc(containerID), "network")
	for _, part := range rest {
		path += "/" + part
	}
	return path
}

func (c *Client) GetContainerNetwork(ctx context.Context, projectID, containerID string) (ContainerNetwork, error) {
	var out ContainerNetwork
	err := c.do(ctx, http.MethodGet, containerNetworkPath(projectID, containerID), nil, nil, &out)
	return out, err
}

// HTTPRouteConfig sets TLS for an HTTP endpoint or domain.
type HTTPRouteConfig struct {
	SSL      bool `json:"ssl"`
	ForceSSL bool `json:"forceSsl"`
}

// ContainerEndpointInput is the body of POST .../network/endpoints/create.
type ContainerEndpointInput struct {
	Port       int64            `json:"port"`
	Protocol   string           `json:"protocol,omitempty"`
	Subdomain  string           `json:"subdomain,omitempty"`
	HTTPConfig *HTTPRouteConfig `json:"httpConfig,omitempty"`
}

// CreateContainerEndpoint publishes a container port and returns the endpoint id.
func (c *Client) CreateContainerEndpoint(ctx context.Context, projectID, containerID string, in ContainerEndpointInput) (string, error) {
	var out struct {
		EndpointID string `json:"endpointId"`
	}
	err := c.do(ctx, http.MethodPost, containerNetworkPath(projectID, containerID, "endpoints", "create"), nil, in, &out)
	return out.EndpointID, err
}

func (c *Client) UpdateContainerEndpoint(ctx context.Context, projectID, containerID, endpointID string, port int64, config *HTTPRouteConfig) error {
	body := map[string]any{"port": port}
	if config != nil {
		body["httpConfig"] = config
	}
	return c.do(ctx, http.MethodPost, containerNetworkPath(projectID, containerID, "endpoints", esc(endpointID), "update"), nil, body, nil)
}

func (c *Client) RemoveContainerEndpoint(ctx context.Context, projectID, containerID, endpointID string) error {
	return c.do(ctx, http.MethodPost, containerNetworkPath(projectID, containerID, "endpoints", esc(endpointID), "remove"), nil, map[string]any{}, nil)
}

// ContainerDomainInput routes one of the account's domains to a container port.
type ContainerDomainInput struct {
	DomainID string `json:"domainId,omitempty"`
	Port     string `json:"port"`
	SSL      bool   `json:"ssl"`
	ForceSSL bool   `json:"forceSsl"`
}

func (c *Client) AttachContainerDomain(ctx context.Context, projectID, containerID string, in ContainerDomainInput) error {
	return c.do(ctx, http.MethodPost, containerNetworkPath(projectID, containerID, "domains", "attach"), nil, in, nil)
}

func (c *Client) UpdateContainerDomain(ctx context.Context, projectID, containerID, domainID string, in ContainerDomainInput) error {
	in.DomainID = ""
	return c.do(ctx, http.MethodPost, containerNetworkPath(projectID, containerID, "domains", esc(domainID), "update"), nil, in, nil)
}

func (c *Client) RemoveContainerDomain(ctx context.Context, projectID, containerID, domainID string) error {
	return c.do(ctx, http.MethodPost, containerNetworkPath(projectID, containerID, "domains", esc(domainID), "remove"), nil, map[string]any{}, nil)
}

// LoadBalancerTarget is a container port a load balancer sends traffic to.
type LoadBalancerTarget struct {
	ID          string `json:"id,omitempty"`
	ContainerID string `json:"containerId"`
	Port        int64  `json:"port"`
	Weight      int64  `json:"weight"`
}

// LoadBalancerDomain is a hostname a load balancer answers on.
type LoadBalancerDomain struct {
	ID         string `json:"id"`
	DomainName string `json:"domainName"`
	SSL        bool   `json:"ssl"`
	ForceSSL   bool   `json:"forceSsl"`
	Status     string `json:"status"`
	LastError  string `json:"lastError"`
}

// LoadBalancerSettings are the settings of a load balancer that can change.
type LoadBalancerSettings struct {
	Name                   string `json:"name"`
	Description            string `json:"description"`
	Algorithm              string `json:"algorithm"`
	HealthcheckPath        string `json:"healthcheckPath"`
	HealthcheckIntervalSec int64  `json:"healthcheckIntervalSec"`
	Active                 bool   `json:"active"`
	CacheEnabled           bool   `json:"cacheEnabled"`
	CacheDefaultTTL        int64  `json:"cacheDefaultTtl"`
}

// LoadBalancer spreads traffic over containers of a project.
type LoadBalancer struct {
	ID string `json:"id"`
	LoadBalancerSettings
	Targets []LoadBalancerTarget `json:"targets"`
	Domains []LoadBalancerDomain `json:"domains"`
}

func lbPath(projectID string, rest ...string) string {
	return projectPath(projectID, append([]string{"load-balancers"}, rest...)...)
}

func (c *Client) CreateLoadBalancer(ctx context.Context, projectID string, in LoadBalancerSettings) (LoadBalancer, error) {
	var out LoadBalancer
	err := c.do(ctx, http.MethodPost, lbPath(projectID, "create"), nil, in, &out)
	return out, err
}

// GetLoadBalancer reads a load balancer. The API answers with no data for one
// that does not exist, which this reports as found == false.
func (c *Client) GetLoadBalancer(ctx context.Context, projectID, id string) (lb LoadBalancer, found bool, err error) {
	err = c.do(ctx, http.MethodGet, lbPath(projectID, esc(id)), nil, nil, &lb)
	if IsNotFound(err) {
		return lb, false, nil
	}
	return lb, err == nil && lb.ID != "", err
}

func (c *Client) UpdateLoadBalancer(ctx context.Context, projectID, id string, in LoadBalancerSettings) error {
	return c.do(ctx, http.MethodPut, lbPath(projectID, esc(id), "update"), nil, in, nil)
}

func (c *Client) DeleteLoadBalancer(ctx context.Context, projectID, id string) error {
	return c.do(ctx, http.MethodDelete, lbPath(projectID, esc(id), "delete"), nil, nil, nil)
}

func (c *Client) CreateLoadBalancerTarget(ctx context.Context, projectID, id string, target LoadBalancerTarget) error {
	target.ID = ""
	return c.do(ctx, http.MethodPost, lbPath(projectID, esc(id), "targets", "create"), nil, target, nil)
}

func (c *Client) UpdateLoadBalancerTarget(ctx context.Context, projectID, id, targetID string, weight int64) error {
	return c.do(ctx, http.MethodPut, lbPath(projectID, esc(id), "targets", esc(targetID), "update"), nil, map[string]int64{"weight": weight}, nil)
}

func (c *Client) DeleteLoadBalancerTarget(ctx context.Context, projectID, id, targetID string) error {
	return c.do(ctx, http.MethodDelete, lbPath(projectID, esc(id), "targets", esc(targetID), "delete"), nil, nil, nil)
}

// GenerateLoadBalancerDomain asks for a free hostname on the platform's domain.
func (c *Client) GenerateLoadBalancerDomain(ctx context.Context, projectID, baseName string) (string, error) {
	var out struct {
		Domain string `json:"domain"`
	}
	err := c.do(ctx, http.MethodPost, lbPath(projectID, "generate-domain"), nil, map[string]string{"baseName": baseName}, &out)
	return out.Domain, err
}

func (c *Client) CreateLoadBalancerDomain(ctx context.Context, projectID, id, domainName string, config HTTPRouteConfig) (LoadBalancerDomain, error) {
	body := map[string]any{"domainName": domainName, "ssl": config.SSL, "forceSsl": config.ForceSSL}
	var out LoadBalancerDomain
	err := c.do(ctx, http.MethodPost, lbPath(projectID, esc(id), "domains", "create"), nil, body, &out)
	return out, err
}

func (c *Client) UpdateLoadBalancerDomain(ctx context.Context, projectID, id, domainID string, config HTTPRouteConfig) error {
	return c.do(ctx, http.MethodPut, lbPath(projectID, esc(id), "domains", esc(domainID), "update"), nil, config, nil)
}

func (c *Client) DeleteLoadBalancerDomain(ctx context.Context, projectID, id, domainID string) error {
	return c.do(ctx, http.MethodDelete, lbPath(projectID, esc(id), "domains", esc(domainID), "delete"), nil, nil, nil)
}
