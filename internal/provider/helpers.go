package provider

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
)

// pollInterval is how often asynchronous changes are checked; tests shorten it.
var pollInterval = 3 * time.Second

const (
	shortWait = 10 * time.Minute
	longWait  = 30 * time.Minute
)

// clientFrom reads the API client the provider passed to a resource or data source.
func clientFrom(providerData any, diags *diag.Diagnostics) *client.Client {
	if providerData == nil {
		return nil
	}
	api, ok := providerData.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T. This is a bug in the provider.", providerData))
		return nil
	}
	return api
}

// waitUntil calls check every pollInterval until it reports done, fails, or
// the timeout passes.
func waitUntil(ctx context.Context, timeout time.Duration, what string, check func() (bool, error)) error {
	deadline := time.Now().Add(timeout)
	for {
		done, err := check()
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for %s", timeout, what)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// splitImportID splits "a/b/c" into exactly n non-empty parts.
func splitImportID(id string, n int) ([]string, bool) {
	parts := strings.Split(id, "/")
	if len(parts) != n {
		return nil, false
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return nil, false
		}
	}
	return parts, true
}

// replaceIfSet replaces the resource when the attribute changes, except when
// the state has no value for it. The API does not return every attribute, so
// an imported resource starts without them; filling one in must not destroy it.
func replaceIfSet() planmodifier.String {
	const description = "Changing this value replaces the resource."
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull()
		},
		description, description,
	)
}

// stringOrNull maps an empty API string to null.
func stringOrNull(value string) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(value)
}

// stringMap reads a map attribute into a Go map; null and unknown give an empty map.
func stringMap(ctx context.Context, value types.Map, diags *diag.Diagnostics) map[string]string {
	out := map[string]string{}
	if value.IsNull() || value.IsUnknown() {
		return out
	}
	diags.Append(value.ElementsAs(ctx, &out, false)...)
	return out
}

// mapValue builds a map attribute. An empty map stays null when the prior
// value was null, so an attribute the configuration leaves out shows no change.
func mapValue(ctx context.Context, values map[string]string, prior types.Map, diags *diag.Diagnostics) types.Map {
	if len(values) == 0 && prior.IsNull() {
		return types.MapNull(types.StringType)
	}
	out, d := types.MapValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	return out
}

// stringList reads a list attribute into a Go slice; null and unknown give nil.
func stringList(ctx context.Context, value types.List, diags *diag.Diagnostics) []string {
	if value.IsNull() || value.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(value.ElementsAs(ctx, &out, false)...)
	return out
}

// listValue builds a list attribute, keeping null for an empty list when the
// prior value was null.
func listValue(ctx context.Context, values []string, prior types.List, diags *diag.Diagnostics) types.List {
	if len(values) == 0 && prior.IsNull() {
		return types.ListNull(types.StringType)
	}
	if values == nil {
		values = []string{}
	}
	out, d := types.ListValueFrom(ctx, types.StringType, values)
	diags.Append(d...)
	return out
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// waitBoxOperation follows an operation of a box project until it ends. An
// operation that is no longer listed has finished: the list keeps unfinished
// operations and only the latest finished ones.
func waitBoxOperation(ctx context.Context, api *client.Client, projectID, operationID string) error {
	if operationID == "" {
		return nil
	}
	return waitUntil(ctx, longWait, "operation "+operationID, func() (bool, error) {
		operations, err := api.ListBoxOperations(ctx, projectID)
		if err != nil {
			return false, err
		}
		for _, operation := range operations {
			if operation.ID != operationID {
				continue
			}
			switch operation.Status {
			case "succeeded":
				return true, nil
			case "failed", "partial", "canceled":
				reason := operation.Status
				if operation.ErrorCode != "" {
					reason += " (" + operation.ErrorCode + ")"
				}
				return false, fmt.Errorf("the %s operation %s ended as %s; see the project's activity in the AQS Cloud dashboard", operation.Kind, operationID, reason)
			}
			return false, nil
		}
		return true, nil
	})
}

// replaceIfSetDescription describes the replaceIfSet rule for attributes of
// other types, which declare it inline.
const replaceIfSetDescription = "Changing this value replaces the resource."

// waitManagedOperation waits for an asynchronous change to a managed
// instance. An operation that can no longer be found has finished: a deleted
// instance drops its operations.
func waitManagedOperation(ctx context.Context, api *client.Client, projectID, instanceID, operationID string) error {
	if operationID == "" {
		return nil
	}
	return waitUntil(ctx, longWait, "operation "+operationID, func() (bool, error) {
		operation, err := api.GetManagedOperation(ctx, projectID, instanceID, operationID)
		if client.IsNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		switch operation.Status {
		case "succeeded":
			return true, nil
		case "failed", "canceled":
			reason := operation.Status
			if operation.Error != nil && operation.Error.Message != "" {
				reason = operation.Error.Message
			}
			return false, fmt.Errorf("the %s operation did not complete: %s", operation.Kind, reason)
		}
		return false, nil
	})
}

// idAttribute is the computed "id" of a resource.
func idAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		MarkdownDescription: description,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// parentAttribute is a required reference to a parent; changing it replaces the resource.
func parentAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Required:            true,
		MarkdownDescription: description + " Changing it replaces the resource.",
		PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
	}
}

