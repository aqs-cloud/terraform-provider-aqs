package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/client"
	"github.com/aqs-cloud/terraform-provider-aqs/internal/fakeapi"
)

const globalConfig = `
resource "aqs_global_project" "app" {
  name = "%[1]s"
  %[2]s
}

resource "aqs_project" "web" {
  global_project_id = aqs_global_project.app.id
  region_id         = "reg_kgl1"
}

# Same global project, type and region: the same regional project.
resource "aqs_project" "web_again" {
  global_project_id = aqs_global_project.app.id
  region_id         = "reg_kgl1"
}

resource "aqs_project" "db" {
  global_project_id = aqs_global_project.app.id
  type              = "managed"
  managed_service   = "database"
  region_id         = "reg_kgl1"
}

resource "aqs_volume" "data" {
  project_id = aqs_project.web.id
  name       = "data"
  size_gb    = 5
}

resource "aqs_container" "web" {
  project_id = aqs_project.web.id
  name       = "web"
  image      = "nginx:1.29"
  volumes    = [{ volume_id = aqs_volume.data.id, mount_path = "/data" }]
}

data "aqs_global_project" "app" {
  # Read once the regional project exists.
  id = aqs_project.web.global_project_id
}

data "aqs_project" "web" {
  id = aqs_project.web.id
}
`

func TestAccGlobalProject(t *testing.T) {
	api := setup(t)
	first := fmt.Sprintf(globalConfig, "shop", "")
	second := fmt.Sprintf(globalConfig, "shop-renamed", `budget = "25"`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy: resource.ComposeTestCheckFunc(destroyed(api), func(*terraform.State) error {
			// A global project's regional projects go with it.
			if n := api.Calls("DELETE /api/v1/projects/{projectId}/delete"); n != 0 {
				return fmt.Errorf("classic project delete called %d times", n)
			}
			return nil
		}),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("aqs_global_project.app", "id", regexp.MustCompile(`^gpj_`)),
					resource.TestCheckResourceAttr("aqs_global_project.app", "name", "shop"),
					resource.TestCheckResourceAttr("aqs_global_project.app", "budget", "-1.00"),
					resource.TestCheckResourceAttr("aqs_global_project.app", "status", "active"),
					resource.TestCheckNoResourceAttr("aqs_global_project.app", "organization_id"),
					resource.TestCheckResourceAttrPair("aqs_project.web", "global_project_id", "aqs_global_project.app", "id"),
					resource.TestCheckResourceAttrPair("aqs_project.web_again", "id", "aqs_project.web", "id"),
					resource.TestCheckResourceAttr("aqs_project.web", "name", "shop"),
					resource.TestCheckResourceAttr("aqs_project.web", "type", "cell"),
					resource.TestCheckResourceAttr("aqs_project.web", "region_id", "reg_kgl1"),
					resource.TestCheckResourceAttr("aqs_project.web", "status", "healthy"),
					resource.TestCheckResourceAttr("aqs_project.db", "type", "managed"),
					resource.TestCheckResourceAttr("aqs_project.db", "region_id", "reg_kgl1"),
					resource.TestCheckResourceAttrPair("data.aqs_project.web", "global_project_id", "aqs_global_project.app", "id"),
					resource.TestCheckResourceAttr("data.aqs_global_project.app", "name", "shop"),
					resource.TestCheckResourceAttr("data.aqs_global_project.app", "region_ids.#", "1"),
					resource.TestCheckResourceAttr("data.aqs_global_project.app", "region_ids.0", "reg_kgl1"),
					resource.TestCheckResourceAttr("aqs_container.web", "status", "running"),
					func(*terraform.State) error {
						if n := api.Calls("POST /api/v1/projects/create"); n != 0 {
							return fmt.Errorf("classic project create called %d times", n)
						}
						return nil
					},
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				// Renaming and capping the global project change it in place.
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_global_project.app", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_project.web", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_global_project.app", "name", "shop-renamed"),
					resource.TestCheckResourceAttr("aqs_global_project.app", "budget", "25"),
				),
			},
			{
				// The regional projects follow the name without being replaced.
				Config:           second,
				ConfigPlanChecks: noChanges(),
				Check:            resource.TestCheckResourceAttr("aqs_project.web", "name", "shop-renamed"),
			},
			{ResourceName: "aqs_global_project.app", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"budget"}},
			{ResourceName: "aqs_project.web", ImportState: true, ImportStateVerify: true},
		},
	})
}

