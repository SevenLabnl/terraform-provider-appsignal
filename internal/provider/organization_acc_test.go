package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccOrganizationDataSource(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	const addr = "data.appsignal_organization.test"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6Factories,
		CheckDestroy:             appIsGone,
		Steps: []resource.TestStep{{
			Config: appConfig(name) + fmt.Sprintf(`
data "appsignal_organization" "test" {
  slug       = %q
  depends_on = [appsignal_app.test]
}

locals {
  matching = [for a in data.appsignal_organization.test.apps : a if startswith(a.name, %q)]
}

output "matching_ids" {
  value = [for a in local.matching : a.id]
}
`, os.Getenv("APPSIGNAL_ORGANIZATION"), name),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrSet(addr, "id"),
				resource.TestCheckResourceAttrSet(addr, "name"),
				resource.TestCheckResourceAttrSet(addr, "push_api_key"),
				resource.TestCheckTypeSetElemNestedAttrs(addr, "apps.*", map[string]string{
					"name": name, "environment": "test",
				}),
				func(s *terraform.State) error {
					// The name pattern finds exactly the app made by this test.
					got := fmt.Sprint(s.RootModule().Outputs["matching_ids"].Value)
					want := fmt.Sprint([]any{s.RootModule().Resources["appsignal_app.test"].Primary.ID})
					if got != want {
						return fmt.Errorf("matching_ids = %s, want %s", got, want)
					}
					return nil
				},
			),
		}},
	})
}
