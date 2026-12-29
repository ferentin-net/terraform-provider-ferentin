package provider

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/ferentin-net/ferentin-cli-app/pkg/adminapi"
)

// AlertSettingsResource is `ferentin_alert_settings`: which alerts the tenant's
// administrators get, how soon and where (ferentin-platform#3959).
//
// One set per tenant. It always reads, and has no DELETE and no version. So:
//
//   - State holds only what the config sets, per alert and per source. The parts
//     need different scopes, and a service client can never change the shared
//     channels, so a config has to be able to leave them alone.
//   - An update sends only what changed, for the same reason: sending unchanged
//     channels beside a changed delivery would be refused.
//   - Destroy leaves the settings in force, with a warning.
type AlertSettingsResource struct{ tenantResource }

type AlertSettingsResourceModel struct {
	ID                 types.String                      `tfsdk:"id"`
	TenantID           types.String                      `tfsdk:"tenant_id"`
	Channels           *AlertChannelsModel               `tfsdk:"channels"`
	Deliveries         map[string]types.String           `tfsdk:"deliveries"`
	SourceChannels     map[string]AlertSlackChannelModel `tfsdk:"source_channels"`
	TellAdministrators types.Bool                        `tfsdk:"tell_administrators"`
}

type AlertChannelsModel struct {
	Slack          []AlertSlackChannelModel `tfsdk:"slack"`
	EmailAddresses []types.String           `tfsdk:"email_addresses"`
}

type AlertSlackChannelModel struct {
	WorkspaceID types.String `tfsdk:"workspace_id"`
	Channel     types.String `tfsdk:"channel"`
}

// The platform's bounds and shapes (AlertSettingsService), checked at plan.
const (
	alertMaxChannels  = 16
	alertMaxAddresses = 50
)

