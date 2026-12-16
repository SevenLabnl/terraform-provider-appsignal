package client

import (
	"context"
	"errors"
)

// Notifier types as NotifierTypeEnum names them. SLACK, PAGERDUTY and TEAM are the
// deprecated versions of SLACK2, PAGERDUTY2 and TEAM2.
const (
	NotifierSlack     = "SLACK2"
	NotifierEmail     = "EMAIL"
	NotifierWebhook   = "WEBHOOK"
	NotifierDiscord   = "DISCORD"
	NotifierHangout   = "HANGOUT"
	NotifierTeams     = "TEAM2"
	NotifierOpsgenie  = "OPSGENIE2"
	NotifierPagerduty = "PAGERDUTY2"
)

// notifierConfigKey is the member of NotifierConfigInput for each type.
var notifierConfigKey = map[string]string{
	NotifierSlack: "slack2", NotifierEmail: "email", NotifierWebhook: "webhook", NotifierDiscord: "discord",
	NotifierHangout: "hangout", NotifierTeams: "team2", NotifierOpsgenie: "opsgenie2", NotifierPagerduty: "pagerduty2",
}

// OrganizationNotifier is a notifier as the organization's notifier settings show it.
// Secrets, such as tokens, webhook URLs and API keys, are never returned.
type OrganizationNotifier struct {
	ID                    string                `json:"id"`
	Name                  string                `json:"name"`
	Type                  string                `json:"type"`
	Deprecated            bool                  `json:"deprecated"`
	EnableForNewApps      bool                  `json:"enableForNewApps"`
	Subscriptions         []string              `json:"subscriptions"`
	ExceptionNamespaces   []string              `json:"exceptionNamespaces"`
	PerformanceNamespaces []string              `json:"performanceNamespaces"`
	Apps                  []struct{ ID string } `json:"apps"`
	Config                *NotifierConfig       `json:"config"`
}

// NotifierConfig is the readable part of the NotifierConfig union; which fields are set
// depends on Typename.
type NotifierConfig struct {
	Typename          string   `json:"__typename"`
	Channel           *string  `json:"channel"`
	ChannelID         *string  `json:"channelId"`
	ConfigurationURL  *string  `json:"configurationUrl"`
	Recipients        []string `json:"recipients"`
	ReminderInterval  *int64   `json:"reminderInterval"`
	Endpoint          *string  `json:"endpoint"`
	Priority          *string  `json:"priority"`
	Severity          *string  `json:"severity"`
	VerificationToken *string  `json:"verificationToken"`
}

const notifierFields = `id name type deprecated enableForNewApps subscriptions exceptionNamespaces performanceNamespaces
	apps { id }
	config { __typename
		... on SlackNotifierConfig { channel channelId configurationUrl }
		... on EmailNotifierConfig { recipients reminderInterval }
		... on OpsgenieNotifierConfig { endpoint priority }
		... on PagerdutyNotifierConfig { severity }
		... on WebhookNotifierConfig { verificationToken } }`

// NotifierSettings is what a notifier is created or updated with. Config holds the
// type's settings as the API names them; nil values are sent as null.
type NotifierSettings struct {
	Name                  string
	Type                  string
	AppIDs                []string
	Subscriptions         []string
	ExceptionNamespaces   []string
	PerformanceNamespaces []string
	EnableForNewApps      bool
	Config                map[string]any
}

func emptyIfNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s NotifierSettings) common() map[string]any {
	return map[string]any{
		"name": s.Name, "appIds": emptyIfNil(s.AppIDs), "subscriptions": emptyIfNil(s.Subscriptions),
		"exceptionNamespaces": emptyIfNil(s.ExceptionNamespaces), "performanceNamespaces": emptyIfNil(s.PerformanceNamespaces),
		"enableForNewApps": s.EnableForNewApps,
	}
}

func (s NotifierSettings) configInput() (map[string]any, error) {
	key, ok := notifierConfigKey[s.Type]
	if !ok {
		return nil, errors.New("appsignal: unknown notifier type " + s.Type)
	}
	cfg := s.Config
	if cfg == nil {
		cfg = map[string]any{}
	}
	return map[string]any{key: cfg}, nil
}

func (c *Client) GetNotifier(ctx context.Context, org, id string) (*OrganizationNotifier, error) {
	var out struct {
		Organization *struct{ Notifier *OrganizationNotifier }
	}
	if err := c.Do(ctx, `query($org: String!, $id: String!) { organization(slug: $org) { notifier(id: $id) { `+notifierFields+` } } }`,
		map[string]any{"org": org, "id": id}, &out); err != nil {
		return nil, err
	}
	if out.Organization == nil || out.Organization.Notifier == nil {
		return nil, &Error{Messages: []string{"Object not found."}}
	}
	return out.Organization.Notifier, nil
}

// CreateNotifier needs an owner's token. A Slack notifier needs the data of the Slack
// app's OAuth flow, so in practice it is made in the AppSignal UI and imported.
func (c *Client) CreateNotifier(ctx context.Context, org string, s NotifierSettings) (*OrganizationNotifier, error) {
	in := s.common()
	cfg, err := s.configInput()
	if err != nil {
		return nil, err
	}
	in["config"] = cfg
	var out struct{ CreateNotifier *OrganizationNotifier }
	err = c.Do(ctx, `mutation($org: String!, $n: NotifierInput!) { createNotifier(organizationSlug: $org, notifier: $n) { `+notifierFields+` } }`,
		map[string]any{"org": org, "n": in}, &out)
	if err != nil {
		return nil, err
	}
	if out.CreateNotifier == nil {
		return nil, errors.New("appsignal: createNotifier returned no notifier")
	}
	return out.CreateNotifier, nil
}

// UpdateNotifier sends every common setting, and the type's settings only when Config is
// set. Slack takes none: its settings come from Slack.
func (c *Client) UpdateNotifier(ctx context.Context, org, id string, s NotifierSettings) (*OrganizationNotifier, error) {
	in := s.common()
	if s.Config != nil && s.Type != NotifierSlack {
		cfg, err := s.configInput()
		if err != nil {
			return nil, err
		}
		in["config"] = cfg
	}
	var out struct{ UpdateNotifier *OrganizationNotifier }
	err := c.Do(ctx, `mutation($org: String!, $id: String!, $n: UpdateNotifierInput!) { updateNotifier(organizationSlug: $org, id: $id, notifier: $n) { `+notifierFields+` } }`,
		map[string]any{"org": org, "id": id, "n": in}, &out)
	if err != nil {
		return nil, err
	}
	if out.UpdateNotifier == nil {
		return nil, errors.New("appsignal: updateNotifier returned no notifier")
	}
	return out.UpdateNotifier, nil
}

func (c *Client) DeleteNotifier(ctx context.Context, org, id string) error {
	return c.Do(ctx, `mutation($org: String!, $id: String!) { deleteNotifier(organizationSlug: $org, id: $id) { id } }`,
		map[string]any{"org": org, "id": id}, nil)
}
