// Package fakeapi is an in-memory stand-in for the AQS Cloud API, used by the
// provider's acceptance tests. It follows the request and response shapes of
// the API's OpenAPI document for the endpoints the provider calls, and makes
// new resources pass through their transitional statuses so the provider's
// waiting is exercised.
package fakeapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Token is the bearer token the fake accepts.
const Token = "test-token"

type project struct {
	ID, Name, Type, RegionID, OrganizationID, ManagedService string
	// GlobalProjectID is the parent of a global project's child.
	GlobalProjectID string
	polls           int
	needsSync       bool
	env             []map[string]any
}

type volume struct {
	ID, ProjectID, Name, Description, PerformanceMode string
	SizeGB                                            float64
	polls                                             int
}

type container struct {
	ID, ProjectID string
	Body          map[string]any
	polls         int
	// rolling is set while a change to the project's variables redeploys the
	// container.
	rolling bool
}

type domain struct {
	ID, Name string
}

type dbUser struct {
	Name, Preset string
	Databases    []string
	All          bool
}

type instance struct {
	ID, ProjectID, Name, Engine, Version string
	CPU, MemoryMiB, StorageGiB           float64
	PublicAccess, DeletionProtection     bool
	DefaultDatabase, AdminUsername       string
	Deleted, Upgraded                    bool
	users                                []*dbUser
	ops                                  map[string]int
}

// Server is the fake API.
type Server struct {
	*httptest.Server

	mu         sync.Mutex
	seq        int
	projects   map[string]*project
	volumes    map[string]*volume
	containers map[string]*container
	domains    map[string]*domain
	instances  map[string]*instance
	boxes      map[string]*box
	boxVolumes map[string]*boxVolume
	mappings   map[string]*portMapping
	boxOps     []*boxOp
	calls      []string
	lost       int
	imageRoute string
	x          *ext
	globals    map[string]*globalProject
}

// How the image route misbehaves, for SetImageRoute.
const (
	// ImageRouteMissing is a platform that does not have the route yet.
	ImageRouteMissing = "missing"
	// ImageRolloutThenTimeout rolls the image out, but a gateway answers first.
	ImageRolloutThenTimeout = "rollout-then-timeout"
	// ImageTimeout is a gateway answering for a rollout that never happens.
	ImageTimeout = "timeout"
)

// SetImageRoute makes the image route misbehave; "" restores it.
func (s *Server) SetImageRoute(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.imageRoute = mode
}

// New starts a fake API server; close it with Close.
func New() *Server {
	s := &Server{
		projects:   map[string]*project{},
		volumes:    map[string]*volume{},
		containers: map[string]*container{},
		domains:    map[string]*domain{},
		instances:  map[string]*instance{},
		boxes:      map[string]*box{},
		boxVolumes: map[string]*boxVolume{},
		mappings:   map[string]*portMapping{},
		x:          newExt(),
		globals:    map[string]*globalProject{},
	}
	mux := http.NewServeMux()
	p := "/api/v1/projects/{projectId}"
	i := p + "/managed/instances/{instanceId}"
	routes := map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v1/regions":                           s.listRegions,
		"POST /api/v1/projects/create":                  s.createProject,
		"GET " + p:                                      s.getProject,
		"DELETE " + p + "/delete":                       s.deleteProject,
		"GET " + p + "/env":                             s.getEnv,
		"POST " + p + "/env/update":                     s.setEnv,
		"POST " + p + "/volumes/create":                 s.createVolume,
		"GET " + p + "/volumes/{id}":                    s.getVolume,
		"POST " + p + "/volumes/{id}/resize":            s.resizeVolume,
		"DELETE " + p + "/volumes/{id}/remove":          s.removeVolume,
		"POST " + p + "/containers/create":              s.createContainer,
		"GET " + p + "/containers/{id}":                 s.getContainer,
		"PATCH " + p + "/containers/{id}/config":        s.patchContainer,
		"PUT " + p + "/terraform/containers/{id}/image": s.putContainerImage,
		"DELETE " + p + "/containers/{id}/remove":       s.removeContainer,
		"GET /api/v1/domains":                           s.listDomains,
		"POST /api/v1/domains/create":                   s.createDomain,
		"POST /api/v1/domains/{id}/remove":              s.removeDomain,
		"GET /api/v1/pricing/managed/estimate":          s.estimate,
		"POST " + p + "/managed/instances/create":       s.createInstance,
		"GET " + i:                                   s.getInstance,
		"PUT " + i + "/update":                       s.renameInstance,
		"POST " + i + "/resize":                      s.resizeInstance,
		"DELETE " + i + "/delete":                    s.deleteInstance,
		"PUT " + i + "/deletion-protection/update":   s.setDeletionProtection,
		"PUT " + i + "/network/public-access/update": s.setPublicAccess,
		"GET " + i + "/operations/{operationId}":     s.getOperation,
		"POST " + i + "/credentials/reveal":          s.revealCredentials,
		"GET " + i + "/users":                        s.listUsers,
		"POST " + i + "/users/create":                s.createUser,
		"PUT " + i + "/users/{userName}/update":      s.updateUser,
		"DELETE " + i + "/users/{userName}/delete":   s.deleteUser,
	}
	for pattern, handler := range s.boxRoutes(p) {
		routes[pattern] = handler
	}
	for pattern, handler := range s.globalRoutes() {
		routes[pattern] = handler
	}
	for pattern, handler := range s.moreRoutes(p) {
		routes[pattern] = handler
	}
	for pattern, handler := range routes {
		mux.HandleFunc(pattern, s.guard(pattern, handler))
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fail(w, http.StatusNotFound, "ROUTE_NOT_FOUND", "the fake API has no route "+r.Method+" "+r.URL.Path)
	})
	s.Server = httptest.NewServer(mux)
	return s
}

