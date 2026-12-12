package provider

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// The published tests are the live tests run with the provider that the
// Terraform Registry serves, instead of this checkout's code: Terraform
// downloads aqs-cloud/aqs like a user's `terraform init` does. They need
// AQS_PUBLISHED_VERSION (such as 0.1.1) next to the live test variables.

func published(t *testing.T, build func(region string) resource.TestCase) {
	t.Helper()
	region := liveSetup(t)
	version := os.Getenv("AQS_PUBLISHED_VERSION")
	if version == "" {
		t.Skip("set AQS_PUBLISHED_VERSION to test a version from the Terraform Registry")
	}
	testCase := build(region)
	testCase.ProtoV6ProviderFactories = nil
	testCase.ExternalProviders = map[string]resource.ExternalProvider{
		"aqs": {Source: "aqs-cloud/aqs", VersionConstraint: version},
	}
	resource.Test(t, testCase)
}

func TestPublishedCell(t *testing.T) { published(t, cellCase) }
func TestPublishedBox(t *testing.T)  { published(t, boxCase) }
func TestPublishedNetwork(t *testing.T) {
	published(t, func(region string) resource.TestCase { return networkCase(region, true) })
}
func TestPublishedStorage(t *testing.T) {
	published(t, func(region string) resource.TestCase { return storageCase(region, true) })
}
func TestPublishedBoxNetwork(t *testing.T) {
	published(t, func(region string) resource.TestCase { return boxNetworkCase(region, true) })
}
func TestPublishedRealtime(t *testing.T) {
	published(t, func(region string) resource.TestCase { return realtimeCase(region, true) })
}
func TestPublishedDatabase(t *testing.T) {
	published(t, func(region string) resource.TestCase { return managedDatabaseCase(region, true) })
}

// A domain nobody owns stays pending, which is all that registering,
// importing and replacing it need.
func TestPublishedDomain(t *testing.T) {
	stamp := time.Now().Unix()
	config := `resource "aqs_domain" "live" { domain_name = "%s" }`
	first := fmt.Sprintf(config, fmt.Sprintf("tf-live-%d.example.com", stamp))
	second := fmt.Sprintf(config, fmt.Sprintf("tf-live-%d-b.example.com", stamp))
	published(t, func(string) resource.TestCase {
		return resource.TestCase{
			Steps: []resource.TestStep{
				{
					Config: first,
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr("aqs_domain.live", "status", "pending"),
						resource.TestCheckResourceAttrSet("aqs_domain.live", "verification_host"),
						resource.TestCheckResourceAttrSet("aqs_domain.live", "verification_token"),
					),
				},
				{Config: first, ConfigPlanChecks: noChanges()},
				{ResourceName: "aqs_domain.live", ImportState: true, ImportStateVerify: true},
				{
					Config: second,
					ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("aqs_domain.live", plancheck.ResourceActionDestroyBeforeCreate),
					}},
				},
			},
		}
	})
}
