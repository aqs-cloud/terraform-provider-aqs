resource "aqs_project" "realtime" {
  name            = "realtime"
  region_id       = "reg_kgl1"
  type            = "managed"
  managed_service = "realtime"
}

resource "aqs_realtime_server" "events" {
  project_id = aqs_project.realtime.id
  name       = "events"
  cpu        = 0.5
  memory_mib = 512
}