// guard checks the token, records the call and serializes handlers.
func (s *Server) guard(pattern string, handler func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+Token {
			fail(w, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid token")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.calls = append(s.calls, pattern)
		handler(w, r)
	}
}

// Calls returns how many times a route such as "POST /api/v1/projects/create" was called.
func (s *Server) Calls(pattern string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, call := range s.calls {
		if call == pattern {
			n++
		}
	}
	return n
}

// Empty reports whether every resource has been deleted.
func (s *Server) Empty() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := 0
	for _, in := range s.instances {
		if !in.Deleted {
			live++
		}
	}
	envs := 0
	for _, p := range s.projects {
		envs += len(p.env)
	}
	boxParts := len(s.boxes) + len(s.boxVolumes) + len(s.mappings)
	if n := s.x.leftovers(); n > 0 {
		return fmt.Errorf("fake API still holds %d endpoints, attached domains, load balancers, buckets, keys, firewalls, gateways or realtime apps", n)
	}
	if n := len(s.globals); n > 0 {
		return fmt.Errorf("fake API still holds %d global projects", n)
	}
	if n := len(s.projects) + len(s.volumes) + len(s.containers) + len(s.domains) + live + envs + boxParts; n > 0 {
		return fmt.Errorf("fake API still holds %d projects, %d volumes, %d containers, %d domains, %d instances, %d env vars, %d boxes, %d box volumes, %d port mappings",
			len(s.projects), len(s.volumes), len(s.containers), len(s.domains), live, envs, len(s.boxes), len(s.boxVolumes), len(s.mappings))
	}
	return nil
}

// SetContainerEnv changes a container's variables behind Terraform's back.
func (s *Server) SetContainerEnv(containerID string, vars []map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.containers[containerID]; c != nil {
		c.Body["environmentVariables"] = toAnySlice(vars)
	}
}

// RemoveContainer deletes a container behind Terraform's back.
func (s *Server) RemoveContainer(containerID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.containers, containerID)
}

func toAnySlice(items []map[string]any) []any {
	out := make([]any, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	return out
}

func (s *Server) nextID(prefix string) string {
	s.seq++
	return prefix + "_" + strconv.Itoa(s.seq)
}

func ok(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true, "data": data, "meta": map[string]string{"requestId": "req_fake", "timestamp": "2026-01-01T00:00:00.000Z"},
	})
}

func fail(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": false, "error": map[string]string{"code": code, "message": message}, "meta": map[string]string{"requestId": "req_fake"},
	})
}

func body(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var out map[string]any
	if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body")
		return nil, false
	}
	return out, true
}

func str(m map[string]any, key string) string {
	value, _ := m[key].(string)
	return value
}

func num(m map[string]any, key string) float64 {
	value, _ := m[key].(float64)
	return value
}

func flag(m map[string]any, key string) bool {
	value, _ := m[key].(bool)
	return value
}

const createdAt = "2026-01-01T00:00:00.000Z"

// --- regions and projects ---

