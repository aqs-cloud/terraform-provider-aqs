package client

import (
	"context"
	"net/http"
	"net/url"
)

// Bucket is an object storage bucket of a storage project.
type Bucket struct {
	ID                    string `json:"id"`
	Name                  string `json:"name"`
	Versioning            string `json:"versioning"`
	ImageRetentionSeconds int64  `json:"image_retention_seconds"`
	CreatedAt             string `json:"created_at"`
}

func storagePath(projectID string, rest ...string) string {
	return projectPath(projectID, append([]string{"storage"}, rest...)...)
}

func (c *Client) CreateBucket(ctx context.Context, projectID, name string) (Bucket, error) {
	var out Bucket
	err := c.do(ctx, http.MethodPost, storagePath(projectID, "buckets", "create"), nil, map[string]string{"name": name}, &out)
	return out, err
}

func (c *Client) ListBuckets(ctx context.Context, projectID string) ([]Bucket, error) {
	var out []Bucket
	err := c.do(ctx, http.MethodGet, storagePath(projectID, "buckets"), nil, nil, &out)
	return out, err
}

// UpdateBucket sets versioning ("disabled", "suspended" or "enabled") and,
// when retention is not nil, how long image variants are kept.
func (c *Client) UpdateBucket(ctx context.Context, projectID, name, versioning string, retention *int64) (Bucket, error) {
	body := map[string]any{"name": name, "versioning": versioning}
	if retention != nil {
		body["imageRetentionSeconds"] = *retention
	}
	var out Bucket
	err := c.do(ctx, http.MethodPut, storagePath(projectID, "buckets", "update"), nil, body, &out)
	return out, err
}

func (c *Client) DeleteBucket(ctx context.Context, projectID, name string) error {
	return c.do(ctx, http.MethodDelete, storagePath(projectID, "buckets", "delete"), url.Values{"name": {name}}, nil, nil)
}

// StorageAccessKey is an S3 access key. SecretKey is only returned at creation.
type StorageAccessKey struct {
	AccessKey   string `json:"access_key"`
	SecretKey   string `json:"secret_key"`
	Name        string `json:"name"`
	Permission  string `json:"permission"`
	BucketScope string `json:"bucket_scope"`
	RevokedAt   string `json:"revoked_at"`
}

func (c *Client) CreateStorageAccessKey(ctx context.Context, projectID, name, permission, bucketScope string) (StorageAccessKey, error) {
	body := map[string]string{"name": name, "permission": permission}
	if bucketScope != "" {
		body["bucketScope"] = bucketScope
	}
	var out StorageAccessKey
	err := c.do(ctx, http.MethodPost, storagePath(projectID, "access-keys", "create"), nil, body, &out)
	return out, err
}

func (c *Client) ListStorageAccessKeys(ctx context.Context, projectID string) ([]StorageAccessKey, error) {
	var out []StorageAccessKey
	err := c.do(ctx, http.MethodGet, storagePath(projectID, "access-keys"), nil, nil, &out)
	return out, err
}

func (c *Client) RevokeStorageAccessKey(ctx context.Context, projectID, accessKey string) error {
	return c.do(ctx, http.MethodDelete, storagePath(projectID, "access-keys", "revoke"), url.Values{"accessKey": {accessKey}}, nil, nil)
}

// StorageAPIKey is a key for the storage HTTP API. Key is only returned at creation.
type StorageAPIKey struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	TokenPrefix string `json:"tokenPrefix"`
	BucketName  string `json:"bucketName"`
	ExpiresAt   string `json:"expiresAt"`
	RevokedAt   string `json:"revokedAt"`
	Key         string `json:"key"`
}

func (c *Client) CreateStorageAPIKey(ctx context.Context, projectID, name, bucketName string, expiresInDays int64) (StorageAPIKey, error) {
	body := map[string]any{"name": name}
	if bucketName != "" {
		body["bucketName"] = bucketName
	}
	if expiresInDays > 0 {
		body["expiresInDays"] = expiresInDays
	}
	var out StorageAPIKey
	err := c.do(ctx, http.MethodPost, storagePath(projectID, "api-keys", "create"), nil, body, &out)
	return out, err
}

func (c *Client) ListStorageAPIKeys(ctx context.Context, projectID string) ([]StorageAPIKey, error) {
	var out []StorageAPIKey
	err := c.do(ctx, http.MethodGet, storagePath(projectID, "api-keys"), nil, nil, &out)
	return out, err
}

func (c *Client) RevokeStorageAPIKey(ctx context.Context, projectID, keyID string) error {
	return c.do(ctx, http.MethodDelete, storagePath(projectID, "api-keys", "revoke"), url.Values{"keyId": {keyID}}, nil, nil)
}
