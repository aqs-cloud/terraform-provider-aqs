package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// Attaching a domain needs a verified domain of the account, so it only runs
// against the fake API.
const containerDomainConfig = `
resource "aqs_project" "app" {
  name      = "app"
  region_id = "reg_kgl1"
}

resource "aqs_container" "web" {
  project_id = aqs_project.app.id
  name       = "web"
  image      = "nginx:1.29-alpine"
  cpu        = 0.1
  memory_mb  = 128
  storage_gb = 1
  ports      = [{ protocol = "http", container_port = 80 }]
}

resource "aqs_domain" "site" {
  domain_name = "www.example.com"
}

resource "aqs_container_domain" "site" {
  project_id   = aqs_project.app.id
  container_id = aqs_container.web.id
  domain_id    = aqs_domain.site.id
  port         = %[1]d
  force_ssl    = %[2]t
}
`

func TestAccContainerDomain(t *testing.T) {
	api := setup(t)
	first := fmt.Sprintf(containerDomainConfig, 80, true)
	second := fmt.Sprintf(containerDomainConfig, 8080, false)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container_domain.site", "domain_name", "www.example.com"),
					resource.TestCheckResourceAttr("aqs_container_domain.site", "ssl", "true"),
					resource.TestCheckResourceAttr("aqs_container_domain.site", "status", "verified"),
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_container_domain.site", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container_domain.site", "port", "8080"),
					resource.TestCheckResourceAttr("aqs_container_domain.site", "force_ssl", "false"),
				),
			},
			{
				ResourceName: "aqs_container_domain.site", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_container_domain.site", "project_id", "container_id", "domain_id"),
			},
		},
	})
}

func TestAccNewResourceErrors(t *testing.T) {
	setup(t)
	project := `
resource "aqs_project" "p" {
  name      = "p"
  region_id = "reg_kgl1"
  type      = "%s"
}
`
	cases := map[string]struct{ config, message string }{
		"bucket outside a storage project": {
			fmt.Sprintf(project, "cell") + `resource "aqs_storage_bucket" "b" {
  project_id = aqs_project.p.id
  name       = "b"
}`, `STORAGE_PROJECT_NOT_FOUND`,
		},
		"load balancer hostname without targets": {
			fmt.Sprintf(project, "cell") + `resource "aqs_load_balancer" "l" {
  project_id = aqs_project.p.id
  name       = "l"
}
resource "aqs_load_balancer_domain" "d" {
  project_id       = aqs_project.p.id
  load_balancer_id = aqs_load_balancer.l.id
}`, `NO_TARGETS`,
		},
		"gateway with two addresses": {
			`resource "aqs_box_gateway" "g" {
  project_id  = "prj_x"
  name        = "g"
  subdomain   = "a"
  domain_name = "a.example.com"
  box_id      = "box_x"
  port        = 80
}`, `cannot be configured together`,
		},
		"firewall rule with a bad protocol": {
			`resource "aqs_box_firewall" "f" {
  project_id = "prj_x"
  box_id     = "box_x"
  rules      = [{ direction = "inbound", protocol = "sctp", remote_cidrs = ["0.0.0.0/0"] }]
}`, `Invalid Attribute Value Match`,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testFactories,
				Steps:                    []resource.TestStep{{Config: tc.config, ExpectError: regexp.MustCompile(tc.message)}},
			})
		})
	}
}
