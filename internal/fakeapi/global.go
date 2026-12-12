package fakeapi

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// globalProject is a global project: it owns regional child projects,
// created on demand by children/ensure.
type globalProject struct {
	ID, Name, OrganizationID, Budget string
}

func (s *Server) globalRoutes() map[string]func(http.ResponseWriter, *http.Request) {
	g := "/api/v1/global-projects/{globalProjectId}"
	return map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v1/global-projects":         s.listGlobalProjects,
		"POST /api/v1/global-projects/create": s.createGlobalProject,
		"GET " + g:                            s.getGlobalProject,
		"PUT " + g + "/update":                s.updateGlobalProject,
		"DELETE " + g + "/delete":             s.deleteGlobalProject,
		"POST " + g + "/children/ensure":      s.ensureChild,
	}
}

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// normalizeBudget formats a budget as the API does: "-1.00" for none.
func normalizeBudget(value string) (string, bool) {
	if strings.TrimSpace(value) == "" {
		return "-1.00", true
	}
	amount, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return "", false
	}
	if amount <= 0 {
		return "-1.00", true
	}
	return fmt.Sprintf("%.2f", amount), true
}

func (s *Server) children(globalID string) []*project {
	var out []*project
	for _, p := range s.projects {
		if p.GlobalProjectID == globalID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	return out
}

func (s *Server) globalSummary(g *globalProject) map[string]any {
	regions := []map[string]any{}
	seen := map[string]bool{}
	counts := map[string]int{"cells": 0, "runningCells": 0, "volumes": 0, "boxes": 0, "databases": 0, "realtime": 0, "streams": 0, "storage": 0, "gpus": 0}
	managed := false
	for _, child := range s.children(g.ID) {
		switch child.Type {
		case "managed":
			managed = true
		case "mail":
		default:
			if !seen[child.RegionID] {
				seen[child.RegionID] = true
				regions = append(regions, map[string]any{"id": child.RegionID, "name": child.RegionID, "location": nil})
			}
		}
		if child.Type == "storage" {
			counts["storage"]++
		}
	}
	for _, c := range s.containers {
		if s.projects[c.ProjectID] != nil && s.projects[c.ProjectID].GlobalProjectID == g.ID {
			counts["cells"]++
		}
	}
	ownership := "personal"
	if g.OrganizationID != "" {
		ownership = "organization"
	}
	return map[string]any{
		"id": g.ID, "kind": "global", "name": g.Name, "status": "active", "ownership": ownership,
		"organizationId": nullable(g.OrganizationID), "organizationName": nil, "groupId": nil, "budget": g.Budget,
		"regions": regions, "hasManagedServices": managed, "counts": counts, "billing": nil,
		"createdAt": createdAt, "updatedAt": createdAt,
	}
}

func (s *Server) global(w http.ResponseWriter, r *http.Request) *globalProject {
	g := s.globals[r.PathValue("globalProjectId")]
	if g == nil {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Project not found")
	}
	return g
}

func validGlobalName(name string) bool {
	n := len(strings.TrimSpace(name))
	return n >= 3 && n <= 64
}

func (s *Server) listGlobalProjects(w http.ResponseWriter, _ *http.Request) {
	items := []map[string]any{}
	ids := sortedKeys(s.globals)
	for _, id := range ids {
		items = append(items, s.globalSummary(s.globals[id]))
	}
	ok(w, map[string]any{"enabled": true, "items": items})
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func (s *Server) createGlobalProject(w http.ResponseWriter, r *http.Request) {
	in, good := body(w, r)
	if !good {
		return
	}
	if !validGlobalName(str(in, "name")) {
		fail(w, http.StatusBadRequest, "INVALID_PROJECT_NAME", "Project name must be 3 to 64 characters")
		return
	}
	budget, valid := normalizeBudget(str(in, "budget"))
	if !valid {
		fail(w, http.StatusBadRequest, "INVALID_PROJECT_BUDGET", "Budget must be a dollar amount, or -1 for unlimited")
		return
	}
	g := &globalProject{ID: s.nextID("gpj"), Name: strings.TrimSpace(str(in, "name")), OrganizationID: str(in, "organizationId"), Budget: budget}
	s.globals[g.ID] = g
	ok(w, s.globalSummary(g))
}

func (s *Server) getGlobalProject(w http.ResponseWriter, r *http.Request) {
	if g := s.global(w, r); g != nil {
		ok(w, s.globalSummary(g))
	}
}

func (s *Server) updateGlobalProject(w http.ResponseWriter, r *http.Request) {
	g := s.global(w, r)
	if g == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	if name, set := in["name"].(string); set {
		if !validGlobalName(name) {
			fail(w, http.StatusBadRequest, "INVALID_PROJECT_NAME", "Project name must be 3 to 64 characters")
			return
		}
		g.Name = strings.TrimSpace(name)
		// Children follow the name.
		for _, child := range s.children(g.ID) {
			child.Name = g.Name
		}
	}
	if value, set := in["budget"].(string); set {
		budget, valid := normalizeBudget(value)
		if !valid {
			fail(w, http.StatusBadRequest, "INVALID_BUDGET", "Budget must be a dollar amount, or -1 for unlimited")
			return
		}
		g.Budget = budget
	}
	ok(w, s.globalSummary(g))
}

func (s *Server) deleteGlobalProject(w http.ResponseWriter, r *http.Request) {
	g := s.global(w, r)
	if g == nil {
		return
	}
	children := s.children(g.ID)
	remaining := 0
	for _, child := range children {
		for _, c := range s.containers {
			if c.ProjectID == child.ID {
				remaining++
			}
		}
		for _, v := range s.volumes {
			if v.ProjectID == child.ID {
				remaining++
			}
		}
		for _, in := range s.instances {
			if in.ProjectID == child.ID && !in.Deleted {
				remaining++
			}
		}
		if s.hasBoxResources(child.ID) {
			remaining++
		}
	}
	if remaining > 0 {
		fail(w, http.StatusConflict, "GLOBAL_PROJECT_NOT_EMPTY", "Delete every service, volume, Box, GPU and managed service in this project first.")
		return
	}
	for _, child := range children {
		delete(s.projects, child.ID)
	}
	delete(s.globals, g.ID)
	ok(w, map[string]any{"success": true})
}

func (s *Server) ensureChild(w http.ResponseWriter, r *http.Request) {
	g := s.global(w, r)
	if g == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	kind, region := str(in, "type"), str(in, "regionId")
	switch kind {
	case "cell", "box", "storage":
		if region == "" {
			fail(w, http.StatusBadRequest, "REGION_REQUIRED", "Choose a region.")
			return
		}
	case "managed", "mail":
		// AQS Cloud places these; the region is never revealed.
		region = "global"
	default:
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "type must be cell, box, storage, managed or mail")
		return
	}
	for _, child := range s.children(g.ID) {
		if child.Type == kind && child.RegionID == region {
			ok(w, map[string]any{"projectId": child.ID, "type": kind, "regionId": region, "networkLabel": networkLabel(kind), "created": false})
			return
		}
	}
	child := &project{
		ID: s.nextID("prj"), Name: g.Name, Type: kind, RegionID: region, OrganizationID: g.OrganizationID,
		ManagedService: str(in, "managedService"), GlobalProjectID: g.ID, polls: 1, needsSync: kind == "box",
	}
	s.projects[child.ID] = child
	ok(w, map[string]any{"projectId": child.ID, "type": kind, "regionId": region, "networkLabel": networkLabel(kind), "created": true})
}

func networkLabel(kind string) any {
	if kind == "cell" || kind == "box" {
		return "main"
	}
	return nil
}
