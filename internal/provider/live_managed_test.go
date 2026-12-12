package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

const liveRealtimeConfig = `
resource "aqs_project" "live" {
  name            = "tf-live-realtime"
  region_id       = "%[1]s"
  type            = "managed"
  managed_service = "realtime"
}

resource "aqs_realtime_server" "live" {
  project_id = aqs_project.live.id
  name       = "%[2]s"
  cpu        = 0.5
  memory_mib = %[3]d
}

resource "aqs_realtime_app" "live" {
  project_id      = aqs_project.live.id
  server_id       = aqs_realtime_server.live.id
  name            = "%[4]s"
  allowed_origins = %[5]s
  client_events   = %[6]t
}

resource "terraform_data" "upgrade" {
  input = "%[2]s"
  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.aqs_managed_instance_upgrade.live]
    }
  }
}

action "aqs_managed_instance_upgrade" "live" {
  config {
    project_id  = aqs_project.live.id
    instance_id = aqs_realtime_server.live.id
  }
}
`

func realtimeCase(region string, live bool) resource.TestCase {
	first := fmt.Sprintf(liveRealtimeConfig, region, "tf-live-rt", 512, "tf-live-app", `["https://one.example.com"]`, false)
	second := fmt.Sprintf(liveRealtimeConfig, region, "tf-live-rt-renamed", 1024, "tf-live-app-two", `["https://one.example.com", "https://two.example.com"]`, true)
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_realtime_server.live", "status", "running"),
					resource.TestCheckResourceAttr("aqs_realtime_server.live", "storage_gib", "1"),
					resource.TestCheckResourceAttrSet("aqs_realtime_server.live", "initial_app_id"),
					resource.TestCheckResourceAttrSet("aqs_realtime_server.live", "ws_url"),
					resource.TestCheckResourceAttrSet("aqs_realtime_app.live", "key"),
					resource.TestCheckResourceAttrSet("aqs_realtime_app.live", "secret"),
					resource.TestCheckResourceAttr("aqs_realtime_app.live", "client_events", "false"),
					resource.TestCheckResourceAttrSet("aqs_realtime_app.live", "max_connections"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_realtime_server.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_realtime_app.live", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_realtime_server.live", "name", "tf-live-rt-renamed"),
					resource.TestCheckResourceAttr("aqs_realtime_server.live", "memory_mib", "1024"),
					resource.TestCheckResourceAttr("aqs_realtime_app.live", "name", "tf-live-app-two"),
					resource.TestCheckResourceAttr("aqs_realtime_app.live", "allowed_origins.#", "2"),
					resource.TestCheckResourceAttr("aqs_realtime_app.live", "client_events", "true"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_realtime_server.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       importID("aqs_realtime_server.live", "project_id", "id"),
				ImportStateVerifyIgnore: []string{"initial_app_id"},
			},
			{
				ResourceName: "aqs_realtime_app.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_realtime_app.live", "project_id", "server_id", "id"),
			},
		},
	}
}

func TestLiveRealtime(t *testing.T) { resource.Test(t, realtimeCase(liveSetup(t), true)) }

func TestAccRealtime(t *testing.T) {
	api := setup(t)
	testCase := realtimeCase("reg_kgl1", false)
	testCase.CheckDestroy = destroyed(api)
	resource.Test(t, testCase)
	if calls := api.Calls("POST /api/v1/projects/{projectId}/managed/instances/{instanceId}/upgrade"); calls != 1 {
		t.Errorf("expected the upgrade action to call the API once, got %d", calls)
	}
}

const liveDatabaseConfig = `
resource "aqs_project" "live" {
  name            = "tf-live-db"
  region_id       = "%[1]s"
  type            = "managed"
  managed_service = "database"
}

resource "aqs_database_instance" "live" {
  project_id    = aqs_project.live.id
  name          = "%[2]s"
  engine        = "postgresql"
  cpu           = 0.5
  memory_mib    = %[3]d
  storage_gib   = %[4]d
  public_access = %[5]t
}

resource "aqs_database_user" "live" {
  project_id  = aqs_project.live.id
  instance_id = aqs_database_instance.live.id
  name        = "tfapp"
  preset      = "%[6]s"
}

resource "terraform_data" "upgrade" {
  input = "%[2]s"
  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.aqs_managed_instance_upgrade.live]
    }
  }
}

action "aqs_managed_instance_upgrade" "live" {
  config {
    project_id  = aqs_project.live.id
    instance_id = aqs_database_instance.live.id
  }
}
`

func managedDatabaseCase(region string, live bool) resource.TestCase {
	first := fmt.Sprintf(liveDatabaseConfig, region, "tf-live-pg", 512, 1, false, "read_write")
	second := fmt.Sprintf(liveDatabaseConfig, region, "tf-live-pg-renamed", 1024, 2, true, "read_only")
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_database_instance.live", "status", "running"),
					resource.TestCheckResourceAttrSet("aqs_database_instance.live", "version"),
					resource.TestCheckResourceAttrSet("aqs_database_instance.live", "host"),
					resource.TestCheckResourceAttrSet("aqs_database_instance.live", "admin_password"),
					resource.TestCheckResourceAttrSet("aqs_database_user.live", "password"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_database_instance.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_database_user.live", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_database_instance.live", "name", "tf-live-pg-renamed"),
					resource.TestCheckResourceAttr("aqs_database_instance.live", "memory_mib", "1024"),
					resource.TestCheckResourceAttr("aqs_database_instance.live", "storage_gib", "2"),
					resource.TestCheckResourceAttr("aqs_database_instance.live", "public_access", "true"),
					resource.TestCheckResourceAttr("aqs_database_user.live", "preset", "read_only"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_database_instance.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_database_instance.live", "project_id", "id"),
			},
			{
				ResourceName: "aqs_database_user.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       importID("aqs_database_user.live", "project_id", "instance_id", "name"),
				ImportStateVerifyIgnore: []string{"password"},
			},
		},
	}
}

func TestLiveDatabase(t *testing.T) { resource.Test(t, managedDatabaseCase(liveSetup(t), true)) }

func TestAccManagedDatabase(t *testing.T) {
	api := setup(t)
	testCase := managedDatabaseCase("reg_kgl1", false)
	testCase.CheckDestroy = destroyed(api)
	resource.Test(t, testCase)
	if calls := api.Calls("POST /api/v1/projects/{projectId}/managed/instances/{instanceId}/upgrade"); calls != 1 {
		t.Errorf("expected the upgrade action to call the API once, got %d", calls)
	}
}
