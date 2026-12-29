package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/BeerSolutions/terraform-provider-cronice/internal/client"
)

var (
	_ resource.Resource                = (*eventResource)(nil)
	_ resource.ResourceWithConfigure   = (*eventResource)(nil)
	_ resource.ResourceWithImportState = (*eventResource)(nil)
)

// Cronice saves IDs in lowercase and without other characters than letters, digits and underscores. An ID
// in any other form would be saved differently from the configuration.
var idPattern = regexp.MustCompile(`^[a-z0-9_]+$`)

const idDescription = "must contain only lowercase letters, digits and underscores"

type eventResource struct {
	client  *client.Client
	manager string
}

// NewEventResource returns the cronice_event resource.
func NewEventResource() resource.Resource {
	return &eventResource{}
}

type eventModel struct {
	ID            types.String         `tfsdk:"id"`
	Title         types.String         `tfsdk:"title"`
	Enabled       types.Bool           `tfsdk:"enabled"`
	Category      types.String         `tfsdk:"category"`
	Target        types.String         `tfsdk:"target"`
	Plugin        types.String         `tfsdk:"plugin"`
	Params        jsontypes.Normalized `tfsdk:"params"`
	Timing        *timingModel         `tfsdk:"timing"`
	Timezone      types.String         `tfsdk:"timezone"`
	Algo          types.String         `tfsdk:"algo"`
	Multiplex     types.Bool           `tfsdk:"multiplex"`
	Stagger       types.Int64          `tfsdk:"stagger"`
	MaxChildren   types.Int64          `tfsdk:"max_children"`
	Timeout       types.Int64          `tfsdk:"timeout"`
	CatchUp       types.Bool           `tfsdk:"catch_up"`
	Detached      types.Bool           `tfsdk:"detached"`
	Isolated      types.Bool           `tfsdk:"isolated"`
	KeepState     types.Bool           `tfsdk:"keep_state"`
	Queue         types.Bool           `tfsdk:"queue"`
	QueueMax      types.Int64          `tfsdk:"queue_max"`
	Chain         types.String         `tfsdk:"chain"`
	ChainError    types.String         `tfsdk:"chain_error"`
	NotifySuccess types.String         `tfsdk:"notify_success"`
	NotifyFail    types.String         `tfsdk:"notify_fail"`
	WebHook       types.String         `tfsdk:"web_hook"`
	CPULimit      types.Int64          `tfsdk:"cpu_limit"`
	CPUSustain    types.Int64          `tfsdk:"cpu_sustain"`
	MemoryLimit   types.Int64          `tfsdk:"memory_limit"`
	MemorySustain types.Int64          `tfsdk:"memory_sustain"`
	LogMaxSize    types.Int64          `tfsdk:"log_max_size"`
	Retries       types.Int64          `tfsdk:"retries"`
	RetryDelay    types.Int64          `tfsdk:"retry_delay"`
	Notes         types.String         `tfsdk:"notes"`
	Identity      *identityModel       `tfsdk:"identity"`
	Release       *releaseModel        `tfsdk:"release"`
	Managed       types.Bool           `tfsdk:"managed"`
}

type timingModel struct {
	Years    []int64 `tfsdk:"years"`
	Months   []int64 `tfsdk:"months"`
	Days     []int64 `tfsdk:"days"`
	Weekdays []int64 `tfsdk:"weekdays"`
	Hours    []int64 `tfsdk:"hours"`
	Minutes  []int64 `tfsdk:"minutes"`
}

type identityModel struct {
	Provider       types.String `tfsdk:"provider"`
	Audience       types.String `tfsdk:"audience"`
	ServiceAccount types.String `tfsdk:"service_account"`
	TokenLifetime  types.Int64  `tfsdk:"token_lifetime"`
	RoleARN        types.String `tfsdk:"role_arn"`
	ClientID       types.String `tfsdk:"client_id"`
	TenantID       types.String `tfsdk:"tenant_id"`
}

type releaseModel struct {
	Provider types.String `tfsdk:"provider"`
	Repo     types.String `tfsdk:"repo"`
	Asset    types.String `tfsdk:"asset"`
	Slug     types.String `tfsdk:"slug"`
}

func (r *eventResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event"
}

