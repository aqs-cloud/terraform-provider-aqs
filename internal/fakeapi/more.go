package fakeapi

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
)

// This file fakes container networking, load balancers, object storage, box
// firewalls and gateways, and realtime apps. Each handler mirrors behaviour
// seen on the real API, noted where it is surprising.

type lb struct {
	ID, ProjectID string
	Settings      map[string]any
	Targets       []map[string]any
	Domains       []map[string]any
}

type gateway struct {
	ID, ProjectID, Name, Hostname, Status string
	Revision                              float64
	Routes                                []any
	Settings                              map[string]any
}

type rtApp struct {
	ID, InstanceID, Name string
	Enabled              bool
	Settings             map[string]any
	Revision             float64
}

// ext holds the resources of this file.
type ext struct {
	endpoints  map[string]map[string]any // endpoint id -> endpoint
	attached   map[string]map[string]any // domain id -> attachment
	lbs        map[string]*lb
	buckets    map[string]map[string]any // project id + "/" + name -> bucket
	accessKeys []map[string]any
	apiKeys    []map[string]any
	firewalls  map[string]map[string]any // box id -> policy
	gateways   map[string]*gateway
	nicsSeen   map[string]bool // boxes whose interfaces were listed
	apps       map[string]*rtApp
}

func newExt() *ext {
	return &ext{
		endpoints: map[string]map[string]any{}, attached: map[string]map[string]any{}, lbs: map[string]*lb{},
		buckets: map[string]map[string]any{}, firewalls: map[string]map[string]any{}, gateways: map[string]*gateway{},
		nicsSeen: map[string]bool{}, apps: map[string]*rtApp{},
	}
}

// leftovers counts what Terraform should have deleted. Revoked keys stay
// listed on the real API, and a box firewall falls back to its default.
func (e *ext) leftovers() int {
	live := 0
	for _, key := range append(append([]map[string]any{}, e.accessKeys...), e.apiKeys...) {
		if key["revoked"] == nil {
			live++
		}
	}
	custom := 0
	for _, policy := range e.firewalls {
		if len(anySlice(policy["rules"])) > 0 {
			custom++
		}
	}
	return len(e.endpoints) + len(e.attached) + len(e.lbs) + len(e.buckets) + live + custom + len(e.gateways) + len(e.apps)
}

func (s *Server) moreRoutes(p string) map[string]func(http.ResponseWriter, *http.Request) {
	n := p + "/containers/{id}/network"
	l := p + "/load-balancers"
	st := p + "/storage"
	g := p + "/box-gateways"
	a := p + "/managed/instances/{instanceId}/realtime"
	return map[string]func(http.ResponseWriter, *http.Request){
		"GET " + n:                        s.getNetwork,
		"POST " + n + "/endpoints/create": s.createEndpoint,
		"POST " + n + "/endpoints/{endpointId}/update":          s.updateEndpoint,
		"POST " + n + "/endpoints/{endpointId}/remove":          s.removeEndpoint,
		"POST " + n + "/domains/attach":                         s.attachDomain,
		"POST " + n + "/domains/{domainId}/update":              s.updateAttachedDomain,
		"POST " + n + "/domains/{domainId}/remove":              s.detachDomain,
		"POST " + l + "/create":                                 s.createLB,
		"POST " + l + "/generate-domain":                        s.generateLBDomain,
		"GET " + l + "/{lbId}":                                  s.getLB,
		"PUT " + l + "/{lbId}/update":                           s.updateLB,
		"DELETE " + l + "/{lbId}/delete":                        s.deleteLB,
		"POST " + l + "/{lbId}/targets/create":                  s.createLBTarget,
		"PUT " + l + "/{lbId}/targets/{tid}/update":             s.updateLBTarget,
		"DELETE " + l + "/{lbId}/targets/{tid}/delete":          s.deleteLBTarget,
		"POST " + l + "/{lbId}/domains/create":                  s.createLBDomain,
		"PUT " + l + "/{lbId}/domains/{did}/update":             s.updateLBDomain,
		"DELETE " + l + "/{lbId}/domains/{did}/delete":          s.deleteLBDomain,
		"GET " + st + "/buckets":                                s.listBuckets,
		"POST " + st + "/buckets/create":                        s.createBucket,
		"PUT " + st + "/buckets/update":                         s.updateBucket,
		"DELETE " + st + "/buckets/delete":                      s.deleteBucket,
		"GET " + st + "/access-keys":                            s.listAccessKeys,
		"POST " + st + "/access-keys/create":                    s.createAccessKey,
		"DELETE " + st + "/access-keys/revoke":                  s.revokeAccessKey,
		"GET " + st + "/api-keys":                               s.listAPIKeys,
		"POST " + st + "/api-keys/create":                       s.createAPIKey,
		"DELETE " + st + "/api-keys/revoke":                     s.revokeAPIKey,
		"GET " + p + "/boxes/{boxId}/firewall":                  s.getFirewall,
		"PUT " + p + "/boxes/{boxId}/firewall/update":           s.putFirewall,
		"DELETE " + p + "/boxes/{boxId}/firewall/delete":        s.deleteFirewall,
		"POST " + g + "/create":                                 s.createGateway,
		"GET " + g + "/{gatewayId}":                             s.getGateway,
		"PUT " + g + "/{gatewayId}/update":                      s.updateGateway,
		"POST " + g + "/{gatewayId}/sync":                       s.syncGateway,
		"DELETE " + g + "/{gatewayId}/delete":                   s.deleteGateway,
		"GET /api/v1/managed/catalog":                           s.catalog,
		"POST " + p + "/managed/instances/{instanceId}/upgrade": s.upgradeInstance,
		"GET " + a + "/connection":                              s.realtimeConnection,
		"POST " + a + "/apps/create":                            s.createApp,
		"GET " + a + "/apps/{appId}":                            s.getApp,
		"PUT " + a + "/apps/{appId}/update":                     s.updateApp,
		"PUT " + a + "/apps/{appId}/settings/update":            s.updateAppSettings,
		"DELETE " + a + "/apps/{appId}/delete":                  s.deleteApp,
		"POST " + a + "/apps/{appId}/keys/{keyId}/reveal":       s.revealAppKey,
	}
}

