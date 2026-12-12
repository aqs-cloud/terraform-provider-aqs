package fakeapi

import (
	"net/http"
	"sort"
)

type box struct {
	ID, ProjectID, Name, ImageID, Status string
	VCPUs, MemoryMiB, RootDiskGiB        float64
	password                             string
}

type boxVolume struct {
	ID, ProjectID, Name, Status, AttachedBoxID string
	SizeGiB                                    float64
}

type portMapping struct {
	ID, ProjectID, BoxID, NICID, Protocol string
	GuestPort, GuestPortEnd, HostPort     float64
	Status                                string
}

// boxOp is an operation that lists as "running" once, then finishes.
type boxOp struct {
	ID, ProjectID, Kind string
	left                int
	done                func()
}

func (s *Server) boxRoutes(p string) map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"POST " + p + "/provisioning/sync":               s.syncProvisioning,
		"GET " + p + "/boxes/images":                     s.listBoxImages,
		"POST " + p + "/boxes/create":                    s.createBox,
		"GET " + p + "/boxes":                            s.listBoxes,
		"GET " + p + "/boxes/{boxId}/runtime":            s.boxRuntime,
		"POST " + p + "/boxes/{boxId}/resize":            s.resizeBox,
		"POST " + p + "/boxes/{boxId}/control":           s.controlBox,
		"DELETE " + p + "/boxes/{boxId}/delete":          s.deleteBox,
		"POST " + p + "/boxes/{boxId}/password/reveal":   s.revealBoxPassword,
		"GET " + p + "/boxes/{boxId}/nics":               s.listBoxNICs,
		"GET " + p + "/box-operations":                   s.listBoxOperations,
		"POST " + p + "/box-volumes/create":              s.createBoxVolume,
		"GET " + p + "/box-volumes":                      s.listBoxVolumes,
		"POST " + p + "/box-volumes/{id}/mutate":         s.mutateBoxVolume,
		"POST " + p + "/box-port-mappings/create":        s.createPortMapping,
		"GET " + p + "/box-port-mappings":                s.listPortMappings,
		"DELETE " + p + "/box-port-mappings/{id}/delete": s.deletePortMapping,
	}
}

func (s *Server) hasBoxResources(projectID string) bool {
	for _, b := range s.boxes {
		if b.ProjectID == projectID {
			return true
		}
	}
	for _, v := range s.boxVolumes {
		if v.ProjectID == projectID {
			return true
		}
	}
	return false
}

// boxProject returns the project if it is a ready box project.
func (s *Server) boxProject(w http.ResponseWriter, r *http.Request) *project {
	p := s.project(w, r)
	if p == nil {
		return nil
	}
	if p.Type != "box" {
		fail(w, http.StatusConflict, "BOX_PROJECT_REQUIRED", "This action requires a Box project")
		return nil
	}
	if p.needsSync {
		fail(w, http.StatusConflict, "PROJECT_PROVISIONING", "The project is still provisioning")
		return nil
	}
	return p
}

func (s *Server) startBoxOp(projectID, kind string, done func()) string {
	op := &boxOp{ID: s.nextID("boxop"), ProjectID: projectID, Kind: kind, left: 1, done: done}
	s.boxOps = append(s.boxOps, op)
	return op.ID
}

func (s *Server) syncProvisioning(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	if p.Type != "box" {
		fail(w, http.StatusConflict, "BOX_PROJECT_REQUIRED", "This action requires a Box project")
		return
	}
	p.needsSync = false
	ok(w, map[string]any{"status": "healthy", "phase": nil, "progress": nil})
}

func (s *Server) listBoxOperations(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, op := range s.boxOps {
		if op.ProjectID != p.ID {
			continue
		}
		status := "succeeded"
		if op.left > 0 {
			op.left--
			status = "running"
		} else if op.done != nil {
			op.done()
			op.done = nil
		}
		out = append(out, map[string]any{"id": op.ID, "projectId": p.ID, "kind": op.Kind, "status": status, "errorCode": nil})
	}
	ok(w, out)
}