func (r *eventResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	timingField := func(name string, low, high int64) schema.SetAttribute {
		return schema.SetAttribute{
			ElementType: types.Int64Type,
			Optional:    true,
			Description: fmt.Sprintf("%s to run in (%d to %d). Without it, every one.", name, low, high),
			Validators:  []validator.Set{setvalidator.ValueInt64sAre(int64validator.Between(low, high))},
		}
	}
	optionalString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:    true,
			Computed:    true,
			Default:     stringdefault.StaticString(""),
			Description: description + " Defaults to empty.",
		}
	}
	optionalInt := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{
			Optional:    true,
			Computed:    true,
			Default:     int64default.StaticInt64(0),
			Validators:  []validator.Int64{int64validator.AtLeast(0)},
			Description: description + " Defaults to `0`.",
		}
	}
	optionalBool := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{
			Optional:    true,
			Computed:    true,
			Default:     booldefault.StaticBool(false),
			Description: description + " Defaults to `false`.",
		}
	}
	// An empty optional value would be left out by Cronice and read back as missing, so it is refused.
	identityString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:    true,
			Description: description,
			Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
		}
	}

	resp.Schema = schema.Schema{
		Description: "An event of the Cronice schedule: what to run, where and when. " +
			"See the Event Data Format in docs/APIReference.md of Cronice.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "ID of the event: lowercase letters, digits and underscores. Cronice generates one " +
					"when it is left out. The ID is the subject of the event's workload identity tokens " +
					"(`event:<id>`) and the target of chain reactions; changing it creates a new event.",
				Validators: []validator.String{stringvalidator.RegexMatches(idPattern, idDescription)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"title": schema.StringAttribute{
				Required:    true,
				Description: "Display name of the event.",
				Validators:  []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be blank")},
			},
			"enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
				Description: "Whether the scheduler runs the event. Defaults to `true`.",
			},
			"category": schema.StringAttribute{
				Required:    true,
				Description: "ID of the category of the event.",
			},
			"target": schema.StringAttribute{
				Required:    true,
				Description: "ID of a server group, or the hostname of a server, that runs the jobs.",
			},
			"plugin": schema.StringAttribute{
				Required:    true,
				Description: "ID of the Plugin that runs the jobs, such as `shellplug`.",
			},
			"params": schema.StringAttribute{
				CustomType: jsontypes.NormalizedType{},
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString("{}"),
				Description: "Plugin parameters as a JSON object, such as " +
					"`jsonencode({ script = \"#!/bin/sh\\n...\", annotate = 0, json = 0 })`. Types matter: " +
					"a checkbox of the Shell Plugin is the number `0` or `1`. Defaults to `{}`. Not sensitive: " +
					"plans and their logs show it in full, so keep secrets out of it, for example in files or " +
					"environment variables on the servers.",
			},
			"timing": schema.SingleNestedAttribute{
				Optional: true,
				Description: "When the scheduler runs the event, like a crontab line. Without it, the event " +
					"runs only on demand. An empty object runs it every minute.",
				Attributes: map[string]schema.Attribute{
					"years":    schema.SetAttribute{ElementType: types.Int64Type, Optional: true, Description: "Years to run in. Without it, every one."},
					"months":   timingField("Months", 1, 12),
					"days":     timingField("Days of the month", 1, 31),
					"weekdays": timingField("Weekdays, Sunday is 0,", 0, 6),
					"hours":    timingField("Hours", 0, 23),
					"minutes":  timingField("Minutes", 0, 59),
				},
			},
			"timezone": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "IANA time zone of the timing. A new event without it gets the time zone of the server. " +
					"Removing it keeps the current time zone of the event.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"algo": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("random"),
				Description: "How a server of the target group is chosen. Defaults to `random`.",
			},
			"multiplex":    optionalBool("Run the job on every server of the target group at once."),
			"stagger":      optionalInt("Seconds between the jobs of a multiplexed event."),
			"max_children": optionalInt("Maximum number of jobs of the event that run at once, 0 for no limit."),
			"timeout":      optionalInt("Maximum run time of a job in seconds, 0 for none."),
			"catch_up":     optionalBool("Run All Mode: run the jobs that were missed while the scheduler was off."),
			"detached":     optionalBool("Run the jobs detached from the Cronice daemon."),
			"isolated": optionalBool("Run each job as a temporary user that exists only while it runs, so no other job " +
				"can read its token, log, working directory or release, and the job does not see the configuration, storage " +
				"or logs of Cronice. systemd enforces `memory_limit` and `cpu_limit` (or the server's limits): the job is " +
				"killed at its memory limit and slowed down to its CPU limit, and `memory_sustain` and `cpu_sustain` do not " +
				"apply. The output of a job cannot set its chain, chain params or notification addresses: the event " +
				"chains and notifies only as set here. Needs Cronice 1.4.0 or newer on Linux with systemd 254 or newer and nss-systemd, running as root, " +
				"and cannot be combined with `detached`. See docs/Isolation.md of Cronice."),
			"keep_state": optionalBool("Give the jobs of an `isolated` event a private directory that survives runs, for " +
				"example for a cursor or a small state file. They get its path in `CRONICLE_STATE_DIR`. The event then runs " +
				"one job at a time, so `max_children` cannot be more than 1, and each server has a directory of its own. " +
				"Cronice never deletes the directory: it stays when this is turned off or the event is destroyed, and goes by " +
				"the `id`, so set one to get the directory back when the event is created again. Needs Cronice 1.7.0 or " +
				"newer. See docs/Isolation.md of Cronice."),
			"queue":          optionalBool("Queue the jobs that cannot start right away."),
			"queue_max":      optionalInt("Maximum length of the queue, 0 for no limit."),
			"chain":          optionalString("ID of the event to run when a job succeeds."),
			"chain_error":    optionalString("ID of the event to run when a job fails."),
			"notify_success": optionalString("E-mail addresses to notify when a job succeeds, separated by commas."),
			"notify_fail":    optionalString("E-mail addresses to notify when a job fails, separated by commas."),
			"web_hook":       optionalString("URL to call when a job starts and ends."),
			"cpu_limit":      optionalInt("CPU limit in percent of a core, 0 for none."),
			"cpu_sustain":    optionalInt("Seconds over the CPU limit before the job is aborted."),
			"memory_limit":   optionalInt("Memory limit in bytes, 0 for none."),
			"memory_sustain": optionalInt("Seconds over the memory limit before the job is aborted."),
			"log_max_size":   optionalInt("Maximum size of the job log in bytes, 0 for no limit."),
			"retries":        optionalInt("Number of retries of a failed job."),
			"retry_delay":    optionalInt("Seconds between retries."),
			"notes":          optionalString("Notes, included in e-mail notifications."),
			"identity": schema.SingleNestedAttribute{
				Optional: true,
				Description: "Workload identity: each job gets a short-lived OIDC token for cloud access. " +
					"The jobs must run as a user of their own: set `isolated`, or use a Plugin that runs jobs as such a user. " +
					"See docs/WorkloadIdentity.md of Cronice.",
				Attributes: map[string]schema.Attribute{
					"provider": schema.StringAttribute{
						Required:    true,
						Description: "`gcp`, `aws`, `azure`, or an empty string for a raw token.",
						Validators:  []validator.String{stringvalidator.OneOf("gcp", "aws", "azure", "")},
					},
					"audience":        identityString("Audience of the token. For `gcp`, the full resource name of the Workload Identity Provider."),
					"service_account": identityString("`gcp`: e-mail of a service account to impersonate."),
					"token_lifetime": schema.Int64Attribute{
						Optional:    true,
						Description: "`gcp`: lifetime of the impersonated access token in seconds (600 to 43200).",
						Validators:  []validator.Int64{int64validator.Between(600, 43200)},
					},
					"role_arn":  identityString("`aws`: ARN of the IAM role to assume."),
					"client_id": identityString("`azure`: client ID of the app registration or managed identity."),
					"tenant_id": identityString("`azure`: Microsoft Entra tenant ID."),
				},
			},
			"release": schema.SingleNestedAttribute{
				Optional: true,
				Description: "Release source: a GitHub repository whose newest release Cronice keeps unpacked " +
					"for the jobs. See docs/Releases.md of Cronice.",
				Attributes: map[string]schema.Attribute{
					"provider": schema.StringAttribute{
						Optional:    true,
						Computed:    true,
						Default:     stringdefault.StaticString("github"),
						Description: "Always `github`, the default.",
						Validators:  []validator.String{stringvalidator.OneOf("github")},
					},
					"repo":  schema.StringAttribute{Required: true, Description: "Repository, as `owner/name`."},
					"asset": schema.StringAttribute{Required: true, Description: "Asset file name pattern, such as `app-{version}.tar.gz`."},
					"slug":  schema.StringAttribute{Required: true, Description: "Name of the release directory."},
				},
			},
			"managed": managedSchema("event"),
		},
	}
}