// --- container endpoints and domains ---

// endpointPorts lists a container's endpoints the way the real API mixes
// them into the container's own ports.
func (s *Server) endpointPorts(containerID string) []any {
	out := []any{}
	for _, id := range sortedIDs(s.x.endpoints) {
		e := s.x.endpoints[id]
		if str(e, "containerId") == containerID {
			out = append(out, map[string]any{"id": id, "protocol": e["protocol"], "container": e["port"], "tunnelUrl": e["tunnelUrl"], "proxySiteId": e["hostname"]})
		}
	}
	return out
}

func sortedIDs[V any](m map[string]V) []string {
	ids := make([]string, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (s *Server) getNetwork(w http.ResponseWriter, r *http.Request) {
	c := s.container(w, r)
	if c == nil {
		return
	}
	endpoints := []any{}
	for _, id := range sortedIDs(s.x.endpoints) {
		e := s.x.endpoints[id]
		if str(e, "containerId") != c.ID {
			continue
		}
		item := map[string]any{"id": id, "hostname": e["hostname"], "port": e["port"], "protocol": e["protocol"],
			"publicPort": e["publicPort"], "tunnelUrl": e["tunnelUrl"], "httpConfig": nil}
		if str(e, "protocol") == "http" {
			item["httpConfig"] = map[string]any{"ssl": e["ssl"], "forceSsl": e["forceSsl"], "templates": []any{}}
		}
		endpoints = append(endpoints, item)
	}
	domains := []any{}
	for _, id := range sortedIDs(s.x.attached) {
		a := s.x.attached[id]
		if str(a, "containerId") == c.ID {
			domains = append(domains, map[string]any{"id": id, "domainName": s.domains[id].Name, "port": a["port"],
				"ssl": a["ssl"], "forceSsl": a["forceSsl"], "status": "verified"})
		}
	}
	ok(w, map[string]any{"projectId": c.ProjectID, "containerId": c.ID, "expectedCnameTarget": "cell.fake.aqscloud.online",
		"publicEndpoints": endpoints, "customDomains": domains})
}

func httpConfig(in map[string]any) (ssl, force any) {
	config, _ := in["httpConfig"].(map[string]any)
	if config == nil {
		return true, true
	}
	return flag(config, "ssl"), flag(config, "forceSsl")
}

func (s *Server) createEndpoint(w http.ResponseWriter, r *http.Request) {
	c := s.container(w, r)
	in, good := body(w, r)
	if c == nil || !good {
		return
	}
	id := s.nextID("ep")
	protocol := orDefault(str(in, "protocol"), "http")
	label := orDefault(str(in, "subdomain"), fmt.Sprint(c.Body["name"]))
	e := map[string]any{"containerId": c.ID, "port": num(in, "port"), "protocol": protocol, "publicPort": nil}
	if protocol == "http" {
		e["hostname"] = label + ".cell.fake.aqscloud.online"
		e["tunnelUrl"] = "https://" + label + ".cell.fake.aqscloud.online"
		e["ssl"], e["forceSsl"] = httpConfig(in)
	} else {
		e["hostname"], e["tunnelUrl"], e["publicPort"] = "tcp.fake.aqscloud.online", "tcp.fake.aqscloud.online", 40000+float64(s.seq)
	}
	s.x.endpoints[id] = e
	ok(w, map[string]any{"endpointId": id, "hostname": e["hostname"], "tunnelUrl": e["tunnelUrl"]})
}

func (s *Server) endpoint(w http.ResponseWriter, r *http.Request) map[string]any {
	e := s.x.endpoints[r.PathValue("endpointId")]
	if e == nil || str(e, "containerId") != r.PathValue("id") {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found")
		return nil
	}
	return e
}

func (s *Server) updateEndpoint(w http.ResponseWriter, r *http.Request) {
	e := s.endpoint(w, r)
	in, good := body(w, r)
	if e == nil || !good {
		return
	}
	e["port"] = num(in, "port")
	if in["httpConfig"] != nil {
		e["ssl"], e["forceSsl"] = httpConfig(in)
	}
	ok(w, map[string]any{"success": true})
}

func (s *Server) removeEndpoint(w http.ResponseWriter, r *http.Request) {
	if e := s.endpoint(w, r); e != nil {
		delete(s.x.endpoints, r.PathValue("endpointId"))
		ok(w, map[string]any{"success": true})
	}
}

func (s *Server) attachDomain(w http.ResponseWriter, r *http.Request) {
	c := s.container(w, r)
	in, good := body(w, r)
	if c == nil || !good {
		return
	}
	id := str(in, "domainId")
	if s.domains[id] == nil {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Custom domain not found")
		return
	}
	if _, isString := in["port"].(string); !isString {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "$.input.port: expected string")
		return
	}
	s.x.attached[id] = map[string]any{"containerId": c.ID, "port": in["port"], "ssl": flag(in, "ssl"), "forceSsl": flag(in, "forceSsl")}
	ok(w, map[string]any{"success": true, "transferred": false})
}

func (s *Server) attachment(w http.ResponseWriter, r *http.Request) map[string]any {
	a := s.x.attached[r.PathValue("domainId")]
	if a == nil || str(a, "containerId") != r.PathValue("id") {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Domain not found")
		return nil
	}
	return a
}

func (s *Server) updateAttachedDomain(w http.ResponseWriter, r *http.Request) {
	a := s.attachment(w, r)
	in, good := body(w, r)
	if a == nil || !good {
		return
	}
	a["port"], a["ssl"], a["forceSsl"] = in["port"], flag(in, "ssl"), flag(in, "forceSsl")
	ok(w, map[string]any{"success": true})
}

func (s *Server) detachDomain(w http.ResponseWriter, r *http.Request) {
	if a := s.attachment(w, r); a != nil {
		delete(s.x.attached, r.PathValue("domainId"))
		ok(w, map[string]any{"success": true})
	}
}

// --- load balancers ---

func (s *Server) lb(w http.ResponseWriter, r *http.Request) *lb {
	l := s.x.lbs[r.PathValue("lbId")]
	if l == nil || l.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Load balancer group not found")
		return nil
	}
	return l
}

