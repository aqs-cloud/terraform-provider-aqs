package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// FirewallRule is one rule of a box firewall. Ports and ICMP fields are nil
// when they do not apply.
type FirewallRule struct {
	Direction   string   `json:"direction"`
	Protocol    string   `json:"protocol"`
	RemoteCIDRs []string `json:"remote_cidrs"`
	PortStart   *int64   `json:"port_start,omitempty"`
	PortEnd     *int64   `json:"port_end,omitempty"`
	ICMPType    *int64   `json:"icmp_type,omitempty"`
	ICMPCode    *int64   `json:"icmp_code,omitempty"`
	Description string   `json:"description,omitempty"`
	Enabled     bool     `json:"enabled"`
}

// FirewallPolicy is the firewall of a box or of one of its network
// interfaces. Modes are "allowlist" or "allow_all"; an interface can also
// "inherit" the box's mode.
type FirewallPolicy struct {
	Generation   int64          `json:"generation,omitempty"`
	Enabled      bool           `json:"enabled"`
	InboundMode  string         `json:"inboundMode"`
	OutboundMode string         `json:"outboundMode"`
	Rules        []FirewallRule `json:"rules"`
	Status       string         `json:"status,omitempty"`
}

// firewallPath addresses the firewall of a box, or of one interface when
// nicID is set.
func firewallPath(projectID, boxID, nicID string, rest ...string) string {
	parts := []string{"boxes", esc(boxID)}
	if nicID != "" {
		parts = append(parts, "nics", esc(nicID))
	}
	parts = append(parts, "firewall")
	return projectPath(projectID, append(parts, rest...)...)
}

// GetBoxFirewall returns the firewall policy, or nil when there is none.
func (c *Client) GetBoxFirewall(ctx context.Context, projectID, boxID, nicID string) (*FirewallPolicy, error) {
	var out struct {
		Policy *FirewallPolicy `json:"policy"`
	}
	err := c.do(ctx, http.MethodGet, firewallPath(projectID, boxID, nicID), nil, nil, &out)
	return out.Policy, err
}

// PutBoxFirewall replaces the firewall policy and returns the stored policy
// and the operation to wait for.
func (c *Client) PutBoxFirewall(ctx context.Context, projectID, boxID, nicID string, policy FirewallPolicy) (FirewallPolicy, string, error) {
	if policy.Rules == nil {
		policy.Rules = []FirewallRule{}
	}
	policy.Status = ""
	var out struct {
		Policy      FirewallPolicy `json:"policy"`
		OperationID string         `json:"operationId"`
	}
	err := c.do(ctx, http.MethodPut, firewallPath(projectID, boxID, nicID, "update"), nil, policy, &out)
	return out.Policy, out.OperationID, err
}

func (c *Client) DeleteBoxFirewall(ctx context.Context, projectID, boxID, nicID string, generation int64) (string, error) {
	var out struct {
		OperationID string `json:"operationId"`
	}
	query := url.Values{"generation": {strconv.FormatInt(generation, 10)}}
	err := c.do(ctx, http.MethodDelete, firewallPath(projectID, boxID, nicID, "delete"), query, nil, &out)
	return out.OperationID, err
}

// GatewayTarget is the box port a gateway sends requests to.
type GatewayTarget struct {
	BoxID  string `json:"boxId"`
	Port   int64  `json:"port"`
	Scheme string `json:"scheme,omitempty"`
}

// GatewayHost is the address of a gateway.
type GatewayHost struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Hostname   string `json:"hostname"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	CertStatus string `json:"certStatus"`
	DNSRecords []struct {
		Type    string `json:"type"`
		Name    string `json:"name"`
		Value   string `json:"value"`
		Purpose string `json:"purpose"`
	} `json:"dnsRecords"`
}

// Gateway is an HTTP gateway in front of boxes. Routes and Settings keep the
// API's own JSON, so an update sends back the parts the provider does not manage.
type Gateway struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Status    string           `json:"status"`
	URL       string           `json:"url"`
	Revision  int64            `json:"revision"`
	LastError string           `json:"lastError"`
	Routes    []map[string]any `json:"routes"`
	Settings  map[string]any   `json:"settings"`
	Hosts     []GatewayHost    `json:"hosts"`
}

// CreateGatewayInput is the body of POST .../box-gateways/create.
type CreateGatewayInput struct {
	Name       string        `json:"name"`
	Subdomain  string        `json:"subdomain,omitempty"`
	DomainName string        `json:"domainName,omitempty"`
	Target     GatewayTarget `json:"target"`
}

func (c *Client) CreateGateway(ctx context.Context, projectID string, in CreateGatewayInput) (Gateway, error) {
	var out Gateway
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "box-gateways", "create"), nil, in, &out)
	return out, err
}

func (c *Client) GetGateway(ctx context.Context, projectID, gatewayID string) (Gateway, error) {
	var out Gateway
	err := c.do(ctx, http.MethodGet, projectPath(projectID, "box-gateways", esc(gatewayID)), nil, nil, &out)
	if err == nil && out.ID == "" {
		return out, &APIError{StatusCode: http.StatusNotFound, Code: "NOT_FOUND", Message: "Gateway not found"}
	}
	return out, err
}

// UpdateGateway changes a gateway. Fields left nil or empty stay as they are;
// revision must be the gateway's current revision.
func (c *Client) UpdateGateway(ctx context.Context, projectID, gatewayID string, revision int64, name string, routes []map[string]any, settings map[string]any) (Gateway, error) {
	body := map[string]any{"revision": revision}
	if name != "" {
		body["name"] = name
	}
	if routes != nil {
		body["routes"] = routes
	}
	if settings != nil {
		body["settings"] = settings
	}
	var out Gateway
	err := c.do(ctx, http.MethodPut, projectPath(projectID, "box-gateways", esc(gatewayID), "update"), nil, body, &out)
	return out, err
}

// SyncGateway makes AQS Cloud apply the gateway again and returns it.
func (c *Client) SyncGateway(ctx context.Context, projectID, gatewayID string) (Gateway, error) {
	var out Gateway
	err := c.do(ctx, http.MethodPost, projectPath(projectID, "box-gateways", esc(gatewayID), "sync"), nil, map[string]any{}, &out)
	return out, err
}

func (c *Client) DeleteGateway(ctx context.Context, projectID, gatewayID string) error {
	return c.do(ctx, http.MethodDelete, projectPath(projectID, "box-gateways", esc(gatewayID), "delete"), nil, nil, nil)
}

// GatewayTargetOf reads the first target of a route.
func GatewayTargetOf(route map[string]any) (GatewayTarget, bool) {
	raw, err := json.Marshal(route["targets"])
	if err != nil {
		return GatewayTarget{}, false
	}
	var targets []GatewayTarget
	if json.Unmarshal(raw, &targets) != nil || len(targets) == 0 {
		return GatewayTarget{}, false
	}
	return targets[0], true
}
