package provider

import (
	"fmt"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

const liveBoxNetworkConfig = `
resource "aqs_project" "live" {
  name      = "tf-live-boxnet"
  region_id = "%[1]s"
  type      = "box"
}

data "aqs_box_images" "all" {
  project_id = aqs_project.live.id
}

resource "aqs_box" "live" {
  project_id        = aqs_project.live.id
  name              = "tf-live-web-vm"
  image_id          = data.aqs_box_images.all.images[0].id
  vcpus             = 1
  memory_mib        = 1024
  root_disk_gib     = data.aqs_box_images.all.images[0].minimum_disk_gib
  generate_password = true
  cloud_config      = <<-YAML
    #cloud-config
    runcmd:
      - mkdir -p /srv/www
      - sh -c 'echo ok > /srv/www/index.html'
      - sh -c 'cd /srv/www && nohup python3 -m http.server 8080 >/dev/null 2>&1 &'
  YAML
}

resource "aqs_box_firewall" "live" {
  project_id = aqs_project.live.id
  box_id     = aqs_box.live.id
  rules = [
    { direction = "inbound", protocol = "tcp", remote_cidrs = ["0.0.0.0/0"], port_start = 22, port_end = 22, description = "ssh" },
    { direction = "inbound", protocol = "tcp", remote_cidrs = ["0.0.0.0/0"], port_start = 8080, port_end = %[4]d },%[5]s
  ]
}

resource "aqs_box_gateway" "live" {
  project_id = aqs_project.live.id
  name       = "%[3]s"
  subdomain  = "tf-live-gw-%[2]s"
  box_id     = aqs_box.live.id
  port       = 8080
  depends_on = [aqs_box_firewall.live]
}

resource "terraform_data" "reboot" {
  input = "%[3]s"
  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.aqs_box_reboot.live]
    }
  }
}

action "aqs_box_reboot" "live" {
  config {
    project_id = aqs_project.live.id
    box_id     = aqs_box.live.id
  }
}
`

func boxNetworkCase(region string, live bool) resource.TestCase {
	suffix := fmt.Sprintf("%d", time.Now().Unix()%100000)
	first := fmt.Sprintf(liveBoxNetworkConfig, region, suffix, "tf-live-gw", 8080, "")
	second := fmt.Sprintf(liveBoxNetworkConfig, region, suffix, "tf-live-gw-renamed", 8090,
		`
    { direction = "inbound", protocol = "icmp", remote_cidrs = ["10.0.0.0/8", "192.168.0.0/16"] },`)
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box_firewall.live", "inbound_mode", "allowlist"),
					resource.TestCheckResourceAttr("aqs_box_firewall.live", "rules.#", "2"),
					resource.TestCheckResourceAttrSet("aqs_box_gateway.live", "hostname"),
					reachableIf(live, "aqs_box_gateway.live", "url"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_box_firewall.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box_gateway.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_box.live", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_box_firewall.live", "rules.#", "3"),
					resource.TestCheckResourceAttr("aqs_box_firewall.live", "rules.2.protocol", "icmp"),
					resource.TestCheckResourceAttr("aqs_box_gateway.live", "name", "tf-live-gw-renamed"),
				),
			},
			// The reboot action ran in the step above; the box must be back.
			{
				Config:           second,
				ConfigPlanChecks: noChanges(),
				Check:            resource.TestCheckResourceAttr("aqs_box.live", "status", "running"),
			},
			{
				ResourceName: "aqs_box_firewall.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_box_firewall.live", "project_id", "box_id"),
			},
			{
				ResourceName: "aqs_box_gateway.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       importID("aqs_box_gateway.live", "project_id", "id"),
				ImportStateVerifyIgnore: []string{"subdomain"},
			},
		},
	}
}

func TestLiveBoxNetwork(t *testing.T) { resource.Test(t, boxNetworkCase(liveSetup(t), true)) }

func TestAccBoxNetwork(t *testing.T) {
	api := setup(t)
	testCase := boxNetworkCase("reg_kgl1", false)
	testCase.CheckDestroy = destroyed(api)
	resource.Test(t, testCase)
	// One "start" when the box was created, one "reboot" from the action.
	if calls := api.Calls("POST /api/v1/projects/{projectId}/boxes/{boxId}/control"); calls != 2 {
		t.Errorf("expected 2 box control calls (start, reboot), got %d", calls)
	}
}