var boxImages = []map[string]any{
	{"id": "ubuntu-24.04", "name": "Ubuntu 24.04 LTS", "description": "Ubuntu Server", "defaultUser": "ubuntu", "minimumDiskGib": 10, "sourceKind": "cloud", "guestOs": "linux"},
	{"id": "debian-13", "name": "Debian 13", "description": nil, "defaultUser": "debian", "minimumDiskGib": 8, "sourceKind": "cloud", "guestOs": "linux"},
}

func (s *Server) listBoxImages(w http.ResponseWriter, r *http.Request) {
	if s.boxProject(w, r) != nil {
		ok(w, boxImages)
	}
}

func (s *Server) box(w http.ResponseWriter, r *http.Request) *box {
	b := s.boxes[r.PathValue("boxId")]
	if b == nil || b.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "BOX_NOT_FOUND", "Box not found")
		return nil
	}
	return b
}

func (s *Server) createBox(w http.ResponseWriter, r *http.Request) {
	p := s.boxProject(w, r)
	if p == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	minimum := -1.0
	for _, image := range boxImages {
		if image["id"] == str(in, "imageId") {
			minimum = float64(image["minimumDiskGib"].(int))
		}
	}
	switch {
	case minimum < 0:
		fail(w, http.StatusBadRequest, "BOX_IMAGE_NOT_FOUND", "The selected image is not available in this region")
		return
	case num(in, "rootDiskGib") < minimum:
		fail(w, http.StatusBadRequest, "BOX_DISK_TOO_SMALL", "The root disk is smaller than the image needs")
		return
	case num(in, "vcpus") < 1 || num(in, "memoryMib") < 1 || str(in, "name") == "":
		fail(w, http.StatusBadRequest, "INVALID_BOX_SIZE", "Select a supported VM size")
		return
	}
	b := &box{ID: s.nextID("box"), ProjectID: p.ID, Name: str(in, "name"), ImageID: str(in, "imageId"), Status: "provisioning",
		VCPUs: num(in, "vcpus"), MemoryMiB: num(in, "memoryMib"), RootDiskGiB: num(in, "rootDiskGib")}
	if flag(in, "generatePassword") {
		b.password = "box-pass-" + b.ID
	}
	s.boxes[b.ID] = b
	// A new box is defined but not powered on, as on the real platform.
	op := s.startBoxOp(p.ID, "box.create", func() { b.Status = "stopped" })
	ok(w, map[string]any{"id": b.ID, "operationId": op, "passwordRevealAvailable": b.password != ""})
}

func (s *Server) listBoxes(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, b := range s.boxes {
		if b.ProjectID == p.ID {
			out = append(out, map[string]any{"id": b.ID, "name": b.Name, "status": b.Status, "imageId": b.ImageID, "vcpus": b.VCPUs,
				"memoryMib": b.MemoryMiB, "rootDiskGib": b.RootDiskGiB, "initializationStatus": "done", "activeOperationId": nil,
				"privateIpv4": "10.20.0." + b.ID[len("box_"):]})
		}
	}
	sort.Slice(out, func(a, b int) bool { return str(out[a], "id") < str(out[b], "id") })
	ok(w, out)
}

func (s *Server) boxRuntime(w http.ResponseWriter, r *http.Request) {
	if b := s.box(w, r); b != nil {
		ok(w, map[string]any{"id": b.ID, "name": b.Name, "status": b.Status, "imageId": b.ImageID, "vcpus": b.VCPUs,
			"memoryMib": b.MemoryMiB, "rootDiskGib": b.RootDiskGiB})
	}
}

func (s *Server) resizeBox(w http.ResponseWriter, r *http.Request) {
	b := s.box(w, r)
	if b == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	compute := num(in, "vcpus") != 0 || num(in, "memoryMib") != 0
	disk := num(in, "rootDiskGib") != 0
	switch {
	case compute && disk:
		fail(w, http.StatusBadRequest, "MIXED_BOX_RESIZE_UNSUPPORTED", "Queue compute and root disk changes separately")
		return
	case disk && num(in, "rootDiskGib") <= b.RootDiskGiB:
		fail(w, http.StatusBadRequest, "INVALID_BOX_SIZE", "The root disk can only grow")
		return
	case str(in, "mode") == "":
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "mode is required")
		return
	}
	op := s.startBoxOp(b.ProjectID, "box.resize", func() {
		if compute {
			b.VCPUs, b.MemoryMiB = num(in, "vcpus"), num(in, "memoryMib")
		} else {
			b.RootDiskGiB = num(in, "rootDiskGib")
		}
	})
	ok(w, map[string]any{"operationId": op, "status": "queued"})
}