func lbBody(l *lb) map[string]any {
	out := map[string]any{"id": l.ID, "projectId": l.ProjectID, "targets": l.Targets, "domains": l.Domains, "customDomains": []any{}}
	for key, value := range l.Settings {
		out[key] = value
	}
	return out
}

func (s *Server) createLB(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	in, good := body(w, r)
	if p == nil || !good {
		return
	}
	settings := map[string]any{"name": "", "description": "", "algorithm": "round_robin", "healthcheckPath": "/",
		"healthcheckIntervalSec": 30.0, "active": true, "cacheEnabled": false, "cacheDefaultTtl": 3600.0}
	for key := range settings {
		if value, set := in[key]; set {
			settings[key] = value
		}
	}
	l := &lb{ID: s.nextID("lbg"), ProjectID: p.ID, Settings: settings, Targets: []map[string]any{}, Domains: []map[string]any{}}
	s.x.lbs[l.ID] = l
	ok(w, lbBody(l))
}

// getLB answers a missing load balancer with no data instead of 404, as the real API does.
func (s *Server) getLB(w http.ResponseWriter, r *http.Request) {
	l := s.x.lbs[r.PathValue("lbId")]
	if l == nil || l.ProjectID != r.PathValue("projectId") {
		ok(w, nil)
		return
	}
	ok(w, lbBody(l))
}

