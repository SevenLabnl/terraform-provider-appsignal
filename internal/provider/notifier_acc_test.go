package provider

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The notifier tests need an organization owner's token.

func notifierGone(org string, id *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if *id == "" {
			return nil
		}
		if _, err := testClient().GetNotifier(context.Background(), org, *id); err == nil {
			return fmt.Errorf("notifier %s still exists", *id)
		}
		return appIsGone(s)
	}
}

func notifierImportID(org string, id *string) resource.ImportStateIdFunc {
	return func(*terraform.State) (string, error) { return org + "/" + *id, nil }
}

func TestAccNotifierWebhook(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	org := os.Getenv("APPSIGNAL_ORGANIZATION")
	const addr = "appsignal_notifier.test"
	var first string
	cfg := func(extra string) string {
		return appConfig(name) + fmt.Sprintf(`
resource "appsignal_notifier" "test" {
  organization_slug = %q
  name              = %q
  type              = "webhook"
  %s
}
`, org, name, extra)
	}
	full := `webhook_url            = "https://example.com/hook"
  headers                = { "X-Token" = "secret" }
  app_ids                = [appsignal_app.test.id]
  subscriptions          = ["new_marker", "new_exception", "new_performance_incident"]
  exception_namespaces   = ["web"]
  performance_namespaces = ["web", "background"]
  enable_for_new_apps    = true`

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6Factories,
		CheckDestroy:             notifierGone(org, &first),
		Steps: []resource.TestStep{
			{
				Config: cfg(full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "type", "webhook"),
					resource.TestCheckResourceAttr(addr, "deprecated", "false"),
					resource.TestCheckResourceAttr(addr, "app_ids.#", "1"),
					resource.TestCheckResourceAttrPair(addr, "app_ids.0", "appsignal_app.test", "id"),
					resource.TestCheckResourceAttr(addr, "subscriptions.#", "3"),
					resource.TestCheckResourceAttr(addr, "exception_namespaces.#", "1"),
					resource.TestCheckResourceAttr(addr, "performance_namespaces.#", "2"),
					resource.TestCheckResourceAttr(addr, "enable_for_new_apps", "true"),
					resource.TestCheckResourceAttrSet(addr, "verification_token"),
					saveID(addr, &first),
				),
			},
			{
				// The data source finds it once it is attached to the app.
				Config: cfg(full) + `
data "appsignal_notifier" "found" {
  app_id     = appsignal_app.test.id
  name       = appsignal_notifier.test.name
  depends_on = [appsignal_notifier.test]
}
`,
				Check: resource.TestCheckResourceAttrPair("data.appsignal_notifier.found", "id", addr, "id"),
			},
			{
				Config: cfg(`webhook_url            = "https://example.org/other"
  headers                = { "X-Token" = "rotated", "X-Other" = "1" }
  app_ids                = [appsignal_app.test.id]
  subscriptions          = ["new_exception"]
  exception_namespaces   = ["background"]
  performance_namespaces = ["web"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					idIs(addr, &first, true),
					resource.TestCheckResourceAttr(addr, "subscriptions.#", "1"),
					resource.TestCheckTypeSetElemAttr(addr, "subscriptions.*", "new_exception"),
					resource.TestCheckTypeSetElemAttr(addr, "exception_namespaces.*", "background"),
					resource.TestCheckResourceAttr(addr, "enable_for_new_apps", "false"),
				),
			},
			{
				ResourceName: addr, ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc:       notifierImportID(org, &first),
				ImportStateVerifyIgnore: []string{"webhook_url", "headers"},
			},
			{
				// Removing headers clears them; removing every optional list clears it.
				Config: cfg(`webhook_url = "https://example.org/other"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					idIs(addr, &first, true),
					resource.TestCheckResourceAttr(addr, "app_ids.#", "0"),
					resource.TestCheckResourceAttr(addr, "subscriptions.#", "0"),
					resource.TestCheckResourceAttr(addr, "exception_namespaces.#", "0"),
					resource.TestCheckResourceAttr(addr, "performance_namespaces.#", "0"),
					resource.TestCheckNoResourceAttr(addr, "headers"),
					func(*terraform.State) error {
						n, err := testClient().GetNotifier(context.Background(), org, first)
						if err != nil {
							return err
						}
						if len(n.Apps)+len(n.Subscriptions)+len(n.ExceptionNamespaces)+len(n.PerformanceNamespaces) != 0 {
							return fmt.Errorf("AppSignal kept old values: %+v", n)
						}
						return nil
					},
				),
			},
			{
				Config:      cfg(`webhook_url = "https://example.org/other"` + "\n  app_ids = [\"000000000000000000000000\"]"),
				ExpectError: regexp.MustCompile(`Unknown apps`),
			},
			{
				PreConfig: func() {
					if err := testClient().DeleteNotifier(context.Background(), org, first); err != nil {
						t.Fatal(err)
					}
				},
				Config: cfg(`webhook_url = "https://example.org/other"`),
				Check:  resource.ComposeAggregateTestCheckFunc(idIs(addr, &first, false), saveID(addr, &first)),
			},
		},
	})
}

