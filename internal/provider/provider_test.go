package provider

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/fakeapi"
)

var testFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"aqs": providerserver.NewProtocol6WithError(New("test")()),
}

// setup starts a fake API and points the provider at it.
func setup(t *testing.T) *fakeapi.Server {
	t.Helper()
	// The fake answers at once; the real interval comes back for live tests.
	previous := pollInterval
	pollInterval = 5 * time.Millisecond
	t.Cleanup(func() { pollInterval = previous })
	api := fakeapi.New()
	t.Cleanup(api.Close)
	t.Setenv("AQS_API_URL", api.URL)
	t.Setenv("AQS_TOKEN", fakeapi.Token)
	return api
}

func destroyed(api *fakeapi.Server) resource.TestCheckFunc {
	return func(*terraform.State) error { return api.Empty() }
}

// importID builds "project_id/id" style import IDs from a resource's state.
func importID(name string, attributes ...string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		rs, found := state.RootModule().Resources[name]
		if !found {
			return "", fmt.Errorf("%s is not in the state", name)
		}
		id := ""
		for n, attribute := range attributes {
			if n > 0 {
				id += "/"
			}
			id += rs.Primary.Attributes[attribute]
		}
		return id, nil
	}
}

func noChanges() resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
}

const stackConfig = `
data "aqs_regions" "all" {}

resource "aqs_project" "app" {
  name      = "shop"
  region_id = data.aqs_regions.all.regions[0].id
}

data "aqs_project" "app" {
  id = aqs_project.app.id
}

resource "aqs_project_env" "app" {
  project_id       = aqs_project.app.id
  variables        = { LOG_LEVEL = "%[1]s" }
  secret_variables = { SESSION_KEY = "s3cret" }
}

resource "aqs_volume" "data" {
  project_id = aqs_project.app.id
  name       = "data"
  size_gb    = %[2]d
}

resource "aqs_volume" "cache" {
  project_id       = aqs_project.app.id
  name             = "cache"
  description      = "Build cache"
  size_gb          = 5
  performance_mode = "standard"
}

resource "aqs_container" "web" {
  project_id = aqs_project.app.id
  name       = "web"
  image      = "nginx:1.29"
  cpu        = %[3]s
  memory_mb  = 512
  command    = %[4]s

  env        = { PORT = "8080", MODE = "%[1]s" }
  secret_env = { API_KEY = "%[5]s" }

  ports = [
    { protocol = "tcp", container_port = 9000, public_port = 31000 },
    { protocol = "http", container_port = 8080 },
  ]

  volumes = [
    { volume_id = aqs_volume.data.id, mount_path = "/var/data" },
    { volume_id = aqs_volume.cache.id, mount_path = "/cache", read_only = true },
  ]
}

resource "aqs_container" "worker" {
  project_id = aqs_project.app.id
  name       = "worker"
  image      = "busybox:1.37"
}
`