func (s *Server) controlBox(w http.ResponseWriter, r *http.Request) {
	b := s.box(w, r)
	if b == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	target := map[string]string{"start": "running", "reboot": "running", "shutdown": "stopped", "force-stop": "stopped"}[str(in, "action")]
	if target == "" {
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "unknown action")
		return
	}
	op := s.startBoxOp(b.ProjectID, "box."+str(in, "action"), func() { b.Status = target })
	ok(w, map[string]any{"operationId": op, "status": "queued"})
}

func (s *Server) deleteBox(w http.ResponseWriter, r *http.Request) {
	b := s.box(w, r)
	if b == nil {
		return
	}
	for _, m := range s.mappings {
		if m.BoxID == b.ID {
			fail(w, http.StatusConflict, "BOX_HAS_PORT_MAPPINGS", "Delete the Box's port mappings first")
			return
		}
	}
	for _, v := range s.boxVolumes {
		if v.AttachedBoxID == b.ID {
			fail(w, http.StatusConflict, "BOX_HAS_VOLUMES", "Detach the Box's volumes first")
			return
		}
	}
	b.Status = "deleting"
	op := s.startBoxOp(b.ProjectID, "box.delete", func() { delete(s.boxes, b.ID) })
	ok(w, map[string]any{"operationId": op})
}

func (s *Server) revealBoxPassword(w http.ResponseWriter, r *http.Request) {
	b := s.box(w, r)
	if b == nil {
		return
	}
	if b.password == "" {
		fail(w, http.StatusGone, "PASSWORD_REVEAL_UNAVAILABLE", "This password has already been revealed")
		return
	}
	password := b.password
	b.password = ""
	ok(w, map[string]any{"password": password})
}

func (s *Server) listBoxNICs(w http.ResponseWriter, r *http.Request) {
	if b := s.box(w, r); b != nil {
		s.x.nicsSeen[b.ID] = true
		ok(w, []map[string]any{{"id": "nic_" + b.ID, "projectId": b.ProjectID, "boxId": b.ID, "mac": "52:54:00:00:00:01", "ipv4": "10.20.0.2", "status": "attached"}})
	}
}

// --- box volumes ---

func (s *Server) createBoxVolume(w http.ResponseWriter, r *http.Request) {
	p := s.boxProject(w, r)
	if p == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	if num(in, "sizeGib") < 1 || str(in, "name") == "" {
		fail(w, http.StatusBadRequest, "INVALID_BOX_VOLUME", "name and sizeGib are required")
		return
	}
	v := &boxVolume{ID: s.nextID("bvol"), ProjectID: p.ID, Name: str(in, "name"), SizeGiB: num(in, "sizeGib"), Status: "creating"}
	s.boxVolumes[v.ID] = v
	op := s.startBoxOp(p.ID, "volume.create", func() { v.Status = "ready" })
	ok(w, map[string]any{"id": v.ID, "operationId": op})
}

func (s *Server) listBoxVolumes(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, v := range s.boxVolumes {
		if v.ProjectID != p.ID {
			continue
		}
		var attached, target any
		if v.AttachedBoxID != "" {
			attached, target = v.AttachedBoxID, "vdb"
		}
		out = append(out, map[string]any{"id": v.ID, "projectId": p.ID, "name": v.Name, "sizeGib": v.SizeGiB, "format": "qcow2",
			"status": v.Status, "attachedBoxId": attached, "target": target, "deletedAt": nil})
	}
	sort.Slice(out, func(a, b int) bool { return str(out[a], "id") < str(out[b], "id") })
	ok(w, out)
}