func (s *Server) listRegions(w http.ResponseWriter, _ *http.Request) {
	ok(w, []map[string]any{
		{"id": "reg_kgl1", "name": "Kigali", "location": "Kigali, Rwanda", "primaryProvider": "aqs",
			"products": map[string]bool{"cell": true, "box": true, "storage": true, "mail": false, "stream": true, "analytics": true}},
		{"id": "reg_nbo1", "name": "Nairobi", "location": "Nairobi, Kenya", "primaryProvider": "aqs",
			"products": map[string]bool{"cell": true, "box": false, "storage": false, "mail": false, "stream": false, "analytics": false}},
	})
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) *project {
	p := s.projects[r.PathValue("projectId")]
	if p == nil {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Project not found")
	}
	return p
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	in, good := body(w, r)
	if !good {
		return
	}
	if str(in, "name") == "" || str(in, "type") == "" {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "name and type are required")
		return
	}
	p := &project{
		ID: s.nextID("prj"), Name: str(in, "name"), Type: str(in, "type"), RegionID: str(in, "regionId"),
		OrganizationID: str(in, "organizationId"), ManagedService: str(in, "managedService"), polls: 1,
	}
	// A box project stays provisioning until its network is synced.
	p.needsSync = p.Type == "box"
	if p.RegionID == "" {
		fail(w, http.StatusBadRequest, "REGION_REQUIRED", "A project region is required")
		return
	}
	s.projects[p.ID] = p
	ok(w, map[string]any{
		"id": p.ID, "name": p.Name, "networkName": "net-" + p.ID, "status": "provisioning", "ownership": "personal",
		"organizationId": p.OrganizationID, "regionId": p.RegionID, "type": p.Type, "createdAt": createdAt,
	})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	status := "healthy"
	if p.polls > 0 || p.needsSync {
		if p.polls > 0 {
			p.polls--
		}
		status = "provisioning"
	}
	// The real API reports "global" for a managed project, whatever region it was created with.
	region := p.RegionID
	if p.Type == "managed" {
		region = "global"
	}
	ok(w, map[string]any{
		"id": p.ID, "name": p.Name, "type": p.Type, "networkName": "net-" + p.ID, "status": status,
		"ownership": "personal", "organizationId": p.OrganizationID,
		"region":    map[string]any{"id": region, "name": "Kigali", "location": "Kigali, Rwanda"},
		"createdAt": createdAt, "globalProjectId": nullable(p.GlobalProjectID),
	})
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	if p.GlobalProjectID != "" {
		fail(w, http.StatusConflict, "GLOBAL_PROJECT_CHILD", "This project is part of a global project; delete the global project instead.")
		return
	}
	for _, in := range s.instances {
		if in.ProjectID == p.ID && !in.Deleted {
			fail(w, http.StatusConflict, "PROJECT_NOT_EMPTY", "Delete all managed instances before deleting this project")
			return
		}
	}
	for _, c := range s.containers {
		if c.ProjectID == p.ID {
			fail(w, http.StatusBadRequest, "BAD_REQUEST", "Cannot delete project with existing containers. Please delete all containers first.")
			return
		}
	}
	for _, v := range s.volumes {
		if v.ProjectID == p.ID {
			fail(w, http.StatusBadRequest, "BAD_REQUEST", "Cannot delete project with existing volumes.")
			return
		}
	}
	if s.hasBoxResources(p.ID) {
		fail(w, http.StatusConflict, "PROJECT_NOT_EMPTY", "Delete all Boxes and VM volumes before deleting this project")
		return
	}
	delete(s.projects, p.ID)
	ok(w, map[string]any{"success": true})
}

func (s *Server) getEnv(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	vars := append([]map[string]any{}, p.env...)
	sort.Slice(vars, func(a, b int) bool { return str(vars[a], "key") < str(vars[b], "key") })
	ok(w, vars)
}

func (s *Server) setEnv(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	raw, _ := in["envVars"].([]any)
	if len(raw) > 50 {
		fail(w, http.StatusBadRequest, "TOO_MANY_PROJECT_ENVIRONMENT_VARIABLES", "A project can define at most 50 environment variables")
		return
	}
	vars := []map[string]any{}
	for n, item := range raw {
		v, _ := item.(map[string]any)
		if str(v, "value") == "" {
			fail(w, http.StatusBadRequest, "INVALID_PROJECT_ENVIRONMENT_VALUE", "Environment variable values must be between 1 and 32768 characters")
			return
		}
		vars = append(vars, map[string]any{"id": "penv_" + strconv.Itoa(n), "key": str(v, "key"), "value": str(v, "value"), "isSecret": flag(v, "isSecret")})
	}
	p.env = vars
	// The API redeploys the project's containers before it answers, and other
	// requests are served meanwhile.
	redeployed := []*container{}
	for _, c := range s.containers {
		if c.ProjectID == p.ID {
			c.rolling = true
			redeployed = append(redeployed, c)
		}
	}
	if len(redeployed) > 0 {
		s.mu.Unlock()
		time.Sleep(150 * time.Millisecond)
		s.mu.Lock()
		for _, c := range redeployed {
			c.rolling = false
		}
	}
	ok(w, map[string]any{"success": true, "count": len(vars), "redeployed": len(redeployed)})
}

