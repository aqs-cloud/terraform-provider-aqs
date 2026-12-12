package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const boxConfig = `
resource "aqs_project" "vms" {
  name      = "vms"
  region_id = "reg_kgl1"
  type      = "box"
}

data "aqs_box_images" "all" {
  project_id = aqs_project.vms.id
}

resource "aqs_box" "web" {
  project_id        = aqs_project.vms.id
  name              = "web"
  image_id          = data.aqs_box_images.all.images[0].id
  vcpus             = %[1]d
  memory_mib        = %[2]d
  root_disk_gib     = %[3]d
  username          = "deploy"
  ssh_keys          = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeKeyForTests deploy@laptop"]
  generate_password = true
  cloud_config      = "#cloud-config\npackages: [nginx]\n"
}

resource "aqs_box" "db" {
  project_id    = aqs_project.vms.id
  name          = "db"
  image_id      = "debian-13"
  vcpus         = 1
  memory_mib    = 1024
  root_disk_gib = 10
  running       = %[6]t
}

resource "aqs_box_volume" "data" {
  project_id = aqs_project.vms.id
  name       = "data"
  size_gib   = %[4]d
  %[5]s
}

resource "aqs_box_volume" "spare" {
  project_id = aqs_project.vms.id
  name       = "spare"
  size_gib   = 5
}

resource "aqs_box_port_mapping" "ssh" {
  project_id = aqs_project.vms.id
  box_id     = aqs_box.web.id
  protocol   = "tcp"
  guest_port = 22
}

resource "aqs_box_port_mapping" "game" {
  project_id     = aqs_project.vms.id
  box_id         = aqs_box.web.id
  protocol       = "udp"
  guest_port     = 27000
  guest_port_end = 27010
}
`

func TestAccBox(t *testing.T) {
	api := setup(t)
	first := fmt.Sprintf(boxConfig, 2, 2048, 20, 10, "box_id = aqs_box.web.id", false)
	// Compute and disk both change: the API needs them as separate requests.
	second := fmt.Sprintf(boxConfig, 4, 4096, 40, 25, "box_id = aqs_box.db.id", true)
	third := fmt.Sprintf(boxConfig, 4, 4096, 40, 25, "", false)
	var webID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					// A box project only becomes healthy once its provisioning is synced.
					resource.TestCheckResourceAttr("aqs_project.vms", "status", "healthy"),
					resource.TestCheckResourceAttr("data.aqs_box_images.all", "images.#", "2"),
					resource.TestCheckResourceAttr("data.aqs_box_images.all", "images.0.default_user", "ubuntu"),
					// The API creates a box stopped; the provider starts it unless told not to.
					resource.TestCheckResourceAttr("aqs_box.web", "status", "running"),
					resource.TestCheckResourceAttr("aqs_box.web", "running", "true"),
					resource.TestCheckResourceAttr("aqs_box.db", "status", "stopped"),
					resource.TestCheckResourceAttr("aqs_box.db", "running", "false"),
					resource.TestCheckResourceAttr("aqs_box.web", "image_id", "ubuntu-24.04"),
					resource.TestCheckResourceAttr("aqs_box.web", "vcpus", "2"),
					resource.TestMatchResourceAttr("aqs_box.web", "password", regexp.MustCompile(`^box-pass-`)),
					resource.TestCheckResourceAttrSet("aqs_box.web", "private_ipv4"),
					resource.TestCheckNoResourceAttr("aqs_box.db", "password"),
					resource.TestCheckResourceAttrPair("aqs_box_volume.data", "box_id", "aqs_box.web", "id"),
					resource.TestCheckResourceAttr("aqs_box_volume.data", "status", "attached"),
					resource.TestCheckResourceAttr("aqs_box_volume.data", "device", "vdb"),
					resource.TestCheckNoResourceAttr("aqs_box_volume.spare", "box_id"),
					resource.TestCheckResourceAttr("aqs_box_volume.spare", "status", "ready"),
					resource.TestCheckResourceAttrSet("aqs_box_port_mapping.ssh", "nic_id"),
					resource.TestCheckResourceAttr("aqs_box_port_mapping.ssh", "public_ip", "197.243.0.10"),
					resource.TestCheckResourceAttrSet("aqs_box_port_mapping.ssh", "public_port"),
					resource.TestCheckNoResourceAttr("aqs_box_port_mapping.ssh", "guest_port_end"),
					resource.TestCheckNoResourceAttr("aqs_box_port_mapping.ssh", "public_port_end"),
					resource.TestCheckResourceAttr("aqs_box_port_mapping.game", "guest_port_end", "27010"),
					resource.TestCheckResourceAttrSet("aqs_box_port_mapping.game", "public_port_end"),
					func(state *terraform.State) error {
						webID = state.RootModule().Resources["aqs_box.web"].Primary.ID
						if n := api.Calls("POST /api/v1/projects/{projectId}/provisioning/sync"); n == 0 {
							return fmt.Errorf("the box project's provisioning was never synced")
						}
						return nil
					},
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			// Resize the box and the volume, and move the volume to the other box.
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_box.web", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box_volume.data", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box.db", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box_port_mapping.ssh", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box.db", "status", "running"),
					resource.TestCheckResourceAttr("aqs_box.web", "vcpus", "4"),
					resource.TestCheckResourceAttr("aqs_box.web", "memory_mib", "4096"),
					resource.TestCheckResourceAttr("aqs_box.web", "root_disk_gib", "40"),
					resource.TestMatchResourceAttr("aqs_box.web", "password", regexp.MustCompile(`^box-pass-`)),
					resource.TestCheckResourceAttr("aqs_box_volume.data", "size_gib", "25"),
					resource.TestCheckResourceAttrPair("aqs_box_volume.data", "box_id", "aqs_box.db", "id"),
					func(state *terraform.State) error {
						if id := state.RootModule().Resources["aqs_box.web"].Primary.ID; id != webID {
							return fmt.Errorf("box was replaced: %s became %s", webID, id)
						}
						return nil
					},
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			// Removing box_id detaches the volume.
			{
				Config: third,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box.db", "status", "stopped"),
					resource.TestCheckNoResourceAttr("aqs_box_volume.data", "box_id"),
					resource.TestCheckNoResourceAttr("aqs_box_volume.data", "device"),
				),
			},
			{Config: third, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_box.web", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_box.web", "project_id", "id"),
				// The API does not return login settings, and reveals a password once.
				ImportStateVerifyIgnore: []string{"username", "ssh_keys", "generate_password", "cloud_config", "password"},
			},
			{
				ResourceName: "aqs_box_volume.data", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_box_volume.data", "project_id", "id"),
			},
			{
				ResourceName: "aqs_box_port_mapping.game", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_box_port_mapping.game", "project_id", "id"),
			},
			// Shrinking the root disk replaces the box, and its port mappings with it.
			{
				Config: fmt.Sprintf(boxConfig, 4, 4096, 30, 25, "", false),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_box.web", plancheck.ResourceActionDestroyBeforeCreate),
					plancheck.ExpectResourceAction("aqs_box_port_mapping.ssh", plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.TestCheckResourceAttr("aqs_box.web", "root_disk_gib", "30"),
			},
		},
	})
}

