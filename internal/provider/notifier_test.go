package provider

import (
	"context"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestNotifierValidation(t *testing.T) {
	cases := map[string]struct {
		set map[string]string
		err string
	}{
		"unknown type":         {map[string]string{"type": `"sms"`}, `value must be one of`},
		"header on discord":    {map[string]string{"type": `"discord"`, "headers": `{ a = "b" }`}, `headers only applies to type webhook, not to discord`},
		"url on email":         {map[string]string{"type": `"email"`, "webhook_url": `"https://x"`}, `webhook_url only applies to type`},
		"api key on pagerduty": {map[string]string{"type": `"pagerduty"`, "api_key": `"k"`}, `api_key only applies to type opsgenie`},
		"settings on slack":    {map[string]string{"type": `"slack"`, "reminder_interval": "15"}, `reminder_interval only applies to type email`},
		"odd reminder":         {map[string]string{"reminder_interval": "20"}, `value must be one of`},
		"unknown subscription": {map[string]string{"subscriptions": `["deploys"]`}, `value must be one of`},
		"bad severity":         {map[string]string{"type": `"pagerduty"`, "severity": `"high"`}, `value must be one of`},
		"priority p6":          {map[string]string{"type": `"opsgenie"`, "priority": `"P6"`}, `value must be one of`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			attrs := map[string]string{"organization_slug": `"o"`, "name": `"n"`, "type": `"email"`}
			for k, v := range c.set {
				attrs[k] = v
			}
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: protoV6Factories,
				Steps: []resource.TestStep{{
					Config: hcl("appsignal_notifier", attrs), PlanOnly: true,
					ExpectError: regexp.MustCompile(regexp.QuoteMeta(c.err)),
				}},
			})
		})
	}
}

func TestTypeConfigSendsOnlyWhatChanged(t *testing.T) {
	ctx := context.Background()
	base := func() notifierResourceModel {
		return notifierResourceModel{
			WebhookURL: types.StringNull(), Headers: types.MapNull(types.StringType), APIKey: types.StringNull(),
			Endpoint: types.StringNull(), Priority: types.StringNull(), RoutingKey: types.StringNull(),
			Severity: types.StringNull(), ReminderInterval: types.Int64Null(),
		}
	}
	var diags diag.Diagnostics

	plan := base()
	plan.WebhookURL = types.StringValue("https://example.com/a")
	plan.Headers = types.MapValueMust(types.StringType, map[string]attr.Value{"X-Key": types.StringValue("v")})
	got := typeConfig(ctx, &plan, nil, &diags)
	if got["webhookUrl"] != "https://example.com/a" || got["headers"] != `{"X-Key":"v"}` || len(got) != 2 {
		t.Fatalf("create sent %v", got)
	}

	// A secret removed from the configuration is kept, not sent as null.
	prior := plan
	plan.WebhookURL = types.StringNull()
	if got := typeConfig(ctx, &plan, &prior, &diags); len(got) != 0 {
		t.Fatalf("removing a secret sent %v", got)
	}

	plan = prior
	plan.Headers = types.MapNull(types.StringType)
	if got := typeConfig(ctx, &plan, &prior, &diags); len(got) != 1 || got["headers"] != nil {
		t.Fatalf("removing headers sent %v, want headers: null", got)
	}

	prior, plan = base(), base()
	prior.Severity = types.StringValue("critical")
	if got := typeConfig(ctx, &plan, &prior, &diags); len(got) != 1 || got["severity"] != nil {
		t.Fatalf("clearing severity sent %#v, want null so AppSignal resets it", got)
	}
	if diags.HasError() {
		t.Fatal(diags)
	}
}

func TestWithDefaultHidesTheDefaultOnlyWhenUnset(t *testing.T) {
	p3 := "P3"
	if v := withDefault(types.StringNull(), &p3, "P3"); !v.IsNull() {
		t.Errorf("unset priority read back as %s", v)
	}
	if v := withDefault(types.StringValue("P3"), &p3, "P3"); v.ValueString() != "P3" {
		t.Errorf("configured P3 read back as %s", v)
	}
	p1 := "P1"
	if v := withDefault(types.StringNull(), &p1, "P3"); v.ValueString() != "P1" {
		t.Errorf("a change outside Terraform was hidden: %s", v)
	}
}