func (s *Server) mutateBoxVolume(w http.ResponseWriter, r *http.Request) {
	v := s.boxVolumes[r.PathValue("id")]
	if v == nil || v.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "BOX_VOLUME_NOT_FOUND", "Volume not found")
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	var done func()
	switch str(in, "action") {
	case "resize":
		size := num(in, "sizeGib")
		if size <= v.SizeGiB {
			fail(w, http.StatusBadRequest, "INVALID_BOX_VOLUME_SIZE", "A volume can only grow")
			return
		}
		done = func() { v.SizeGiB = size }
	case "attach":
		b := s.boxes[str(in, "boxId")]
		if b == nil || b.ProjectID != v.ProjectID {
			fail(w, http.StatusNotFound, "BOX_NOT_FOUND", "Box not found")
			return
		}
		if v.AttachedBoxID != "" {
			fail(w, http.StatusConflict, "BOX_VOLUME_ATTACHED", "Detach the volume first")
			return
		}
		done = func() { v.AttachedBoxID, v.Status = b.ID, "attached" }
	case "detach":
		if v.AttachedBoxID == "" {
			fail(w, http.StatusConflict, "BOX_VOLUME_NOT_ATTACHED", "The volume is not attached")
			return
		}
		done = func() { v.AttachedBoxID, v.Status = "", "ready" }
	case "delete":
		if v.AttachedBoxID != "" {
			fail(w, http.StatusConflict, "BOX_VOLUME_ATTACHED", "Detach the volume first")
			return
		}
		v.Status = "deleting"
		done = func() { delete(s.boxVolumes, v.ID) }
	default:
		fail(w, http.StatusBadRequest, "BAD_REQUEST", "unknown action")
		return
	}
	ok(w, map[string]any{"operationId": s.startBoxOp(v.ProjectID, "volume."+str(in, "action"), done)})
}

// --- port mappings ---

func (s *Server) createPortMapping(w http.ResponseWriter, r *http.Request) {
	p := s.boxProject(w, r)
	if p == nil {
		return
	}
	in, good := body(w, r)
	if !good {
		return
	}
	b := s.boxes[str(in, "boxId")]
	if b == nil || b.ProjectID != p.ID || str(in, "nicId") != "nic_"+b.ID {
		fail(w, http.StatusNotFound, "BOX_NIC_NOT_FOUND", "Network interface not found")
		return
	}
	end := num(in, "guestPortEnd")
	if end != 0 && end < num(in, "guestPort") {
		fail(w, http.StatusBadRequest, "INVALID_PORT_RANGE", "The range must end at or after its first port")
		return
	}
	// A single port is stored as a range of one, as the real API does.
	if end == 0 {
		end = num(in, "guestPort")
	}
	m := &portMapping{ID: s.nextID("map"), ProjectID: p.ID, BoxID: b.ID, NICID: str(in, "nicId"), Protocol: str(in, "protocol"),
		GuestPort: num(in, "guestPort"), GuestPortEnd: end, HostPort: 40000 + float64(s.seq), Status: "creating"}
	s.mappings[m.ID] = m
	op := s.startBoxOp(p.ID, "mapping.create", func() { m.Status = "active" })
	ok(w, map[string]any{"id": m.ID, "operationId": op})
}

func (s *Server) listPortMappings(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	out := []map[string]any{}
	for _, m := range s.mappings {
		if m.ProjectID == p.ID {
			out = append(out, map[string]any{"id": m.ID, "projectId": p.ID, "boxId": m.BoxID, "nicId": m.NICID, "protocol": m.Protocol,
				"bindIp": "197.243.0.10", "hostPort": m.HostPort, "guestPort": m.GuestPort,
				"hostPortEnd": m.HostPort + (m.GuestPortEnd - m.GuestPort), "guestPortEnd": m.GuestPortEnd, "status": m.Status, "deletedAt": nil})
		}
	}
	sort.Slice(out, func(a, b int) bool { return str(out[a], "id") < str(out[b], "id") })
	ok(w, out)
}

func (s *Server) deletePortMapping(w http.ResponseWriter, r *http.Request) {
	m := s.mappings[r.PathValue("id")]
	if m == nil || m.ProjectID != r.PathValue("projectId") {
		fail(w, http.StatusNotFound, "BOX_PORT_MAPPING_NOT_FOUND", "Port mapping not found")
		return
	}
	m.Status = "deleting"
	ok(w, map[string]any{"operationId": s.startBoxOp(m.ProjectID, "mapping.delete", func() { delete(s.mappings, m.ID) })})
}