func TestAccNotifierEmail(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	org := os.Getenv("APPSIGNAL_ORGANIZATION")
	const addr = "appsignal_notifier.test"
	var first string
	cfg := func(extra string) string {
		return appConfig(name) + fmt.Sprintf(`
resource "appsignal_notifier" "test" {
  organization_slug = %q
  name              = %q
  type              = "email"
  app_ids           = [appsignal_app.test.id]
  %s
}
`, org, name, extra)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6Factories,
		CheckDestroy:             notifierGone(org, &first),
		Steps: []resource.TestStep{
			{
				Config: cfg("reminder_interval = 30"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "reminder_interval", "30"),
					resource.TestCheckResourceAttrSet(addr, "recipients.#"),
					saveID(addr, &first),
				),
			},
			{
				Config: cfg("reminder_interval = 60"),
				Check: resource.ComposeAggregateTestCheckFunc(
					idIs(addr, &first, true), resource.TestCheckResourceAttr(addr, "reminder_interval", "60"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true, ImportStateIdFunc: notifierImportID(org, &first)},
			{
				Config: cfg(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					idIs(addr, &first, true), resource.TestCheckNoResourceAttr(addr, "reminder_interval"),
				),
			},
		},
	})
}

func TestAccNotifierOpsgenieAndPagerduty(t *testing.T) {
	name := acctest.RandomWithPrefix("tf-acc")
	org := os.Getenv("APPSIGNAL_ORGANIZATION")
	var og, pd string
	cfg := func(ogExtra, pdExtra string) string {
		return appConfig(name) + fmt.Sprintf(`
resource "appsignal_notifier" "og" {
  organization_slug = %[1]q
  name              = "%[2]s-og"
  type              = "opsgenie"
  api_key           = "00000000-0000-0000-0000-000000000000"
  %[3]s
}

resource "appsignal_notifier" "pd" {
  organization_slug = %[1]q
  name              = "%[2]s-pd"
  type              = "pagerduty"
  routing_key       = "00000000000000000000000000000000"
  %[4]s
}
`, org, name, ogExtra, pdExtra)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6Factories,
		CheckDestroy: func(s *terraform.State) error {
			if err := notifierGone(org, &og)(s); err != nil {
				return err
			}
			return notifierGone(org, &pd)(s)
		},
		Steps: []resource.TestStep{
			{
				// Left out, the AppSignal defaults apply and the plan stays empty.
				Config: cfg("", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("appsignal_notifier.og", "endpoint"),
					resource.TestCheckNoResourceAttr("appsignal_notifier.og", "priority"),
					resource.TestCheckNoResourceAttr("appsignal_notifier.pd", "severity"),
					saveID("appsignal_notifier.og", &og), saveID("appsignal_notifier.pd", &pd),
				),
			},
			{
				Config: cfg(`endpoint = "https://api.eu.opsgenie.com"`+"\n  priority = \"P1\"", `severity = "critical"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appsignal_notifier.og", "endpoint", "https://api.eu.opsgenie.com"),
					resource.TestCheckResourceAttr("appsignal_notifier.og", "priority", "P1"),
					resource.TestCheckResourceAttr("appsignal_notifier.pd", "severity", "critical"),
					idIs("appsignal_notifier.og", &og, true), idIs("appsignal_notifier.pd", &pd, true),
				),
			},
			{
				ResourceName: "appsignal_notifier.og", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: notifierImportID(org, &og), ImportStateVerifyIgnore: []string{"api_key"},
			},
			{
				ResourceName: "appsignal_notifier.pd", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: notifierImportID(org, &pd), ImportStateVerifyIgnore: []string{"routing_key"},
			},
			{
				// Removing the settings resets them to the AppSignal defaults.
				Config: cfg("", ""),
				Check: func(*terraform.State) error {
					o, err := testClient().GetNotifier(context.Background(), org, og)
					if err != nil {
						return err
					}
					p, err := testClient().GetNotifier(context.Background(), org, pd)
					if err != nil {
						return err
					}
					if *o.Config.Endpoint != opsgenieDefaultEndpoint || *o.Config.Priority != opsgenieDefaultPriority ||
						*p.Config.Severity != pagerdutyDefaultSeverity {
						return fmt.Errorf("defaults not restored: %+v %+v", o.Config, p.Config)
					}
					return nil
				},
			},
			{
				Config:      cfg("", `subscriptions = ["new_marker"]`),
				ExpectError: regexp.MustCompile(`Events this type can't send`),
			},
		},
	})
}

func TestAccNotifierSlackCannotBeCreated(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6Factories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
resource "appsignal_notifier" "test" {
  organization_slug = %q
  name              = "tf-acc-slack"
  type              = "slack"
}
`, os.Getenv("APPSIGNAL_ORGANIZATION")),
			ExpectError: regexp.MustCompile(`Make it in the AppSignal\s+UI, then import it`),
		}},
	})
}

// TestAccNotifierSlackImport imports an existing Slack notifier without taking it over:
// the import is not kept, so the test never changes or deletes it. Set
// APPSIGNAL_SLACK_NOTIFIER_ID to its id.
func TestAccNotifierSlackImport(t *testing.T) {
	id := os.Getenv("APPSIGNAL_SLACK_NOTIFIER_ID")
	if id == "" {
		t.Skip("APPSIGNAL_SLACK_NOTIFIER_ID is not set")
	}
	org := os.Getenv("APPSIGNAL_ORGANIZATION")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: protoV6Factories,
		Steps: []resource.TestStep{{
			// An import step's own config gets no provider source added, so it names it.
			Config: fmt.Sprintf(`
terraform {
  required_providers {
    appsignal = { source = "sevenlabnl/appsignal" }
  }
}

resource "appsignal_notifier" "test" {
  organization_slug = %q
  name              = "unused"
  type              = "slack"
}
`, org),
			ResourceName: "appsignal_notifier.test", ImportState: true, ImportStateId: org + "/" + id,
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				a := states[0].Attributes
				if a["type"] != "slack" || a["channel"] == "" || a["channel_id"] == "" {
					return fmt.Errorf("unexpected import: type=%q channel=%q channel_id=%q", a["type"], a["channel"], a["channel_id"])
				}
				return nil
			},
		}},
	})
}