var (
	alertSlackChannelPattern = regexp.MustCompile(`^#?[\p{L}\p{N}._-]{1,80}$`)
	alertEmailPattern        = regexp.MustCompile(`^[^\s@,;<>"]+@[^\s@,;<>"]+\.[^\s@,;<>"]+$`)
	lowercaseUUIDPattern     = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

func NewAlertSettingsResource() resource.Resource { return &AlertSettingsResource{} }

var (
	_ resource.ResourceWithConfigure        = (*AlertSettingsResource)(nil)
	_ resource.ResourceWithImportState      = (*AlertSettingsResource)(nil)
	_ resource.ResourceWithValidateConfig   = (*AlertSettingsResource)(nil)
	_ resource.ResourceWithConfigValidators = (*AlertSettingsResource)(nil)
)

func (r *AlertSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_alert_settings"
}

func (r *AlertSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	slackChannel := map[string]schema.Attribute{
		"workspace_id": schema.StringAttribute{Required: true,
			MarkdownDescription: "The connected workspace: `data.ferentin_slack_workspace.<name>.id`.",
			Validators: []validator.String{stringvalidator.RegexMatches(lowercaseUUIDPattern,
				"must be the lowercase UUID of a connected workspace: data.ferentin_slack_workspace.<name>.id")}},
		"channel": schema.StringAttribute{Required: true,
			MarkdownDescription: "Channel name or id, such as `#ai-alerts` or `C0123ABCD`. An id survives a rename.",
			Validators: []validator.String{stringvalidator.RegexMatches(alertSlackChannelPattern,
				"must be a Slack channel name or id")}},
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Which alerts the tenant's administrators get, how soon and where: the **Alerts** page " +
			"of the admin console. One per tenant.\n\n" +
			"What an alert watches for is set elsewhere: budget thresholds on `ferentin_usage_policy` " +
			"(`alert_config`), spend alerts on the spend connector in the console.\n\n" +
			"**Only what you set is managed.** Anything left out, down to a single alert in `deliveries`, stays as " +
			"it is in the console and shows no drift. Creating this resource writes what you set over the current " +
			"values.\n\n" +
			"~> **Destroy does not reset anything.** The platform cannot delete these settings, so destroying the " +
			"resource leaves them in force, with a warning.\n\n" +
			"### Who can apply it\n\n" +
			"Alerts is included in the Business plan and above. Without it every change is refused.\n\n" +
			"| Argument | Needs |\n" +
			"| --- | --- |\n" +
			"| `deliveries`, `source_channels` | `policy:rw` for `llm`, `spend:rw` for `spend` |\n" +
			"| `channels`, `tell_administrators` | a tenant administrator |\n\n" +
			"The built-in `ferentin.iac.operator` role holds `policy:rw` but not `spend:rw`. " +
			"A service account (`client_id` and `client_secret`) can never change `channels` or " +
			"`tell_administrators`. Apply those signed in as an administrator, with the provider's `profile`, or " +
			"leave them to the console and manage the rest from CI.\n\n" +
			"## Import\n\n" +
			"Import reads every setting. Remove what you do not want to manage from the configuration.\n\n" +
			"```\n" +
			"terraform import ferentin_alert_settings.this <tenant_id>\n" +
			"```",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "The tenant id.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"tenant_id": tenantIDAttribute(),
			"channels": schema.SingleNestedAttribute{Optional: true,
				MarkdownDescription: "The shared list: where `RIGHT_AWAY` alerts go. It replaces the whole list, so a " +
					"channel or address added in the console is removed. A source that used a removed channel goes back " +
					"to the shared ones. `channels = {}` clears the list. Removing the argument leaves it as it is.",
				Attributes: map[string]schema.Attribute{
					"slack": schema.SetNestedAttribute{Optional: true,
						MarkdownDescription: "Slack channels. Together with `email_addresses`, which count as one, at most 16.",
						NestedObject:        schema.NestedAttributeObject{Attributes: slackChannel}},
					"email_addresses": schema.SetAttribute{Optional: true, ElementType: types.StringType,
						MarkdownDescription: "Email addresses, at most 50.",
						Validators: []validator.Set{
							setvalidator.SizeAtMost(alertMaxAddresses),
							setvalidator.ValueStringsAre(stringvalidator.LengthAtMost(254),
								stringvalidator.RegexMatches(alertEmailPattern, "must be an email address")),
						}},
				}},
			"deliveries": schema.MapAttribute{Optional: true, ElementType: types.StringType,
				MarkdownDescription: "How soon each alert is sent, by alert key. `RIGHT_AWAY` (the default for an alert " +
					"nobody has set) sends it to the Inbox and the channels, `INBOX` to the Inbox only, and `OFF` " +
					"nowhere. `DAILY` is reserved for the daily summary, and the platform refuses it until there is one.\n\n" +
					"Alert keys today: `llm.usage_limit`, `spend.spike`, `spend.shadow_ai`, `spend.new_model` and " +
					"`spend.drift`. The platform checks them, so a new one works without a provider update. Removing " +
					"a key leaves that alert as it is.",
				Validators: []validator.Map{mapvalidator.ValueStringsAre(
					stringvalidator.OneOf("RIGHT_AWAY", "DAILY", "INBOX", "OFF"))}},
			"source_channels": schema.MapNestedAttribute{Optional: true,
				MarkdownDescription: "The one Slack channel a source's alerts go to in place of the shared Slack " +
					"channels, by source: `llm` or `spend`. It must be on the shared list. The shared email addresses " +
					"still get the alerts. Removing a source sends its alerts back to the shared channels.",
				NestedObject: schema.NestedAttributeObject{Attributes: slackChannel}},
			"tell_administrators": schema.BoolAttribute{Optional: true,
				MarkdownDescription: "Whether `RIGHT_AWAY` alerts are also sent to every tenant administrator " +
					"directly. With `false` they go to the channels alone, and with no channel they wait in the Inbox."},
		},
	}
}

func (r *AlertSettingsResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{resourcevalidator.AtLeastOneOf(
		path.MatchRoot("channels"), path.MatchRoot("deliveries"),
		path.MatchRoot("source_channels"), path.MatchRoot("tell_administrators"))}
}

// ValidateConfig refuses at plan the lists the platform would refuse, and the
// ones it would store differently from how they were written.
func (r *AlertSettingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var channels types.Object
	var sources types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("channels"), &channels)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("source_channels"), &sources)...)
	if channels.IsNull() || channels.IsUnknown() {
		return
	}
	slack, _ := channels.Attributes()["slack"].(basetypes.SetValue)
	emails, _ := channels.Attributes()["email_addresses"].(basetypes.SetValue)

	entries := len(slack.Elements())
	if len(emails.Elements()) > 0 {
		entries++ // sent as one entry
	}
	if entries > alertMaxChannels {
		resp.Diagnostics.AddAttributeError(path.Root("channels"), "Too many channels",
			fmt.Sprintf("The shared list holds %d entries, and all email addresses together count as one. This has %d.",
				alertMaxChannels, entries))
	}
	seen := map[string]string{}
	for _, e := range emails.Elements() {
		address, ok := e.(basetypes.StringValue)
		if !ok || address.IsNull() || address.IsUnknown() {
			continue
		}
		key := strings.ToLower(address.ValueString())
		if first, dup := seen[key]; dup {
			resp.Diagnostics.AddAttributeError(path.Root("channels").AtName("email_addresses"), "Duplicate email address",
				fmt.Sprintf("%q and %q differ only in case, and the platform keeps one. Remove one.",
					first, address.ValueString()))
		}
		seen[key] = address.ValueString()
	}

	if slack.IsUnknown() || sources.IsUnknown() {
		return
	}
	shared := map[string]bool{}
	for _, e := range slack.Elements() {
		key, known := slackChannelKey(e)
		if !known {
			return
		}
		shared[key] = true
	}
	for source, e := range sources.Elements() {
		if key, known := slackChannelKey(e); known && !shared[key] {
			resp.Diagnostics.AddAttributeError(path.Root("source_channels").AtMapKey(source), "Not on the shared list",
				"A source can only use a Slack channel that is also in `channels.slack`, with the same "+
					"`workspace_id` and the channel written the same way.")
		}
	}
}

