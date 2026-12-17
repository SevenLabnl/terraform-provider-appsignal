resource "appsignal_notifier" "oncall" {
  organization_slug = "example"
  name              = "PagerDuty on-call"
  type              = "pagerduty"
  routing_key       = var.pagerduty_routing_key
  severity          = "critical"
  app_ids           = [appsignal_app.web.id]
  subscriptions     = ["new_exception", "new_performance_incident"]
}

# Made in the AppSignal UI, imported, then managed here.
resource "appsignal_notifier" "slack" {
  organization_slug   = "example"
  name                = "Slack #alerts"
  type                = "slack"
  app_ids             = [appsignal_app.web.id]
  subscriptions       = ["new_marker", "new_exception", "new_performance_incident"]
  enable_for_new_apps = true
}