func (s *Server) updateLB(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	in, good := body(w, r)
	if l == nil || !good {
		return
	}
	for key := range l.Settings {
		if value, set := in[key]; set {
			l.Settings[key] = value
		}
	}
	ok(w, map[string]any{"success": true})
}

func (s *Server) deleteLB(w http.ResponseWriter, r *http.Request) {
	if l := s.lb(w, r); l != nil {
		delete(s.x.lbs, l.ID)
		ok(w, map[string]any{"success": true})
	}
}

func (s *Server) createLBTarget(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	in, good := body(w, r)
	if l == nil || !good {
		return
	}
	if c := s.containers[str(in, "containerId")]; c == nil || c.ProjectID != l.ProjectID {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Container not found")
		return
	}
	weight := num(in, "weight")
	if weight == 0 {
		weight = 1
	}
	l.Targets = append(l.Targets, map[string]any{"id": s.nextID("lbgt"), "containerId": str(in, "containerId"), "port": num(in, "port"), "weight": weight})
	ok(w, map[string]any{"success": true})
}

// find returns the index of the item with the id, or -1 after answering 404.
func find(w http.ResponseWriter, items []map[string]any, id, what string) int {
	for n, item := range items {
		if str(item, "id") == id {
			return n
		}
	}
	fail(w, http.StatusNotFound, "NOT_FOUND", what+" not found")
	return -1
}

func (s *Server) updateLBTarget(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	in, good := body(w, r)
	if l == nil || !good {
		return
	}
	if n := find(w, l.Targets, r.PathValue("tid"), "Target"); n >= 0 {
		l.Targets[n]["weight"] = num(in, "weight")
		ok(w, map[string]any{"success": true})
	}
}

func (s *Server) deleteLBTarget(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	if l == nil {
		return
	}
	if n := find(w, l.Targets, r.PathValue("tid"), "Target"); n >= 0 {
		l.Targets = append(l.Targets[:n], l.Targets[n+1:]...)
		ok(w, map[string]any{"success": true})
	}
}

func (s *Server) generateLBDomain(w http.ResponseWriter, r *http.Request) {
	in, good := body(w, r)
	if s.project(w, r) == nil || !good {
		return
	}
	ok(w, map[string]any{"domain": str(in, "baseName") + "-ln-" + strconv.Itoa(s.seq) + ".cell.fake.aqscloud.online"})
}

func (s *Server) createLBDomain(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	in, good := body(w, r)
	if l == nil || !good {
		return
	}
	if len(l.Targets) == 0 {
		fail(w, http.StatusConflict, "NO_TARGETS", "Add at least one target before attaching a domain.")
		return
	}
	d := map[string]any{"id": s.nextID("lbgd"), "groupId": l.ID, "domainName": str(in, "domainName"), "ssl": flag(in, "ssl"),
		"forceSsl": flag(in, "forceSsl"), "templates": []any{}, "status": "active", "lastError": nil}
	l.Domains = append(l.Domains, d)
	ok(w, d)
}

func (s *Server) updateLBDomain(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	in, good := body(w, r)
	if l == nil || !good {
		return
	}
	if n := find(w, l.Domains, r.PathValue("did"), "Domain"); n >= 0 {
		l.Domains[n]["ssl"], l.Domains[n]["forceSsl"] = flag(in, "ssl"), flag(in, "forceSsl")
		ok(w, map[string]any{"success": true})
	}
}

