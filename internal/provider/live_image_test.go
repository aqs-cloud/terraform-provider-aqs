package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/aqs-cloud/terraform-provider-aqs/internal/fakeapi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const liveImageConfig = `
resource "aqs_project" "live" {
  name      = "tf-live-image"
  region_id = "%[1]s"
}

resource "aqs_container" "live" {
  project_id = aqs_project.live.id
  name       = "tf-live-rollout"
  image      = "%[2]s"
  cpu        = 0.1
  memory_mb  = %[3]d
  storage_gb = 1
  env        = { RELEASE = "%[4]s" }
  ports      = [{ protocol = "http", container_port = 80 }]
}

resource "aqs_container_endpoint" "live" {
  project_id   = aqs_project.live.id
  container_id = aqs_container.live.id
  port         = 80
}
`

// imageCase changes a container's image. The container must stay the same
// one, with its public URL answering, and an image that cannot start must
// leave the previous one running.
func imageCase(region string, live bool) resource.TestCase {
	const before, after = "nginx:1.28-alpine", "nginx:1.29-alpine"
	first := fmt.Sprintf(liveImageConfig, region, before, 128, "one")
	second := fmt.Sprintf(liveImageConfig, region, after, 128, "one")
	// A tag the registry does not have, together with a setting that does apply.
	broken := fmt.Sprintf(liveImageConfig, region, "nginx:broken", 128, "two")
	third := fmt.Sprintf(liveImageConfig, region, after, 128, "two")
	// The image and other settings in one apply.
	fourth := fmt.Sprintf(liveImageConfig, region, before, 256, "three")

	var containerID, url string
	sameContainer := func(state *terraform.State) error {
		container := state.RootModule().Resources["aqs_container.live"].Primary
		endpoint := state.RootModule().Resources["aqs_container_endpoint.live"].Primary
		if containerID == "" {
			containerID, url = container.ID, endpoint.Attributes["url"]
			return nil
		}
		if container.ID != containerID {
			return fmt.Errorf("container was replaced: %s became %s", containerID, container.ID)
		}
		if endpoint.Attributes["url"] != url {
			return fmt.Errorf("public URL changed: %s became %s", url, endpoint.Attributes["url"])
		}
		return nil
	}
	inPlace := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("aqs_container.live", plancheck.ResourceActionUpdate),
		plancheck.ExpectResourceAction("aqs_container_endpoint.live", plancheck.ResourceActionNoop),
	}}

	return resource.TestCase{
		ProtoV6ProviderFactories: testFactories,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container.live", "image", before),
					sameContainer,
					reachableIf(live, "aqs_container_endpoint.live", "url"),
				),
			},
			{
				Config:           second,
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container.live", "image", after),
					resource.TestCheckResourceAttr("aqs_container.live", "status", "running"),
					sameContainer,
					reachableIf(live, "aqs_container_endpoint.live", "url"),
				),
			},
			{Config: second, ConfigPlanChecks: noChanges()},
			{
				Config:      broken,
				ExpectError: regexp.MustCompile(`Could not roll out the new image`),
			},
			// The failed rollout left the previous image running and recorded,
			// while the setting changed in the same apply did go through.
			{
				Config:           third,
				ConfigPlanChecks: noChanges(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container.live", "image", after),
					resource.TestCheckResourceAttr("aqs_container.live", "env.RELEASE", "two"),
					resource.TestCheckResourceAttr("aqs_container.live", "status", "running"),
					sameContainer,
					reachableIf(live, "aqs_container_endpoint.live", "url"),
				),
			},
			{
				Config:           fourth,
				ConfigPlanChecks: inPlace,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("aqs_container.live", "image", before),
					resource.TestCheckResourceAttr("aqs_container.live", "memory_mb", "256"),
					resource.TestCheckResourceAttr("aqs_container.live", "env.RELEASE", "three"),
					sameContainer,
					reachableIf(live, "aqs_container_endpoint.live", "url"),
				),
			},
			{Config: fourth, ConfigPlanChecks: noChanges()},
			{
				ResourceName: "aqs_container.live", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: importID("aqs_container.live", "project_id", "id"),
			},
		},
	}
}

func TestLiveImage(t *testing.T) { resource.Test(t, imageCase(liveSetup(t), true)) }

func TestAccImage(t *testing.T) {
	api := setup(t)
	testCase := imageCase("reg_kgl1", false)
	testCase.CheckDestroy = destroyed(api)
	resource.Test(t, testCase)
	const route = "PUT /api/v1/projects/{projectId}/terraform/containers/{id}/image"
	// Two rollouts that went through and one that the API refused.
	if calls := api.Calls(route); calls != 3 {
		t.Fatalf("the image route was called %d times, want 3", calls)
	}
	if calls := api.Calls("POST /api/v1/projects/{projectId}/containers/create"); calls != 1 {
		t.Fatalf("%d containers were created, want 1", calls)
	}
}

// The request for a rollout can end without an answer from the API, and a
// platform may not have the route yet.
func TestAccImageWithoutAnAnswer(t *testing.T) {
	const before, after = "nginx:1.28-alpine", "nginx:1.29-alpine"
	cases := map[string]struct {
		mode    string
		failure string
		image   string
	}{
		"a gateway answers while the rollout goes through": {mode: fakeapi.ImageRolloutThenTimeout, image: after},
		"a gateway answers and nothing was rolled out": {mode: fakeapi.ImageTimeout, image: before,
			failure: `did not complete and the container\s+still\s+runs\s+nginx:1.28-alpine`},
		"the platform does not have the route yet": {mode: fakeapi.ImageRouteMissing, image: before,
			failure: `cannot change a container's image\s+in\s+place\s+yet`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			api := setup(t)
			change := resource.TestStep{
				PreConfig: func() { api.SetImageRoute(tc.mode) },
				Config:    fmt.Sprintf(liveImageConfig, "reg_kgl1", after, 128, "one"),
				Check:     resource.TestCheckResourceAttr("aqs_container.live", "image", after),
			}
			if tc.failure != "" {
				change.Check = nil
				change.ExpectError = regexp.MustCompile(tc.failure)
			}
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testFactories,
				CheckDestroy:             destroyed(api),
				Steps: []resource.TestStep{
					{Config: fmt.Sprintf(liveImageConfig, "reg_kgl1", before, 128, "one")},
					change,
					// The state holds the image that really runs.
					{
						PreConfig:        func() { api.SetImageRoute("") },
						Config:           fmt.Sprintf(liveImageConfig, "reg_kgl1", tc.image, 128, "one"),
						ConfigPlanChecks: noChanges(),
					},
				},
			})
		})
	}
}