// LostUpdates counts container settings saved while the container was being
// redeployed: the real API stores them without applying them to the running
// container.
func (s *Server) LostUpdates() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lost
}

// --- volumes ---

func (s *Server) volume(w http.ResponseWriter, r *http.Request) *volume {
	v := s.volumes[r.PathValue("id")]
	if v == nil || v.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "VOLUME_NOT_FOUND", "Volume not found")
		return nil
	}
	return v
}

func (s *Server) createVolume(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	size := num(in, "sizeGb")
	if size < 1 {
		fail(w, http.StatusBadRequest, "INVALID_VOLUME_SIZE", "Volume size must be between 1 and 819200 GB")
		return
	}
	v := &volume{ID: s.nextID("vol"), ProjectID: p.ID, Name: str(in, "name"), Description: str(in, "description"),
		PerformanceMode: str(in, "performanceMode"), SizeGB: size, polls: 1}
	if v.PerformanceMode == "" {
		v.PerformanceMode = "balanced"
	}
	s.volumes[v.ID] = v
	ok(w, map[string]any{"id": v.ID, "projectId": p.ID, "name": v.Name, "sizeGb": fmt.Sprintf("%.2f", size), "status": "creating", "createdAt": createdAt})
}

func (s *Server) getVolume(w http.ResponseWriter, r *http.Request) {
	v := s.volume(w, r)
	if v == nil {
		return
	}
	status := "available"
	if v.polls > 0 {
		v.polls--
		status = "creating"
	}
	for _, c := range s.containers {
		mounts, _ := c.Body["volumeMounts"].([]any)
		for _, m := range mounts {
			if mount, _ := m.(map[string]any); str(mount, "volumeId") == v.ID && status == "available" {
				status = "attached"
			}
		}
	}
	var description any
	if v.Description != "" {
		description = v.Description
	}
	ok(w, map[string]any{
		"id": v.ID, "projectId": v.ProjectID, "name": v.Name, "description": description,
		"sizeGb": fmt.Sprintf("%.2f", v.SizeGB), "performanceMode": v.PerformanceMode, "status": status,
		"readOnly": false, "createdAt": createdAt, "updatedAt": createdAt,
	})
}

func (s *Server) resizeVolume(w http.ResponseWriter, r *http.Request) {
	v := s.volume(w, r)
	if v == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	target := num(in, "targetSizeGb")
	if target <= v.SizeGB {
		fail(w, http.StatusBadRequest, "INVALID_VOLUME_SIZE", "A volume can only grow")
		return
	}
	previous := v.SizeGB
	v.SizeGB = target
	ok(w, map[string]any{"previousSizeGb": fmt.Sprintf("%.2f", previous), "sizeGb": fmt.Sprintf("%.2f", target), "status": "available"})
}

func (s *Server) removeVolume(w http.ResponseWriter, r *http.Request) {
	v := s.volume(w, r)
	if v == nil {
		return
	}
	for _, c := range s.containers {
		mounts, _ := c.Body["volumeMounts"].([]any)
		for _, m := range mounts {
			if mount, _ := m.(map[string]any); str(mount, "volumeId") == v.ID {
				fail(w, http.StatusConflict, "VOLUME_IN_USE", "Detach the volume from its containers first")
				return
			}
		}
	}
	delete(s.volumes, v.ID)
	ok(w, map[string]any{"success": true, "projectId": v.ProjectID})
}

// --- containers ---

func (s *Server) container(w http.ResponseWriter, r *http.Request) *container {
	c := s.containers[r.PathValue("id")]
	if c == nil || c.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "CONTAINER_NOT_FOUND", "Container not found")
		return nil
	}
	return c
}