// An imported box gets its login settings from the configuration without being replaced.
func TestAccBoxImportKeepsBox(t *testing.T) {
	api := setup(t)
	box := func(name string) string {
		return fmt.Sprintf(`
resource "aqs_project" "vms" {
  name      = "vms"
  region_id = "reg_kgl1"
  type      = "box"
}

resource "aqs_box" "%s" {
  project_id        = aqs_project.vms.id
  name              = "web"
  image_id          = "ubuntu-24.04"
  vcpus             = 1
  memory_mib        = 1024
  root_disk_gib     = 10
  username          = "deploy"
  ssh_keys          = ["ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFakeKeyForTests deploy@laptop"]
  generate_password = false
  cloud_config      = "#cloud-config\n"
}
`, name)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{Config: box("web"), Check: resource.TestCheckResourceAttr("aqs_box.web", "id", "box_2")},
			// Forget the box, then import it under another name.
			{
				Config: box("imported") + `
removed {
  from = aqs_box.web
  lifecycle {
    destroy = false
  }
}

import {
  to = aqs_box.imported
  id = "prj_1/box_2"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_box.imported", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box.imported", "id", "box_2"),
					resource.TestCheckResourceAttr("aqs_box.imported", "username", "deploy"),
				),
			},
			{Config: box("imported"), ConfigPlanChecks: noChanges()},
		},
	})
}

func TestAccBoxNeedsBoxProject(t *testing.T) {
	api := setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{{
			Config: `
resource "aqs_project" "app" {
  name      = "app"
  region_id = "reg_kgl1"
}

resource "aqs_box" "vm" {
  project_id    = aqs_project.app.id
  name          = "vm"
  image_id      = "ubuntu-24.04"
  vcpus         = 1
  memory_mib    = 1024
  root_disk_gib = 10
}`,
			ExpectError: regexp.MustCompile("BOX_PROJECT_REQUIRED"),
		}},
	})
}