// slackChannelKey identifies a configured Slack channel, or reports that part
// of it is not known yet.
func slackChannelKey(v any) (key string, known bool) {
	obj, ok := v.(basetypes.ObjectValue)
	if !ok || obj.IsUnknown() || obj.IsNull() {
		return "", false
	}
	workspace, _ := obj.Attributes()["workspace_id"].(basetypes.StringValue)
	channel, _ := obj.Attributes()["channel"].(basetypes.StringValue)
	if workspace.IsUnknown() || channel.IsUnknown() {
		return "", false
	}
	return workspace.ValueString() + " " + channel.ValueString(), true
}

func (r *AlertSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AlertSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state, ok := r.apply(ctx, plan, AlertSettingsResourceModel{}, &resp.Diagnostics); ok {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

func (r *AlertSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AlertSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tenantID := r.resolveTenant(state.TenantID)
	got, err := r.sdk.AlertSettings().Get(ctx, tenantID)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to read alert settings", err)
		return
	}
	if got.Entitled != nil && !*got.Entitled {
		resp.Diagnostics.AddWarning("Alerts is not in the tenant's plan",
			"The platform keeps these alert settings but does not use them, and refuses to change them. "+
				"Alerts is included in the Business plan and above.")
	}
	refreshed := alertSettingsToModel(tenantID, got, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *AlertSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior AlertSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state, ok := r.apply(ctx, plan, prior, &resp.Diagnostics); ok {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

// Delete calls nothing: there is no reset, and silently sending every alert
// everywhere again is not what removing a block asks for.
func (r *AlertSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Alert settings removed from state, but STILL IN FORCE",
		"The platform cannot delete these settings, so Terraform has stopped managing them and left them as they "+
			"are. Change them on the Alerts page of the admin console.")
}

// ImportState reads every setting here, because Read keeps only what the state
// already holds.
func (r *AlertSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, err := uuid.Parse(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected the tenant id (a UUID), got %q.", req.ID))
		return
	}
	got, err := r.sdk.AlertSettings().Get(ctx, req.ID)
	if err != nil {
		addSDKError(&resp.Diagnostics, "Failed to read alert settings", err)
		return
	}
	state := alertSettingsToModel(req.ID, got, everyAlertSetting(got))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// apply sends what differs between prior and plan, and returns the new state.
func (r *AlertSettingsResource) apply(ctx context.Context, plan, prior AlertSettingsResourceModel, diags *diag.Diagnostics) (AlertSettingsResourceModel, bool) {
	tenantID := r.resolveTenant(plan.TenantID)
	change := alertSettingsChange(plan, prior)
	var got *adminapi.AlertSettings
	var err error
	if reflect.DeepEqual(change, adminapi.AlertSettingsUpdate{}) {
		got, err = r.sdk.AlertSettings().Get(ctx, tenantID) // only stopped managing something
	} else {
		got, err = r.sdk.AlertSettings().Update(ctx, tenantID, change)
	}
	if err != nil {
		r.addWriteError(ctx, diags, tenantID, change, err)
		return AlertSettingsResourceModel{}, false
	}
	return alertSettingsToModel(tenantID, got, plan), true
}

// alertSettingsChange is what to send to get from prior to plan. Something the
// plan no longer sets is left alone, but for a source's own channel: that has a
// natural "none", the shared channels.
func alertSettingsChange(plan, prior AlertSettingsResourceModel) adminapi.AlertSettingsUpdate {
	var out adminapi.AlertSettingsUpdate
	if plan.Channels != nil {
		list := plan.Channels.toSDK()
		if prior.Channels == nil || !reflect.DeepEqual(list, prior.Channels.toSDK()) {
			out.Channels = &list
		}
	}
	for key, delivery := range plan.Deliveries {
		if was, ok := prior.Deliveries[key]; ok && was.Equal(delivery) {
			continue
		}
		if out.Deliveries == nil {
			out.Deliveries = map[string]string{}
		}
		out.Deliveries[key] = delivery.ValueString()
	}
	sources := map[string]*adminapi.NotificationChannel{}
	for source, channel := range plan.SourceChannels {
		if was, ok := prior.SourceChannels[source]; !ok || was != channel {
			c := channel.toSDK()
			sources[source] = &c
		}
	}
	for source := range prior.SourceChannels {
		if _, ok := plan.SourceChannels[source]; !ok {
			sources[source] = nil
		}
	}
	if len(sources) > 0 {
		out.SourceChannels = sources
	}
	if !plan.TellAdministrators.IsNull() && !plan.TellAdministrators.Equal(prior.TellAdministrators) {
		out.TellAdministrators = boolPtrFromTF(plan.TellAdministrators)
	}
	return out
}

// toSDK lists Slack channels and then every address as one entry, in a fixed
// order, so two equal sets compare equal. Never nil: an empty list clears.
func (c *AlertChannelsModel) toSDK() []adminapi.NotificationChannel {
	out := make([]adminapi.NotificationChannel, 0, len(c.Slack)+1)
	for _, s := range c.Slack {
		out = append(out, s.toSDK())
	}
	sort.Slice(out, func(i, j int) bool {
		if *out[i].Channel != *out[j].Channel {
			return *out[i].Channel < *out[j].Channel
		}
		return *out[i].ProviderInstanceId < *out[j].ProviderInstanceId
	})
	if len(c.EmailAddresses) > 0 {
		addresses := make([]string, 0, len(c.EmailAddresses))
		for _, a := range c.EmailAddresses {
			addresses = append(addresses, a.ValueString())
		}
		slices.Sort(addresses)
		out = append(out, adminapi.NotificationChannel{Type: adminapi.NotificationChannelEmail, Addresses: &addresses})
	}
	return out
}

func (s AlertSlackChannelModel) toSDK() adminapi.NotificationChannel {
	workspace, channel := s.WorkspaceID.ValueString(), s.Channel.ValueString()
	return adminapi.NotificationChannel{Type: adminapi.NotificationChannelSlack, ProviderInstanceId: &workspace, Channel: &channel}
}

func alertSlackChannelFromSDK(c adminapi.NotificationChannel) AlertSlackChannelModel {
	return AlertSlackChannelModel{WorkspaceID: strPtrToTF(c.ProviderInstanceId), Channel: strPtrToTF(c.Channel)}
}

// alertSettingsToModel reads the parts of got that managed sets, and leaves the
// rest null. A key the platform no longer has drops out, so the plan shows it.
func alertSettingsToModel(tenantID string, got *adminapi.AlertSettings, managed AlertSettingsResourceModel) AlertSettingsResourceModel {
	m := AlertSettingsResourceModel{ID: types.StringValue(tenantID), TenantID: types.StringValue(tenantID)}
	if managed.Channels != nil {
		m.Channels = alertChannelsFromSDK(got.Channels, managed.Channels)
	}
	deliveries, sources := alertSettingsByKey(got)
	if managed.Deliveries != nil {
		m.Deliveries = map[string]types.String{}
		for key := range managed.Deliveries {
			if delivery, ok := deliveries[key]; ok {
				m.Deliveries[key] = types.StringValue(delivery)
			}
		}
	}
	if managed.SourceChannels != nil {
		m.SourceChannels = map[string]AlertSlackChannelModel{}
		for source := range managed.SourceChannels {
			if s, ok := sources[source]; ok && s.SlackChannel != nil {
				m.SourceChannels[source] = alertSlackChannelFromSDK(*s.SlackChannel)
			}
		}
	}
	if !managed.TellAdministrators.IsNull() {
		m.TellAdministrators = types.BoolPointerValue(got.TellAdministrators)
	}
	return m
}

// alertChannelsFromSDK splits the platform's one list. An empty half reads as
// the managed one wrote it, null or empty, which mean the same.
func alertChannelsFromSDK(list *[]adminapi.NotificationChannel, managed *AlertChannelsModel) *AlertChannelsModel {
	out := &AlertChannelsModel{}
	if managed.Slack != nil {
		out.Slack = []AlertSlackChannelModel{}
	}
	if managed.EmailAddresses != nil {
		out.EmailAddresses = []types.String{}
	}
	if list == nil {
		return out
	}
	for _, c := range *list {
		switch {
		case c.Type == adminapi.NotificationChannelSlack:
			out.Slack = append(out.Slack, alertSlackChannelFromSDK(c))
		case c.Type == adminapi.NotificationChannelEmail && c.Addresses != nil:
			for _, a := range *c.Addresses {
				out.EmailAddresses = append(out.EmailAddresses, types.StringValue(a))
			}
		}
	}
	return out
}

func alertSettingsByKey(got *adminapi.AlertSettings) (deliveries map[string]string, sources map[string]adminapi.AlertSettingsSource) {
	deliveries, sources = map[string]string{}, map[string]adminapi.AlertSettingsSource{}
	if got.Sources == nil {
		return deliveries, sources
	}
	for _, s := range *got.Sources {
		if s.Key != nil {
			sources[*s.Key] = s
		}
		if s.Alerts == nil {
			continue
		}
		for _, a := range *s.Alerts {
			if a.Key != nil && a.Delivery != nil {
				deliveries[*a.Key] = string(*a.Delivery)
			}
		}
	}
	return deliveries, sources
}

// everyAlertSetting is a model that manages all the tenant has set, for import.
func everyAlertSetting(got *adminapi.AlertSettings) AlertSettingsResourceModel {
	all := AlertSettingsResourceModel{TellAdministrators: types.BoolValue(true), Deliveries: map[string]types.String{}}
	if got.Channels != nil && len(*got.Channels) > 0 {
		all.Channels = &AlertChannelsModel{}
	}
	deliveries, sources := alertSettingsByKey(got)
	for key := range deliveries {
		all.Deliveries[key] = types.StringNull()
	}
	for source, s := range sources {
		if s.SlackChannel == nil {
			continue
		}
		if all.SourceChannels == nil {
			all.SourceChannels = map[string]AlertSlackChannelModel{}
		}
		all.SourceChannels[source] = AlertSlackChannelModel{}
	}
	return all
}

// addWriteError says which of the reasons for a 403 it was. The settings say
// what the caller may change, and a refused update changed nothing.
func (r *AlertSettingsResource) addWriteError(ctx context.Context, diags *diag.Diagnostics, tenantID string, change adminapi.AlertSettingsUpdate, err error) {
	const op = "Failed to write alert settings"
	if !errors.Is(err, adminapi.ErrForbidden) {
		addSDKError(diags, op, err)
		return
	}
	got, readErr := r.sdk.AlertSettings().Get(ctx, tenantID)
	if readErr != nil {
		addSDKError(diags, op, err)
		return
	}
	const unchanged = "\n\nNothing was changed."
	if got.Entitled != nil && !*got.Entitled {
		diags.AddError("Alerts is not in the tenant's plan",
			"Alerts is included in the Business plan and above."+unchanged)
		return
	}
	explained := false
	if (change.Channels != nil || change.TellAdministrators != nil) && (got.CanManageShared == nil || !*got.CanManageShared) {
		explained = true
		diags.AddError("Only a tenant administrator can change the shared alert settings",
			"`channels` and `tell_administrators` need `alerts:rw`, which a service account (`client_id` and "+
				"`client_secret`) can never hold. Apply them signed in as a tenant administrator, with the provider's "+
				"`profile`, or remove them from this configuration and manage them in the console."+unchanged)
	}
	if locked := alertSourcesNotEditable(change, got); len(locked) > 0 {
		explained = true
		diags.AddError("Not allowed to change these alerts",
			fmt.Sprintf("The credentials cannot change alerts from: %s. That takes `policy:rw` for `llm` and "+
				"`spend:rw` for `spend`.", strings.Join(locked, ", "))+unchanged)
	}
	if !explained {
		addSDKError(diags, op, err)
	}
}

// alertSourcesNotEditable lists the sources change touches that the caller may
// not edit.
func alertSourcesNotEditable(change adminapi.AlertSettingsUpdate, got *adminapi.AlertSettings) []string {
	var locked []string
	if got.Sources == nil {
		return nil
	}
	for _, s := range *got.Sources {
		if s.Key == nil || (s.CanEdit != nil && *s.CanEdit) {
			continue
		}
		_, touched := change.SourceChannels[*s.Key]
		if s.Alerts != nil {
			for _, a := range *s.Alerts {
				if a.Key != nil {
					_, set := change.Deliveries[*a.Key]
					touched = touched || set
				}
			}
		}
		if touched {
			locked = append(locked, "`"+*s.Key+"`")
		}
	}
	return locked
}