func (s *Server) createContainer(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	source, _ := in["source"].(map[string]any)
	resources, _ := in["resources"].(map[string]any)
	if str(in, "name") == "" || str(source, "dockerImage") == "" || resources == nil {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "name, source.dockerImage and resources are required")
		return
	}
	if cpu := num(resources, "cpu"); cpu < 0.1 || cpu > 32 {
		fail(w, http.StatusBadRequest, "INVALID_CONTAINER_CPU", "CPU must be between 0.1 and 32 cores")
		return
	}
	for _, m := range anySlice(in["volumeMounts"]) {
		mount, _ := m.(map[string]any)
		if v := s.volumes[str(mount, "volumeId")]; v == nil || v.ProjectID != p.ID {
			fail(w, http.StatusBadRequest, "VOLUME_NOT_FOUND", "Volume not found")
			return
		}
	}
	c := &container{ID: s.nextID("ctr"), ProjectID: p.ID, polls: 2, Body: map[string]any{
		"name":                 str(in, "name"),
		"kind":                 orDefault(str(in, "kind"), "service"),
		"tier":                 orDefault(str(in, "tier"), "shared"),
		"source":               map[string]any{"type": "docker", "dockerImage": str(source, "dockerImage")},
		"resources":            resources,
		"process":              orObject(in["process"]),
		"ports":                anySlice(in["ports"]),
		"environmentVariables": anySlice(in["environmentVariables"]),
		"volumeMounts":         anySlice(in["volumeMounts"]),
	}}
	s.containers[c.ID] = c
	ok(w, map[string]any{"id": c.ID, "projectId": p.ID, "name": c.Body["name"], "kind": c.Body["kind"], "tier": c.Body["tier"],
		"status": "pending", "runtimeId": nil, "createdAt": createdAt})
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func orObject(value any) map[string]any {
	if object, isObject := value.(map[string]any); isObject {
		return object
	}
	return map[string]any{}
}

func anySlice(value any) []any {
	items, _ := value.([]any)
	if items == nil {
		return []any{}
	}
	return items
}

func (s *Server) getContainer(w http.ResponseWriter, r *http.Request) {
	c := s.container(w, r)
	if c == nil {
		return
	}
	status := "running"
	if c.polls > 0 {
		c.polls--
		status = "deploying"
	}
	// Secrets are returned without their value, as the real API does.
	env := []any{}
	for _, item := range anySlice(c.Body["environmentVariables"]) {
		v, _ := item.(map[string]any)
		entry := map[string]any{"key": str(v, "key"), "isSecret": flag(v, "isSecret")}
		if !flag(v, "isSecret") {
			entry["value"] = str(v, "value")
		}
		env = append(env, entry)
	}
	// The API lists ports and mounts in its own order, not the request's.
	ports := append([]any{}, anySlice(c.Body["ports"])...)
	sort.SliceStable(ports, func(a, b int) bool {
		return num(ports[a].(map[string]any), "container") < num(ports[b].(map[string]any), "container")
	})
	ports = append(ports, s.endpointPorts(c.ID)...)
	mounts := []any{}
	for _, item := range anySlice(c.Body["volumeMounts"]) {
		m, _ := item.(map[string]any)
		mounts = append(mounts, map[string]any{"volumeId": str(m, "volumeId"), "volumeName": "vol", "dockerVolumeName": "dv",
			"mountPoint": str(m, "mountPoint"), "readOnly": flag(m, "readOnly"), "sizeGb": "1.00"})
	}
	sort.SliceStable(mounts, func(a, b int) bool {
		return str(mounts[a].(map[string]any), "mountPoint") < str(mounts[b].(map[string]any), "mountPoint")
	})
	ok(w, map[string]any{
		"id": c.ID, "projectId": c.ProjectID, "name": c.Body["name"], "kind": c.Body["kind"], "tier": c.Body["tier"],
		"status": status, "source": c.Body["source"], "resources": c.Body["resources"], "process": c.Body["process"],
		"runtime":              map[string]any{"autoSleep": true, "autoScale": false, "is24x7": false},
		"networking":           map[string]any{"ports": ports},
		"primaryNetworkAlias":  fmt.Sprintf("%v.internal", c.Body["name"]),
		"environmentVariables": env, "volumeMounts": mounts, "createdAt": createdAt, "updatedAt": createdAt,
	})
}

func (s *Server) patchContainer(w http.ResponseWriter, r *http.Request) {
	c := s.container(w, r)
	if c == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	if vars, has := in["environmentVariables"]; has {
		c.Body["environmentVariables"] = anySlice(vars)
	}
	if process, has := in["process"].(map[string]any); has {
		merged := orObject(c.Body["process"])
		for key, value := range process {
			if items, _ := value.([]any); len(items) == 0 {
				delete(merged, key)
			} else {
				merged[key] = value
			}
		}
		c.Body["process"] = merged
	}
	if resources, has := in["resources"].(map[string]any); has {
		if str(resources, "tier") == "" {
			fail(w, http.StatusBadRequest, "INVALID_TIER", "Container tier is invalid")
			return
		}
		c.Body["resources"] = map[string]any{"cpu": resources["cpu"], "ram": resources["ram"], "storage": resources["storage"]}
		c.Body["tier"] = str(resources, "tier")
	}
	if c.rolling {
		s.lost++
	}
	c.polls = 1
	ok(w, map[string]any{"success": true, "mode": "restart"})
}