func (r *eventResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	d := dataFromProvider(req, resp)
	r.client, r.manager = d.client, d.manager
}

func (r *eventResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan eventModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	event, err := plan.toAPI(r.manager)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("params"), "Invalid params", err.Error())
		return
	}
	id, err := r.client.CreateEvent(ctx, event)
	if err != nil {
		resp.Diagnostics.AddError("Creating the event failed", err.Error()+importHint(plan.ID, "cronice_event"))
		return
	}
	// With the ID in the state, a failed read keeps the new event as tainted instead of losing it.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	r.readInto(ctx, id, plan.Managed, &resp.State, &resp.Diagnostics)
}

func (r *eventResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state eventModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	event, err := r.client.GetEvent(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading the event failed", err.Error())
		return
	}
	model, err := eventFromAPI(event, r.manager)
	if err != nil {
		resp.Diagnostics.AddError("Reading the event failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func (r *eventResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan eventModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	event, err := plan.toAPI(r.manager)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("params"), "Invalid params", err.Error())
		return
	}
	if err := r.client.UpdateEvent(ctx, event); err != nil {
		resp.Diagnostics.AddError("Updating the event failed", err.Error())
		return
	}
	r.readInto(ctx, plan.ID.ValueString(), plan.Managed, &resp.State, &resp.Diagnostics)
}

func (r *eventResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state eventModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteEvent(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting the event failed", err.Error())
	}
}

func (r *eventResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// readInto saves the event as Cronice holds it after a change, so that the state never assumes what the
// server did with the request.
func (r *eventResource) readInto(ctx context.Context, id string, managed types.Bool, state *tfsdk.State, diags *diag.Diagnostics) {
	event, err := r.client.GetEvent(ctx, id)
	if err == nil {
		var model eventModel
		if model, err = eventFromAPI(event, r.manager); err == nil {
			diags.Append(state.Set(ctx, &model)...)
			checkManaged(managed, model.Managed, "event", diags)
			return
		}
	}
	diags.AddError("Reading the event after the change failed", err.Error())
}

// toAPI makes the event object of create_event and update_event. It holds every property that the resource
// manages, so that a property removed from the configuration returns to its default.
func (m eventModel) toAPI(manager string) (client.Object, error) {
	params, err := decodeObject(m.Params, "params")
	if err != nil {
		return nil, err
	}
	o := client.Object{
		"title":          m.Title.ValueString(),
		"enabled":        boolInt(m.Enabled),
		"category":       m.Category.ValueString(),
		"target":         m.Target.ValueString(),
		"plugin":         m.Plugin.ValueString(),
		"params":         params,
		"algo":           m.Algo.ValueString(),
		"multiplex":      boolInt(m.Multiplex),
		"catch_up":       boolInt(m.CatchUp),
		"detached":       boolInt(m.Detached),
		"isolated":       boolInt(m.Isolated),
		"keep_state":     boolInt(m.KeepState),
		"queue":          boolInt(m.Queue),
		"chain":          m.Chain.ValueString(),
		"chain_error":    m.ChainError.ValueString(),
		"notify_success": m.NotifySuccess.ValueString(),
		"notify_fail":    m.NotifyFail.ValueString(),
		"web_hook":       m.WebHook.ValueString(),
		"notes":          m.Notes.ValueString(),
		"managed_by":     managedBy(m.Managed, manager),
		// false and an empty string are how the API removes these.
		"timing":   false,
		"identity": false,
		"release":  "",
	}
	for key, value := range map[string]types.Int64{
		"stagger": m.Stagger, "max_children": m.MaxChildren, "timeout": m.Timeout, "queue_max": m.QueueMax,
		"cpu_limit": m.CPULimit, "cpu_sustain": m.CPUSustain, "memory_limit": m.MemoryLimit,
		"memory_sustain": m.MemorySustain, "log_max_size": m.LogMaxSize, "retries": m.Retries,
		"retry_delay": m.RetryDelay,
	} {
		o[key] = value.ValueInt64()
	}
	if !m.ID.IsNull() && !m.ID.IsUnknown() {
		o["id"] = m.ID.ValueString()
	}
	if !m.Timezone.IsNull() && !m.Timezone.IsUnknown() {
		o["timezone"] = m.Timezone.ValueString()
	}
	if m.Timing != nil {
		timing := client.Object{}
		for key, values := range map[string][]int64{
			"years": m.Timing.Years, "months": m.Timing.Months, "days": m.Timing.Days,
			"weekdays": m.Timing.Weekdays, "hours": m.Timing.Hours, "minutes": m.Timing.Minutes,
		} {
			if values != nil {
				timing[key] = values
			}
		}
		o["timing"] = timing
	}
	if m.Identity != nil {
		identity := client.Object{"provider": m.Identity.Provider.ValueString()}
		for key, value := range map[string]types.String{
			"audience": m.Identity.Audience, "service_account": m.Identity.ServiceAccount,
			"role_arn": m.Identity.RoleARN, "client_id": m.Identity.ClientID, "tenant_id": m.Identity.TenantID,
		} {
			if !value.IsNull() {
				identity[key] = value.ValueString()
			}
		}
		if !m.Identity.TokenLifetime.IsNull() {
			identity["token_lifetime"] = m.Identity.TokenLifetime.ValueInt64()
		}
		o["identity"] = identity
	}
	if m.Release != nil {
		o["release"] = client.Object{
			"provider": m.Release.Provider.ValueString(),
			"repo":     m.Release.Repo.ValueString(),
			"asset":    m.Release.Asset.ValueString(),
			"slug":     m.Release.Slug.ValueString(),
		}
	}
	return o, nil
}

// eventFromAPI reads an event of get_event, with the values that Cronice assumes for missing properties.
func eventFromAPI(o client.Object, manager string) (eventModel, error) {
	var errs []error
	integer := func(key string) types.Int64 {
		i, err := apiInt(o, key)
		errs = append(errs, err)
		return types.Int64Value(i)
	}
	str := func(key string) types.String { return types.StringValue(apiString(o, key, "")) }
	boolean := func(key string) types.Bool { return types.BoolValue(apiBool(o, key)) }

	params, err := jsonObject(o["params"], "params")
	errs = append(errs, err)

	m := eventModel{
		ID:            str("id"),
		Title:         str("title"),
		Enabled:       boolean("enabled"),
		Category:      str("category"),
		Target:        str("target"),
		Plugin:        str("plugin"),
		Params:        params,
		Algo:          types.StringValue(apiString(o, "algo", "random")),
		Multiplex:     boolean("multiplex"),
		Stagger:       integer("stagger"),
		MaxChildren:   integer("max_children"),
		Timeout:       integer("timeout"),
		CatchUp:       boolean("catch_up"),
		Detached:      boolean("detached"),
		Isolated:      boolean("isolated"),
		KeepState:     boolean("keep_state"),
		Queue:         boolean("queue"),
		QueueMax:      integer("queue_max"),
		Chain:         str("chain"),
		ChainError:    str("chain_error"),
		NotifySuccess: str("notify_success"),
		NotifyFail:    str("notify_fail"),
		WebHook:       str("web_hook"),
		CPULimit:      integer("cpu_limit"),
		CPUSustain:    integer("cpu_sustain"),
		MemoryLimit:   integer("memory_limit"),
		MemorySustain: integer("memory_sustain"),
		LogMaxSize:    integer("log_max_size"),
		Retries:       integer("retries"),
		RetryDelay:    integer("retry_delay"),
		Notes:         str("notes"),
		Timezone:      types.StringNull(),
		Managed:       isManaged(o, manager),
	}
	if tz, ok := o["timezone"].(string); ok && tz != "" {
		m.Timezone = types.StringValue(tz)
	}

	// false, an empty string or no property at all mean: on demand, no identity, no release source.
	if timing, ok := o["timing"].(map[string]any); ok {
		m.Timing = &timingModel{}
		for key, field := range map[string]*[]int64{
			"years": &m.Timing.Years, "months": &m.Timing.Months, "days": &m.Timing.Days,
			"weekdays": &m.Timing.Weekdays, "hours": &m.Timing.Hours, "minutes": &m.Timing.Minutes,
		} {
			if value, present := timing[key]; present {
				*field, err = apiInts(value, "timing."+key)
				errs = append(errs, err)
			}
		}
	}
	if identity, ok := o["identity"].(map[string]any); ok && len(identity) > 0 {
		optional := func(key string) types.String {
			if v, ok := identity[key].(string); ok && v != "" {
				return types.StringValue(v)
			}
			return types.StringNull()
		}
		m.Identity = &identityModel{
			Provider:       types.StringValue(apiString(identity, "provider", "")),
			Audience:       optional("audience"),
			ServiceAccount: optional("service_account"),
			RoleARN:        optional("role_arn"),
			ClientID:       optional("client_id"),
			TenantID:       optional("tenant_id"),
			TokenLifetime:  types.Int64Null(),
		}
		if _, present := identity["token_lifetime"]; present {
			lifetime, err := apiInt(identity, "token_lifetime")
			errs = append(errs, err)
			m.Identity.TokenLifetime = types.Int64Value(lifetime)
		}
	}
	if release, ok := o["release"].(map[string]any); ok {
		m.Release = &releaseModel{
			Provider: types.StringValue(apiString(release, "provider", "github")),
			Repo:     types.StringValue(apiString(release, "repo", "")),
			Asset:    types.StringValue(apiString(release, "asset", "")),
			Slug:     types.StringValue(apiString(release, "slug", "")),
		}
	}
	if err := errors.Join(errs...); err != nil {
		return eventModel{}, fmt.Errorf("event %s: %w", m.ID.ValueString(), err)
	}
	return m, nil
}