// deleteLBDomain refuses to remove the only hostname, as the real API does.
func (s *Server) deleteLBDomain(w http.ResponseWriter, r *http.Request) {
	l := s.lb(w, r)
	if l == nil {
		return
	}
	n := find(w, l.Domains, r.PathValue("did"), "Domain")
	if n < 0 {
		return
	}
	if len(l.Domains) == 1 {
		fail(w, http.StatusConflict, "LAST_PLATFORM_DOMAIN", "Cannot delete the last platform domain.")
		return
	}
	l.Domains = append(l.Domains[:n], l.Domains[n+1:]...)
	ok(w, map[string]any{"success": true})
}

// --- object storage ---

func (s *Server) storageProject(w http.ResponseWriter, r *http.Request) *project {
	p := s.projects[r.PathValue("projectId")]
	if p == nil || p.Type != "storage" {
		fail(w, http.StatusNotFound, "STORAGE_PROJECT_NOT_FOUND", "Storage project not found")
		return nil
	}
	return p
}

func (s *Server) listBuckets(w http.ResponseWriter, r *http.Request) {
	p := s.storageProject(w, r)
	if p == nil {
		return
	}
	out := []any{}
	for _, key := range sortedIDs(s.x.buckets) {
		if s.x.buckets[key]["project"] == p.ID {
			out = append(out, s.x.buckets[key])
		}
	}
	ok(w, out)
}

func (s *Server) createBucket(w http.ResponseWriter, r *http.Request) {
	p := s.storageProject(w, r)
	in, good := body(w, r)
	if p == nil || !good {
		return
	}
	key := p.ID + "/" + str(in, "name")
	if s.x.buckets[key] != nil {
		fail(w, http.StatusConflict, "BUCKET_EXISTS", "Bucket already exists")
		return
	}
	s.x.buckets[key] = map[string]any{"id": s.nextID("bkt"), "project": p.ID, "name": str(in, "name"), "versioning": "disabled",
		"image_retention_seconds": 86400.0, "created_at": createdAt}
	ok(w, s.x.buckets[key])
}

func (s *Server) updateBucket(w http.ResponseWriter, r *http.Request) {
	p := s.storageProject(w, r)
	in, good := body(w, r)
	if p == nil || !good {
		return
	}
	b := s.x.buckets[p.ID+"/"+str(in, "name")]
	if b == nil {
		fail(w, http.StatusNotFound, "NOT_FOUND", "Bucket not found")
		return
	}
	b["versioning"] = str(in, "versioning")
	if in["imageRetentionSeconds"] != nil {
		b["image_retention_seconds"] = num(in, "imageRetentionSeconds")
	}
	ok(w, b)
}

func (s *Server) deleteBucket(w http.ResponseWriter, r *http.Request) {
	if p := s.storageProject(w, r); p != nil {
		delete(s.x.buckets, p.ID+"/"+r.URL.Query().Get("name"))
		ok(w, map[string]any{"ok": true})
	}
}

// listKeys lists a project's keys; revoked keys stay listed, as on the real API.
func listKeys(keys []map[string]any, projectID string, hide ...string) []any {
	out := []any{}
	for _, key := range keys {
		if key["project"] != projectID {
			continue
		}
		item := map[string]any{}
		for name, value := range key {
			item[name] = value
		}
		for _, name := range hide {
			delete(item, name)
		}
		out = append(out, item)
	}
	return out
}

func (s *Server) listAccessKeys(w http.ResponseWriter, r *http.Request) {
	if p := s.storageProject(w, r); p != nil {
		ok(w, listKeys(s.x.accessKeys, p.ID, "secret_key"))
	}
}

func (s *Server) createAccessKey(w http.ResponseWriter, r *http.Request) {
	p := s.storageProject(w, r)
	in, good := body(w, r)
	if p == nil || !good {
		return
	}
	key := map[string]any{"project": p.ID, "access_key": "HUB" + s.nextID("AK"), "secret_key": "secret-" + strconv.Itoa(s.seq),
		"name": str(in, "name"), "permission": str(in, "permission"), "created_at": createdAt}
	if str(in, "bucketScope") != "" {
		key["bucket_scope"] = str(in, "bucketScope")
	}
	s.x.accessKeys = append(s.x.accessKeys, key)
	ok(w, key)
}

func revoke(keys []map[string]any, field, id, stamp string) {
	for _, key := range keys {
		if key[field] == id {
			key["revoked"], key[stamp] = true, createdAt
		}
	}
}