// putContainerImage replaces the image in place, for the Terraform provider
// only. An image tagged "broken" stands for one that never becomes ready.
func (s *Server) putContainerImage(w http.ResponseWriter, r *http.Request) {
	if agent := r.UserAgent(); !strings.HasPrefix(agent, "terraform-provider-aqs/") || agent == "terraform-provider-aqs/" {
		fail(w, http.StatusForbidden, "TERRAFORM_ONLY", "This endpoint is reserved for the AQS Terraform provider")
		return
	}
	if s.imageRoute == ImageRouteMissing {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Route not found")
		return
	}
	c := s.container(w, r)
	if c == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	image := strings.TrimSpace(str(in, "image"))
	if s.imageRoute == ImageRolloutThenTimeout || s.imageRoute == ImageTimeout {
		if s.imageRoute == ImageRolloutThenTimeout {
			c.Body["source"] = map[string]any{"type": "docker", "dockerImage": image}
			c.polls = 2
		}
		fail(w, http.StatusGatewayTimeout, "", "upstream request timeout")
		return
	}
	if image == "" || strings.ContainsAny(image, " \t") || strings.Contains(image, "://") {
		fail(w, http.StatusBadRequest, "INVALID_DOCKER_IMAGE", "Enter a valid Docker image reference")
		return
	}
	if c.polls > 0 {
		fail(w, http.StatusConflict, "DEPLOYMENT_IN_PROGRESS", "A deployment is already in progress for this container")
		return
	}
	if strings.HasSuffix(image, ":broken") {
		fail(w, http.StatusUnprocessableEntity, "IMAGE_DEPLOY_FAILED",
			"The replacement did not become ready; the previous version remains active. Check that the image exists and starts.")
		return
	}
	source := orObject(c.Body["source"])
	previous := str(source, "dockerImage")
	c.Body["source"] = map[string]any{"type": "docker", "dockerImage": image}
	ok(w, map[string]any{"success": true, "deploymentId": s.nextID("dep"), "image": image, "previousImage": previous})
}

func (s *Server) removeContainer(w http.ResponseWriter, r *http.Request) {
	c := s.container(w, r)
	if c == nil {
		return
	}
	delete(s.containers, c.ID)
	ok(w, map[string]any{"success": true, "projectId": c.ProjectID})
}

// --- domains ---

func (s *Server) listDomains(w http.ResponseWriter, _ *http.Request) {
	out := []map[string]any{}
	for _, d := range s.domains {
		out = append(out, map[string]any{
			"id": d.ID, "domainName": d.Name, "status": "pending", "verificationFqdn": "_aqs-verification." + d.Name,
			"verificationToken": "aqs-verify=" + d.ID, "createdAt": createdAt, "verifiedAt": nil, "lastError": nil,
			"containerId": nil, "cnameTarget": "edge.aqscloud.online",
		})
	}
	sort.Slice(out, func(a, b int) bool { return str(out[a], "id") < str(out[b], "id") })
	ok(w, out)
}

func (s *Server) createDomain(w http.ResponseWriter, r *http.Request) {
	in, good := body(w, r)
	if !good {
		return
	}
	name := str(in, "domainName")
	for _, d := range s.domains {
		if d.Name == name {
			fail(w, http.StatusConflict, "DOMAIN_EXISTS", "Domain is already registered")
			return
		}
	}
	d := &domain{ID: s.nextID("dom"), Name: name}
	s.domains[d.ID] = d
	ok(w, map[string]any{"domainId": d.ID, "domainName": name, "verificationHost": "_aqs-verification." + name,
		"verificationToken": "aqs-verify=" + d.ID, "status": "pending"})
}

func (s *Server) removeDomain(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.domains[id] == nil {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Domain not found")
		return
	}
	delete(s.domains, id)
	ok(w, map[string]any{"success": true})
}

// --- managed databases ---

func hourly(cpu, memoryMiB, storageGiB float64) float64 {
	return cpu*0.01 + memoryMiB/1024*0.005 + storageGiB*0.0002
}

