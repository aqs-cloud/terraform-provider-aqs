package client

import (
	"context"
	"net/http"
	"net/url"
)

// CreateRealtimeServer starts creating a realtime server and returns its id,
// the operation to wait for and the id of the app the API creates with it.
func (c *Client) CreateRealtimeServer(ctx context.Context, projectID string, in CreateManagedInstanceInput, initialAppName string) (instanceID, operationID, appID string, err error) {
	in.Service, in.Engine, in.PublicAccess = "realtime", "", true
	if initialAppName != "" {
		in.InitialApp = &struct {
			Name string `json:"name"`
		}{Name: initialAppName}
	}
	out, err := c.createManagedInstance(ctx, projectID, in)
	if out.InitialApp != nil {
		appID = out.InitialApp.AppID
	}
	return out.Instance.ID, out.OperationID, appID, err
}

// RealtimeConnection is how clients reach a realtime server.
type RealtimeConnection struct {
	Host    string `json:"host"`
	WSURL   string `json:"wsUrl"`
	HTTPURL string `json:"httpUrl"`
	Ready   bool   `json:"ready"`
}

func (c *Client) GetRealtimeConnection(ctx context.Context, projectID, instanceID string) (RealtimeConnection, error) {
	var out RealtimeConnection
	err := c.do(ctx, http.MethodGet, managedPath(projectID, instanceID, "realtime", "connection"), nil, nil, &out)
	return out, err
}

// RealtimeAppSettings are the app settings the provider manages. Nil fields
// are left to the API.
type RealtimeAppSettings struct {
	AllowedOrigins            []string `json:"allowedOrigins,omitempty"`
	ClientEvents              *bool    `json:"clientEvents,omitempty"`
	RequireUserAuthentication *bool    `json:"requireUserAuthentication,omitempty"`
	MaxConnections            *int64   `json:"maxConnections,omitempty"`
}

// RealtimeKey is an app key; the secret is read with RevealRealtimeKey.
type RealtimeKey struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Status string `json:"status"`
}

// RealtimeApp is an app of a realtime server.
type RealtimeApp struct {
	AppID            string              `json:"appId"`
	Name             string              `json:"name"`
	Enabled          bool                `json:"enabled"`
	Settings         RealtimeAppSettings `json:"settings"`
	SettingsRevision int64               `json:"settingsRevision"`
	Keys             []RealtimeKey       `json:"keys"`
}

// ActiveKey returns the app's first active key.
func (a RealtimeApp) ActiveKey() (RealtimeKey, bool) {
	for _, key := range a.Keys {
		if key.Status == "active" {
			return key, true
		}
	}
	return RealtimeKey{}, false
}

func realtimeAppPath(projectID, instanceID string, rest ...string) string {
	return managedPath(projectID, instanceID, append([]string{"realtime", "apps"}, rest...)...)
}

// CreateRealtimeApp creates an app and returns it with the secret of its first key.
func (c *Client) CreateRealtimeApp(ctx context.Context, projectID, instanceID, name string, settings RealtimeAppSettings) (RealtimeApp, string, error) {
	var out struct {
		App    RealtimeApp `json:"app"`
		Secret string      `json:"secret"`
	}
	body := map[string]any{"name": name, "settings": settings}
	err := c.do(ctx, http.MethodPost, realtimeAppPath(projectID, instanceID, "create"), nil, body, &out)
	return out.App, out.Secret, err
}

func (c *Client) GetRealtimeApp(ctx context.Context, projectID, instanceID, appID string) (RealtimeApp, error) {
	var out RealtimeApp
	err := c.do(ctx, http.MethodGet, realtimeAppPath(projectID, instanceID, esc(appID)), nil, nil, &out)
	if err == nil && out.AppID == "" {
		return out, &APIError{StatusCode: http.StatusNotFound, Code: "NOT_FOUND", Message: "Realtime app not found"}
	}
	return out, err
}

func (c *Client) UpdateRealtimeApp(ctx context.Context, projectID, instanceID, appID, name string, enabled bool) error {
	body := map[string]any{"name": name, "enabled": enabled}
	return c.do(ctx, http.MethodPut, realtimeAppPath(projectID, instanceID, esc(appID), "update"), nil, body, nil)
}

// UpdateRealtimeAppSettings changes settings; revision must be the app's
// current settings revision.
func (c *Client) UpdateRealtimeAppSettings(ctx context.Context, projectID, instanceID, appID string, settings RealtimeAppSettings, revision int64) error {
	body := map[string]any{"settings": settings, "revision": revision}
	return c.do(ctx, http.MethodPut, realtimeAppPath(projectID, instanceID, esc(appID), "settings", "update"), nil, body, nil)
}

func (c *Client) DeleteRealtimeApp(ctx context.Context, projectID, instanceID, appID, confirmName string) error {
	query := url.Values{"confirmName": {confirmName}}
	return c.do(ctx, http.MethodDelete, realtimeAppPath(projectID, instanceID, esc(appID), "delete"), query, nil, nil)
}

// RevealRealtimeKey returns the secret of an app key.
func (c *Client) RevealRealtimeKey(ctx context.Context, projectID, instanceID, appID, keyID string) (string, error) {
	var out struct {
		Secret string `json:"secret"`
	}
	err := c.do(ctx, http.MethodPost, realtimeAppPath(projectID, instanceID, esc(appID), "keys", esc(keyID), "reveal"), nil, map[string]any{}, &out)
	return out.Secret, err
}