func (s *Server) revokeAccessKey(w http.ResponseWriter, r *http.Request) {
	if s.storageProject(w, r) != nil {
		revoke(s.x.accessKeys, "access_key", r.URL.Query().Get("accessKey"), "revoked_at")
		ok(w, map[string]any{"ok": true})
	}
}

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	if p := s.storageProject(w, r); p != nil {
		ok(w, listKeys(s.x.apiKeys, p.ID, "key"))
	}
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request) {
	p := s.storageProject(w, r)
	in, good := body(w, r)
	if p == nil || !good {
		return
	}
	key := map[string]any{"project": p.ID, "id": s.nextID("sak"), "name": str(in, "name"), "tokenPrefix": "hfs_fake",
		"bucketName": in["bucketName"], "createdAt": createdAt, "expiresAt": nil, "revokedAt": nil, "key": "hfs_fake_" + strconv.Itoa(s.seq)}
	if num(in, "expiresInDays") > 0 {
		key["expiresAt"] = "2026-02-01T00:00:00.000Z"
	}
	s.x.apiKeys = append(s.x.apiKeys, key)
	ok(w, key)
}

func (s *Server) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	if s.storageProject(w, r) != nil {
		revoke(s.x.apiKeys, "id", r.URL.Query().Get("keyId"), "revokedAt")
		ok(w, map[string]any{"ok": true})
	}
}

// --- box firewall ---

// firewall returns the box's policy. Every box has one: the real API starts
// it as an inbound allowlist with no rules.
func (s *Server) firewall(b *box) map[string]any {
	if s.x.firewalls[b.ID] == nil {
		s.x.firewalls[b.ID] = map[string]any{"id": b.ID, "generation": 1.0, "enabled": true, "inboundMode": "allowlist",
			"outboundMode": "allow_all", "rules": []any{}, "status": "active"}
	}
	return s.x.firewalls[b.ID]
}

func (s *Server) getFirewall(w http.ResponseWriter, r *http.Request) {
	if b := s.box(w, r); b != nil {
		ok(w, map[string]any{"supported": true, "policy": s.firewall(b)})
	}
}

func (s *Server) putFirewall(w http.ResponseWriter, r *http.Request) {
	b := s.box(w, r)
	in, good := body(w, r)
	if b == nil || !good {
		return
	}
	policy := s.firewall(b)
	if sent := num(in, "generation"); sent != 0 && sent != num(policy, "generation") {
		fail(w, http.StatusConflict, "FIREWALL_GENERATION_CONFLICT", "The firewall changed; reload it")
		return
	}
	if in["rules"] == nil {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "$.input.rules: expected array")
		return
	}
	policy["generation"] = num(policy, "generation") + 1
	policy["enabled"], policy["inboundMode"], policy["outboundMode"], policy["rules"] = flag(in, "enabled"), str(in, "inboundMode"), str(in, "outboundMode"), in["rules"]
	ok(w, map[string]any{"policy": policy, "operationId": s.startBoxOp(b.ProjectID, "firewall.policy.apply", nil)})
}

func (s *Server) deleteFirewall(w http.ResponseWriter, r *http.Request) {
	b := s.box(w, r)
	if b == nil {
		return
	}
	policy := s.firewall(b)
	if r.URL.Query().Get("generation") != strconv.Itoa(int(num(policy, "generation"))) {
		fail(w, http.StatusConflict, "FIREWALL_GENERATION_CONFLICT", "The firewall changed; reload it")
		return
	}
	delete(s.x.firewalls, b.ID)
	ok(w, map[string]any{"operationId": s.startBoxOp(b.ProjectID, "firewall.policy.delete", nil)})
}

// --- box gateways ---

func (s *Server) gateway(w http.ResponseWriter, r *http.Request) *gateway {
	g := s.x.gateways[r.PathValue("gatewayId")]
	if g == nil || g.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "GATEWAY_NOT_FOUND", "Gateway not found")
		return nil
	}
	return g
}

// place decides the gateway's status. The real API only routes to a box
// whose interface it has seen attached, and it only looks when the
// interfaces are listed; until then the gateway is degraded.
func (s *Server) place(g *gateway) {
	g.Status = "active"
	for _, route := range g.Routes {
		for _, target := range anySlice(route.(map[string]any)["targets"]) {
			id := str(target.(map[string]any), "boxId")
			if b := s.boxes[id]; b == nil || b.Status != "running" || !s.x.nicsSeen[id] {
				g.Status = "degraded"
			}
		}
	}
}