func (s *Server) estimate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cpu, _ := strconv.ParseFloat(q.Get("cpu"), 64)
	memory, _ := strconv.ParseFloat(q.Get("memoryMib"), 64)
	storage, err := strconv.ParseFloat(q.Get("storageGib"), 64)
	if err != nil || cpu <= 0 || memory <= 0 {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "cpu, memoryMib and storageGib are required")
		return
	}
	total := hourly(cpu, memory, storage)
	ok(w, map[string]any{"currency": "USD", "hoursPerMonth": 730,
		"hourly":  map[string]any{"compute": total, "storage": 0, "management": 0, "total": total},
		"monthly": map[string]any{"compute": total * 730, "storage": 0, "management": 0, "total": total * 730}})
}

func (s *Server) instance(w http.ResponseWriter, r *http.Request) *instance {
	in := s.instances[r.PathValue("instanceId")]
	if in == nil || in.ProjectID != r.PathValue("projectId") || in.Deleted {
		fail(w, http.StatusNotFound, "MANAGED_INSTANCE_NOT_FOUND", "Instance not found")
		return nil
	}
	return in
}

// startOp registers an operation that reports "running" once, then "succeeded".
func (s *Server) startOp(in *instance) string {
	id := s.nextID("op")
	in.ops[id] = 1
	return id
}

func (s *Server) createInstance(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	if p.Type != "managed" {
		fail(w, http.StatusBadRequest, "MANAGED_PROJECT_REQUIRED", "Managed instances need a managed project")
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	size, _ := in["size"].(map[string]any)
	if str(in, "idempotencyKey") == "" || size == nil {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "size and idempotencyKey are required")
		return
	}
	if quoted := num(in, "quotedHourlyTotal"); quoted != hourly(num(size, "cpu"), num(size, "memoryMib"), num(size, "storageGib")) {
		fail(w, http.StatusConflict, "MANAGED_PRICE_CHANGED", "The price changed; quote it again")
		return
	}
	// The real API does not pick a database version, and creates a realtime
	// server together with a first app.
	engine, version := str(in, "engine"), str(in, "version")
	if str(in, "service") == "realtime" {
		engine, version = "realtime", "1"
	}
	if version == "" {
		fail(w, http.StatusBadRequest, "MANAGED_VERSION_UNSUPPORTED", "PostgreSQL version  is not available")
		return
	}
	inst := &instance{
		ID: s.nextID("mi"), ProjectID: p.ID, Name: str(in, "name"), Engine: engine, Version: version,
		CPU: num(size, "cpu"), MemoryMiB: num(size, "memoryMib"), StorageGiB: num(size, "storageGib"),
		PublicAccess: flag(in, "publicAccess"), DefaultDatabase: orDefault(str(in, "defaultDatabaseName"), "defaultdb"),
		AdminUsername: orDefault(str(in, "adminUsername"), "admin"), ops: map[string]int{},
	}
	inst.users = []*dbUser{{Name: inst.AdminUsername, Preset: "admin", All: true}}
	s.instances[inst.ID] = inst
	out := map[string]any{"instance": s.instanceBody(inst, "provisioning"), "operationId": s.startOp(inst)}
	if engine == "realtime" {
		app := s.newApp(inst.ID, "production", nil)
		out["initialApp"] = map[string]any{"appId": app.ID, "name": app.Name}
	}
	ok(w, out)
}

func (s *Server) instanceBody(in *instance, status string) map[string]any {
	service := "database"
	if in.Engine == "realtime" {
		service = "realtime"
	}
	// A public instance is reached on another port.
	port := 5432
	if in.PublicAccess {
		port = 40002
	}
	return map[string]any{
		"id": in.ID, "name": in.Name, "service": service, "engine": in.Engine, "version": in.Version,
		"engineVersion": in.Version + ".1", "status": status, "statusReason": nil,
		"size":         map[string]any{"cpu": in.CPU, "memoryMib": in.MemoryMiB, "storageGib": in.StorageGiB},
		"publicAccess": in.PublicAccess, "deletionProtection": in.DeletionProtection,
		"endpoint":      map[string]any{"host": in.ID + ".db.aqscloud.online", "port": port},
		"adminUsername": in.AdminUsername, "defaultDatabase": in.DefaultDatabase, "createdAt": createdAt,
	}
}

func (s *Server) getInstance(w http.ResponseWriter, r *http.Request) {
	if in := s.instance(w, r); in != nil {
		ok(w, s.instanceBody(in, "running"))
	}
}

func (s *Server) renameInstance(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	b, good := body(w, r)
	if !good {
		return
	}
	in.Name = str(b, "name")
	ok(w, s.instanceBody(in, "running"))
}

