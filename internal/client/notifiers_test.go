package client

import (
	"context"
	"testing"
)

func TestAMissingNotifierIsNotFound(t *testing.T) {
	c, _ := fake(t, 200, `{"data":{"organization":{"notifier":null}}}`)
	if _, err := c.GetNotifier(context.Background(), "org", "gone"); !IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
}

func TestCreateNotifierSendsTheTypeAsTheConfigMember(t *testing.T) {
	c, seen := fake(t, 200, `{"data":{"createNotifier":{"id":"n1","name":"hook","type":"WEBHOOK"}}}`)
	_, err := c.CreateNotifier(context.Background(), "org", NotifierSettings{
		Name: "hook", Type: NotifierWebhook, Config: map[string]any{"webhookUrl": "https://example.com/hook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	n := (*seen)[0].Variables["n"].(map[string]any)
	cfg := n["config"].(map[string]any)
	if len(cfg) != 1 || cfg["webhook"].(map[string]any)["webhookUrl"] != "https://example.com/hook" {
		t.Fatalf("config = %v", cfg)
	}
	for _, k := range []string{"appIds", "subscriptions", "exceptionNamespaces", "performanceNamespaces"} {
		if l, ok := n[k].([]any); !ok || len(l) != 0 {
			t.Errorf("%s = %#v, want an empty list so AppSignal clears it", k, n[k])
		}
	}
}

func TestUpdatingASlackNotifierSendsNoConfig(t *testing.T) {
	c, seen := fake(t, 200, `{"data":{"updateNotifier":{"id":"n1","name":"Slack","type":"SLACK2"}}}`)
	_, err := c.UpdateNotifier(context.Background(), "org", "n1", NotifierSettings{
		Name: "Slack", Type: NotifierSlack, Config: map[string]any{"webhookUrl": "x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := (*seen)[0].Variables["n"].(map[string]any)["config"]; ok {
		t.Fatal("config was sent for a Slack notifier")
	}
}

func TestUpdateWithoutConfigLeavesItOut(t *testing.T) {
	c, seen := fake(t, 200, `{"data":{"updateNotifier":{"id":"n1","name":"hook","type":"WEBHOOK"}}}`)
	if _, err := c.UpdateNotifier(context.Background(), "org", "n1", NotifierSettings{Name: "hook", Type: NotifierWebhook}); err != nil {
		t.Fatal(err)
	}
	if _, ok := (*seen)[0].Variables["n"].(map[string]any)["config"]; ok {
		t.Fatal("an empty config was sent; it would be read as a change")
	}
}
