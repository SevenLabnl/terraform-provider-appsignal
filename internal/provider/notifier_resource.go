package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/SevenLabnl/terraform-provider-appsignal/internal/client"
)

var (
	_ resource.Resource                   = &notifierResource{}
	_ resource.ResourceWithConfigure      = &notifierResource{}
	_ resource.ResourceWithImportState    = &notifierResource{}
	_ resource.ResourceWithValidateConfig = &notifierResource{}
)

// notifierTypes maps the provider's type names to NotifierTypeEnum.
var notifierTypes = map[string]string{
	"slack": client.NotifierSlack, "email": client.NotifierEmail, "webhook": client.NotifierWebhook,
	"discord": client.NotifierDiscord, "google_chat": client.NotifierHangout, "microsoft_teams": client.NotifierTeams,
	"opsgenie": client.NotifierOpsgenie, "pagerduty": client.NotifierPagerduty,
	"slack_legacy": "SLACK", "pagerduty_legacy": "PAGERDUTY", "microsoft_teams_legacy": "TEAM",
}

var notifierSubscriptions = []string{"new_marker", "new_exception", "new_performance_incident"}

// notifierSettingTypes lists, per type-specific attribute, the types that take it.
var notifierSettingTypes = map[string][]string{
	"webhook_url":       {"webhook", "discord", "google_chat", "microsoft_teams"},
	"headers":           {"webhook"},
	"api_key":           {"opsgenie"},
	"endpoint":          {"opsgenie"},
	"priority":          {"opsgenie"},
	"routing_key":       {"pagerduty"},
	"severity":          {"pagerduty"},
	"reminder_interval": {"email"},
}

const (
	opsgenieDefaultEndpoint  = "https://api.opsgenie.com"
	opsgenieDefaultPriority  = "P3"
	pagerdutyDefaultSeverity = "error"
)

func notifierTypeName(enum string) string {
	for name, e := range notifierTypes {
		if e == enum {
			return name
		}
	}
	return strings.ToLower(enum)
}

func NewNotifierResource() resource.Resource { return &notifierResource{} }

type notifierResource struct{ client *client.Client }

type notifierResourceModel struct {
	ID                    types.String `tfsdk:"id"`
	OrganizationSlug      types.String `tfsdk:"organization_slug"`
	Name                  types.String `tfsdk:"name"`
	Type                  types.String `tfsdk:"type"`
	AppIDs                types.Set    `tfsdk:"app_ids"`
	Subscriptions         types.Set    `tfsdk:"subscriptions"`
	ExceptionNamespaces   types.Set    `tfsdk:"exception_namespaces"`
	PerformanceNamespaces types.Set    `tfsdk:"performance_namespaces"`
	EnableForNewApps      types.Bool   `tfsdk:"enable_for_new_apps"`
	Deprecated            types.Bool   `tfsdk:"deprecated"`
	WebhookURL            types.String `tfsdk:"webhook_url"`
	Headers               types.Map    `tfsdk:"headers"`
	APIKey                types.String `tfsdk:"api_key"`
	Endpoint              types.String `tfsdk:"endpoint"`
	Priority              types.String `tfsdk:"priority"`
	RoutingKey            types.String `tfsdk:"routing_key"`
	Severity              types.String `tfsdk:"severity"`
	ReminderInterval      types.Int64  `tfsdk:"reminder_interval"`
	Recipients            types.List   `tfsdk:"recipients"`
	VerificationToken     types.String `tfsdk:"verification_token"`
	Channel               types.String `tfsdk:"channel"`
	ChannelID             types.String `tfsdk:"channel_id"`
	ConfigurationURL      types.String `tfsdk:"configuration_url"`
}

func (r *notifierResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_notifier"
}