func gatewayBody(g *gateway) map[string]any {
	var lastError any
	if g.Status == "degraded" {
		lastError = "No running Box with a private address serves /"
	}
	return map[string]any{"id": g.ID, "projectId": g.ProjectID, "name": g.Name, "status": g.Status, "routes": g.Routes,
		"settings": g.Settings, "url": "https://" + g.Hostname, "revision": g.Revision, "appliedRevision": g.Revision, "lastError": lastError,
		"hosts": []any{map[string]any{"id": "bgh_" + g.ID, "kind": "managed", "hostname": g.Hostname, "url": "https://" + g.Hostname, "status": "active", "certStatus": "valid"}}}
}

func (s *Server) createGateway(w http.ResponseWriter, r *http.Request) {
	p := s.boxProject(w, r)
	in, good := body(w, r)
	if p == nil || !good {
		return
	}
	target, _ := in["target"].(map[string]any)
	if target == nil || s.boxes[str(target, "boxId")] == nil {
		fail(w, http.StatusBadRequest, "INVALID_TARGET", "Choose a Box of this project")
		return
	}
	hostname := str(in, "domainName")
	if hostname == "" {
		if str(in, "subdomain") == "" {
			fail(w, http.StatusBadRequest, "INVALID_SUBDOMAIN", "A subdomain is required")
			return
		}
		hostname = str(in, "subdomain") + ".box.fake.aqscloud.online"
	}
	target["scheme"], target["weight"] = orDefault(str(target, "scheme"), "http"), 1.0
	g := &gateway{ID: s.nextID("bgw"), ProjectID: p.ID, Name: str(in, "name"), Hostname: hostname, Revision: 1,
		Routes:   []any{map[string]any{"id": "rt_1", "path": "/", "targets": []any{target}, "strategy": "round-robin"}},
		Settings: map[string]any{"forceHttps": true}}
	s.place(g)
	s.x.gateways[g.ID] = g
	ok(w, gatewayBody(g))
}

func (s *Server) getGateway(w http.ResponseWriter, r *http.Request) {
	if g := s.gateway(w, r); g != nil {
		ok(w, gatewayBody(g))
	}
}

func (s *Server) updateGateway(w http.ResponseWriter, r *http.Request) {
	g := s.gateway(w, r)
	in, good := body(w, r)
	if g == nil || !good {
		return
	}
	if num(in, "revision") != g.Revision {
		fail(w, http.StatusConflict, "GATEWAY_REVISION_CONFLICT", "This gateway was changed by someone else. Reload it and try again.")
		return
	}
	if str(in, "name") != "" {
		g.Name = str(in, "name")
	}
	if routes, set := in["routes"].([]any); set {
		g.Routes = routes
	}
	if settings, set := in["settings"].(map[string]any); set {
		g.Settings = settings
	}
	g.Revision++
	s.place(g)
	ok(w, gatewayBody(g))
}

func (s *Server) syncGateway(w http.ResponseWriter, r *http.Request) {
	if g := s.gateway(w, r); g != nil {
		s.place(g)
		ok(w, gatewayBody(g))
	}
}

func (s *Server) deleteGateway(w http.ResponseWriter, r *http.Request) {
	if g := s.gateway(w, r); g != nil {
		delete(s.x.gateways, g.ID)
		ok(w, map[string]any{"success": true})
	}
}

// --- managed catalog, upgrades and realtime ---

func (s *Server) catalog(w http.ResponseWriter, _ *http.Request) {
	version := func(id string) []any {
		return []any{map[string]any{"id": id + "-old", "isDefault": false, "status": "available"}, map[string]any{"id": id, "isDefault": true, "status": "available"}}
	}
	ok(w, map[string]any{"available": true, "engines": []any{
		map[string]any{"id": "postgresql", "versions": version("17")},
		map[string]any{"id": "mysql", "versions": version("8.4")},
		map[string]any{"id": "libsql", "versions": version("0.24")},
	}})
}

func (s *Server) upgradeInstance(w http.ResponseWriter, r *http.Request) {
	in := s.instance(w, r)
	if in == nil {
		return
	}
	if in.Upgraded {
		fail(w, http.StatusConflict, "MANAGED_UP_TO_DATE", "This instance is up to date.")
		return
	}
	in.Upgraded = true
	ok(w, map[string]any{"operationId": s.startOp(in)})
}

