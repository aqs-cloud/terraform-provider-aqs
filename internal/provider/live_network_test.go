package provider

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These tests run twice: against the real API ("TestLive...", see live_test.go)
// and against the fake one ("TestAcc...").

// reachableIf checks, on the real API only, that the URL in a resource
// attribute answers with HTTP 200, retrying while the route and its
// certificate come up.
func reachableIf(live bool, name, attribute string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		if !live {
			return nil
		}
		rs, ok := state.RootModule().Resources[name]
		if !ok {
			return fmt.Errorf("resource %s not found", name)
		}
		target := rs.Primary.Attributes[attribute]
		var last string
		for attempt := 0; attempt < 90; attempt++ {
			resp, err := http.Get(target)
			if err == nil {
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil
				}
				last = resp.Status
			} else {
				last = err.Error()
			}
			time.Sleep(4 * time.Second)
		}
		return fmt.Errorf("%s (%s of %s) did not answer 200: %s", target, attribute, name, last)
	}
}

const liveNetworkConfig = `
resource "aqs_project" "live" {
  name      = "tf-live-net"
  region_id = "%[1]s"
}

resource "aqs_container" "web" {
  count      = 2
  project_id = aqs_project.live.id
  name       = "tf-live-web-${count.index}"
  image      = "nginx:1.29-alpine"
  cpu        = 0.1
  memory_mb  = 128
  storage_gb = 1
  ports      = [{ protocol = "http", container_port = 80 }]
}

resource "aqs_container_endpoint" "web" {
  project_id   = aqs_project.live.id
  container_id = aqs_container.web[0].id
  port         = 80
  force_ssl    = %[2]t
}

resource "aqs_load_balancer" "live" {
  project_id  = aqs_project.live.id
  name        = "tf-live-lb"
  description = %[3]s
  algorithm   = "%[4]s"
  targets     = [%[5]s]
}

resource "aqs_load_balancer_domain" "live" {
  project_id       = aqs_project.live.id
  load_balancer_id = aqs_load_balancer.live.id
}
`

func networkCase(region string, live bool) resource.TestCase {
	both := `{ container_id = aqs_container.web[0].id, port = 80 }, { container_id = aqs_container.web[1].id, port = 80 }`
	one := `{ container_id = aqs_container.web[1].id, port = 80, weight = 3 }`
	first := fmt.Sprintf(liveNetworkConfig, region, true, "null", "round_robin", both)
	second := fmt.Sprintf(liveNetworkConfig, region, false, `"two"`, "weighted_round_robin", one)
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container_endpoint.web", "protocol", "http"),
					resource.TestCheckResourceAttr("aqs_container_endpoint.web", "ssl", "true"),
					resource.TestCheckResourceAttrSet("aqs_container_endpoint.web", "hostname"),
					reachableIf(live, "aqs_container_endpoint.web", "url"),
					resource.TestCheckResourceAttr("aqs_load_balancer.live", "targets.#", "2"),
					resource.TestCheckResourceAttr("aqs_load_balancer_domain.live", "status", "active"),
					reachableIf(live, "aqs_load_balancer_domain.live", "url"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_container_endpoint.web", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_load_balancer.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_load_balancer_domain.live", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container_endpoint.web", "force_ssl", "false"),
					resource.TestCheckResourceAttr("aqs_load_balancer.live", "algorithm", "weighted_round_robin"),
					resource.TestCheckResourceAttr("aqs_load_balancer.live", "description", "two"),
					resource.TestCheckResourceAttr("aqs_load_balancer.live", "targets.#", "1"),
					reachableIf(live, "aqs_load_balancer_domain.live", "url"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_container_endpoint.web", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_container_endpoint.web", "project_id", "container_id", "id"),
			},
			{
				ResourceName: "aqs_load_balancer.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_load_balancer.live", "project_id", "id"),
			},
			{
				ResourceName: "aqs_load_balancer_domain.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_load_balancer_domain.live", "project_id", "load_balancer_id", "id"),
			},
		},
	}
}

func TestLiveNetwork(t *testing.T) { resource.Test(t, networkCase(liveSetup(t), true)) }

func TestAccNetwork(t *testing.T) {
	api := setup(t)
	testCase := networkCase("reg_kgl1", false)
	testCase.CheckDestroy = destroyed(api)
	resource.Test(t, testCase)
}

const liveStorageConfig = `
resource "aqs_project" "live" {
  name      = "tf-live-storage"
  region_id = "%[1]s"
  type      = "storage"
}

resource "aqs_storage_bucket" "live" {
  project_id = aqs_project.live.id
  name       = "tf-live-bucket-%[2]s"
  versioning = "%[3]s"
}

resource "aqs_storage_access_key" "live" {
  project_id = aqs_project.live.id
  name       = "tf-live-s3"
  permission = "%[4]s"
  bucket     = aqs_storage_bucket.live.name
}

resource "aqs_storage_api_key" "live" {
  project_id      = aqs_project.live.id
  name            = "tf-live-api"
  bucket          = aqs_storage_bucket.live.name
  expires_in_days = 7
}
`

func storageCase(region string, live bool) resource.TestCase {
	suffix := fmt.Sprintf("%d", time.Now().Unix()%100000)
	first := fmt.Sprintf(liveStorageConfig, region, suffix, "disabled", "readwrite")
	second := fmt.Sprintf(liveStorageConfig, region, suffix, "enabled", "read")
	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_storage_bucket.live", "versioning", "disabled"),
					resource.TestCheckResourceAttrSet("aqs_storage_bucket.live", "image_retention_seconds"),
					resource.TestCheckResourceAttrSet("aqs_storage_access_key.live", "access_key"),
					resource.TestCheckResourceAttrSet("aqs_storage_access_key.live", "secret_key"),
					resource.TestCheckResourceAttrSet("aqs_storage_api_key.live", "key"),
					resource.TestCheckResourceAttrSet("aqs_storage_api_key.live", "expires_at"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_storage_bucket.live", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_storage_access_key.live", plancheck.ResourceActionReplace),
					plancheck.ExpectResourceAction("aqs_storage_api_key.live", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_storage_bucket.live", "versioning", "enabled"),
					resource.TestCheckResourceAttr("aqs_storage_access_key.live", "permission", "read"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_storage_bucket.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_storage_bucket.live", "project_id", "name"),
			},
		},
	}
}

func TestLiveStorage(t *testing.T) { resource.Test(t, storageCase(liveSetup(t), true)) }

func TestAccStorage(t *testing.T) {
	api := setup(t)
	testCase := storageCase("reg_kgl1", false)
	testCase.CheckDestroy = destroyed(api)
	resource.Test(t, testCase)
}