// computedString is a string the API sets.
func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

// importParts reads an import ID of the form a/b/... into the named
// attributes, and reports whether it was valid.
func importParts(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, attributes ...string) bool {
	parts, ok := splitImportID(req.ID, len(attributes))
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Use the form "+strings.Join(attributes, "/")+".")
		return false
	}
	for i, attribute := range attributes {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(attribute), parts[i])...)
	}
	return !resp.Diagnostics.HasError()
}

// errorOrMissing words a failed read-back: the error, or that the API no
// longer lists the resource.
func errorOrMissing(err error) string {
	if err != nil {
		return err.Error()
	}
	return "AQS Cloud no longer lists it."
}

// useStateForUnknownString keeps a computed string that never changes.
func useStateForUnknownString() planmodifier.String { return stringplanmodifier.UseStateForUnknown() }

// retryBoxConflict runs a Box change again while AQS Cloud answers that
// another change to the same Box is still running. Terraform changes several
// parts of a Box at once, and the API takes them one at a time.
func retryBoxConflict(ctx context.Context, change func() error) error {
	deadline := time.Now().Add(3 * time.Minute)
	for {
		err := change()
		var apiErr *client.APIError
		if err == nil || !errors.As(err, &apiErr) || apiErr.Code != "BOX_OPERATION_CONFLICT" || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}

// deleteManagedInstance deletes a managed instance and waits until it is
// gone, because its project can only be deleted after that.
func deleteManagedInstance(ctx context.Context, api *client.Client, projectID, id, name string) error {
	operationID, err := api.DeleteManagedInstance(ctx, projectID, id, name)
	if client.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := waitManagedOperation(ctx, api, projectID, id, operationID); err != nil {
		return err
	}
	return waitUntil(ctx, longWait, "instance "+id+" to be deleted", func() (bool, error) {
		instance, err := api.GetManagedInstance(ctx, projectID, id)
		if client.IsNotFound(err) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		return instance.Status == "deleted", nil
	})
}

// projectRollouts keeps a change to a project's variables apart from changes
// to its containers within one Terraform run. AQS Cloud redeploys every
// container of the project when its variables change. A container setting
// saved during that redeploy is stored but never reaches the running
// container, and a variables change made while a container is deploying
// skips that container. Terraform changes both at once when it can, so the
// variables take the lock alone while the containers share it.
var projectRollouts sync.Map

func projectRollout(projectID string) *sync.RWMutex {
	lock, _ := projectRollouts.LoadOrStore(projectID, &sync.RWMutex{})
	return lock.(*sync.RWMutex)
}