func (s *Server) realtimeServer(w http.ResponseWriter, r *http.Request) *instance {
	in := s.instance(w, r)
	if in != nil && in.Engine != "realtime" {
		fail(w, http.StatusConflict, "MANAGED_SERVICE_MISMATCH", "This instance is not a realtime server")
		return nil
	}
	return in
}

func (s *Server) realtimeConnection(w http.ResponseWriter, r *http.Request) {
	if in := s.realtimeServer(w, r); in != nil {
		host := in.ID + ".rt.fake.aqscloud.online"
		ok(w, map[string]any{"host": host, "wsUrl": "wss://" + host, "httpUrl": "https://" + host, "port": 443, "ready": true})
	}
}

func appBody(a *rtApp) map[string]any {
	return map[string]any{"appId": a.ID, "instanceId": a.InstanceID, "name": a.Name, "enabled": a.Enabled, "settings": a.Settings,
		"settingsRevision": a.Revision, "keys": []any{map[string]any{"id": "key_" + a.ID, "appId": a.ID, "key": "pk_" + a.ID, "status": "active"}}}
}

// newApp adds an app with the API's default settings, overridden by settings.
func (s *Server) newApp(instanceID, name string, settings map[string]any) *rtApp {
	a := &rtApp{ID: s.nextID("app"), InstanceID: instanceID, Name: name, Enabled: true, Revision: 1, Settings: map[string]any{
		"allowedOrigins": []any{}, "clientEvents": false, "requireUserAuthentication": false, "maxConnections": 2500.0,
	}}
	for key, value := range settings {
		a.Settings[key] = value
	}
	s.x.apps[a.ID] = a
	return a
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request) {
	in := s.realtimeServer(w, r)
	b, good := body(w, r)
	if in == nil || !good {
		return
	}
	a := s.newApp(in.ID, str(b, "name"), orObject(b["settings"]))
	ok(w, map[string]any{"app": appBody(a), "key": map[string]any{"id": "key_" + a.ID, "key": "pk_" + a.ID}, "secret": "sk_" + a.ID})
}

func (s *Server) app(w http.ResponseWriter, r *http.Request) *rtApp {
	if s.realtimeServer(w, r) == nil {
		return nil
	}
	a := s.x.apps[r.PathValue("appId")]
	if a == nil || a.InstanceID != r.PathValue("instanceId") {
		fail(w, http.StatusNotFound, "REALTIME_APP_NOT_FOUND", "App not found")
		return nil
	}
	return a
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	if a := s.app(w, r); a != nil {
		ok(w, appBody(a))
	}
}

func (s *Server) updateApp(w http.ResponseWriter, r *http.Request) {
	a := s.app(w, r)
	b, good := body(w, r)
	if a == nil || !good {
		return
	}
	if str(b, "name") != "" {
		a.Name = str(b, "name")
	}
	if enabled, set := b["enabled"].(bool); set {
		a.Enabled = enabled
	}
	ok(w, map[string]any{"app": appBody(a)})
}

func (s *Server) updateAppSettings(w http.ResponseWriter, r *http.Request) {
	a := s.app(w, r)
	b, good := body(w, r)
	if a == nil || !good {
		return
	}
	if num(b, "revision") != a.Revision {
		fail(w, http.StatusConflict, "REALTIME_SETTINGS_CONFLICT", "The settings changed; reload them")
		return
	}
	for key, value := range orObject(b["settings"]) {
		a.Settings[key] = value
	}
	a.Revision++
	ok(w, map[string]any{"app": appBody(a)})
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request) {
	a := s.app(w, r)
	if a == nil {
		return
	}
	if r.URL.Query().Get("confirmName") != a.Name {
		fail(w, http.StatusBadRequest, "REALTIME_CONFIRMATION_MISMATCH", "Type the app name exactly to confirm deletion.")
		return
	}
	delete(s.x.apps, a.ID)
	ok(w, map[string]any{"deleted": true})
}

func (s *Server) revealAppKey(w http.ResponseWriter, r *http.Request) {
	if a := s.app(w, r); a != nil {
		ok(w, map[string]any{"keyId": r.PathValue("keyId"), "appId": a.ID, "key": "pk_" + a.ID, "secret": "sk_" + a.ID})
	}
}