func (s *Server) resizeInstance(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	b, good := body(w, r)
	if !good {
		return
	}
	if num(b, "quotedHourlyTotal") != hourly(num(b, "cpu"), num(b, "memoryMib"), num(b, "storageGib")) {
		fail(w, http.StatusConflict, "MANAGED_PRICE_CHANGED", "The price changed; quote it again")
		return
	}
	in.CPU, in.MemoryMiB, in.StorageGiB = num(b, "cpu"), num(b, "memoryMib"), num(b, "storageGib")
	ok(w, map[string]any{"operationId": s.startOp(in), "restartRecommended": false})
}

func (s *Server) deleteInstance(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	if r.URL.Query().Get("confirmName") != in.Name {
		fail(w, http.StatusBadRequest, "MANAGED_CONFIRM_NAME_MISMATCH", "confirmName must equal the instance name")
		return
	}
	if in.DeletionProtection {
		fail(w, http.StatusConflict, "MANAGED_DELETION_PROTECTED", "Turn off deletion protection first")
		return
	}
	id := s.startOp(in)
	in.Deleted = true
	for appID, app := range s.x.apps {
		if app.InstanceID == in.ID {
			delete(s.x.apps, appID)
		}
	}
	ok(w, map[string]any{"operationId": id})
}

func (s *Server) setDeletionProtection(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	b, good := body(w, r)
	if !good {
		return
	}
	in.DeletionProtection = flag(b, "enabled")
	ok(w, map[string]any{"deletionProtection": in.DeletionProtection})
}

func (s *Server) setPublicAccess(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	b, good := body(w, r)
	if !good {
		return
	}
	in.PublicAccess = flag(b, "enabled")
	ok(w, map[string]any{"operationId": s.startOp(in), "publicAccess": in.PublicAccess})
}

func (s *Server) getOperation(w http.ResponseWriter, r *http.Request) {
	// Operations stay readable while their instance is being deleted.
	in := s.instances[r.PathValue("instanceId")]
	if in == nil {
		fail(w, http.StatusNotFound, "MANAGED_INSTANCE_NOT_FOUND", "Instance not found")
		return
	}
	id := r.PathValue("operationId")
	left, known := in.ops[id]
	if !known {
		fail(w, http.StatusNotFound, "MANAGED_OBJECT_NOT_FOUND", "Operation not found")
		return
	}
	status := "succeeded"
	if left > 0 {
		in.ops[id] = left - 1
		status = "running"
	}
	ok(w, map[string]any{"id": id, "instanceId": in.ID, "kind": "create", "status": status, "steps": []any{}, "error": nil})
}

func (s *Server) revealCredentials(w http.ResponseWriter, r *http.Request) {
	if in := s.instance(w, r); in != nil {
		ok(w, map[string]any{"kind": "password", "username": in.AdminUsername, "value": "admin-pass-" + in.ID})
	}
}

func userBody(u *dbUser, primary bool) map[string]any {
	databases := u.Databases
	if databases == nil {
		databases = []string{}
	}
	return map[string]any{"name": u.Name, "preset": u.Preset, "databases": databases, "allDatabases": u.All, "isPrimary": primary, "canLogin": true}
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	items := []map[string]any{}
	for n, u := range in.users {
		items = append(items, userBody(u, n == 0))
	}
	ok(w, map[string]any{"items": items})
}

func applyUser(u *dbUser, b map[string]any) {
	u.Preset = str(b, "preset")
	u.All = flag(b, "allDatabases")
	u.Databases = nil
	for _, name := range anySlice(b["databases"]) {
		if database, isString := name.(string); isString {
			u.Databases = append(u.Databases, database)
		}
	}
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	b, good := body(w, r)
	if !good {
		return
	}
	for _, u := range in.users {
		if u.Name == str(b, "name") {
			fail(w, http.StatusConflict, "MANAGED_OBJECT_EXISTS", "User already exists")
			return
		}
	}
	u := &dbUser{Name: str(b, "name")}
	applyUser(u, b)
	in.users = append(in.users, u)
	ok(w, map[string]any{"user": userBody(u, false), "password": "pass-" + u.Name})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	b, good := body(w, r)
	if !good {
		return
	}
	for _, u := range in.users {
		if u.Name == r.PathValue("userName") {
			applyUser(u, b)
			ok(w, map[string]any{"name": u.Name})
			return
		}
	}
	fail(w, http.StatusNotFound, "MANAGED_OBJECT_NOT_FOUND", "User not found")
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	for n, u := range in.users {
		if u.Name == r.PathValue("userName") {
			in.users = append(in.users[:n], in.users[n+1:]...)
			ok(w, map[string]any{"dropped": true})
			return
		}
	}
	fail(w, http.StatusNotFound, "MANAGED_OBJECT_NOT_FOUND", "User not found")
}
