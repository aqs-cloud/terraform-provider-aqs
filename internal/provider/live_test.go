package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// The live tests run against the real AQS Cloud API and create billable
// resources, which they destroy again. They only run with AQS_LIVE_TEST=1 and
// AQS_TOKEN set ("make test-live"). AQS_LIVE_REGION picks the region.

func liveSetup(t *testing.T) string {
	t.Helper()
	if os.Getenv("AQS_LIVE_TEST") != "1" {
		t.Skip("set AQS_LIVE_TEST=1 and AQS_TOKEN to run against the real AQS Cloud API")
	}
	if os.Getenv("AQS_TOKEN") == "" {
		t.Fatal("AQS_TOKEN must be set for live tests")
	}
	region := os.Getenv("AQS_LIVE_REGION")
	if region == "" {
		region = "reg_kgl1"
	}
	return region
}

const liveCellConfig = `
resource "aqs_project" "live" {
  name      = "tf-live-cell"
  region_id = "%[1]s"
}

resource "aqs_project_env" "live" {
  project_id       = aqs_project.live.id
  variables        = { TF_LIVE = "%[2]s" }
  secret_variables = { TF_LIVE_SECRET = "not-a-real-secret" }
}

resource "aqs_volume" "live" {
  project_id = aqs_project.live.id
  name       = "tf-live-data"
  size_gb    = %[3]d
}

resource "aqs_container" "live" {
  project_id = aqs_project.live.id
  name       = "tf-live-web"
  image      = "nginx:1.29-alpine"
  cpu        = 0.1
  memory_mb  = %[4]d
  storage_gb = 1

  env        = { GREETING = "%[2]s" }
  secret_env = { TOKEN = "not-a-real-secret" }

  ports   = [{ protocol = "http", container_port = 80 }]
  volumes = [{ volume_id = aqs_volume.live.id, mount_path = "/data" }]
}
`

func TestLiveCell(t *testing.T) { resource.Test(t, cellCase(liveSetup(t))) }

func cellCase(region string) resource.TestCase {
	first := fmt.Sprintf(liveCellConfig, region, "one", 1, 128)
	second := fmt.Sprintf(liveCellConfig, region, "two", 2, 256)
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_project.live", "status", "healthy"),
					resource.TestCheckResourceAttr("aqs_container.live", "status", "running"),
					resource.TestCheckResourceAttrSet("aqs_container.live", "internal_hostname"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_container.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_volume.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_project_env.live", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_volume.live", "size_gb", "2"),
					resource.TestCheckResourceAttr("aqs_container.live", "memory_mb", "256"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{ResourceName: "aqs_project.live", ImportState: true, ImportStateVerify: true},
			{ResourceName: "aqs_project_env.live", ImportState: true, ImportStateVerify: true},
			{ResourceName: "aqs_volume.live", ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID("aqs_volume.live", "project_id", "id")},
			{
				ResourceName: "aqs_container.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       importID("aqs_container.live", "project_id", "id"),
				ImportStateVerifyIgnore: []string{"secret_env"},
			},
		},
	}
}

const liveBoxConfig = `
resource "aqs_project" "live" {
  name      = "tf-live-box"
  region_id = "%[1]s"
  type      = "box"
}

data "aqs_box_images" "all" {
  project_id = aqs_project.live.id
}

resource "aqs_box" "live" {
  project_id        = aqs_project.live.id
  name              = "tf-live-vm"
  image_id          = data.aqs_box_images.all.images[0].id
  vcpus             = 1
  memory_mib        = %[2]d
  root_disk_gib     = data.aqs_box_images.all.images[0].minimum_disk_gib
  generate_password = true
  running           = %[4]t
}

resource "aqs_box_volume" "live" {
  project_id = aqs_project.live.id
  name       = "tf-live-disk"
  size_gib   = %[3]d
  box_id     = aqs_box.live.id
}

resource "aqs_box_port_mapping" "ssh" {
  project_id = aqs_project.live.id
  box_id     = aqs_box.live.id
  protocol   = "tcp"
  guest_port = 22
}
`

func TestLiveBox(t *testing.T) { resource.Test(t, boxCase(liveSetup(t))) }

func boxCase(region string) resource.TestCase {
	first := fmt.Sprintf(liveBoxConfig, region, 1024, 1, true)
	second := fmt.Sprintf(liveBoxConfig, region, 2048, 2, true)
	third := fmt.Sprintf(liveBoxConfig, region, 2048, 2, false)
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_project.live", "status", "healthy"),
					resource.TestCheckResourceAttr("aqs_box.live", "status", "running"),
					resource.TestCheckResourceAttrSet("aqs_box.live", "password"),
					resource.TestCheckResourceAttrSet("aqs_box.live", "private_ipv4"),
					resource.TestCheckResourceAttrPair("aqs_box_volume.live", "box_id", "aqs_box.live", "id"),
					resource.TestCheckResourceAttrSet("aqs_box_port_mapping.ssh", "public_ip"),
					resource.TestCheckResourceAttrSet("aqs_box_port_mapping.ssh", "public_port"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_box.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box_volume.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box_port_mapping.ssh", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box.live", "memory_mib", "2048"),
					resource.TestCheckResourceAttr("aqs_box_volume.live", "size_gib", "2"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_box.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       importID("aqs_box.live", "project_id", "id"),
				ImportStateVerifyIgnore: []string{"generate_password", "password"},
			},
			{
				ResourceName: "aqs_box_volume.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_box_volume.live", "project_id", "id"),
			},
			{
				ResourceName: "aqs_box_port_mapping.ssh", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_box_port_mapping.ssh", "project_id", "id"),
			},
			// Shut the box down.
			{
				Config: third,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box.live", "status", "stopped"),
					resource.TestCheckResourceAttr("aqs_box.live", "running", "false"),
				),
			},
			{Config: third, ConfigPlanChecks: noChanges()},
		},
	}
}