// Classic projects keep working, and the two kinds sit side by side.
func TestAccGlobalProjectBesideClassic(t *testing.T) {
	api := setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{{
			Config: `
resource "aqs_global_project" "app" {
  name = "global-one"
}

resource "aqs_project" "box" {
  global_project_id = aqs_global_project.app.id
  type              = "box"
  region_id         = "reg_kgl1"
}

resource "aqs_project" "classic" {
  name      = "classic-one"
  region_id = "reg_nbo1"
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("aqs_project.box", "status", "healthy"),
				resource.TestCheckResourceAttr("aqs_project.box", "name", "global-one"),
				resource.TestCheckNoResourceAttr("aqs_project.classic", "global_project_id"),
				resource.TestCheckResourceAttr("aqs_project.classic", "name", "classic-one"),
			),
		}},
	})
}

func TestAccGlobalProjectConfigErrors(t *testing.T) {
	setup(t)
	cases := map[string]struct{ config, want string }{
		"name with global project": {`resource "aqs_project" "p" {
  name              = "p1"
  global_project_id = "gpj_1"
  region_id         = "reg_kgl1"
}`, "Name set with global_project_id"},
		"no name": {`resource "aqs_project" "p" {
  region_id = "reg_kgl1"
}`, "Missing name"},
		"analytics": {`resource "aqs_project" "p" {
  type              = "analytics"
  global_project_id = "gpj_1"
  region_id         = "reg_kgl1"
}`, "Type not available in a global project"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testFactories,
				Steps:                    []resource.TestStep{{Config: tc.config, PlanOnly: true, ExpectError: regexp.MustCompile(tc.want)}},
			})
		})
	}
}

// The fake refuses as the API does: a global project with resources left,
// and the classic delete of a child.
func TestGlobalProjectRefusals(t *testing.T) {
	api := fakeapi.New()
	defer api.Close()
	ctx := context.Background()
	c := client.New(api.URL, fakeapi.Token, "test")

	g, err := c.CreateGlobalProject(ctx, client.CreateGlobalProjectInput{Name: "refusals"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := c.EnsureGlobalProjectChild(ctx, g.ID, client.EnsureChildInput{Type: "cell", RegionID: "reg_kgl1"})
	if err != nil || !child.Created {
		t.Fatalf("ensure: %+v %v", child, err)
	}
	again, err := c.EnsureGlobalProjectChild(ctx, g.ID, client.EnsureChildInput{Type: "cell", RegionID: "reg_kgl1"})
	if err != nil || again.Created || again.ProjectID != child.ProjectID {
		t.Fatalf("ensure again: %+v %v", again, err)
	}
	if _, err := c.EnsureGlobalProjectChild(ctx, g.ID, client.EnsureChildInput{Type: "storage"}); !client.HasCode(err, "REGION_REQUIRED") {
		t.Fatalf("storage without region: %v", err)
	}
	if err := c.DeleteProject(ctx, child.ProjectID); !client.HasCode(err, "GLOBAL_PROJECT_CHILD") {
		t.Fatalf("classic delete of a child: %v", err)
	}
	containerID, err := c.CreateContainer(ctx, child.ProjectID, client.CreateContainerInput{
		Name: "web", Source: client.ContainerSource{Type: "docker", DockerImage: "nginx"}, Resources: client.ContainerResources{CPU: 0.5, RAM: 512, Storage: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteGlobalProject(ctx, g.ID); !client.HasCode(err, "GLOBAL_PROJECT_NOT_EMPTY") {
		t.Fatalf("delete with a container: %v", err)
	}
	api.RemoveContainer(containerID)
	if err := c.DeleteGlobalProject(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetProject(ctx, child.ProjectID); !client.IsNotFound(err) {
		t.Fatalf("child after delete: %v", err)
	}
	if err := api.Empty(); err != nil {
		t.Fatal(err)
	}
}