func (r *notifierResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	emptySet := setdefault.StaticValue(types.SetValueMust(types.StringType, nil))
	typeNames := make([]string, 0, len(notifierTypes))
	for name := range notifierTypes {
		typeNames = append(typeNames, name)
	}
	sort.Strings(typeNames)
	only := func(attr string) string {
		return " Only for type " + strings.Join(notifierSettingTypes[attr], ", ") + "."
	}
	resp.Schema = schema.Schema{
		Description: "A notifier of an AppSignal organization: where alerts, error and performance incidents and " +
			"deploys are sent. Notifiers belong to the organization and are attached to apps. Reading and changing " +
			"them needs the token of an organization owner.\n\n" +
			"A Slack notifier is made from Slack's OAuth flow, so make it in the AppSignal UI and import it; " +
			"its channel can't be changed through the API. Secrets (`webhook_url`, `headers`, `api_key`, " +
			"`routing_key`) are never returned by AppSignal: they are left out after an import, and a change made " +
			"outside Terraform is not detected.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"organization_slug": schema.StringAttribute{
				Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
			"type": schema.StringAttribute{
				Description: "One of `" + strings.Join(typeNames, "`, `") + "`. The `_legacy` types are deprecated by " +
					"AppSignal: they can be imported but not created or changed. Changing the type replaces the notifier.",
				Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{stringvalidator.OneOf(typeNames...)},
			},
			"app_ids": schema.SetAttribute{
				Description: "Apps the notifier sends notifications for.",
				ElementType: types.StringType, Optional: true, Computed: true, Default: emptySet,
			},
			"subscriptions": schema.SetAttribute{
				Description: "Events besides alerts the notifier is sent: `" + strings.Join(notifierSubscriptions, "`, `") +
					"`. Alerts are always sent. Some types can't send every event, such as deploys to PagerDuty.",
				ElementType: types.StringType, Optional: true, Computed: true, Default: emptySet,
				Validators: []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf(notifierSubscriptions...))},
			},
			"exception_namespaces": schema.SetAttribute{
				Description: "Namespaces of the error incidents the notifier is sent. Empty for all namespaces.",
				ElementType: types.StringType, Optional: true, Computed: true, Default: emptySet,
			},
			"performance_namespaces": schema.SetAttribute{
				Description: "Namespaces of the performance incidents the notifier is sent. Empty for all namespaces.",
				ElementType: types.StringType, Optional: true, Computed: true, Default: emptySet,
			},
			"enable_for_new_apps": schema.BoolAttribute{
				Description: "Attach new apps of the organization to the notifier.",
				Optional:    true, Computed: true, Default: booldefault.StaticBool(false),
			},
			"deprecated": schema.BoolAttribute{
				Description: "Is true when AppSignal deprecated the notifier's type.", Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"webhook_url": schema.StringAttribute{
				Description: "URL the notifications are posted to. Required to create the notifier. A Discord URL ends in `/slack`." + only("webhook_url"),
				Optional:    true, Sensitive: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"headers": schema.MapAttribute{
				Description: "Extra request headers." + only("headers"),
				ElementType: types.StringType, Optional: true, Sensitive: true,
			},
			"api_key": schema.StringAttribute{
				Description: "Opsgenie API key. Required to create the notifier." + only("api_key"),
				Optional:    true, Sensitive: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"endpoint": schema.StringAttribute{
				Description: "Opsgenie API endpoint. AppSignal uses `" + opsgenieDefaultEndpoint + "` when it is not set." + only("endpoint"),
				Optional:    true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"priority": schema.StringAttribute{
				Description: "Priority of the alerts in Opsgenie, `P1` to `P5`. AppSignal uses `" + opsgenieDefaultPriority + "` when it is not set." + only("priority"),
				Optional:    true, Validators: []validator.String{stringvalidator.OneOf("P1", "P2", "P3", "P4", "P5")},
			},
			"routing_key": schema.StringAttribute{
				Description: "Integration key of the PagerDuty service. Required to create the notifier." + only("routing_key"),
				Optional:    true, Sensitive: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"severity": schema.StringAttribute{
				Description: "PagerDuty event severity: `critical`, `error`, `warning` or `info`. AppSignal uses `" + pagerdutyDefaultSeverity + "` when it is not set." + only("severity"),
				Optional:    true, Validators: []validator.String{stringvalidator.OneOf("critical", "error", "warning", "info")},
			},
			"reminder_interval": schema.Int64Attribute{
				Description: "Minutes between reminders of an open alert: 15, 30 or 60. No reminders when not set." + only("reminder_interval"),
				Optional:    true, Validators: []validator.Int64{int64validator.OneOf(15, 30, 60)},
			},
			"recipients": schema.ListAttribute{
				Description: "Addresses an email notifier sends to.", ElementType: types.StringType, Computed: true,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"verification_token": schema.StringAttribute{
				Description: "Token a webhook notifier sends along, to verify the requests come from AppSignal.",
				Computed:    true, Sensitive: true, PlanModifiers: keep,
			},
			"channel":           schema.StringAttribute{Description: "Slack channel name.", Computed: true, PlanModifiers: keep},
			"channel_id":        schema.StringAttribute{Description: "Slack channel ID.", Computed: true, PlanModifiers: keep},
			"configuration_url": schema.StringAttribute{Description: "Slack page to configure the integration.", Computed: true, PlanModifiers: keep},
		},
	}
}

func (r *notifierResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (m *notifierResourceModel) settingIsSet(name string) bool {
	var v attr.Value
	switch name {
	case "webhook_url":
		v = m.WebhookURL
	case "headers":
		v = m.Headers
	case "api_key":
		v = m.APIKey
	case "endpoint":
		v = m.Endpoint
	case "priority":
		v = m.Priority
	case "routing_key":
		v = m.RoutingKey
	case "severity":
		v = m.Severity
	case "reminder_interval":
		v = m.ReminderInterval
	}
	return !v.IsNull()
}

func (r *notifierResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m notifierResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Type.IsUnknown() || m.Type.IsNull() {
		return
	}
	typ := m.Type.ValueString()
	attrs := make([]string, 0, len(notifierSettingTypes))
	for a := range notifierSettingTypes {
		attrs = append(attrs, a)
	}
	sort.Strings(attrs)
	for _, a := range attrs {
		if !m.settingIsSet(a) {
			continue
		}
		ok := false
		for _, t := range notifierSettingTypes[a] {
			ok = ok || t == typ
		}
		if !ok {
			resp.Diagnostics.AddAttributeError(path.Root(a), "Setting not used by this type",
				fmt.Sprintf("%s only applies to type %s, not to %s.", a, strings.Join(notifierSettingTypes[a], ", "), typ))
		}
	}
}

func (r *notifierResource) settings(ctx context.Context, m *notifierResourceModel, diags *diag.Diagnostics) client.NotifierSettings {
	s := client.NotifierSettings{
		Name: m.Name.ValueString(), Type: notifierTypes[m.Type.ValueString()],
		AppIDs:                stringSet(ctx, m.AppIDs, diags),
		Subscriptions:         upper(stringSet(ctx, m.Subscriptions, diags)),
		ExceptionNamespaces:   stringSet(ctx, m.ExceptionNamespaces, diags),
		PerformanceNamespaces: stringSet(ctx, m.PerformanceNamespaces, diags),
		EnableForNewApps:      m.EnableForNewApps.ValueBool(),
	}
	return s
}

func upper(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.ToUpper(v)
	}
	return out
}

func lower(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = strings.ToLower(v)
	}
	return out
}

type notifierSetting struct {
	key    string
	pick   func(*notifierResourceModel) attr.Value
	secret bool
}

var notifierSettings = []notifierSetting{
	{"webhookUrl", func(m *notifierResourceModel) attr.Value { return m.WebhookURL }, true},
	{"headers", func(m *notifierResourceModel) attr.Value { return m.Headers }, false},
	{"apiKey", func(m *notifierResourceModel) attr.Value { return m.APIKey }, true},
	{"endpoint", func(m *notifierResourceModel) attr.Value { return m.Endpoint }, false},
	{"priority", func(m *notifierResourceModel) attr.Value { return m.Priority }, false},
	{"routingKey", func(m *notifierResourceModel) attr.Value { return m.RoutingKey }, true},
	{"severity", func(m *notifierResourceModel) attr.Value { return m.Severity }, false},
	{"reminderInterval", func(m *notifierResourceModel) attr.Value { return m.ReminderInterval }, false},
}

// typeConfig returns the type's settings, as the API names them, that differ between
// plan and prior; with no prior (create), every setting that is set. A secret removed
// from the configuration is left out, which keeps it: AppSignal requires one.
func typeConfig(ctx context.Context, plan, prior *notifierResourceModel, diags *diag.Diagnostics) map[string]any {
	cfg := map[string]any{}
	for _, st := range notifierSettings {
		v := st.pick(plan)
		if prior == nil && v.IsNull() || prior != nil && (v.Equal(st.pick(prior)) || st.secret && v.IsNull()) {
			continue
		}
		if v.IsNull() {
			cfg[st.key] = nil
			continue
		}
		switch v := v.(type) {
		case types.String:
			cfg[st.key] = v.ValueString()
		case types.Int64:
			cfg[st.key] = v.ValueInt64()
		case types.Map:
			h := map[string]string{}
			diags.Append(v.ElementsAs(ctx, &h, false)...)
			b, _ := json.Marshal(h)
			cfg[st.key] = string(b)
		}
	}
	return cfg
}

// withDefault keeps an attribute null while AppSignal reports its default for it, so
// leaving it out of the configuration does not show a change.
func withDefault(prior types.String, got *string, def string) types.String {
	if got == nil || *got == "" || *got == def && prior.IsNull() {
		return types.StringNull()
	}
	return types.StringValue(*got)
}

func (m *notifierResourceModel) fill(n *client.OrganizationNotifier, diags *diag.Diagnostics) {
	m.ID = types.StringValue(n.ID)
	m.Name = types.StringValue(n.Name)
	m.Type = types.StringValue(notifierTypeName(n.Type))
	m.Deprecated = types.BoolValue(n.Deprecated)
	m.EnableForNewApps = types.BoolValue(n.EnableForNewApps)
	apps := make([]string, 0, len(n.Apps))
	for _, a := range n.Apps {
		apps = append(apps, a.ID)
	}
	m.AppIDs = stringValueSet(apps, diags)
	m.Subscriptions = stringValueSet(lower(n.Subscriptions), diags)
	m.ExceptionNamespaces = stringValueSet(n.ExceptionNamespaces, diags)
	m.PerformanceNamespaces = stringValueSet(n.PerformanceNamespaces, diags)

	c := n.Config
	if c == nil {
		c = &client.NotifierConfig{}
	}
	m.Endpoint = withDefault(m.Endpoint, c.Endpoint, opsgenieDefaultEndpoint)
	m.Priority = withDefault(m.Priority, c.Priority, opsgenieDefaultPriority)
	m.Severity = withDefault(m.Severity, c.Severity, pagerdutyDefaultSeverity)
	m.ReminderInterval = types.Int64PointerValue(c.ReminderInterval)
	m.VerificationToken = optionalString(c.VerificationToken)
	m.Channel = optionalString(c.Channel)
	m.ChannelID = optionalString(c.ChannelID)
	m.ConfigurationURL = optionalString(c.ConfigurationURL)
	if c.Recipients == nil {
		m.Recipients = types.ListNull(types.StringType)
	} else {
		elems := make([]attr.Value, 0, len(c.Recipients))
		for _, r := range c.Recipients {
			elems = append(elems, types.StringValue(r))
		}
		l, d := types.ListValue(types.StringType, elems)
		diags.Append(d...)
		m.Recipients = l
	}
}

// checkDropped reports what AppSignal silently ignored: unknown app ids and events the
// type can't send.
func checkDropped(s client.NotifierSettings, got *client.OrganizationNotifier, diags *diag.Diagnostics) {
	apps := make([]string, 0, len(got.Apps))
	for _, a := range got.Apps {
		apps = append(apps, a.ID)
	}
	if ignored := ignoredMonitors(s.AppIDs, apps); len(ignored) > 0 {
		diags.AddAttributeError(path.Root("app_ids"), "Unknown apps",
			"AppSignal left out "+strings.Join(ignored, ", ")+": no active app with that id in this organization.")
	}
	if ignored := ignoredMonitors(s.Subscriptions, got.Subscriptions); len(ignored) > 0 {
		diags.AddAttributeError(path.Root("subscriptions"), "Events this type can't send",
			"AppSignal left out "+strings.ToLower(strings.Join(ignored, ", "))+" for this notifier type.")
	}
}

func (r *notifierResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan notifierResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	typ := plan.Type.ValueString()
	if typ == "slack" || strings.HasSuffix(typ, "_legacy") {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Notifier type can't be created",
			fmt.Sprintf("A %s notifier can't be created with Terraform. Make it in the AppSignal UI, then import it "+
				"with the ID %s/<notifier_id>.", typ, plan.OrganizationSlug.ValueString()))
		return
	}
	required := map[string]types.String{"webhook_url": plan.WebhookURL, "api_key": plan.APIKey, "routing_key": plan.RoutingKey}
	for a, v := range required {
		for _, t := range notifierSettingTypes[a] {
			if t == typ && v.IsNull() {
				resp.Diagnostics.AddAttributeError(path.Root(a), "Missing setting", a+" is required to create a "+typ+" notifier.")
			}
		}
	}
	s := r.settings(ctx, &plan, &resp.Diagnostics)
	s.Config = typeConfig(ctx, &plan, nil, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.CreateNotifier(ctx, plan.OrganizationSlug.ValueString(), s)
	if err != nil {
		resp.Diagnostics.AddError("Creating AppSignal notifier", err.Error())
		return
	}
	// Save the id first, so a failed check below does not leave the notifier untracked.
	plan.fill(got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	checkDropped(s, got, &resp.Diagnostics)
}

func (r *notifierResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state notifierResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.GetNotifier(ctx, state.OrganizationSlug.ValueString(), state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading AppSignal notifier", err.Error())
		return
	}
	state.fill(got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *notifierResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state notifierResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s := r.settings(ctx, &plan, &resp.Diagnostics)
	if plan.Type.ValueString() != "slack" {
		if cfg := typeConfig(ctx, &plan, &state, &resp.Diagnostics); len(cfg) > 0 {
			s.Config = cfg
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	got, err := r.client.UpdateNotifier(ctx, plan.OrganizationSlug.ValueString(), state.ID.ValueString(), s)
	if err != nil {
		resp.Diagnostics.AddError("Updating AppSignal notifier", err.Error())
		return
	}
	plan.fill(got, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	checkDropped(s, got, &resp.Diagnostics)
}

func (r *notifierResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state notifierResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteNotifier(ctx, state.OrganizationSlug.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting AppSignal notifier", err.Error())
	}
}

func (r *notifierResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	org, id, ok := splitImportID(req.ID)
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", "Expected <organization_slug>/<notifier_id>, got "+req.ID)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization_slug"), org)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