func TestAccStack(t *testing.T) {
	api := setup(t)
	first := fmt.Sprintf(stackConfig, "info", 10, "0.5", `["nginx", "-g", "daemon off;"]`, "key-1")
	second := fmt.Sprintf(stackConfig, "debug", 20, "2", "null", "key-2")
	var webID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.aqs_regions.all", "regions.#", "2"),
					resource.TestCheckResourceAttr("data.aqs_regions.all", "regions.0.id", "reg_kgl1"),
					resource.TestCheckTypeSetElemAttr("data.aqs_regions.all", "regions.0.products.*", "cell"),
					resource.TestCheckResourceAttr("aqs_project.app", "type", "cell"),
					resource.TestCheckResourceAttr("aqs_project.app", "status", "healthy"),
					resource.TestCheckResourceAttr("aqs_project.app", "region_id", "reg_kgl1"),
					resource.TestCheckNoResourceAttr("aqs_project.app", "organization_id"),
					resource.TestCheckResourceAttr("data.aqs_project.app", "name", "shop"),
					resource.TestCheckResourceAttr("aqs_project_env.app", "variables.LOG_LEVEL", "info"),
					resource.TestCheckResourceAttr("aqs_project_env.app", "secret_variables.SESSION_KEY", "s3cret"),
					resource.TestCheckResourceAttr("aqs_volume.data", "size_gb", "10"),
					resource.TestCheckResourceAttr("aqs_volume.data", "performance_mode", "balanced"),
					resource.TestCheckResourceAttr("aqs_volume.cache", "performance_mode", "standard"),
					resource.TestCheckResourceAttr("aqs_container.web", "status", "running"),
					resource.TestCheckResourceAttr("aqs_container.web", "kind", "service"),
					resource.TestCheckResourceAttr("aqs_container.web", "tier", "shared"),
					resource.TestCheckResourceAttr("aqs_container.web", "cpu", "0.5"),
					resource.TestCheckResourceAttr("aqs_container.web", "storage_gb", "4"),
					resource.TestCheckResourceAttr("aqs_container.web", "command.#", "3"),
					resource.TestCheckResourceAttr("aqs_container.web", "env.MODE", "info"),
					resource.TestCheckResourceAttr("aqs_container.web", "secret_env.API_KEY", "key-1"),
					resource.TestCheckResourceAttr("aqs_container.web", "ports.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs("aqs_container.web", "ports.*", map[string]string{"protocol": "tcp", "container_port": "9000", "public_port": "31000"}),
					resource.TestCheckTypeSetElemNestedAttrs("aqs_container.web", "ports.*", map[string]string{"protocol": "http", "container_port": "8080"}),
					resource.TestCheckTypeSetElemNestedAttrs("aqs_container.web", "volumes.*", map[string]string{"mount_path": "/var/data", "read_only": "false"}),
					resource.TestCheckTypeSetElemNestedAttrs("aqs_container.web", "volumes.*", map[string]string{"mount_path": "/cache", "read_only": "true"}),
					resource.TestCheckResourceAttr("aqs_container.web", "internal_hostname", "web.internal"),
					resource.TestCheckResourceAttr("aqs_container.worker", "cpu", "1"),
					resource.TestCheckResourceAttr("aqs_container.worker", "memory_mb", "1024"),
					resource.TestCheckNoResourceAttr("aqs_container.worker", "env.%"),
					resource.TestCheckNoResourceAttr("aqs_container.worker", "ports.#"),
					func(state *terraform.State) error {
						webID = state.RootModule().Resources["aqs_container.web"].Primary.ID
						return nil
					},
				),
			},
			// The same configuration plans no changes.
			{Config: first, ConfigPlanChecks: noChanges()},
			// Updates happen in place: nothing is replaced.
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_container.web", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_volume.data", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_project_env.app", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_container.worker", plancheck.ResourceActionNoop),
					plancheck.ExpectResourceAction("aqs_project.app", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_project_env.app", "variables.LOG_LEVEL", "debug"),
					resource.TestCheckResourceAttr("aqs_volume.data", "size_gb", "20"),
					resource.TestCheckResourceAttr("aqs_container.web", "cpu", "2"),
					resource.TestCheckResourceAttr("aqs_container.web", "env.MODE", "debug"),
					resource.TestCheckResourceAttr("aqs_container.web", "secret_env.API_KEY", "key-2"),
					resource.TestCheckNoResourceAttr("aqs_container.web", "command.#"),
					func(state *terraform.State) error {
						if id := state.RootModule().Resources["aqs_container.web"].Primary.ID; id != webID {
							return fmt.Errorf("container was replaced: %s became %s", webID, id)
						}
						return nil
					},
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			// Imports read back the same state.
			{ResourceName: "aqs_project.app", ImportState: true, ImportStateVerify: true},
			{ResourceName: "aqs_project_env.app", ImportState: true, ImportStateVerify: true},
			{ResourceName: "aqs_volume.data", ImportState: true, ImportStateVerify: true, ImportStateIdFunc: importID("aqs_volume.data", "project_id", "id")},
			{
				ResourceName: "aqs_container.web", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_container.web", "project_id", "id"),
				// The API never returns secret values.
				ImportStateVerifyIgnore: []string{"secret_env"},
			},
			// A variable changed outside Terraform is put back.
			{
				PreConfig: func() {
					api.SetContainerEnv(webID, []map[string]any{
						{"key": "PORT", "value": "9999", "isSecret": false},
						{"key": "EXTRA", "value": "x", "isSecret": true},
					})
				},
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_container.web", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container.web", "env.PORT", "8080"),
					resource.TestCheckResourceAttr("aqs_container.web", "secret_env.%", "1"),
				),
			},
			// A container deleted outside Terraform is created again.
			{
				PreConfig: func() { api.RemoveContainer(webID) },
				Config:    second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_container.web", plancheck.ResourceActionCreate),
				}},
			},
			// Shrinking a volume replaces it, and with it the container that mounts it.
			{
				Config: fmt.Sprintf(stackConfig, "debug", 8, "2", "null", "key-2"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_volume.data", plancheck.ResourceActionDestroyBeforeCreate),
					plancheck.ExpectResourceAction("aqs_container.web", plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.TestCheckResourceAttr("aqs_volume.data", "size_gb", "8"),
			},
		},
	})
	// The second step changed the project's variables and the container's
	// settings in one apply: the container change must not land in the
	// middle of the redeploy that the variables cause.
	if lost := api.LostUpdates(); lost != 0 {
		t.Fatalf("%d container updates were sent while the project was redeploying its containers", lost)
	}
}

// Values that are only known during the apply, such as another resource's
// id, are ordinary in environment variables.
func TestAccEnvFromOtherResources(t *testing.T) {
	api := setup(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{{
			Config: `
resource "aqs_project" "app" {
  name      = "shop"
  region_id = "reg_kgl1"
}

resource "aqs_volume" "data" {
  project_id = aqs_project.app.id
  name       = "data"
  size_gb    = 1
}

resource "aqs_project_env" "app" {
  project_id       = aqs_project.app.id
  variables        = { DATA_VOLUME = aqs_volume.data.id }
  secret_variables = { DATA_VOLUME_SECRET = aqs_volume.data.id }
}

resource "aqs_container" "web" {
  project_id = aqs_project.app.id
  name       = "web"
  image      = "nginx:1.29"
  env        = { DATA_VOLUME = aqs_volume.data.id }
  secret_env = { DATA_VOLUME_SECRET = aqs_volume.data.id }
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("aqs_container.web", "env.DATA_VOLUME", "aqs_volume.data", "id"),
				resource.TestCheckResourceAttrPair("aqs_project_env.app", "variables.DATA_VOLUME", "aqs_volume.data", "id"),
			),
		}},
	})
}

func TestAccDomain(t *testing.T) {
	api := setup(t)
	config := `resource "aqs_domain" "site" { domain_name = "%s" }`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(config, "shop.example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_domain.site", "status", "pending"),
					resource.TestCheckResourceAttr("aqs_domain.site", "verification_host", "_aqs-verification.shop.example.com"),
					resource.TestCheckResourceAttrSet("aqs_domain.site", "verification_token"),
					resource.TestCheckResourceAttr("aqs_domain.site", "cname_target", "edge.aqscloud.online"),
				),
			},
			{Config: fmt.Sprintf(config, "shop.example.com"), ConfigPlanChecks: noChanges()},
			{ResourceName: "aqs_domain.site", ImportState: true, ImportStateVerify: true},
			{
				Config: fmt.Sprintf(config, "store.example.com"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_domain.site", plancheck.ResourceActionDestroyBeforeCreate),
				}},
			},
		},
	})
}

const databaseConfig = `
resource "aqs_project" "data" {
  name            = "data"
  region_id       = "reg_kgl1"
  type            = "managed"
  managed_service = "database"
}

resource "aqs_database_instance" "main" {
  project_id          = aqs_project.data.id
  name                = "%[1]s"
  engine              = "postgresql"
  cpu                 = %[2]s
  memory_mib          = %[3]d
  storage_gib         = 20
  public_access       = %[4]t
  deletion_protection = %[5]t
}

resource "aqs_database_user" "app" {
  project_id  = aqs_project.data.id
  instance_id = aqs_database_instance.main.id
  name        = "app"
  preset      = "%[6]s"
  %[7]s
}

resource "aqs_database_user" "reporting" {
  project_id  = aqs_project.data.id
  instance_id = aqs_database_instance.main.id
  name        = "reporting"
  preset      = "read_only"
  databases   = ["defaultdb"]
}
`

func TestAccDatabase(t *testing.T) {
	api := setup(t)
	first := fmt.Sprintf(databaseConfig, "main", "1", 2048, false, true, "read_write", "")
	second := fmt.Sprintf(databaseConfig, "primary", "2", 4096, true, false, "admin", `databases = ["defaultdb", "analytics"]`)
	var instanceID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_database_instance.main", "status", "running"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "version", "17"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "admin_username", "admin"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "default_database_name", "defaultdb"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "deletion_protection", "true"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "port", "5432"),
					resource.TestCheckResourceAttrSet("aqs_database_instance.main", "host"),
					resource.TestMatchResourceAttr("aqs_database_instance.main", "admin_password", regexp.MustCompile(`^admin-pass-`)),
					resource.TestCheckResourceAttr("aqs_database_user.app", "password", "pass-app"),
					resource.TestCheckNoResourceAttr("aqs_database_user.app", "databases.#"),
					resource.TestCheckResourceAttr("aqs_database_user.reporting", "databases.#", "1"),
					func(state *terraform.State) error {
						instanceID = state.RootModule().Resources["aqs_database_instance.main"].Primary.ID
						return nil
					},
				),
			},
			{Config: first, ConfigPlanChecks: noChanges()},
			{
				Config: second,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("aqs_database_instance.main", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_database_user.app", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("aqs_database_user.reporting", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_database_instance.main", "name", "primary"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "cpu", "2"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "memory_mib", "4096"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "public_access", "true"),
					resource.TestCheckResourceAttr("aqs_database_instance.main", "deletion_protection", "false"),
					resource.TestMatchResourceAttr("aqs_database_instance.main", "admin_password", regexp.MustCompile(`^admin-pass-`)),
					resource.TestCheckResourceAttr("aqs_database_user.app", "preset", "admin"),
					resource.TestCheckResourceAttr("aqs_database_user.app", "databases.#", "2"),
					resource.TestCheckResourceAttr("aqs_database_user.app", "password", "pass-app"),
					func(state *terraform.State) error {
						if id := state.RootModule().Resources["aqs_database_instance.main"].Primary.ID; id != instanceID {
							return fmt.Errorf("instance was replaced: %s became %s", instanceID, id)
						}
						return nil
					},
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_database_instance.main", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_database_instance.main", "project_id", "id"),
			},
			{
				ResourceName: "aqs_database_user.app", ImportState: true, ImportStateVerify: true,
				// The API shows a user's password only when it creates the user.
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				ResourceName: "aqs_project.data", ImportState: true, ImportStateVerify: true,
				// The API does not return a project's managed service, and
				// reports the region of a managed project as "global".
				ImportStateVerifyIgnore: []string{"managed_service", "region_id"},
			},
			// A version change is refused instead of replacing the database.
			{
				Config: second + "\n# version change\n" + `resource "aqs_database_instance" "other" {
  project_id  = aqs_project.data.id
  name        = "other"
  engine      = "mysql"
  version     = "8.4"
  cpu         = 1
  memory_mib  = 1024
  storage_gib = 10
}`,
				Check: resource.TestCheckResourceAttr("aqs_database_instance.other", "version", "8.4"),
			},
			{
				Config: second + `resource "aqs_database_instance" "other" {
  project_id  = aqs_project.data.id
  name        = "other"
  engine      = "mysql"
  version     = "9.0"
  cpu         = 1
  memory_mib  = 1024
  storage_gib = 10
}`,
				ExpectError: regexp.MustCompile("Version upgrades are not supported"),
			},
			{Config: second},
		},
	})
}

func TestAccDeletionProtectionBlocksDestroy(t *testing.T) {
	api := setup(t)
	config := fmt.Sprintf(databaseConfig, "main", "1", 2048, false, true, "read_write", "")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		CheckDestroy:             destroyed(api),
		Steps: []resource.TestStep{
			{Config: config},
			{Config: config, Destroy: true, ExpectError: regexp.MustCompile("MANAGED_DELETION_PROTECTED")},
			{Config: fmt.Sprintf(databaseConfig, "main", "1", 2048, false, false, "read_write", "")},
		},
	})
}

func TestAccConfigErrors(t *testing.T) {
	setup(t)
	cases := map[string]struct{ config, want string }{
		"duplicate env": {
			`resource "aqs_container" "c" {
  project_id = "prj_1"
  name       = "c"
  image      = "nginx"
  env        = { TOKEN = "a" }
  secret_env = { TOKEN = "b" }
}`, "Duplicate environment variable"},
		"bad env key": {
			`resource "aqs_project_env" "e" {
  project_id = "prj_1"
  variables  = { "1BAD" = "a" }
}`, "must use letters, numbers and underscores"},
		"empty env value": {
			`resource "aqs_project_env" "e" {
  project_id = "prj_1"
  variables  = { GOOD = "" }
}`, "string length must be between 1 and 32768"},
		"bad engine": {
			`resource "aqs_database_instance" "d" {
  project_id  = "prj_1"
  name        = "d"
  engine      = "oracle"
  cpu         = 1
  memory_mib  = 1024
  storage_gib = 10
}`, `value must be one of`},
		"empty databases": {
			`resource "aqs_database_user" "u" {
  project_id  = "prj_1"
  instance_id = "mi_1"
  name        = "u"
  preset      = "admin"
  databases   = []
}`, "Empty database list"},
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

func TestAccMissingToken(t *testing.T) {
	setup(t)
	t.Setenv("AQS_TOKEN", "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{{
			Config:      `data "aqs_regions" "all" {}`,
			ExpectError: regexp.MustCompile("Missing AQS Cloud token"),
		}},
	})
}

func TestAccRejectedToken(t *testing.T) {
	setup(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{{
			Config: `provider "aqs" { token = "wrong" }
data "aqs_regions" "all" {}`,
			ExpectError: regexp.MustCompile(`HTTP 401 UNAUTHORIZED`),
		}},
	})
}
